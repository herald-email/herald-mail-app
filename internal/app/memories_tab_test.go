package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type memoriesExploreStubBackend struct {
	stubBackend
	memories []memory.Memory
	queries  []memory.ExploreQuery
}

func (b *memoriesExploreStubBackend) ExploreMemories(ctx context.Context, query memory.ExploreQuery) (memory.ExploreResult, error) {
	if err := ctx.Err(); err != nil {
		return memory.ExploreResult{}, err
	}
	b.queries = append(b.queries, query)
	return memory.BuildExploreResult(b.memories, query), nil
}

func newMemoriesTestModel(t *testing.T, width, height int) (*Model, *memoriesExploreStubBackend) {
	t.Helper()
	backend := &memoriesExploreStubBackend{memories: testExploreMemories()}
	m := New(backend, nil, "", nil, false)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m = updated.(*Model)
	m.loading = false
	m.activeTab = tabMemories
	return m, backend
}

func testExploreMemories() []memory.Memory {
	now := time.Date(2026, 6, 25, 12, 0, 0, 0, time.Local)
	return []memory.Memory{
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "test-memory-cobalt-open",
			Kind:           memory.KindOpenQuestion,
			Claim:          "Mina asked whether the Cobalt Works interview schedule still works.",
			Summary:        "Cobalt Works is waiting on interview availability.",
			Topic:          "Cobalt Works interview",
			People:         []string{"Mina Park", "mina@cobalt-works.example"},
			Company:        "Cobalt Works",
			Domain:         "cobalt-works.example",
			Status:         memory.StatusWaiting,
			Confidence:     0.94,
			LastActivityAt: now.Add(-2 * time.Hour),
			ObsidianTarget: "Job search/active/Cobalt Works/Memory.md",
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceEmail,
				MessageID:  "msg-cobalt",
				Folder:     "INBOX",
				Date:       now.Add(-2 * time.Hour),
				Snippet:    "Does the interview schedule still work?",
			}},
		}, now),
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "test-memory-sergey-reply",
			Kind:           memory.KindLastUserReply,
			Claim:          "You told Sergey you would send availability by Friday.",
			Summary:        "Sergey is waiting on your availability.",
			Topic:          "Senior engineer interview",
			People:         []string{"Sergey", "sergey@example.com"},
			Company:        "Example",
			Domain:         "example.com",
			Status:         memory.StatusWaiting,
			Confidence:     0.89,
			LastActivityAt: now.Add(-24 * time.Hour),
			ObsidianTarget: "People/Sergey.md",
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceSentEmail,
				MessageID:  "msg-sergey",
				Folder:     "Sent",
				Date:       now.Add(-24 * time.Hour),
				Snippet:    "I will send availability by Friday.",
			}},
		}, now),
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "test-memory-cobalt-conflict",
			Kind:           memory.KindTrackStatus,
			Claim:          "Cobalt Works is both waiting and canceled in conflicting sources.",
			Summary:        "Conflicting source evidence needs review.",
			Topic:          "Cobalt Works interview state",
			Company:        "Cobalt Works",
			Domain:         "cobalt-works.example",
			Status:         memory.StatusConflict,
			Confidence:     0.91,
			LastActivityAt: now.Add(-6 * time.Hour),
			ObsidianTarget: "Job search/active/Cobalt Works/Memory.md",
			Details:        memory.MemoryDetails{ReviewReason: "email and note state disagree"},
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceEmail,
				MessageID:  "msg-conflict",
				Folder:     "INBOX",
				Date:       now.Add(-6 * time.Hour),
				Snippet:    "Looking forward to the next conversation.",
			}, {
				SourceType: memory.SourceObsidian,
				Path:       "Job search/active/Cobalt Works/Memory.md",
				Date:       now.Add(-5 * time.Hour),
				Snippet:    "Marked canceled after budget review.",
			}},
		}, now),
	}
}

