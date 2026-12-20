package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/storageguard"
	"gopkg.in/yaml.v3"
)

// runStorageCheck runs before logger initialization and migration. Only fixed
// category labels can reach the report, including on file and YAML errors.
func runStorageCheck(args []string, stdout, stderr io.Writer, verify func(string) error) int {
	const usage = "Usage: herald storage-check [-config path]"
	fs := flag.NewFlagSet("herald storage-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "~/.herald/conf.yaml", "Profile path")
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stdout, usage)
		fmt.Fprintln(stdout, "Verify OS volume protection without writing files. Any unverified destination returns exit code 1.")
		return 0
	}
	if err != nil || fs.NArg() != 0 || strings.TrimSpace(*path) == "" || strings.HasPrefix(*path, "-") {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	if os.Getenv(storageguard.AcceptRiskEnv) == "1" {
		fmt.Fprintln(stdout, "Storage risk override ignored for this check.")
	}
	profile, err := config.ExpandPath(*path)
	var cfg config.Config
	if err != nil || !readStorageProfile(profile, &cfg) {
		fmt.Fprintln(stderr, "Cannot inspect profile. Check the configuration file and its YAML syntax.")
		return 1
	}
	cfg.ApplyVendorPreset()
	cfg.ApplyStorageDefaults()

	status := 0
	report := func(label string, ok bool) {
		if !ok {
			status = 1
			fmt.Fprintln(stdout, "UNVERIFIED", label)
			return
		}
		fmt.Fprintln(stdout, "VERIFIED", label)
	}
	report("profile", verify(profile) == nil && verify(filepath.Dir(profile)) == nil)
	report("credential directory", verify(profile+".tokens") == nil)
	report("migration directory", verify(profile+".migration") == nil)
	if strings.TrimSpace(cfg.Cache.DatabasePath) == ":memory:" {
		fmt.Fprintln(stdout, "IN MEMORY SQLite")
	} else {
		report("SQLite and recovery files", verifyCacheVolumes(profile, cfg.Cache.DatabasePath, verify))
	}
	if cfg.Memories.Enabled {
		dir, err := cfg.EffectiveMemoryDirectory()
		report("memory directory", err == nil && verify(dir) == nil)
		if cfg.Memories.Obsidian.Enabled {
			vault := strings.TrimSpace(cfg.Memories.Obsidian.VaultPath)
			// ExpandDirectory("") would select the memory store, not the vault.
			if vault == "" {
				report("Obsidian vault", false)
				fmt.Fprintln(stderr, "Obsidian sync is enabled but no vault path is configured. Set memories.obsidian.vault_path or disable sync.")
			} else {
				dir, err := memory.ExpandDirectory(vault)
				ok := err == nil && verify(dir) == nil
				report("Obsidian vault", ok)
				if !ok {
					fmt.Fprintln(stderr, "Herald could not verify the vault volume. Check the configured path, mount and encryption status.")
				}
			}
		}
	}
	endpoint, err := daemonapi.Resolve(&cfg, profile)
	report("daemon bearer file", err == nil && verify(endpoint.TokenPath()) == nil)
	if cfg.Daemon.TCP && cfg.Daemon.TLSKey != "" {
		key, err := config.ExpandPath(cfg.Daemon.TLSKey)
		report("daemon private key", err == nil && verify(key) == nil)
	}
	logDir, err := logger.Directory()
	report("logs", err == nil && verify(logDir) == nil)
	report("temporary directory", verify(os.TempDir()) == nil)
	downloads, err := config.ExpandPath("~/Downloads")
	report("default downloads", err == nil && verify(downloads) == nil)
	return status
}

// Decode the YAML only. config.Inspect also opens credential stores and
// enforces the launch policy, which would stop on the first unknown volume.
func readStorageProfile(path string, cfg *config.Config) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return false
	}
	defer file.Close()
	current, err := file.Stat()
	return err == nil && os.SameFile(current, info) && yaml.NewDecoder(file).Decode(cfg) == nil
}

func verifyCacheVolumes(profile, configured string, verify func(string) error) bool {
	var db string
	var err error
	if configured = strings.TrimSpace(configured); configured == "" {
		db, err = config.DefaultCacheCandidate(profile)
	} else {
		db, err = config.ExpandPath(configured)
	}
	if err != nil || verify(filepath.Dir(db)) != nil {
		return false
	}
	paths, err := cache.StoragePaths(db)
	if err != nil {
		return false
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err == nil && !info.Mode().IsRegular() || err != nil && !errors.Is(err, os.ErrNotExist) {
			return false
		}
		if verify(path) != nil {
			return false
		}
	}
	return true
}
