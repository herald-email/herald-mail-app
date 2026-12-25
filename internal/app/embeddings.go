package app

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// --- Embedding helpers ---

var backgroundAIWarnings sync.Map

type scopedEmbeddingBackend interface {
	GetUnembeddedRefsWithBody(folder string) ([]models.MessageRef, error)
	GetUncachedBodyRefs(folder string, limit int) ([]models.MessageRef, error)
	GetEmailByRef(ref models.MessageRef) (*models.EmailData, error)
	GetBodyTextByRef(ref models.MessageRef) (string, error)
	FetchAndCacheBodyByRef(ref models.MessageRef) (*models.EmailBody, error)
	StoreEmbeddingChunksByRef(ref models.MessageRef, chunks []models.EmbeddingChunk) error
}

func (m *Model) backgroundSemanticEnabled() bool {
	return m != nil &&
		!m.demoMode &&
		m.classifier != nil &&
		m.cfg != nil &&
		m.cfg.Semantic.Enabled && m.cfg.CheckSharing("ai") == nil && m.cfg.CheckSharing("background") == nil
}

func (m *Model) cancelBackgroundWork() {
	m.backgroundWorkGeneration++
	m.embeddingBatchActive = false
	m.contactEnrichmentActive = false
	m.embeddingDone = 0
	m.embeddingTotal = 0
	m.previewPrewarmActive = false
	m.previewPrewarmDone = 0
	m.previewPrewarmTotal = 0
	m.previewPrewarmWarmed = 0
	m.previewPrewarmSkipped = 0
}

func (m *Model) startEmbeddingBatchIfNeeded() tea.Cmd {
	if !m.backgroundSemanticEnabled() || m.embeddingBatchActive {
		return nil
	}
	m.embeddingBatchActive = true
	return m.runEmbeddingBatch(m.currentFolder, m.backgroundWorkGeneration)
}

func (m *Model) startContactEnrichmentIfNeeded() tea.Cmd {
	if !m.backgroundSemanticEnabled() || m.contactEnrichmentActive {
		return nil
	}
	m.contactEnrichmentActive = true
	return m.runContactEnrichment(m.backgroundWorkGeneration)
}

// embedChunksForEmail strips, chunks, and embeds an email body for semantic search.
// Uses nomic-embed-text's search_document: prefix for asymmetric retrieval.
// Returns nil if classifier is nil, body is empty, or all embeddings fail.
func embedChunksForEmail(email *models.EmailData, bodyText string, classifier ai.AIClient) ([]models.EmbeddingChunk, error) {
	if classifier == nil || email == nil || bodyText == "" {
		return nil, nil
	}
	if err := aipolicy.CheckRetrieved(email.Sender, email.Subject, bodyText); err != nil {
		return nil, err
	}
	cleaned := ai.StripQuotedText(bodyText)
	if cleaned == "" {
		cleaned = email.Subject // fallback: at least embed the subject
	}
	rawChunks := ai.ChunkText(cleaned, 800, 200, 10)
	if len(rawChunks) == 0 {
		return nil, nil
	}
	date := email.Date.Format("2006-01-02")
	var result []models.EmbeddingChunk
	var firstErr error
	for i, chunk := range rawChunks {
		vec, doc, err := embedDocumentChunkWithFallback(classifier, email.Sender, date, email.Subject, chunk)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			logger.Debug("embed chunk %d: %v", i, err)
			continue
		}
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(doc)))
		result = append(result, models.EmbeddingChunk{
			MessageID:   email.MessageID,
			ChunkIndex:  i,
			Embedding:   vec,
			ContentHash: hash,
		})
	}
	if len(result) == 0 {
		return nil, firstErr
	}
	return result, nil
}

func embedDocumentChunkWithFallback(classifier ai.AIClient, sender, date, subject, chunk string) ([]float32, string, error) {
	buildDoc := func(body string) string {
		return ai.BuildDocumentChunk(sender, date, subject, body)
	}

	body := chunk
	doc := buildDoc(body)
	vec, err := classifier.Embed(doc)
	if err == nil {
		return vec, doc, nil
	}
	if !ai.IsContextLengthError(err) {
		return nil, "", err
	}

	for {
		runes := []rune(body)
		if len(runes) <= 120 {
			break
		}
		nextLen := len(runes) / 2
		if nextLen < 120 {
			nextLen = 120
		}
		body = string(runes[:nextLen])
		doc = buildDoc(body)
		vec, err = classifier.Embed(doc)
		if err == nil {
			return vec, doc, nil
		}
		if !ai.IsContextLengthError(err) {
			return nil, "", err
		}
	}

	doc = buildDoc(subject)
	vec, err = classifier.Embed(doc)
	return vec, doc, err
}

func warnBackgroundAIOnce(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if _, loaded := backgroundAIWarnings.LoadOrStore(msg, struct{}{}); loaded {
		return
	}
	logger.Warn("%s", msg)
}