func applyMemoriesCmd(t *testing.T, m *Model, cmd tea.Cmd) *Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	model, _ := m.Update(cmd())
	return model.(*Model)
}

func TestMemoriesTabLoadsAndRendersFourPaneExplorer(t *testing.T) {
	m, _ := newMemoriesTestModel(t, 220, 50)
	m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())

	rendered := stripANSI(m.renderMainView())
	for _, want := range []string{"4  Memories", "Filters", "Memory Explorer", "Track / Memory", "Sources + Actions", "Cobalt Works", "SOURCE LINKS", "OBSIDIAN", "read-only"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("memories render missing %q:\n%s", want, rendered)
		}
	}
	firstLine := strings.Split(rendered, "\n")[1]
	if !strings.Contains(firstLine, "Cobalt Works interview") {
		t.Fatalf("expected selected memory title in detail frame border, got %q\n%s", firstLine, rendered)
	}
	assertFitsWidth(t, 220, rendered)
}

func TestMemoriesTabSearchFilterAndLocalDismissAreReadOnly(t *testing.T) {
	m, backend := newMemoriesTestModel(t, 120, 36)
	m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())

	model, _ := m.handleMemoriesKey(keyRunes("/"))
	m = model.(*Model)
	model, cmd := m.handleMemoriesKey(keyRunes("Sergey"))
	m = applyMemoriesCmd(t, model.(*Model), cmd)
	if len(backend.queries) == 0 || backend.queries[len(backend.queries)-1].Text != "Sergey" {
		t.Fatalf("last query = %#v, want Sergey search", backend.queries)
	}
	rendered := stripANSI(m.renderMainView())
	if !strings.Contains(rendered, "Sergey") || strings.Contains(rendered, "Mina asked") {
		t.Fatalf("search render did not narrow to Sergey:\n%s", rendered)
	}
	model, cmd = m.handleMemoriesKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = applyMemoriesCmd(t, model.(*Model), cmd)

	m.memories.focusPanel = memoriesFocusRail
	m.memories.railIdx = 0
	m.applyMemoryRailChoice(m.memoryRailChoices()[1])
	m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())
	if m.memories.filter != memory.ExploreFilterOpenLoops {
		t.Fatalf("filter = %q, want open loops", m.memories.filter)
	}

	before := len(m.memoryVisibleRows())
	model, _ = m.handleMemoriesKey(keyRunes("x"))
	m = model.(*Model)
	if got := len(m.memoryVisibleRows()); got != before-1 {
		t.Fatalf("visible rows after local dismiss = %d, want %d", got, before-1)
	}
	if len(backend.memories) != 3 {
		t.Fatalf("backend memories mutated by local dismiss: %d", len(backend.memories))
	}
}

func TestMemoriesTabEmptyUnavailableAndWidthFit(t *testing.T) {
	m := New(&stubBackend{}, nil, "", nil, false)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(*Model)
	m.loading = false
	m.activeTab = tabMemories
	m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())

	rendered := stripANSI(m.renderMainView())
	if !strings.Contains(rendered, "No memories indexed") {
		t.Fatalf("empty memories render missing empty state:\n%s", rendered)
	}
	assertFitsWidth(t, 80, rendered)
}

func TestMemoriesShortcutHelpAdvertisesReadOnlyActions(t *testing.T) {
	m, _ := newMemoriesTestModel(t, 120, 36)
	m.showHelp = true
	help := stripANSI(m.renderShortcutHelpPanel())
	for _, want := range []string{"Memories", "cycle filter, list, dossier, and source panes", "refresh memory exploration", "hide the selected row for this session"} {
		if !strings.Contains(help, want) {
			t.Fatalf("memories shortcut help missing %q:\n%s", want, help)
		}
	}
}

