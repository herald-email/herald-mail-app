package logger

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func TestInitNeverAppendsToPreexistingLog(t *testing.T) {
	for _, kind := range []string{"symlink", "hard link", "loose file"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HERALD_LOG_DIR", dir)
			resetLoggerState(t)
			synctest.Test(t, func(t *testing.T) {
				occupied := filepath.Join(dir, time.Now().Format("herald_20060102_150405.log"))
				target := filepath.Join(dir, "keep")
				if kind == "loose file" {
					target = occupied
				}
				if err := os.WriteFile(target, []byte("unchanged"), 0600); err != nil {
					t.Fatal(err)
				}
				var err error
				switch kind {
				case "symlink":
					err = os.Symlink("keep", occupied)
				case "hard link":
					err = os.Link(target, occupied)
				case "loose file":
					err = os.Chmod(target, 0644)
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := Init(false); err != nil {
					t.Fatal(err)
				}
				Close()
				if data, err := os.ReadFile(target); err != nil || string(data) != "unchanged" {
					t.Fatal("log wrote to an existing file")
				}
				info, err := os.Lstat(Path())
				if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
					t.Fatal("expected a fresh owner-only log")
				}
			})
		})
	}
}
