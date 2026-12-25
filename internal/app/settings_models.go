package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/aicheck"
)

type modelLookup struct {
	source aicheck.ModelSource
	row    settingsValue
	step   int
	cancel context.CancelFunc
	token  <-chan struct{}
}

type modelsListedMsg struct {
	token   <-chan struct{}
	catalog aicheck.Catalog
	err     error
}

func (r settingsValue) isModel() bool {
	return r.inline == "chat" || r.inline == "embeddings"
}

func (s *Settings) modelSource(row settingsValue) aicheck.ModelSource {
	c := s.providerConfig()
	s.applyConnections(&c)
	source := aicheck.ModelSource{Provider: s.inlineProvider()}
	if row.inline == "embeddings" {
		source.Provider = c.EffectiveEmbeddingProvider()
		source.Endpoint = c.EmbeddingEndpoint()
		source.APIKey = c.EmbeddingAPIKey()
	} else {
		switch source.Provider {
		case "openai":
			source.Endpoint = firstNonEmptyString(c.OpenAI.BaseURL, defaultOpenAIBaseURL)
			source.APIKey = c.OpenAI.APIKey
		case "claude", "anthropic":
			source.Endpoint = "https://api.anthropic.com/v1"
			source.APIKey = c.Claude.APIKey
		case "ollama":
			source.Endpoint = c.Ollama.Host
		}
	}
	if source.Provider == "ollama" {
		source.Endpoint = firstNonEmptyString(source.Endpoint, defaultOllamaHost)
	}
	// Inherited credentials must not follow a change of host even for a
	// read-only catalog request made before the draft is saved.
	if source.Provider == "openai" && s.needsReplacementKey(&c, row.inline == "embeddings") {
		source.APIKey = ""
	}
	return source
}

func (s *Settings) browseModel(row settingsValue, code rune) tea.Cmd {
	n := &s.menu
	step := 1
	if code == tea.KeyLeft {
		step = -1
	}
	source := s.modelSource(row)
	if _, ok := endpointURL(source.Endpoint); !ok {
		s.panelStatus = "Check the endpoint or type a name manually."
		return nil
	}
	if source.Provider != "ollama" && strings.TrimSpace(source.APIKey) == "" {
		s.panelStatus = "Set the API key or type a name manually."
		return nil
	}
	if catalog, ok := n.catalogs[source]; ok {
		s.showModels(row, step, catalog)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.lookup = &modelLookup{source, row, step, cancel, ctx.Done()}
	s.panelStatus = "Loading models…"
	return func() tea.Msg {
		defer cancel()
		catalog, err := source.ListModels(ctx)
		return modelsListedMsg{ctx.Done(), catalog, err}
	}
}

func (s *Settings) finishModelLookup(msg modelsListedMsg) {
	n := &s.menu
	lookup := n.lookup
	if lookup == nil || msg.token != lookup.token {
		return
	}
	n.lookup = nil
	s.panelStatus = ""
	row, ok := s.textRow()
	if !ok || row.inline != lookup.row.inline || s.modelSource(row) != lookup.source {
		return
	}
	if msg.err != nil {
		s.panelStatus = msg.err.Error()
		return
	}
	if n.catalogs == nil {
		n.catalogs = make(map[aicheck.ModelSource]aicheck.Catalog)
	}
	n.catalogs[lookup.source] = msg.catalog
	s.showModels(row, lookup.step, msg.catalog)
}

func (s *Settings) showModels(row settingsValue, step int, catalog aicheck.Catalog) {
	if s.menu.picker != nil {
		s.menu.picker.populate(catalog)
		s.menu.rankMatches(false)
		return
	}
	names := catalog.Chat
	if row.inline == "embeddings" {
		names = catalog.Embeddings
	}
	if len(names) == 0 {
		s.panelStatus = "No matching models. Enter a name manually."
		return
	}
	current := row.value
	if d := s.menu.changeFor(row.inline); d != nil {
		current = d.choice
	}
	index := slices.Index(names, current)
	if index < 0 {
		if step < 0 {
			index = len(names) - 1
		} else {
			index = 0
		}
	} else {
		index = (index + step + len(names)) % len(names)
	}
	s.stageModel(row, names[index])
	s.panelStatus = fmt.Sprintf("Model %d of %d", index+1, len(names))
}

func (s *Settings) stageModel(row settingsValue, name string) {
	d := &inlineEdit{section: settingsPanelSectionAI, choice: name, value: name}
	if row.inline == "embeddings" {
		d.review = "Saving this model resets cached embeddings."
	}
	s.menu.stage(row, d)
}