func TestMemoriesPanelFocusUsesArrowsAndTabHints(t *testing.T) {
	m, _ := newMemoriesTestModel(t, 120, 36)
	m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())
	if m.memories.focusPanel != memoriesFocusRail {
		t.Fatalf("initial memories focus = %d, want rail", m.memories.focusPanel)
	}

	model, _ := m.handleMemoriesKey(tea.KeyPressMsg{Code: tea.KeyRight})
	m = model.(*Model)
	if m.memories.focusPanel != memoriesFocusList {
		t.Fatalf("right arrow focus = %d, want list", m.memories.focusPanel)
	}

	model, _ = m.handleMemoriesKey(tea.KeyPressMsg{Code: tea.KeyRight})
	m = model.(*Model)
	if m.memories.focusPanel != memoriesFocusDetail {
		t.Fatalf("second right arrow focus = %d, want detail", m.memories.focusPanel)
	}

	model, _ = m.handleMemoriesKey(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = model.(*Model)
	if m.memories.focusPanel != memoriesFocusList {
		t.Fatalf("left arrow focus = %d, want list", m.memories.focusPanel)
	}

	model, _ = m.handleMemoriesKey(tea.KeyPressMsg{Code: tea.KeyTab})
	m = model.(*Model)
	if m.memories.focusPanel != memoriesFocusDetail {
		t.Fatalf("tab focus = %d, want detail", m.memories.focusPanel)
	}

	hints := stripANSI(m.renderKeyHints())
	if !strings.Contains(hints, "←/→ or tab/shift+tab: panels") {
		t.Fatalf("memories status hints did not advertise arrow/tab panel switching:\n%s", hints)
	}
}

func TestMemoryEvidenceAttributionAndFailure(t *testing.T) {
	m, _ := newMemoriesTestModel(t, 220, 50)
	m.timeline.emails = []*models.EmailData{{MessageID: "same", AccountID: "a", Sender: "Ari"}, {MessageID: "same", AccountID: "b", Sender: "Rae"}}
	m.memories.result.Rows = []memory.ExploreRow{{ID: "sample", Sources: []memory.SourceSummary{
		{Label: "same", SourceType: memory.SourceEmail, AccountID: "a"},
		{Label: "same", SourceType: memory.SourceEmail},
	}}}
	m.resolveMemorySenders()
	sources := m.memories.result.Rows[0].Sources
	if sources[0].Sender != "Ari" || sources[1].Sender != "" {
		t.Fatalf("unsafe sender attribution: %#v", sources)
	}
	m.openSelectedMemorySource()
	if !strings.Contains(stripANSI(m.renderMemoriesSources(70, 6)), "No excerpt recorded.") {
		t.Error("missing snippet not identified")
	}
	m.memories.result.Rows = nil
	m.memories.err = "Mailbox unavailable"
	if !strings.Contains(stripANSI(m.renderMainView()), "Could not load memories") {
		t.Fatal("failure presented as an empty index")
	}
}

func TestMemoryConflictingSourcesAndRemappedUndo(t *testing.T) {
	m, _ := newMemoriesTestModel(t, 220, 50)
	m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())
	for i, row := range m.memoryVisibleRows() {
		if row.Status == memory.StatusConflict && row.Memory != nil {
			m.memories.rowIdx = i
			break
		}
	}
	row, _ := m.selectedMemoryRow()
	if row.Status != memory.StatusConflict || len(row.Sources) < 2 {
		t.Fatal("expected conflict")
	}
	if got := stripANSI(m.renderMemoriesDetail(100, 30)); !strings.Contains(got, row.Sources[0].Snippet) || !strings.Contains(got, row.Sources[1].Snippet) {
		t.Errorf("missing evidence %s", got)
	}
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  memories:\n    normal:\n      b: memory.restore\n")); err != nil {
		t.Fatal(err)
	}
	m.Update(keyRunes("x"))
	if !strings.Contains(stripANSI(m.renderKeyHints()), "b: undo hide") {
		t.Fatal("no remapped recovery")
	}
	m.Update(keyRunes("b"))
	if restored, _ := m.selectedMemoryRow(); restored.ID != row.ID {
		t.Fatal("did not restore hidden memory")
	}
}

