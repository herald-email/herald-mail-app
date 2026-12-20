package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/migration"
)

// runMigrate runs before logging, onboarding and the ordinary configuration
// loader. Even inspecting an older profile via config.Load can rewrite it.
func runMigrate(args []string, stdout, stderr io.Writer) int {
	const usage = "Usage: herald migrate [-config path] [--check | --dry-run | --rollback]"
	fs := flag.NewFlagSet("herald migrate", flag.ContinueOnError)
	// Do not echo unrecognized options or malformed values into diagnostics.
	fs.SetOutput(io.Discard)
	path := fs.String("config", "~/.herald/conf.yaml", "Path to the Herald configuration file")
	var mode migration.Mode = migration.Apply
	selectMode := func(next migration.Mode) func(string) error {
		return func(value string) error {
			if value != "true" || mode != migration.Apply {
				return errors.New("select exactly one migration mode")
			}
			mode = next
			return nil
		}
	}
	fs.BoolFunc("check", "Check profile compatibility without writing files", selectMode(migration.Check))
	fs.BoolFunc("dry-run", "Preview the upgrade without writing files", selectMode(migration.DryRun))
	fs.BoolFunc("rollback", "Restore the previous profile from the protected backup", selectMode(migration.Rollback))
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stdout, usage)
		fmt.Fprintln(stdout, "With no mode selected, upgrade the profile or resume an interrupted upgrade.")
		fmt.Fprintln(stdout, "Stop all Herald clients before rollback. To upgrade again afterward, run herald migrate.")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
		return 0
	}
	if err != nil || fs.NArg() != 0 || strings.TrimSpace(*path) == "" || strings.HasPrefix(*path, "-") {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	summary, err := migration.Run(*path, mode)
	if err != nil {
		fmt.Fprintln(stderr, "Migration failed.", err)
		return 1
	}
	fmt.Fprintln(stdout, summary)
	return 0
}
