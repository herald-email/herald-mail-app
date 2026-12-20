package logger

import (
	"os"
	"strings"
	"testing"
)

func TestLogCloseFailureWarnsWithoutPath(t *testing.T) {
	for _, action := range []string{"rotate", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			resetLoggerState(t)
			dir := t.TempDir()
			t.Setenv("HERALD_LOG_DIR", dir)
			if err := Init(false); err != nil {
				t.Fatal(err)
			}
			// Simulate a file that can no longer be finalized.
			if err := logFile.Close(); err != nil {
				t.Fatal(err)
			}
			var warnings []string
			SetLogCallback(func(level, message string) {
				if level == "WARN" {
					_ = Path() // The callback must run outside the state lock.
					warnings = append(warnings, message)
				}
			})
			if action == "rotate" {
				if err := Init(false); err != nil {
					t.Fatal(err)
				}
				Info("continued logging")
			}
			Close()
			Close()
			if len(warnings) != 1 || !strings.Contains(warnings[0], "close") || strings.Contains(warnings[0], dir) {
				t.Fatal("expected one generic close warning")
			}
			if action == "rotate" {
				data, err := os.ReadFile(Path())
				if err != nil || !strings.Contains(string(data), "continued logging") || !strings.Contains(string(data), warnings[0]) {
					t.Fatal("new log should remain usable and record the warning")
				}
			}
		})
	}
}
