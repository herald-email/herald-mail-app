package cli

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/migration"
	"github.com/herald-email/herald-mail-app/internal/passkey"
	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

func runSettings(args []string, in io.Reader, out io.Writer) error {
	if len(args) >= 2 && args[0] == "mcp" && args[1] == "enroll-passkey" {
		return passkey.Run(args[2:], out)
	}
	fs := flag.NewFlagSet("herald settings", flag.ContinueOnError)
	fs.SetOutput(out)
	path := fs.String("config", "~/.herald/conf.yaml", "Path to an existing Herald config")
	fs.Usage = func() {
		fmt.Fprintln(out, "Usage: herald settings [mcp] [-config PATH]")
		fmt.Fprintln(out, "Review sharing permissions, sync, offline cache and keyboard preferences.")
		fmt.Fprintln(out, "Use herald settings mcp to review only MCP access. Enter keeps a setting. Type cancel to exit without saving.\nUse herald settings mcp enroll-passkey --issuer URL to add a 1Password or FIDO2 passkey.")
		fs.PrintDefaults()
	}
	mcpOnly := len(args) > 0 && args[0] == "mcp"
	if mcpOnly {
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if !mcpOnly && fs.NArg() == 1 && fs.Arg(0) == "mcp" {
		mcpOnly = true
	} else if fs.NArg() != 0 {
		return errors.New("usage: herald settings [mcp] [-config PATH]")
	}
	resolved, err := config.ExpandPath(*path)
	if err != nil {
		return err
	}
	original, err := readSettingsSnapshot(resolved)
	if err != nil {
		return fmt.Errorf("settings require an existing config: %w", err)
	}
	cfg, err := config.Inspect(resolved)
	if err != nil {
		return fmt.Errorf("could not load settings: %w", err)
	}

	fmt.Fprintf(out, "Herald settings for %q\nEnter keeps a setting. Type cancel to exit without saving.\n", resolved)
	fmt.Fprintln(out, "Sharing covers all accounts and retained history.")
	for _, account := range cfg.AccountGroups() {
		fmt.Fprintf(out, "  %q (%s)\n", account.Address, account.Capability)
	}
	p := settingsPrompt{in: bufio.NewScanner(in), out: out}
	before := cfg.Sharing
	if cfg.RequiresGoogleDataReview() {
		fmt.Fprintln(out, "Google data also requires a current recipient review. See herald google-data-review.")
	}
	if mcpOnly {
		fmt.Fprintln(out, "For remote MCP keys: herald settings mcp enroll-passkey --issuer URL")
	}
	p.permissions(cfg, mcpOnly)
	if !mcpOnly && !p.cancelled {
		p.preferences(cfg)
	}
	if !p.cancelled && len(p.changes) == 0 {
		fmt.Fprintln(out, "No changes.")
		return nil
	}
	if !p.cancelled {
		fmt.Fprintln(out, "\nReview changes")
		fmt.Fprintln(out, strings.Join(p.changes, "\n"))
		if p.ask("Save these changes?", "yes", "no") != "yes" {
			p.cancelled = true
		}
	}
	if p.cancelled {
		fmt.Fprintln(out, "Cancelled. No changes saved.")
		return p.in.Err()
	}
	latest, err := readSettingsSnapshot(resolved)
	if err != nil {
		return err
	}
	if !bytes.Equal(latest, original) {
		return errors.New("config changed during review. Nothing saved. Run herald settings again")
	}
	// Defer profile migration and its writes until the user confirms Save.
	current, release, err := migration.Open(resolved)
	if err != nil {
		return err
	}
	defer release()
	if current.Sharing != before || current.SharingFingerprint("ai") != cfg.SharingFingerprint("ai") || current.SharingFingerprint("mcp_write") != cfg.SharingFingerprint("mcp_write") {
		return errors.New("sharing settings changed during review. Run herald settings again")
	}
	if cfg.Sharing != before {
		cfg.Sharing.Revision = rand.Text()
	}
	current.Sharing = cfg.Sharing
	current.Sync = cfg.Sync
	current.Cache.StoragePolicy = cfg.Cache.StoragePolicy
	current.Keyboard.Profile = cfg.Keyboard.Profile
	if err := current.Save(resolved); err != nil {
		return fmt.Errorf("could not save settings: %w", err)
	}
	fmt.Fprintln(out, "Saved. Restart Herald and any MCP clients to use the new settings.")
	return nil
}

// Snapshot the selected profile to detect changes during review without
// migrating it or taking the profile lease until Save is confirmed.
func readSettingsSnapshot(path string) ([]byte, error) {
	file, err := storageguard.OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

type settingsPrompt struct {
	in        *bufio.Scanner
	out       io.Writer
	changes   []string
	cancelled bool
}

// ask returns an empty answer for Keep, cancellation or EOF. Cancellation
// discards the entire review, including choices made in earlier prompts.
func (p *settingsPrompt) ask(label string, choices ...string) string {
	for !p.cancelled {
		options := strings.Join(choices, "/")
		if len(choices) == 0 {
			options = "minutes, 0 resets to 60s"
		}
		fmt.Fprintf(p.out, "%s [%s] ", label, options)
		if !p.in.Scan() {
			p.cancelled = true
			break
		}
		answer := strings.ToLower(strings.TrimSpace(p.in.Text()))
		switch answer {
		case "cancel", "quit", "q":
			p.cancelled = true
			return ""
		case "", "keep", "k":
			return ""
		case "y":
			answer = "yes"
		case "n":
			answer = "no"
		}
		if len(choices) == 0 {
			n, err := strconv.Atoi(answer)
			if _, ok := config.PollSeconds(n); err == nil && ok {
				return strconv.Itoa(n)
			}
		} else if slices.Contains(choices, answer) {
			return answer
		}
		fmt.Fprintln(p.out, "Invalid choice. Use a listed value or press Enter.")
	}
	return ""
}

func (p *settingsPrompt) changed(label, before, after string) {
	if before != after {
		p.changes = append(p.changes, fmt.Sprintf("  %s: %s -> %s", label, before, after))
	}
}

func (p *settingsPrompt) permissions(cfg *config.Config, mcpOnly bool) {
	grant := func(label, kind string, current string, blocked string) string {
		state := "no"
		if cfg.CheckSharing(kind) == nil {
			state = "yes"
		} else if current != "" {
			state = "expired"
		}
		options := []string{"yes", "no", "keep"}
		if blocked != "" {
			fmt.Fprintln(p.out, blocked)
			options = options[1:]
		}
		answer := p.ask(label+" (currently "+state+")", options...)
		if answer != "" {
			p.changed(label, state, answer)
		}
		return answer
	}
	if !mcpOnly {
		blocked := ""
		if err := cfg.ValidateAIRecipients(); err != nil {
			blocked = err.Error()
		} else if cfg.AI.Provider == "disabled" {
			blocked = "AI is disabled. Configure a provider in Settings > AI before allowing sharing."
		} else {
			fmt.Fprintln(p.out, "\nAI providers may receive mail, attachments, contacts, calendars and prompts.")
			fmt.Fprintln(p.out, cfg.SharingRecipientOrigins())
		}
		ai := grant("AI sharing", "ai", cfg.Sharing.AI, blocked)
		if p.cancelled {
			return
		}
		switch ai {
		case "yes":
			cfg.Sharing.AI = cfg.SharingFingerprint("ai")
		case "no":
			cfg.Sharing.AI = ""
		}
		if cfg.ValidateAIRecipients() != nil || cfg.Sharing.AI == "" || cfg.Sharing.AI != cfg.SharingFingerprint("ai") {
			blocked = "Background AI requires AI sharing."
		}
		fmt.Fprintln(p.out, "Background AI automatically indexes, classifies and enriches mail and contacts.")
		background := grant("Background AI", "background", cfg.Sharing.Background, blocked)
		if background == "yes" {
			cfg.Sharing.Background = cfg.SharingFingerprint("background")
		} else if background == "no" || (ai == "no" && cfg.Sharing.Background != "") {
			if background == "" {
				p.changes = append(p.changes, "  Background AI: revoked with AI sharing")
			}
			cfg.Sharing.Background = ""
		}
	}
	if p.cancelled {
		return
	}
	fmt.Fprintln(p.out, "\nAttached MCP clients can read cached mail, contacts, calendars and memories,")
	fmt.Fprintln(p.out, "and forward results to their AI providers. Actions require separate permission and local approval.")
	if answer := grant("MCP access", "mcp", cfg.Sharing.MCP, ""); answer != "" {
		if answer != "yes" || cfg.CheckSharing("mcp") != nil {
			cfg.SetMCPSharing(answer == "yes")
		}
	}
}

func (p *settingsPrompt) preferences(cfg *config.Config) {
	// Keep both the runtime values and their TUI preferences unchanged on Keep.
	// Runtime polling uses seconds while the TUI stores minutes.
	interval := fmt.Sprintf("%ds", cfg.Sync.Interval)
	if minutes := p.ask("Fallback poll interval (currently " + interval + ")"); minutes != "" {
		n, _ := strconv.Atoi(minutes)
		seconds, _ := config.PollSeconds(n)
		next := minutes + " min"
		if n == 0 {
			next = "default (60s)"
		}
		if seconds != cfg.Sync.Interval || n != cfg.Sync.PollIntervalMinutes {
			p.changed("Fallback poll interval", interval, next)
			cfg.Sync.Interval, cfg.Sync.PollIntervalMinutes = seconds, n
		}
	}
	idle := "no"
	if cfg.Sync.Idle {
		idle = "yes"
	}
	if choice := p.ask("IMAP IDLE (currently "+idle+")", "yes", "no", "keep"); choice != "" {
		enabled := choice == "yes"
		if cfg.Sync.Idle != cfg.Sync.IDLEEnabled {
			idle += " (saved preference differs)"
		}
		p.changed("IMAP IDLE", idle, choice)
		cfg.Sync.Idle, cfg.Sync.IDLEEnabled = enabled, enabled
	}
	edit := func(label, current string, choices ...string) string {
		answer := p.ask(fmt.Sprintf("%s (currently %s)", label, current), choices...)
		if answer == "" {
			return current
		}
		p.changed(label, current, answer)
		return answer
	}
	if p.cancelled {
		return
	}
	fmt.Fprintln(p.out, "\nOffline cache controls how much mail Herald keeps on this device.")
	fmt.Fprintln(p.out, "  lightweight     Previews only")
	fmt.Fprintln(p.out, "  no_attachments  Full messages without attachment files")
	fmt.Fprintln(p.out, "  preserve_all    Full messages and attachments")
	fmt.Fprintln(p.out, "Reducing storage may remove previously cached content when Herald starts.")
	cfg.Cache.StoragePolicy = edit("Offline cache", cfg.Cache.StoragePolicy, config.CacheStoragePolicyLightweight, config.CacheStoragePolicyNoAttachments, config.CacheStoragePolicyPreserveAll)
	profiles := []string{"default", "vim", "emacs"}
	if strings.TrimSpace(cfg.Keyboard.CustomKeymap) != "" {
		profiles = append(profiles, "custom")
	}
	cfg.Keyboard.Profile = edit("Keyboard profile", cfg.Keyboard.Profile, profiles...)
}
