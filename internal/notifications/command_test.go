package notifications

import (
	"io"
	"slices"
	"strings"
	"testing"
)

func TestNotificationCommandSeparatesOptionsAndSource(t *testing.T) {
	req := Request{Title: "--synthetic-title", Body: "quote \" and line\nbreak"}
	for platform, prefix := range map[string][]string{"darwin": {"osascript", "-"}, "linux": {"notify-send", "--"}} {
		cmd := notificationCommand(t.Context(), platform, req)
		if !slices.Equal(cmd.Args, append(prefix, req.Title, req.Body)) {
			t.Errorf("%s lost argument boundaries", platform)
		}
		if platform == "darwin" {
			source, err := io.ReadAll(cmd.Stdin)
			if err != nil || strings.Contains(string(source), req.Title) || strings.Contains(string(source), req.Body) || !strings.Contains(string(source), "on run argv") {
				t.Fatal("notification data entered the script")
			}
		}
	}
	if notificationCommand(t.Context(), "other", req) != nil {
		t.Fatal("unexpected notification process")
	}
}
