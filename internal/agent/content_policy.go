package agent

import (
	"context"
	"errors"
	"strings"

	"github.com/fugue-labs/gollem/core"
	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/searchquery"
)

// A turn's authority comes only from the caller and actual search results.
// Never reconstruct it from serialized prompts, assistant text or citations.
type turnKey struct{}
type turnScope struct {
	input        ChatInput
	refs         map[string]models.MessageRef
	searched     bool
	fallbackText string
}

var errScope = errors.New("request outside the approved chat context")

func newTurnScope(input ChatInput) *turnScope {
	ids := input.SelectedIDs
	if len(ids) == 0 {
		ids = input.VisibleIDs
	}
	scope := &turnScope{input: input, refs: make(map[string]models.MessageRef)}
	for _, id := range ids {
		if input.MessageRefs == nil {
			scope.refs[id] = models.MessageRef{MessageID: id}
		} else if ref, ok := input.MessageRefs[id]; ok && ref.MessageID == id {
			scope.refs[id] = ref
		}
	}
	return scope
}

func scopeFor(ctx context.Context) *turnScope {
	s, _ := ctx.Value(turnKey{}).(*turnScope)
	return s
}

func (s *turnScope) current() bool {
	return s != nil && (s.input.ScopeCurrent == nil || s.input.ScopeCurrent())
}

func (s *turnScope) setSearchResults(rows []*models.EmailData) {
	s.searched = true
	s.refs = make(map[string]models.MessageRef)
	for _, row := range rows {
		if row == nil || row.MessageID == "" {
			continue
		}
		ref := row.MessageRef()
		if prior, ok := s.refs[row.MessageID]; ok && prior != ref {
			// A bare ID cannot disambiguate identical IDs across accounts.
			ref = models.MessageRef{}
		}
		s.refs[row.MessageID] = ref
	}
}

func (s *turnScope) allowsIDs(ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if id == "" || s.refs[id].MessageID != id {
			return false
		}
	}
	return true
}

// Rebuild terms from the user's vocabulary. Never forward model-authored
// search operators, retrieved snippets or other arbitrary text to embeddings.
func (s *turnScope) approvedQuery(query string) string {
	allowed := make(map[string]bool)
	for _, variants := range searchquery.TermVariantGroups(s.input.UserMessage) {
		for _, word := range variants {
			allowed[word] = true
		}
	}
	terms := searchquery.Terms(query)
	for _, term := range terms {
		if !allowed[term] {
			return ""
		}
	}
	return strings.Join(terms, " ")
}

func (s *turnScope) validateCalls(policy chatToolPolicy, response *core.ModelResponse) error {
	if !s.current() {
		return errScope
	}
	seen := make(map[string]bool)
	for _, call := range response.ToolCalls() {
		if call.ToolName == "final_result" {
			continue
		}
		if !policy.allowed[call.ToolName] || seen[call.ToolName] {
			return errScope
		}
		seen[call.ToolName] = true
	}
	return nil
}

// A model may suggest a draft for review only when Compose is active. Timeline
// queries can trigger more network requests, so apply the same retrieval rules
// to structured results and the plain-text fallback.
func (s *turnScope) reviewedResult(result ChatResult) (ChatResult, error) {
	if !s.current() {
		return ChatResult{}, errScope
	}
	if s.input.ComposeSnapshot == nil {
		result.Compose = nil
	}
	if timeline := result.Timeline; timeline != nil {
		switch normalizeTimelineMode(timeline.Mode) {
		case TimelineModeExplicitIDs:
			if !s.allowsIDs(timeline.MessageIDs) {
				result.Timeline = nil
			}
		case TimelineModeKeyword, TimelineModeSemantic, TimelineModeHybrid:
			query := s.approvedQuery(timeline.Query)
			if !chatToolPolicyForInput(s.input).allowed["find_emails"] || query == "" {
				result.Timeline = nil
			} else {
				timeline.Query = query
			}
		default:
			result.Timeline = nil
		}
	}
	return result, nil
}

// Copy request parts so the SDK history and local authority tracking retain
// their original records. Only the outbound representation is screened.
func screenAgentToolReturns(messages []core.ModelMessage) []core.ModelMessage {
	out := append([]core.ModelMessage(nil), messages...)
	for i, message := range out {
		request, ok := message.(core.ModelRequest)
		if !ok {
			continue
		}
		request.Parts = append([]core.ModelRequestPart(nil), request.Parts...)
		for j, part := range request.Parts {
			value, ok := part.(core.ToolReturnPart)
			if !ok {
				continue
			}
			if err := aipolicy.CheckStructuredRetrieved(value.Content); err != nil {
				value.Content = err.Error()
				value.Images = nil
			}
			request.Parts[j] = value
		}
		out[i] = request
	}
	return out
}