func TestMemoriesSearchOwnsPrintableText(t *testing.T) {
	m, _ := newMemoriesTestModel(t, 220, 50)
	m.Update(keyRunes("/"))
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "C", Mod: tea.ModShift})
	m.Update(keyRunes("obalt"))
	m.Update(keyRunes("q"))
	if got := m.memories.search; got != "Cobaltq" || !m.memories.searchMode || m.quitConfirmationActive() {
		t.Errorf("search should own shifted and browse keys, got %q", got)
	}
	if hints := stripANSI(m.renderKeyHints()); strings.Contains(hints, ": quit") || !strings.Contains(hints, "enter: run") {
		t.Errorf("hints must describe the query field: %s", hints)
	}
	m.Update(tea.PasteMsg{Content: " 鈴木\nCOBALT"})
	if got := m.memories.search; got != "Cobaltq 鈴木 COBALT" {
		t.Errorf("single-line paste got %q", got)
	}
	m.Update(keyCode(tea.KeyEsc))
	if m.memories.searchMode || m.memories.search != "" || m.activeTab != tabMemories {
		t.Fatal("Esc should clear search and return to Memories")
	}
}

func TestMemoriesFocusThroughGlobalDispatch(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {220, 50}} {
		m, _ := newMemoriesTestModel(t, size[0], size[1])
		m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())
		for _, want := range []int{memoriesFocusList, memoriesFocusDetail, memoriesFocusSources, memoriesFocusRail} {
			m.Update(keyCode(tea.KeyTab))
			if got := m.memories.focusPanel; got != want {
				t.Fatalf("Tab at %v focused %d, want %d", size, got, want)
			}
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.memories.focusPanel != memoriesFocusSources {
			t.Fatal("Shift+Tab should reverse focus")
		}
		m.Update(keyCode(tea.KeyF6))
		if m.memories.focusPanel != memoriesFocusRail {
			t.Fatal("F6 should follow the same focus order")
		}
	}
}

func TestMemoryEvidenceAndRestore(t *testing.T) {
	m, backend := newMemoriesTestModel(t, 80, 24)
	m = applyMemoriesCmd(t, m, m.loadMemoriesExplore())
	_, _ = m.handleMemoriesKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := stripANSI(m.renderMainView())
	for _, s := range []string{"Mina asked", "Jun 25", "Does the interview schedule still work?", "Mina Park"} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q", s)
		}
	}
	initialRows := len(m.memoryVisibleRows())
	before, _ := m.selectedMemoryRow()
	_, _ = m.handleMemoriesKey(keyRunes("x"))
	if !strings.Contains(stripANSI(m.renderKeyHints()), "undo") {
		t.Error("no way to recover")
	}
	_, _ = m.handleMemoriesKey(keyRunes("u"))
	after, _ := m.selectedMemoryRow()
	if before.ID != after.ID || len(m.memoryVisibleRows()) != initialRows || len(backend.memories) != 3 {
		t.Error("restore did not reselect hidden row")
	}
}
func TestMemoryEvidenceMissingAndZero(t *testing.T) {
	m, _ := newMemoriesTestModel(t, 220, 50)
	m.memories.result.Rows = []memory.ExploreRow{{ID: "empty", Title: "Cobalt Works", Summary: "Review schedule"}}
	got := stripANSI(m.renderMainView())
	for _, fake := range []string{"0.00", "Engineering, Hiring", "Job search/active", "Interview / Opportunity"} {
		if strings.Contains(got, fake) {
			t.Errorf("invented %s", fake)
		}
	}
	m.memories.result.Rows[0].Memory = &memory.Memory{Confidence: 0}
	if !strings.Contains(stripANSI(m.renderMemoriesDetail(55, 20)), "0.00") {
		t.Fatal("stored zero lost")
	}
}
