package memory

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestVaultRejectsLinkedNoteAndParent(t *testing.T) {
	for _, name := range []string{"note", "directory", "hardlink"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			settings := DefaultSettings()
			settings.Obsidian.Enabled = true
			settings.Obsidian.VaultPath = t.TempDir()
			settings.Destinations.Research = "Research/Notes"
			record := testMemory("Synthetic memory")
			record.ObsidianTarget = "Research/Notes/item.md"
			plan, err := PlanObsidianSync(ctx, []Memory{record}, settings, true)
			if err != nil || len(plan.Previews) != 1 {
				t.Fatalf("initial plan: %v, previews %d", err, len(plan.Previews))
			}
			external := t.TempDir()
			outside := filepath.Join(external, "Notes", "item.md")
			if err := os.MkdirAll(filepath.Dir(outside), 0700); err != nil {
				t.Fatal(err)
			}
			const original = "# Outside\n\nOnly in the external folder. https://example.test/item\n"
			if err := os.WriteFile(outside, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(settings.Obsidian.VaultPath, record.ObsidianTarget)
			target := outside
			if name == "directory" {
				link = filepath.Join(settings.Obsidian.VaultPath, "Research")
				target = external
			}
			if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			createLink := os.Symlink
			if name == "hardlink" {
				createLink = os.Link
			}
			if err := createLink(target, link); err != nil {
				t.Fatal(err)
			}
			if notes, err := LoadConfiguredObsidianNotes(ctx, settings); err == nil || len(notes) != 0 {
				t.Error("import did not reject linked note")
			}
			if notes, err := LoadConfiguredResearchNotes(ctx, settings); err == nil || len(notes) != 0 {
				t.Error("research import did not reject linked note")
			}
			if _, err := PlanObsidianSync(ctx, []Memory{record}, settings, true); err == nil {
				t.Error("sync preview followed link")
			}
			store, err := NewFileStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			result, err := store.ApplyObsidianSync(ctx, plan)
			if err == nil || len(result.Failures) != 1 || len(result.Written) != 0 {
				t.Error("approved sync did not reject link introduced after preview")
			}
			if data, err := os.ReadFile(outside); err != nil || string(data) != original {
				t.Error("external note changed")
			}
		})
	}
}

func TestStoreRejectsLinkedSubdirectories(t *testing.T) {
	ctx := t.Context()
	base, outside := t.TempDir(), t.TempDir()
	store, err := NewFileStore(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"records", "state"} {
		if err := os.Symlink(outside, filepath.Join(base, dir)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := store.Append(ctx, testMemory("Synthetic memory")); err == nil {
		t.Error("record creation followed linked directory")
	}
	if err := store.writeObsidianSyncState(ctx, ObsidianSyncState{}); err == nil {
		t.Error("sync state write followed linked directory")
	}
	if _, err := store.AppendControlEvent(ctx, NewPinEvent("example", "", testTime())); err == nil {
		t.Error("log write followed linked directory")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Error("created files or directories outside the memory store")
	}
	for _, name := range []string{controlLogRelPath, obsidianSyncStateRelPath} {
		if err := os.WriteFile(filepath.Join(outside, filepath.Base(name)), []byte("{}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.ReadControlEvents(ctx); err == nil {
		t.Error("log read followed linked directory")
	}
	if _, err := store.ReadObsidianSyncState(ctx); err == nil {
		t.Error("sync state read followed linked directory")
	}
}

func TestAbsentVaultAndStoreAreReadOnlyUntilApply(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	settings := DefaultSettings()
	settings.Obsidian.Enabled = true
	settings.Obsidian.VaultPath = filepath.Join(base, "vault")
	record := testMemory("Synthetic memory")
	record.ObsidianTarget = "Research/item.md"
	store, err := NewFileStore(filepath.Join(base, "memories"))
	if err != nil {
		t.Fatal(err)
	}
	if notes, err := LoadConfiguredResearchNotes(ctx, settings); err != nil || len(notes) != 0 {
		t.Fatalf("empty research: %v", err)
	}
	if notes, err := LoadConfiguredObsidianNotes(ctx, settings); err != nil || len(notes) != 0 {
		t.Fatalf("empty notes: %v", err)
	}
	if events, err := store.ReadControlEvents(ctx); err != nil || len(events) != 0 {
		t.Fatalf("empty events: %v", err)
	}
	if _, err := store.ReadObsidianSyncState(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing state: %v", err)
	}
	plan, err := PlanObsidianSync(ctx, []Memory{record}, settings, true)
	if err != nil || len(plan.Previews) != 1 || !plan.Previews[0].WouldCreate {
		t.Fatalf("plan: %v", err)
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatal("preview created files")
	}
	if result, err := store.ApplyObsidianSync(ctx, plan); err != nil || len(result.Written) != 1 {
		t.Fatalf("apply: %v", err)
	}
}

func TestControlLogRejectsLinkedStateFile(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := store.writeObsidianSyncState(ctx, ObsidianSyncState{AppliedWrites: 1}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(obsidianSyncStateRelPath), filepath.Join(store.Root(), controlLogRelPath)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadControlEvents(ctx); err == nil {
		t.Fatal("accepted a linked control log")
	}
	if _, err := store.AppendControlEvent(ctx, NewPinEvent("example", "", testTime())); err == nil {
		t.Fatal("appended to linked control log")
	}
	if state, err := store.ReadObsidianSyncState(ctx); err != nil || state.AppliedWrites != 1 {
		t.Fatal("sync state changed")
	}
}

func TestControlLogRejectsHardLinks(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	record := NewPinEvent("example", "", testTime())
	if _, err := store.AppendControlEvent(ctx, record); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "linked")
	if err := os.Link(filepath.Join(store.Root(), controlLogRelPath), external); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(external)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadControlEvents(ctx); err == nil {
		t.Error("read a hard-linked control log")
	}
	if _, err := store.AppendControlEvent(ctx, record); err == nil {
		t.Error("appended to a hard-linked control log")
	}
	if after, err := os.ReadFile(external); err != nil || string(before) != string(after) {
		t.Fatal("linked log changed")
	}
}
