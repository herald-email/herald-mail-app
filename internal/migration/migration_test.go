package migration

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
	_ "github.com/herald-email/herald-mail-app/internal/testenv"
)

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("vendor: protonmail\ncredentials: {username: alice@example.test, password: synthetic-only-password}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func run(t *testing.T, path string, mode Mode) {
	t.Helper()
	if _, err := Run(path, mode); err != nil {
		t.Fatal(err)
	}
}
func TestReadOnlyAndFirstLaunch(t *testing.T) {
	path := fixture(t)
	original := read(t, path)
	for _, m := range []Mode{Check, DryRun} {
		summary, err := Run(path, m)
		if err != nil || strings.Contains(summary, "alice") || strings.Contains(summary, "synthetic-only-password") {
			t.Fatalf("unsafe inspection: %v", err)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 || !bytes.Equal(original, read(t, path)) {
		t.Fatal("inspection modified profile")
	}
	cfg, release, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if cfg.Credentials.Password != "synthetic-only-password" || cfg.Cache.DatabasePath == "" {
		t.Fatal("configuration not hydrated")
	}
	if _, err := Run(path, Rollback); err == nil {
		t.Fatal("rolled back live profile")
	}
	for _, p := range []string{path, path + ".migration/state.json"} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm() != 0600 || bytes.Contains(read(t, p), []byte("synthetic-only-password")) {
			t.Fatal("unsafe profile or recovery file")
		}
	}
	before := read(t, path+".migration/state.json")
	_, close2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	close2()
	if !bytes.Equal(before, read(t, path+".migration/state.json")) {
		t.Fatal("second client repeated migration")
	}
}
func TestConcurrentFirstLaunch(t *testing.T) {
	path := fixture(t)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			cfg, close, err := Open(path)
			if err != nil {
				t.Error(err)
				return
			}
			defer close()
			if cfg.Credentials.Password != "synthetic-only-password" {
				t.Error("missing credential")
			}
		})
	}
	wg.Wait()
	run(t, path, Rollback)
}
func TestRollbackRefusesChangedData(t *testing.T) {
	path := fixture(t)
	run(t, path, Apply)
	cfg, err := config.Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.GrantSharing(false, false, false)
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	revised := read(t, path)
	if _, err := Run(path, Rollback); err == nil || !bytes.Equal(revised, read(t, path)) {
		t.Fatal("rollback overwrote newer revocation")
	}
}
func TestDamagedOrReplayedBackupFailsClosed(t *testing.T) {
	path := fixture(t)
	run(t, path, Apply)
	current := read(t, path)
	record := path + ".migration/state.json"
	data := read(t, record)
	other := fixture(t)
	run(t, other, Apply)
	if err := os.WriteFile(other+".migration/state.json", data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(other, Rollback); err == nil {
		t.Fatal("accepted another profile's backup")
	}
	data[len(data)/2] ^= 1
	if err := os.WriteFile(record, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(path, Rollback); err == nil || !bytes.Equal(current, read(t, path)) {
		t.Fatal("accepted damaged backup")
	}
}
func TestUnsafeRecoveryDirectoryAndProfileLink(t *testing.T) {
	path := fixture(t)
	original := read(t, path)
	if err := os.Symlink(t.TempDir(), path+".migration"); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(path), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, link} {
		if _, err := Run(p, Apply); err == nil {
			t.Fatal("accepted a link")
		}
	}
	if !bytes.Equal(original, read(t, path)) {
		t.Fatal("unsafe path changed profile")
	}
}
