package memory

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestMemoryRecordsAreEncryptedAtRest(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saved, path, err := store.Append(t.Context(), testMemory("Synthetic confidential claim"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("Synthetic confidential claim")) || bytes.Contains(raw, []byte(saved.ID)) {
		t.Fatal("memory record is stored in plaintext")
	}
	listed, err := store.List(t.Context())
	if err != nil || len(listed) != 1 || listed[0].Claim != "Synthetic confidential claim" {
		t.Fatalf("list = %#v %v", listed, err)
	}

	if _, err := store.AppendControlEvent(t.Context(), NewPinEvent(saved.ID, "", testTime())); err != nil {
		t.Fatal(err)
	}
	logBytes, err := os.ReadFile(filepath.Join(store.Root(), controlLogRelPath))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(logBytes, []byte(saved.ID)) {
		t.Fatal("control log is stored in plaintext")
	}
	events, err := store.ReadControlEvents(t.Context())
	if err != nil || len(events) != 1 || events[0].MemoryID != saved.ID {
		t.Fatalf("events = %#v %v", events, err)
	}
}
