//go:build unix

package daemon

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPrivatePIDRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run", "daemon.pid")
	if err := WritePID(path); err != nil {
		t.Fatal(err)
	}
	pid, err := ReadPID(path)
	if err != nil || pid != os.Getpid() || !IsRunning(path) {
		t.Fatalf("PID round trip failed: %v", err)
	}
	if err := WritePID(path); err == nil {
		t.Fatal("replaced live daemon")
	}
	if err := RemovePID(path); err != nil {
		t.Fatal(err)
	}
	if IsRunning(path) {
		t.Fatal("removed PID appears live")
	}
}

func TestReadPIDRejectsUnsafeEntries(t *testing.T) {
	for _, kind := range []string{"link", "hard link", "writable", "oversize", "pid overflow"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "daemon.pid")
			original := path
			if kind == "link" || kind == "hard link" {
				original = filepath.Join(dir, "other")
			}
			value := strconv.Itoa(os.Getpid())
			if kind == "oversize" {
				value += strings.Repeat(" ", 4096)
			}
			if kind == "pid overflow" {
				value = "4294967300"
			}
			if err := os.WriteFile(original, []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "link":
				err = os.Symlink("other", path)
			case "hard link":
				err = os.Link(original, path)
			case "writable":
				err = os.Chmod(path, 0666)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ReadPID(path); err == nil {
				t.Fatal("PID accepted an unsafe entry")
			}
			if err := WritePID(path); err == nil {
				t.Fatal("replaced an unsafe entry")
			}
			if data, err := os.ReadFile(original); err != nil || string(data) != value {
				t.Fatal("original PID changed")
			}
		})
	}
}

func TestMigrationDoesNotAssumeUnsafePIDIsStopped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.pid")
	if err := os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if !IsRunning(path) {
		t.Fatal("migration would treat an unverifiable live daemon as stopped")
	}
}
