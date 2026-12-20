package cli

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/herald-email/herald-mail-app/internal/daemon"
	"github.com/herald-email/herald-mail-app/internal/logger"
)

type statusWriter struct{ remaining int }

func (w *statusWriter) Write(p []byte) (int, error) {
	if len(p) > w.remaining {
		return w.remaining, errors.New("private write error")
	}
	w.remaining -= len(p)
	return len(p), nil
}

func TestDaemonStatusOutput(t *testing.T) {
	const status = `{"pid":42}`
	var out bytes.Buffer
	if err := writeDaemonStatus(&out, strings.NewReader(status)); err != nil || out.String() != status+"\n" {
		t.Fatalf("complete status = %q, %v", out.String(), err)
	}
	out.Reset()
	partial := io.MultiReader(strings.NewReader("{"), iotest.ErrReader(errors.New("private read error")))
	if err := writeDaemonStatus(&out, partial); err == nil || strings.Contains(err.Error(), "private") || strings.HasSuffix(out.String(), "\n") {
		t.Fatalf("interrupted status = %q, %v", out.String(), err)
	}
	for _, limit := range []int{1, len(status)} {
		if err := writeDaemonStatus(&statusWriter{limit}, strings.NewReader(status)); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("short output with limit %d succeeded", limit)
		}
	}
}

func TestDaemonPIDCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("daemon PID records require Unix file permissions")
	}
	var warnings bytes.Buffer
	old := log.Writer()
	log.SetOutput(&warnings)
	defer log.SetOutput(old)
	path := filepath.Join(t.TempDir(), "private-record.pid")
	if err := daemon.WritePID(path); err != nil {
		t.Fatal(err)
	}
	removeDaemonPID(path)
	removeDaemonPID(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) || warnings.Len() != 0 {
		t.Fatalf("owned or absent record cleanup = %v, %q", err, warnings.String())
	}
	for _, value := range []string{"2147483647", "invalid"} {
		warnings.Reset()
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		removeDaemonPID(path)
		data, err := os.ReadFile(path)
		if err != nil || string(data) != value {
			t.Errorf("unowned record %q was changed", value)
		}
		if warnings.Len() == 0 || strings.Contains(warnings.String(), "private-record") {
			t.Errorf("expected a warning without the PID path, got %q", warnings.String())
		}
	}
}

type importCacheCloser struct{ err error }

func (c importCacheCloser) Close() error { return c.err }

func TestImportCacheCloseWarning(t *testing.T) {
	var warnings []string
	logger.SetLogCallback(func(level, message string) {
		if level == "WARN" {
			warnings = append(warnings, message)
		}
	})
	defer logger.SetLogCallback(nil)
	closeImportCache(importCacheCloser{})
	closeImportCache(importCacheCloser{errors.New("private database path")})
	if len(warnings) != 1 || strings.Contains(warnings[0], "private") {
		t.Fatalf("expected one generic cache warning, got %q", warnings)
	}
}