func backgroundAIForEmail(base ai.AIClient, email *models.EmailData) ai.AIClient {
	if email == nil {
		return base
	}
	return ai.WithSourceID(base, string(email.MessageRef().SourceID))
}

func backgroundAIForActiveAccount(base ai.AIClient, b backend.Backend) ai.AIClient {
	accountAware, ok := b.(backend.AccountAwareBackend)
	if !ok {
		return base
	}
	info := accountAware.ActiveAccount()
	if info.SourceID == "" || info.SourceID == backend.AllAccountsSourceID {
		return base
	}
	return ai.WithSourceID(base, string(info.SourceID))
}

// runEmbeddingBatch processes one batch of emails for semantic search embedding.
// Pass 1 embeds emails with cached body text.
// Pass 2 lazily fetches bodies for emails not yet cached (rate-limited to 5 per call).
func (m *Model) runEmbeddingBatch(folder string, generation int64) tea.Cmd {
	if !m.backgroundSemanticEnabled() {
		return nil
	}
	backgroundAI := ai.WithTaskKind(ai.WithPriority(m.classifier, ai.PriorityBackground), ai.TaskKindEmbedding)
	mailbox := m.backend
	return func() tea.Msg {
		if backgroundAI == nil {
			return EmbeddingDoneMsg{Folder: folder, Generation: generation}
		}
		notice := ""
		// Pass 1: embed emails that already have body_text in cache
		if scoped, ok := mailbox.(scopedEmbeddingBackend); ok {
			if refs, err := scoped.GetUnembeddedRefsWithBody(folder); err == nil && len(refs) > 0 {
				if len(refs) > 5 {
					refs = refs[:5]
				}
				for _, ref := range refs {
					email, err := scoped.GetEmailByRef(ref)
					if err != nil || email == nil {
						continue
					}
					bodyText, err := scoped.GetBodyTextByRef(ref)
					if err != nil || bodyText == "" {
						continue
					}
					chunks, embErr := embedChunksForEmail(email, bodyText, backgroundAIForEmail(backgroundAI, email))
					if len(chunks) > 0 {
						if err := scoped.StoreEmbeddingChunksByRef(email.MessageRef(), chunks); err != nil {
							logger.Warn("StoreEmbeddingChunksByRef failed: %v", err)
						}
					} else if embErr != nil {
						warnBackgroundAIOnce("runEmbeddingBatch: embeddings deferred or unavailable: %v", embErr)
						if notice == "" && (ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred) {
							notice = aiGuidanceNotice(embErr)
						}
						if ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred {
							break
						}
					}
				}
			}
		} else if ids, err := mailbox.GetUnembeddedIDsWithBody(folder); err == nil && len(ids) > 0 {
			if len(ids) > 5 {
				ids = ids[:5]
			}
			for _, id := range ids {
				email, err := mailbox.GetEmailByID(id)
				if err != nil || email == nil {
					continue
				}
				bodyText, err := mailbox.GetBodyText(id)
				if err != nil || bodyText == "" {
					continue
				}
				chunks, embErr := embedChunksForEmail(email, bodyText, backgroundAIForEmail(backgroundAI, email))
				if len(chunks) > 0 {
					if err := mailbox.StoreEmbeddingChunks(id, chunks); err != nil {
						logger.Warn("StoreEmbeddingChunks failed: %v", err)
					}
				} else if embErr != nil {
					warnBackgroundAIOnce("runEmbeddingBatch: embeddings deferred or unavailable: %v", embErr)
					if notice == "" && (ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred) {
						notice = aiGuidanceNotice(embErr)
					}
					if ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred {
						break
					}
				}
			}
		}

		// Pass 2: lazily fetch bodies for emails with neither body_text nor chunks
		if scoped, ok := mailbox.(scopedEmbeddingBackend); ok {
			if uncached, err := scoped.GetUncachedBodyRefs(folder, 2); err == nil {
				for _, ref := range uncached {
					email, err := scoped.GetEmailByRef(ref)
					if err != nil || email == nil {
						continue
					}
					body, err := scoped.FetchAndCacheBodyByRef(ref)
					if err != nil || body == nil || body.TextPlain == "" {
						continue
					}
					chunks, embErr := embedChunksForEmail(email, body.TextPlain, backgroundAIForEmail(backgroundAI, email))
					if len(chunks) > 0 {
						if err := scoped.StoreEmbeddingChunksByRef(email.MessageRef(), chunks); err != nil {
							logger.Warn("StoreEmbeddingChunksByRef (lazy) failed: %v", err)
						}
					} else if embErr != nil {
						warnBackgroundAIOnce("runEmbeddingBatch: lazy embeddings deferred or unavailable: %v", embErr)
						if notice == "" && (ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred) {
							notice = aiGuidanceNotice(embErr)
						}
						if ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred {
							break
						}
					}
				}
			}
		} else if uncached, err := mailbox.GetUncachedBodyIDs(folder, 2); err == nil {
			for _, id := range uncached {
				email, err := mailbox.GetEmailByID(id)
				if err != nil || email == nil {
					continue
				}
				body, err := mailbox.FetchAndCacheBody(id)
				if err != nil || body == nil || body.TextPlain == "" {
					continue
				}
				chunks, embErr := embedChunksForEmail(email, body.TextPlain, backgroundAIForEmail(backgroundAI, email))
				if len(chunks) > 0 {
					if err := mailbox.StoreEmbeddingChunks(id, chunks); err != nil {
						logger.Warn("StoreEmbeddingChunks (lazy) failed: %v", err)
					}
				} else if embErr != nil {
					warnBackgroundAIOnce("runEmbeddingBatch: lazy embeddings deferred or unavailable: %v", embErr)
					if notice == "" && (ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred) {
						notice = aiGuidanceNotice(embErr)
					}
					if ai.IsUnavailableError(embErr) || embErr == ai.ErrDeferred {
						break
					}
				}
			}
		}

		done, total, _ := mailbox.GetEmbeddingProgress(folder)
		if total == 0 || done >= total {
			return EmbeddingDoneMsg{Folder: folder, Generation: generation}
		}
		return EmbeddingProgressMsg{Folder: folder, Generation: generation, Done: done, Total: total, Notice: notice}
	}
}

