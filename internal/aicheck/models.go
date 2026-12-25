package aicheck

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

// ModelSource identifies a single connection, including unsaved settings.
// It contains credentials and must never be logged or included in errors.
type ModelSource struct {
	Provider, Endpoint, APIKey string
}

type catalogEntry struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Model        string          `json:"model"`
	Capabilities json.RawMessage `json:"capabilities"`
}
type modelPage struct {
	Data    []catalogEntry `json:"data"`
	Models  []catalogEntry `json:"models"`
	HasMore bool           `json:"has_more"`
	LastID  string         `json:"last_id"`
}

type Catalog struct {
	All, Chat, Embeddings []string
}

var errCatalog = errors.New("Cannot list models. Check the endpoint or type a name manually.")

// ListModels only requests metadata. Never forward credentials on redirects
// or surface a provider's response body (which can echo authentication data).
func (src ModelSource) ListModels(ctx context.Context) (Catalog, error) {
	if err := aipolicy.Validate(src.Endpoint); err != nil {
		return Catalog{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var result Catalog
	after := ""
	for range 20 {
		page, err := src.page(ctx, client, after)
		if err != nil {
			return Catalog{}, err
		}
		entries := page.Data
		if src.Provider == "ollama" {
			entries = page.Models
		}
		for _, entry := range entries {
			id := entry.ID
			if src.Provider == "ollama" {
				id = entry.Name
				if id == "" {
					id = entry.Model
				}
			}
			if !validModelID(id) || (id == src.APIKey || len(src.APIKey) >= 6 && strings.Contains(id, src.APIKey)) {
				continue
			}
			result.All = append(result.All, id)
			chat, embed := entry.roles(id)
			if chat {
				result.Chat = append(result.Chat, id)
			}
			if embed {
				result.Embeddings = append(result.Embeddings, id)
			}
		}
		if !page.HasMore {
			slices.Sort(result.All)
			result.All = slices.Compact(result.All)
			slices.Sort(result.Chat)
			slices.Sort(result.Embeddings)
			result.Chat = slices.Compact(result.Chat)
			result.Embeddings = slices.Compact(result.Embeddings)
			return result, nil
		}
		if !validModelID(page.LastID) || page.LastID == after || src.Provider == "ollama" {
			break
		}
		after = page.LastID
	}
	return Catalog{}, errCatalog
}

func (src ModelSource) page(ctx context.Context, client *http.Client, after string) (modelPage, error) {
	var page modelPage
	path := "/models"
	if src.Provider == "ollama" {
		path = "/api/tags"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(src.Endpoint, "/")+path, nil)
	if err != nil || req.URL.User != nil || req.URL.RawQuery != "" || req.URL.Fragment != "" {
		return page, errCatalog
	}
	cursor := "after"
	switch src.Provider {
	case "claude", "anthropic":
		req.Header.Set("x-api-key", src.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		cursor = "after_id"
	case "openai":
		if src.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+src.APIKey)
		}
	case "ollama":
	default:
		return page, errCatalog
	}
	if after != "" {
		q := req.URL.Query()
		q.Set(cursor, after)
		req.URL.RawQuery = q.Encode()
	}
	resp, err := client.Do(req)
	if err != nil {
		return page, errCatalog
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return page, errors.New("Model list denied. Check the API key or type a name manually.")
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&page) != nil {
		return page, errCatalog
	}
	return page, nil
}

func validModelID(id string) bool {
	return id != "" && len(id) <= 512 && !strings.ContainsFunc(id, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) })
}

// Prefer capabilities where supplied. Many compatible servers only list
// opaque deployment names, so keep unrecognized IDs selectable for either role.
func (e catalogEntry) roles(id string) (bool, bool) {
	// Some providers describe capabilities with an object, others use a
	// list of role names. Only the latter is a reliable role filter.
	var caps []string
	if len(e.Capabilities) > 0 && e.Capabilities[0] == '[' {
		_ = json.Unmarshal(e.Capabilities, &caps)
	}
	chat := slices.Contains(caps, "completion") || slices.Contains(caps, "chat")
	embed := slices.Contains(caps, "embedding") || slices.Contains(caps, "embeddings")
	if chat || embed {
		return chat, embed
	}
	name := strings.ToLower(id)
	if strings.Contains(name, "embed") || strings.Contains(name, "bge-") || strings.Contains(name, "minilm") || strings.HasPrefix(name, "e5-") {
		return false, true
	}
	for _, part := range []string{"whisper", "dall-e", "moderation", "gpt-image", "tts-", "transcribe", "realtime", "sora-", "rerank"} {
		if strings.Contains(name, part) {
			return false, false
		}
	}
	for _, prefix := range []string{"gpt-", "chatgpt-", "claude-", "o1", "o3", "o4", "llama", "gemma", "mistral", "qwen", "deepseek"} {
		if strings.HasPrefix(name, prefix) {
			return true, false
		}
	}
	return true, true
}
