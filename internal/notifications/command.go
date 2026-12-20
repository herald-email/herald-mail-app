package notifications

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
)

// SendCommand is also used by the rules engine when no notifier is installed.
// Keep message-derived text separate from both options and script source.
func SendCommand(ctx context.Context, req Request) error {
	cmd := notificationCommand(ctx, runtime.GOOS, req)
	if cmd == nil {
		return nil
	}
	return cmd.Run()
}

func notificationCommand(ctx context.Context, platform string, req Request) *exec.Cmd {
	switch platform {
	case "darwin":
		// A single dash makes osascript read a fixed program from stdin.
		cmd := exec.CommandContext(ctx, "osascript", "-", req.Title, req.Body) // #nosec G204 -- The program is fixed on stdin. Both values are positional arguments after the script name.
		cmd.Stdin = strings.NewReader(`on run argv
    display notification (item 2 of argv) with title (item 1 of argv)
end run
`)
		return cmd
	case "linux":
		return exec.CommandContext(ctx, "notify-send", "--", req.Title, req.Body) // #nosec G204 -- Fixed executable and explicit end of options before either message value.
	default:
		return nil
	}
}
