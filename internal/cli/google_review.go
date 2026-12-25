package cli

import (
	"flag"
	"fmt"
	"io"

	"github.com/herald-email/herald-mail-app/internal/config"
)

func runGoogleDataReview(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("herald google-data-review", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", "~/.herald/conf.yaml", "Profile path")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		return 2
	}
	resolved, err := config.ExpandPath(*path)
	if err != nil {
		fmt.Fprintln(stderr, "Cannot resolve profile.")
		return 1
	}
	cfg, err := config.LoadCurrent(resolved)
	if err != nil {
		fmt.Fprintln(stderr, "Cannot inspect current profile.")
		return 1
	}
	if !cfg.RequiresGoogleDataReview() {
		fmt.Fprintln(stdout, "Google data review is not required for this profile.")
		return 0
	}
	fmt.Fprintln(stdout, "Google data review is required. Record only independently reviewed decisions.")
	for _, kind := range []string{"ai", "background", "mcp", "mcp_write"} {
		status := "HOLD"
		if cfg.CheckGoogleDataReview(kind) == nil {
			status = "REVIEW RECORDED"
		}
		fmt.Fprintf(stdout, "%s %s %s\n", kind, status, cfg.GoogleReviewFingerprint(kind))
	}
	fmt.Fprintln(stdout, "External rule exports: HOLD")
	return 0
}