// runContactEnrichment fetches up to 5 unenriched contacts (email_count >= 3),
// calls Ollama to extract company + topics, stores the results, then embeds each
// enriched contact and stores the embedding. Returns ContactEnrichedMsg.
// This is a no-op (returns Count: 0) when no contacts need enrichment.
func (m *Model) runContactEnrichment(generation int64) tea.Cmd {
	if !m.backgroundSemanticEnabled() {
		return nil
	}
	mailbox, classifier := m.backend, m.classifier
	return func() tea.Msg {
		backgroundAI := ai.WithTaskKind(ai.WithPriority(classifier, ai.PriorityBackground), ai.TaskKindContactEnrich)
		backgroundAI = backgroundAIForActiveAccount(backgroundAI, mailbox)
		if backgroundAI == nil {
			return ContactEnrichedMsg{Count: 0, Background: true, Generation: generation}
		}
		contacts, err := mailbox.GetContactsToEnrich(3, 1)
		if err != nil {
			logger.Warn("runContactEnrichment: GetContactsToEnrich: %v", err)
			return ContactEnrichedMsg{Count: 0, Background: true, Generation: generation}
		}
		if len(contacts) == 0 {
			return ContactEnrichedMsg{Count: 0, Background: true, Generation: generation}
		}

		enriched := 0
		notice := ""
		seenWarnings := map[string]bool{}
		logWarnOnce := func(format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			if seenWarnings[msg] {
				return
			}
			seenWarnings[msg] = true
			logger.Warn("%s", msg)
		}
		for _, contact := range contacts {
			// Fetch recent email subjects for this contact
			subjects, err := mailbox.GetRecentSubjectsByContact(contact.Email, 10)
			if err != nil {
				logWarnOnce("runContactEnrichment: GetRecentSubjectsByContact failed: %v", err)
				continue
			}

			// Ask Ollama to extract company and topics
			company, topics, err := backgroundAI.EnrichContact(contact.Email, subjects)
			if err != nil {
				logWarnOnce("runContactEnrichment: EnrichContact failed: %v", err)
				if notice == "" {
					notice = aiGuidanceNotice(err)
				}
				break
			}

			// Store enrichment result (even if company and topics are empty — marks as processed)
			if err := mailbox.UpdateContactEnrichment(contact.Email, company, topics); err != nil {
				logger.Warn("runContactEnrichment: UpdateContactEnrichment failed: %v", err)
				continue
			}

			// Build embedding text and embed
			displayName := contact.DisplayName
			if displayName == "" {
				displayName = contact.Email
			}
			topicsStr := strings.Join(topics, ", ")
			embText := displayName + " " + contact.Email
			if company != "" {
				embText += " from " + company
			}
			if topicsStr != "" {
				embText += ", topics: " + topicsStr
			}

			vec, embErr := backgroundAI.Embed(embText)
			if embErr != nil {
				logWarnOnce("runContactEnrichment: Embed %s: %v", contact.Email, embErr)
				if notice == "" {
					notice = aiGuidanceNotice(embErr)
				}
				// Enrichment still counts even if embedding fails
			} else {
				if storeErr := mailbox.UpdateContactEmbedding(contact.Email, vec); storeErr != nil {
					logWarnOnce("runContactEnrichment: UpdateContactEmbedding %s: %v", contact.Email, storeErr)
				}
			}

			enriched++
		}

		return ContactEnrichedMsg{Count: enriched, Notice: notice, Background: true, Generation: generation}
	}
}
