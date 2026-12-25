package aicheck

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/config"
)

const (
	defaultOllamaHost           = aipolicy.Ollama
	defaultOllamaModel          = "gemma3:4b"
	defaultOllamaEmbeddingModel = "nomic-embed-text-v2-moe"
	defaultOllamaTimeout        = 6 * time.Second
)

// MissingModel describes one configured local Ollama model that is not installed.
type MissingModel struct {
	Role string
	Name string
}

// Result is the bounded readiness result for local Ollama model validation.
type Result struct {
	Host    string
	Missing []MissingModel
	Failure error
}

func (r Result) OK() bool {
	return r.Failure == nil && len(r.Missing) == 0
}

func (r Result) Err() error {
	if r.OK() {
		return nil
	}
	if r.Failure != nil {
		return r.Failure
	}
	names := make([]string, 0, len(r.Missing))
	for _, missing := range r.Missing {
		names = append(names, missing.Name)
	}
	return fmt.Errorf("missing Ollama model(s): %s", strings.Join(dedupeStrings(names), ", "))
}

func (r Result) InstallCommands() []string {
	names := make([]string, 0, len(r.Missing))
	for _, missing := range r.Missing {
		if trimmed := strings.TrimSpace(missing.Name); trimmed != "" {
			names = append(names, trimmed)
		}
	}
	names = dedupeStrings(names)
	commands := make([]string, 0, len(names))
	for _, name := range names {
		commands = append(commands, "ollama pull "+name)
	}
	return commands
}

func (r Result) UserMessage(logPath, configPath string) string {
	if r.OK() {
		return "Ollama models are installed."
	}
	var parts []string
	if r.Failure != nil {
		host := strings.TrimSpace(r.Host)
		if host == "" {
			host = defaultOllamaHost
		}
		parts = append(parts, fmt.Sprintf("Ollama is not reachable at %s: %s.", host, sanitizeError(r.Failure)))
	} else {
		descriptions := make([]string, 0, len(r.Missing))
		for _, missing := range r.Missing {
			descriptions = append(descriptions, strings.TrimSpace(missing.Role)+" "+strings.TrimSpace(missing.Name))
		}
		parts = append(parts, "Ollama model(s) are not installed: "+strings.Join(dedupeStrings(descriptions), ", ")+".")
	}
	if commands := r.InstallCommands(); len(commands) > 0 {
		parts = append(parts, "Install: "+strings.Join(commands, " ; ")+".")
	}
	if configPath != "" {
		parts = append(parts, "Settings were not saved to "+configPath+".")
	} else {
		parts = append(parts, "Settings were not saved.")
	}
	if logPath != "" {
		parts = append(parts, "Debug log: "+logPath)
	}
	return strings.Join(parts, " ")
}

func (r Result) CompactMessage() string {
	if r.OK() {
		return "Ollama models are installed."
	}
	if commands := r.InstallCommands(); len(commands) > 0 {
		return "AI unavailable. Install: " + strings.Join(commands, " ; ")
	}
	return "AI unavailable. " + sanitizeError(r.Err())
}

type tagsResponse struct {
	Models []struct {
		Name  string `json:"name"`
		Model string `json:"model"`
	} `json:"models"`
}

// ValidateOllamaModels confirms that configured local Ollama model names are
// present in /api/tags. It never pulls or runs a model.
func ValidateOllamaModels(ctx context.Context, cfg *config.Config) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, defaultOllamaTimeout)
	defer cancel()
	result := Result{Host: ollamaHost(cfg)}
	for _, target := range ollamaTargets(cfg) {
		result = validateHost(ctx, target.host, target.models)
		if !result.OK() {
			return result
		}
	}
	return result
}

