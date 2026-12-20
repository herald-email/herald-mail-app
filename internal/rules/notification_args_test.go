package rules

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNotificationTextIsData(t *testing.T) {
	var tool, first string
	switch runtime.GOOS {
	case "darwin":
		tool, first = "osascript", "-"
	case "linux":
		tool, first = "notify-send", "--"
	default:
		t.Skip("no command fallback")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("NOTIFY_RECORD", filepath.Join(dir, "args"))
	if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\nprintf '%s\\0' \"$@\" > \"$NOTIFY_RECORD\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Herald", "--mail subject"} {
		body := "New mail: \"status\"\nline two"
		if err := notify(title, body); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(os.Getenv("NOTIFY_RECORD"))
		if err != nil || string(data) != first+"\x00"+title+"\x00"+body+"\x00" {
			t.Error("notification text was not separated from program syntax")
		}
	}
}
