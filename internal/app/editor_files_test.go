package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestComposeEditorUsesPrivateDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("VISUAL", "true")
	m := newComposeExternalEditorTestModel(t)
	m.composeBody.SetValue("Synthetic draft")
	if cmd := m.openComposeExternalEditorCmd(); cmd == nil {
		t.Fatal("missing editor command")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatal("expected a private per-edit directory")
	}
	parent := filepath.Join(dir, entries[0].Name())
	if info, err := os.Stat(parent); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("editor directory must be owner-only")
	}
	files, err := os.ReadDir(parent)
	if err != nil || len(files) != 1 {
		t.Fatal("expected a single draft")
	}
	data, err := os.ReadFile(filepath.Join(parent, files[0].Name()))
	if err != nil || string(data) != "Synthetic draft" {
		t.Fatal("editor did not receive the draft")
	}
}

func TestEditorDraftAcceptsAtomicSaveAndRefusesLinks(t *testing.T) {
	dir, err := newEditorDraft("before")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	draft := filepath.Join(dir, editorDraftName)
	temp := filepath.Join(dir, "save.md")
	if err := os.WriteFile(temp, []byte("after"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temp, draft); err != nil {
		t.Fatal(err)
	}
	data, err := readEditorDraft(dir)
	if err != nil || string(data) != "after" {
		t.Fatalf("atomic save: %v", err)
	}
	if err := os.Remove(draft); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.txt")
	if err := os.WriteFile(other, []byte("different file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, draft); err != nil {
		t.Skip("symlinks unavailable")
	}
	if got, err := readEditorDraft(dir); err == nil || len(got) > 0 {
		t.Fatal("editor draft followed a symlink")
	}
}