func validateHost(ctx context.Context, host string, models []MissingModel) Result {
	if err := aipolicy.Validate(host); err != nil {
		return Result{Host: "[invalid endpoint]", Failure: err}
	}
	result := Result{Host: host}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(host, "/")+"/api/tags", nil)
	if err != nil {
		result.Failure = aipolicy.RequestError(err)
		return result
	}
	client := aipolicy.NewClient(host, defaultOllamaTimeout, nil)
	resp, err := client.Do(req)
	if err != nil {
		result.Failure = aipolicy.RequestError(err)
		return result
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		result.Failure = fmt.Errorf("ollama /api/tags returned %d", resp.StatusCode)
		return result
	}

	var tags tagsResponse
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		result.Failure = fmt.Errorf("invalid Ollama model list")
		return result
	}
	installed := make(map[string]bool)
	for _, model := range tags.Models {
		if name := strings.TrimSpace(model.Name); name != "" {
			installed[name] = true
		}
		if name := strings.TrimSpace(model.Model); name != "" {
			installed[name] = true
		}
	}
	for _, required := range models {
		if !modelInstalled(installed, required.Name) {
			result.Missing = append(result.Missing, required)
		}
	}
	return result
}

func RequiresOllamaModelValidation(previous, candidate *config.Config) bool {
	next := ollamaTargets(candidate)
	return len(next) > 0 && !slices.EqualFunc(ollamaTargets(previous), next, func(a, b ollamaTarget) bool {
		return a.host == b.host && slices.Equal(a.models, b.models)
	})
}

func OllamaConfigured(cfg *config.Config) bool {
	return len(ollamaTargets(cfg)) > 0
}

type ollamaTarget struct {
	host   string
	models []MissingModel
}

// Query a shared host once. With separate hosts each only needs its own model.
func ollamaTargets(cfg *config.Config) []ollamaTarget {
	if cfg == nil || strings.TrimSpace(cfg.AI.Provider) == "disabled" {
		return nil
	}
	var targets []ollamaTarget
	if usesOllamaChat(cfg) && strings.TrimSpace(cfg.Ollama.Host) != "" {
		chat := MissingModel{Role: "chat/classification", Name: modelValue(cfg.Ollama.Model, defaultOllamaModel)}
		targets = append(targets, ollamaTarget{host: strings.TrimRight(ollamaHost(cfg), "/"), models: []MissingModel{chat}})
	}
	if cfg.EffectiveEmbeddingProvider() == config.EmbeddingProviderOllama {
		host := strings.TrimRight(cfg.EmbeddingEndpoint(), "/")
		embed := MissingModel{Role: "embedding", Name: effectiveEmbeddingModel(cfg)}
		if len(targets) > 0 && targets[0].host == host {
			if targets[0].models[0].Name == embed.Name {
				targets[0].models[0].Role = "chat/classification and embedding"
			} else {
				targets[0].models = append(targets[0].models, embed)
			}
		} else if host != "" {
			targets = append(targets, ollamaTarget{host: host, models: []MissingModel{embed}})
		}
	}
	return targets
}

func usesOllamaChat(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	provider := strings.TrimSpace(cfg.AI.Provider)
	return provider == "" || provider == "ollama"
}

func ollamaHost(cfg *config.Config) string {
	if cfg == nil || strings.TrimSpace(cfg.Ollama.Host) == "" {
		return defaultOllamaHost
	}
	return strings.TrimSpace(cfg.Ollama.Host)
}

func effectiveEmbeddingModel(cfg *config.Config) string {
	if cfg == nil {
		return defaultOllamaEmbeddingModel
	}
	return modelValue(cfg.EffectiveEmbeddingModel(), defaultOllamaEmbeddingModel)
}

func modelValue(value, fallback string) string {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return trimmed
	}
	return fallback
}

func modelInstalled(installed map[string]bool, required string) bool {
	required = strings.TrimSpace(required)
	if required == "" {
		return true
	}
	if installed[required] {
		return true
	}
	if !strings.Contains(required, ":") && installed[required+":latest"] {
		return true
	}
	return false
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	var out []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func sanitizeError(err error) string {
	if err == nil {
		return "unknown error"
	}
	msg := strings.TrimSpace(err.Error())
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.ReplaceAll(msg, "\r", " ")
	if len(msg) > 220 {
		msg = msg[:217] + "..."
	}
	return msg
}
