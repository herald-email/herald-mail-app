package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/accountcheck"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/aicheck"
	"github.com/herald-email/herald-mail-app/internal/app"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/cleanup"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemon"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	demodata "github.com/herald-email/herald-mail-app/internal/demo"
	"github.com/herald-email/herald-mail-app/internal/imagefx"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/mcpserver"
	"github.com/herald-email/herald-mail-app/internal/migration"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/notifications"
	"github.com/herald-email/herald-mail-app/internal/printing"
	appsmtp "github.com/herald-email/herald-mail-app/internal/smtp"
	"github.com/herald-email/herald-mail-app/internal/sshserver"
	"github.com/herald-email/herald-mail-app/internal/storageguard"
	buildversion "github.com/herald-email/herald-mail-app/internal/version"
)

// wizardState tracks which sub-model is active during the first-run wizard.
type wizardState int

const (
	wizardStateSettings wizardState = iota
	wizardStateOAuth
)

type wizardStep int

const (
	wizardStepAccount wizardStep = iota
	wizardStepPreferences
)

// wizardModel is a thin tea.Model wrapper that drives the first-run setup wizard.
type wizardModel struct {
	settings          *app.Settings
	oauthWait         *app.OAuthWaitModel
	configPath        string
	experimental      bool
	state             wizardState
	step              wizardStep
	width             int
	height            int
	err               error
	pendingConfig     *config.Config
	validating        bool
	validationMessage string
	validationStep    wizardStep
}

func (m wizardModel) Init() tea.Cmd {
	return m.settings.Init()
}

type wizardAccountValidationMsg struct {
	Config *config.Config
	Result accountcheck.Result
}

type wizardOllamaValidationMsg struct {
	Config *config.Config
	Result aicheck.Result
}

var validateWizardAccountConfig = accountcheck.Validate
var validateWizardOllamaModels = aicheck.ValidateOllamaModels

func validateWizardAccountCmd(cfg *config.Config, configPath string) tea.Cmd {
	return func() tea.Msg {
		result := validateWizardAccountConfig(context.Background(), cfg, configPath)
		return wizardAccountValidationMsg{Config: cfg, Result: result}
	}
}

func validateWizardOllamaCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		result := validateWizardOllamaModels(context.Background(), cfg)
		return wizardOllamaValidationMsg{Config: cfg, Result: result}
	}
}

func (m wizardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		// Fall through to delegate WindowSizeMsg to the active sub-model.

	case wizardAccountValidationMsg:
		m.validating = false
		m.pendingConfig = msg.Config
		if err := msg.Result.Err(); err != nil {
			m.validationMessage = msg.Result.UserMessage(logger.Path(), m.configPath)
			m.validationStep = wizardStepAccount
			logger.Error("Setup account validation failed: %v", err)
			return m, nil
		}
		if m.step == wizardStepAccount {
			m.step = wizardStepPreferences
			m.validationMessage = ""
			m.settings = newWizardPreferencesSettings(msg.Config, m.configPath, m.experimental)
			m.state = wizardStateSettings
			logger.Info("Setup account validated; continuing to preference setup before saving config")
			return m, m.settings.Init()
		}
		if err := msg.Config.Save(m.configPath); err != nil {
			m.err = err
		}
		return m, tea.Quit

	case wizardOllamaValidationMsg:
		m.validating = false
		m.pendingConfig = msg.Config
		if err := msg.Result.Err(); err != nil {
			m.validationMessage = "AI setup failed. " + msg.Result.UserMessage(logger.Path(), m.configPath)
			m.validationStep = wizardStepPreferences
			logger.Error("Setup Ollama model validation failed: %v", err)
			return m, nil
		}
		if err := msg.Config.Save(m.configPath); err != nil {
			m.err = err
		}
		return m, tea.Quit
	}

	if m.validationMessage != "" {
		if key, ok := msg.(tea.KeyPressMsg); ok {
			switch key.String() {
			case "enter":
				m.validationMessage = ""
				if m.pendingConfig != nil {
					if m.validationStep == wizardStepPreferences {
						m.settings = newWizardPreferencesSettings(m.pendingConfig, m.configPath, m.experimental)
						m.step = wizardStepPreferences
						m.state = wizardStateSettings
						return m, m.settings.Init()
					} else {
						m.settings = newWizardAccountSettings(m.pendingConfig, m.configPath, m.experimental)
						m.step = wizardStepAccount
						m.state = wizardStateSettings
						return m, m.settings.ResetForRetry()
					}
				}
				m.state = wizardStateSettings
				return m, m.settings.Init()
			case "esc", "q", "ctrl+c":
				return m, tea.Quit
			}
		}
		return m, nil
	}

	if m.validating {
		return m, nil
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		// Already recorded above; delegate below.

	case app.SettingsSavedMsg:
		if msg.ValidateAccount {
			m.pendingConfig = msg.Config
			m.validating = true
			m.validationMessage = ""
			m.validationStep = wizardStepAccount
			logger.Info("Validating setup account before continuing")
			return m, validateWizardAccountCmd(msg.Config, m.configPath)
		}
		if msg.ValidateOllamaModels {
			m.pendingConfig = msg.Config
			m.validating = true
			m.validationMessage = ""
			m.validationStep = wizardStepPreferences
			logger.Info("Validating setup Ollama models before saving")
			return m, validateWizardOllamaCmd(msg.Config)
		}
		if err := msg.Config.Save(m.configPath); err != nil {
			m.err = err
		}
		return m, tea.Quit

	case app.SettingsCancelledMsg:
		// Wizard cannot be cancelled — treat as quit (no config written).
		return m, tea.Quit

	case app.OAuthRequiredMsg:
		cfg := msg.Config
		if cfg == nil {
			cfg = &config.Config{}
		}
		m.pendingConfig = cfg
		m.validationStep = wizardStepAccount
		oauthModel, err := app.NewOAuthWaitModelWithOptions(msg.Email, cfg, m.configPath, app.OAuthWaitOptions{
			ReturnToMenu:               msg.ReturnToMenu,
			ReclaimOfflineCacheStorage: msg.ReclaimOfflineCacheStorage,
			ValidateAccount:            msg.ValidateAccount,
			ValidateCalendar:           msg.ValidateCalendar,
			CalendarSourceIDs:          msg.CalendarSourceIDs,
			SourceIDs:                  msg.SourceIDs,
			ServiceLabel:               msg.ServiceLabel,
		})
		if err != nil {
			m.validationMessage = setupAccountRetryMessage(setupOAuthStartFailureMessage(err))
			logger.Error("Setup OAuth start failed: %v", err)
			return m, nil
		}
		m.oauthWait = oauthModel
		m.state = wizardStateOAuth
		return m, m.oauthWait.Init()

	case app.OAuthDoneMsg:
		m.pendingConfig = msg.Config
		m.validating = true
		m.validationMessage = ""
		logger.Info("OAuth tokens received; validating setup account before continuing")
		return m, validateWizardAccountCmd(msg.Config, m.configPath)

	case app.OAuthErrorMsg:
		m.oauthWait = nil
		m.state = wizardStateSettings
		m.validationMessage = setupAccountRetryMessage(msg.UserMessage)
		if m.validationMessage == "" && msg.Err != nil {
			m.validationMessage = setupAccountRetryMessage(msg.Err.Error())
		}
		logger.Error("Setup OAuth failed: %v", msg.Err)
		return m, nil
	}

	// Delegate to the active sub-model.
	switch m.state {
	case wizardStateSettings:
		newModel, cmd := m.settings.Update(msg)
		m.settings = newModel.(*app.Settings)
		return m, cmd
	case wizardStateOAuth:
		newModel, cmd := m.oauthWait.Update(msg)
		m.oauthWait = newModel.(*app.OAuthWaitModel)
		return m, cmd
	}
	return m, nil
}

func (m wizardModel) View() tea.View {
	if m.validating {
		if m.validationStep == wizardStepPreferences {
			return newWizardView(renderWizardStatus(m.width, m.height,
				"Validating AI setup",
				"Checking local Ollama models before saving your config.",
				"You will only continue after the selected models are installed.",
			))
		}
		return newWizardView(renderWizardStatus(m.width, m.height,
			"Verifying access",
			"Checking account access before continuing. This can take a few seconds.",
			"You will only continue after the selected access checks pass.",
		))
	}
	if m.validationMessage != "" {
		title := "Account setup failed"
		if m.validationStep == wizardStepPreferences {
			title = "AI setup failed"
		} else {
			title = "Check account details"
		}
		return newWizardView(renderWizardStatus(m.width, m.height,
			title,
			m.validationMessage,
			"Enter: edit and try again  Esc/q: quit without saving",
		))
	}
	switch m.state {
	case wizardStateOAuth:
		return m.oauthWait.View()
	default:
		return m.settings.View()
	}
}

func renderWizardStatus(width, height int, title, body, footer string) string {
	return app.RenderSetupStatus(width, height, title, body, footer)
}

func setupOAuthStartFailureMessage(err error) string {
	if err == nil {
		return "OAuth could not start. Settings were not saved."
	}
	parts := []string{"OAuth could not start: " + err.Error() + ". Settings were not saved."}
	if path := logger.Path(); path != "" {
		parts = append(parts, "Debug log: "+path)
	}
	return strings.Join(parts, " ")
}

func setupAccountRetryMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return ""
	}
	hint := "Check the email address and account details, then try again."
	if strings.Contains(message, hint) {
		return message
	}
	return message + " " + hint
}

func newWizardView(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	v.KeyboardEnhancements.ReportAlternateKeys = true
	v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = true
	v.KeyboardEnhancements.ReportAssociatedText = true
	v.KeyboardEnhancements.ReportEventTypes = true
	return v
}

// runWizard runs the first-run setup wizard as a standalone Bubble Tea program.
func runWizard(configPath string, experimental bool) error {
	s := newWizardAccountSettings(nil, configPath, experimental)
	wm := wizardModel{settings: s, configPath: configPath, experimental: experimental}
	p := tea.NewProgram(wm, app.ProgramOptions()...)
	finalModel, err := p.Run()
	if err != nil {
		return err
	}
	if final, ok := finalModel.(wizardModel); ok && final.err != nil {
		return final.err
	}
	return nil
}

func newWizardAccountSettings(existing *config.Config, configPath string, experimental bool) *app.Settings {
	return app.NewSettingsWithPathAndOptions(app.SettingsModeWizard, existing, configPath, app.SettingsOptions{
		ShowExperimentalEmailServices: experimental,
		FirstRunAccountOnly:           true,
	})
}

func newWizardPreferencesSettings(existing *config.Config, configPath string, experimental bool) *app.Settings {
	return app.NewSettingsWithPathAndOptions(app.SettingsModeWizard, existing, configPath, app.SettingsOptions{
		ShowExperimentalEmailServices: experimental,
		FirstRunPreferencesOnly:       true,
	})
}

func newDemoModel(configPath string, demoMultiAccount, dryRun bool) *app.Model {
	// Fake config — no real credentials needed
	cfg := &config.Config{}
	cfg.Credentials.Username = "demo@demo.local"
	cfg.Sync.Interval = 60
	cfg.Sync.Idle = false
	cfg.Sync.Background = false
	cfg.Semantic.Enabled = false
	cfg.AI.Provider = "disabled"
	if source := applyDemoConfigOverrides(cfg, configPath); source != "" {
		logger.Info("Demo loaded user preferences from %s", source)
	}
	logger.Info("Demo resource policy: offline fixtures only; no IMAP, SMTP, Ollama, or external HTTP connections are opened on startup")
	logger.Info("Demo resource policy: sync listeners and background semantic indexing disabled; localhost image links start only while previewing embedded MIME images")

	// Build demo backend
	var demoBackend backend.Backend = backend.NewDemoBackend()
	if demoMultiAccount {
		if multi := backend.NewMultiDemoBackend(); multi != nil {
			demoBackend = multi
			cfg.Sources = []config.SourceConfig{
				{ID: "work-mail", Kind: "mail", Provider: "demo-imap", DisplayName: "Work Mail", AccountID: "work", Credentials: config.CredentialsConfig{Username: "work@demo.local"}},
				{ID: "personal-mail", Kind: "mail", Provider: "demo-imap", DisplayName: "Personal", AccountID: "personal", Credentials: config.CredentialsConfig{Username: "personal@demo.local"}},
			}
		}
	}

	// Demo mode uses a deterministic offline AI client.
	var classifier ai.AIClient = demodata.NewAI()

	// Create SMTP client (no-op without real config, but New() is safe)
	mailer := appsmtp.New(cfg)

	// Build the TUI model
	model := app.New(demoBackend, mailer, cfg.Credentials.Username, classifier, dryRun)
	// Keep demo settings in memory. An optional profile supplies preferences
	// only, and even a fixed fallback filename could be an existing profile.
	model.SetConfig(cfg)
	return model
}

// runDemo starts the app with synthetic data and no real IMAP connection.
func runDemo(imageStyle string, imageMode app.PreviewImageMode, dryRun bool, demoKeys bool, demoMultiAccount bool, themeValue string, unsafeLogs bool, openDeepLink string, configPath string) {
	if err := logger.Init(false, logger.WithUnsafeLogs(unsafeLogs)); err != nil && !errors.Is(err, storageguard.ErrUnverified) {
		log.Fatalf("Failed to initialize logging: %v", err)
	}
	defer logger.Close()

	logger.Info("Starting Herald in demo mode...")

	model := newDemoModel(configPath, demoMultiAccount, dryRun)
	model.SetPreviewImageMode(imageMode)
	if imageStyle != "" {
		_ = model.SetPreviewImageStyle(imageStyle)
	}
	model.SetDemoKeyOverlay(demoKeys)
	if strings.TrimSpace(openDeepLink) != "" {
		if err := model.SetInitialDeepLink(openDeepLink); err != nil {
			logger.Error("Invalid deep link: %v", err)
			fmt.Printf("Invalid --open link: %v\n", err)
			os.Exit(1)
		}
	}
	if err := applyLaunchTheme(model, themeValue); err != nil {
		logger.Error("Failed to apply theme override: %v", err)
		fmt.Printf("Error applying theme: %v\n", err)
		os.Exit(1)
	}

	logger.Info("Starting demo TUI application...")
	p := tea.NewProgram(model, app.ProgramOptions()...)
	if _, err := p.Run(); err != nil {
		logger.Error("Demo application error: %v", err)
		fmt.Printf("Error running demo: %v\n", err)
		os.Exit(1)
	}
}

// loadConfigResult holds the resolved config and its path.
type loadConfigResult struct {
	cfg        *config.Config
	configPath string
}

type rootCommand int

const (
	rootCommandTUI rootCommand = iota
	rootCommandServe
	rootCommandStatus
	rootCommandStop
	rootCommandSync
	rootCommandSettings
	rootCommandMCP
	rootCommandSSH
	rootCommandMigrate
	rootCommandStorageCheck
	rootCommandGoogleReview
	rootCommandBridgeTrust
)

type tuiFlagOptions struct {
	debug         *bool
	verbose       *bool
	unsafeLogs    *bool
	demo          *bool
	demoKeys      *bool
	demoMulti     *bool
	dryRun        *bool
	experimental  *bool
	imageProtocol *string
	imageStyle    *string
	theme         *string
	openDeepLink  *string
	configPath    *string
	showHelp      *bool
	showVersion   *bool
}

func registerTUIFlags(fs *flag.FlagSet) tuiFlagOptions {
	const defaultConfig = "~/.herald/conf.yaml"
	return tuiFlagOptions{
		debug:         fs.Bool("debug", false, "Enable debug logging in the Herald user log directory"),
		verbose:       fs.Bool("verbose", false, "Alias for -debug (same behavior today)"),
		unsafeLogs:    fs.Bool("unsafe-logs", false, "Write unredacted private data to logs for explicit local diagnostics"),
		demo:          fs.Bool("demo", false, "Start with synthetic demo data (no real IMAP required)"),
		demoKeys:      fs.Bool("demo-keys", false, "Show a demo keypress overlay while running with --demo"),
		demoMulti:     fs.Bool("demo-multi-account", false, "Start demo mode with two deterministic mail accounts"),
		dryRun:        fs.Bool("dry-run", false, "Log rule and cleanup actions without executing them (dry run)"),
		experimental:  fs.Bool("experimental", false, "Show experimental email service onboarding options"),
		imageStyle:    fs.String("image-style", "", "Inline image style: auto, original, amber-crt, burnt-amber-crt, vault-green-crt, dark-olive-crt, gloom-crt, old-color-tv, worn-vhs, haunted-broadcast (default: config/follow theme)"),
		imageProtocol: fs.String("image-protocol", "auto", "Inline image protocol: auto, iterm2, kitty, links, placeholder, off"),
		theme:         fs.String("theme", "", "Start with a built-in theme name or theme YAML file path without saving config"),
		openDeepLink:  fs.String("open", "", "Open Herald to a herald:// deep-link context"),
		configPath:    fs.String("config", defaultConfig, "Path to configuration file"),
		showHelp:      fs.Bool("help", false, "Show help message"),
		showVersion:   fs.Bool("version", false, "Show version information"),
	}
}

func shouldRunDemo(demo, demoMultiAccount bool) bool {
	return demo || demoMultiAccount
}

func rootCommandFromArgs(args []string) (rootCommand, []string) {
	if len(args) < 2 {
		return rootCommandTUI, nil
	}
	switch args[1] {
	case "bridge-trust":
		return rootCommandBridgeTrust, args[2:]
	case "storage-check":
		return rootCommandStorageCheck, args[2:]
	case "google-data-review":
		return rootCommandGoogleReview, args[2:]
	case "migrate":
		return rootCommandMigrate, args[2:]
	case "serve":
		return rootCommandServe, args[2:]
	case "status":
		return rootCommandStatus, args[2:]
	case "stop":
		return rootCommandStop, args[2:]
	case "sync":
		return rootCommandSync, args[2:]
	case "settings":
		return rootCommandSettings, args[2:]
	case "mcp":
		return rootCommandMCP, args[2:]
	case "ssh":
		return rootCommandSSH, args[2:]
	default:
		return rootCommandTUI, args[1:]
	}
}

func daemonClient(command string, args []string) (*config.Config, *http.Client, string, []string) {
	fs := flag.NewFlagSet(command, flag.ExitOnError)
	configPath := fs.String("config", "~/.herald/conf.yaml", "Path to configuration file")
	_ = fs.Parse(args)
	path, err := config.ExpandPath(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := config.Inspect(path)
	if err != nil {
		log.Fatal(err)
	}
	endpoint, err := daemonapi.Resolve(cfg, path)
	if err != nil {
		log.Fatal(err)
	}
	client, err := endpoint.Client(10 * time.Second)
	if err != nil {
		log.Fatal(err)
	}
	return cfg, client, endpoint.BaseURL(), fs.Args()
}

func configNeedsOnboarding(path string) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	// Match migration's regular-file requirement even for an empty profile.
	if !info.Mode().IsRegular() {
		return false, errors.New("config must be a regular file")
	}
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return false, err
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return false, errors.New("config changed during onboarding")
	}

	// Stop at the first non-space character instead of copying a profile
	// containing credentials just to determine whether it is empty.
	r := bufio.NewReader(f)
	for {
		ch, _, err := r.ReadRune()
		if err == io.EOF {
			return true, nil
		}
		if err != nil || !unicode.IsSpace(ch) {
			return false, err
		}
	}
}

func ensurePrivateConfigDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("default config directory must be a real directory")
	}
	f, err := os.OpenInRoot(filepath.Dir(dir), filepath.Base(dir))
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("config directory changed during setup")
	}
	if opened.Mode().Perm() != 0o700 {
		return f.Chmod(0o700)
	}
	return nil
}

// tryConnectDaemon attempts to connect to a running daemon and returns a
// RemoteBackend if the daemon is reachable, or nil if not.
func tryConnectDaemon(cfg *config.Config, configPath string) backend.Backend {
	endpoint, err := daemonapi.Resolve(cfg, configPath)
	if err != nil {
		logger.Warn("Invalid daemon configuration: %v", err)
		return nil
	}
	b, err := backend.NewRemote(endpoint)
	if err != nil {
		return nil
	}
	return b
}

func Main() {
	if handled, code, err := printing.HandleHelper(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(code)
	}
	cmd, args := rootCommandFromArgs(os.Args)
	switch cmd {
	case rootCommandBridgeTrust:
		if code := runBridgeTrust(args, os.Stdout, os.Stderr); code != 0 {
			os.Exit(code)
		}
		return
	case rootCommandGoogleReview:
		if code := runGoogleDataReview(args, os.Stdout, os.Stderr); code != 0 {
			os.Exit(code)
		}
		return
	case rootCommandStorageCheck:
		if code := runStorageCheck(args, os.Stdout, os.Stderr, storageguard.Verify); code != 0 {
			os.Exit(code)
		}
		return
	case rootCommandMigrate:
		if code := runMigrate(args, os.Stdout, os.Stderr); code != 0 {
			os.Exit(code)
		}
		return
	case rootCommandServe:
		runServe(args)
		return
	case rootCommandStatus:
		if err := runStatus(args); err != nil {
			log.Fatal(err)
		}
		return
	case rootCommandStop:
		runStop(args)
		return
	case rootCommandSync:
		runSync(args)
		return
	case rootCommandSettings:
		if err := runSettings(args, os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	case rootCommandMCP:
		if err := mcpserver.Run("herald mcp", args); err != nil {
			log.Fatal(err)
		}
		return
	case rootCommandSSH:
		if err := sshserver.Run("herald ssh", args); err != nil {
			log.Fatal(err)
		}
		return
	}
	runTUI()
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	configPath := fs.String("config", "~/.herald/conf.yaml", "Path to configuration file")
	_ = fs.Parse(args)

	resolvedConfig, err := config.ExpandPath(*configPath)
	if err != nil {
		log.Fatalf("Failed to resolve config path: %v", err)
	}

	cfg, release, err := migration.Open(resolvedConfig)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	defer release()

	if err := daemon.WritePID(cfg.Daemon.PidFile); err != nil {
		log.Fatalf("pidfile: %v", err)
	}
	defer removeDaemonPID(cfg.Daemon.PidFile)

	srv, err := daemon.New(cfg, resolvedConfig)
	if err != nil {
		removeDaemonPID(cfg.Daemon.PidFile)
		log.Fatalf("daemon: %v", err)
	}

	stop, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stopSignals()
	result := make(chan error, 1)
	go func() { result <- srv.Start() }()
	// Keep the PID visible until streams have closed and the backend has
	// finished stopping its workers. HTTP Serve returns earlier than Shutdown.
	select {
	case <-stop.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("daemon shutdown error: %v", err)
		}
		err = <-result
	case err = <-result:
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	if err != nil && err != http.ErrServerClosed {
		removeDaemonPID(cfg.Daemon.PidFile)
		log.Fatalf("server: %v", err)
	}
}

func removeDaemonPID(path string) {
	// During shutdown the original record may have disappeared or been replaced.
	pid, err := daemon.ReadPID(path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil || pid != os.Getpid() {
		log.Print("daemon: leaving unverified PID record in place")
		return
	}
	if err := daemon.RemovePID(path); err != nil {
		log.Print("daemon: could not remove PID record")
	}
}

func runStatus(args []string) error {
	_, client, baseURL, _ := daemonClient("status", args)
	resp, err := client.Get(baseURL + "/v1/status")
	if err != nil {
		return errors.New("daemon unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("daemon status failed (HTTP %d)", resp.StatusCode)
	}
	return writeDaemonStatus(os.Stdout, resp.Body)
}

func writeDaemonStatus(out io.Writer, body io.Reader) error {
	if _, err := io.Copy(out, body); err != nil {
		return errors.New("daemon status output incomplete")
	}
	if _, err := fmt.Fprintln(out); err != nil {
		return errors.New("daemon status output incomplete")
	}
	return nil
}

func runStop(args []string) {
	cfg, client, baseURL, _ := daemonClient("stop", args)
	pid, err := daemon.ReadPID(cfg.Daemon.PidFile)
	if err != nil || pid <= 1 {
		fmt.Println("daemon: not running or invalid pidfile")
		return
	}
	// Only signal the local process identified by both the PID file and
	// the authenticated endpoint for this profile.
	resp, err := client.Get(baseURL + "/v1/status")
	if err != nil {
		fmt.Printf("cannot verify daemon: %v\n", err)
		return
	}
	defer resp.Body.Close()
	var status struct{ PID int }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&status) != nil || status.PID != pid {
		fmt.Println("cannot verify daemon pid")
		return
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		fmt.Printf("process not found: %v\n", err)
		return
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		fmt.Printf("signal failed: %v\n", err)
		return
	}
	// Wait through the server shutdown timeout.
	for i := 0; i < 120; i++ {
		time.Sleep(100 * time.Millisecond)
		if _, err := os.Stat(cfg.Daemon.PidFile); os.IsNotExist(err) {
			fmt.Println("daemon stopped")
			return
		}
	}
	fmt.Println("daemon stop timed out")
}

func runSync(args []string) {
	_, client, baseURL, rest := daemonClient("sync", args)
	folder := "INBOX"
	if len(rest) > 0 {
		folder = rest[0]
	}
	resp, err := client.Post(baseURL+"/v1/sync?folder="+url.QueryEscape(folder), "application/json", nil)
	if err != nil {
		fmt.Printf("sync failed: %v\n", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		fmt.Printf("sync failed (HTTP %d)\n", resp.StatusCode)
		return
	}
	fmt.Printf("sync started for %s\n", folder)
}

func printRootHelp(w io.Writer, executable string, fs *flag.FlagSet) {
	fmt.Fprintln(w, "Herald - Email analysis and cleanup tool")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintf(w, "  %s [flags]\n", executable)
	fmt.Fprintf(w, "  %s <subcommand> [flags]\n", executable)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintf(w, "  %s settings [mcp]  # Review permissions and preferences in an existing config\n", executable)
	fmt.Fprintf(w, "  %s mcp     # Start MCP (stdio default, optional OAuth HTTP; legacy wrapper: herald-mcp-server)\n", executable)
	fmt.Fprintf(w, "  %s ssh     # Serve the Herald TUI over SSH (legacy wrapper: herald-ssh-server)\n", executable)
	fmt.Fprintf(w, "  %s bridge-trust -cert <file> # Trust a local Proton Mail Bridge public certificate\n", executable)
	fmt.Fprintf(w, "  %s storage-check # Verify profile storage volumes without writing files\n", executable)
	fmt.Fprintf(w, "  %s google-data-review # Inspect recipient review fingerprints and holds\n", executable)
	fmt.Fprintf(w, "  %s migrate # Upgrade or recover a profile (--check, --dry-run, --rollback)\n", executable)
	fmt.Fprintf(w, "  %s serve   # Start the Herald daemon\n", executable)
	fmt.Fprintf(w, "  %s status  # Show daemon status\n", executable)
	fmt.Fprintf(w, "  %s stop    # Stop the running daemon\n", executable)
	fmt.Fprintf(w, "  %s sync    # Trigger a sync (optionally pass folder name)\n", executable)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Flags:")
	oldOutput := fs.Output()
	fs.SetOutput(w)
	fs.PrintDefaults()
	fs.SetOutput(oldOutput)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintf(w, "  %s                         # Run with default config (~/.herald/conf.yaml)\n", executable)
	fmt.Fprintf(w, "  %s -debug                  # Run with debug logging in the Herald user log directory\n", executable)
	fmt.Fprintf(w, "  %s -verbose                # Alias for -debug\n", executable)
	fmt.Fprintf(w, "  %s -debug -unsafe-logs     # Include unredacted private data in local diagnostic logs\n", executable)
	fmt.Fprintf(w, "  %s -experimental           # Show experimental first-run email service onboarding\n", executable)
	fmt.Fprintf(w, "  %s -config custom.yaml     # Use custom config file\n", executable)
	fmt.Fprintf(w, "  %s --demo -theme jade-signal # Preview a built-in app theme without saving config\n", executable)
	fmt.Fprintf(w, "  %s --demo --open 'herald://mail/search?folder=INBOX&q=invoice' # Open a Herald deep link in demo mode\n", executable)
	fmt.Fprintf(w, "  %s mcp --demo              # Run the MCP server with deterministic demo data\n", executable)
	fmt.Fprintf(w, "  %s settings mcp -config custom.yaml  # Review MCP access only\n", executable)
	fmt.Fprintf(w, "  %s ssh -addr :2222         # Serve the TUI over SSH\n", executable)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Log files are created as herald_YYYYMMDD_HHMMSS.log in the user log directory")
}

// buildRuleAction converts a flat action_type + action_value pair (from YAML config)
// into a models.RuleAction, populating the appropriate sub-field by type.
func buildRuleAction(actionType, actionValue string) models.RuleAction {
	a := models.RuleAction{Type: models.RuleActionType(actionType)}
	switch models.RuleActionType(actionType) {
	case models.ActionMove:
		a.DestFolder = actionValue
	case models.ActionWebhook:
		a.WebhookURL = actionValue
	case models.ActionCommand:
		a.Command = actionValue
	case models.ActionNotify:
		a.NotifyBody = actionValue
	}
	return a
}

func closeImportCache(c io.Closer) {
	if err := c.Close(); err != nil {
		logger.Warn("Failed to close cache after config import")
	}
}

func runTUI() {
	// Parse command line flags
	const defaultConfig = "~/.herald/conf.yaml"
	opts := registerTUIFlags(flag.CommandLine)
	flag.Parse()

	if *opts.showVersion {
		fmt.Println(buildversion.String("herald"))
		return
	}

	imageMode, err := parseImageProtocolFlag(*opts.imageProtocol)
	if err != nil {
		log.Fatalf("%v", err)
	}

	imageStyle := *opts.imageStyle
	if _, err := imagefx.Parse(imageStyle); err != nil {
		log.Fatalf("%v", err)
	}

	// Demo mode: skip all real IMAP setup
	if shouldRunDemo(*opts.demo, *opts.demoMulti) {
		runDemo(imageStyle, imageMode, *opts.dryRun, *opts.demoKeys, *opts.demoMulti, *opts.theme, *opts.unsafeLogs, *opts.openDeepLink, *opts.configPath)
		return
	}

	usingDefault := (*opts.configPath == defaultConfig)

	if *opts.showHelp {
		printRootHelp(os.Stdout, os.Args[0], flag.CommandLine)
		os.Exit(0)
	}

	// Expand ~ in config path
	resolvedConfig, err := config.ExpandPath(*opts.configPath)
	if err != nil {
		log.Fatalf("Failed to resolve config path: %v", err)
	}

	if err := storageguard.Check(resolvedConfig); err != nil {
		log.Fatal(err)
	}
	if usingDefault {
		// Backwards-compat: if proton.yaml exists in CWD and ~/.herald/conf.yaml is absent, guide migration
		if _, statErr := os.Stat("proton.yaml"); statErr == nil {
			if _, statErr2 := os.Stat(resolvedConfig); os.IsNotExist(statErr2) {
				fmt.Fprintln(os.Stderr, "Found proton.yaml in current directory. Herald now uses ~/.herald/conf.yaml.")
				fmt.Fprintln(os.Stderr, "Please move your config:")
				fmt.Fprintln(os.Stderr, "  mkdir -p ~/.herald && chmod 700 ~/.herald && mv proton.yaml ~/.herald/conf.yaml")
				os.Exit(1)
			}
		}

		// Ensure ~/.herald directory exists (only when using the default config path)
		heraldDir := filepath.Dir(resolvedConfig)
		if err := ensurePrivateConfigDir(heraldDir); err != nil {
			log.Fatalf("Failed to create config directory %s: %v", heraldDir, err)
		}
	}

	needsOnboarding, err := configNeedsOnboarding(resolvedConfig)
	if err != nil {
		log.Fatalf("Failed to inspect config %s: %v", resolvedConfig, err)
	}

	// Initialize logging before first-run setup so OAuth and validation failures
	// have a user-shareable log path even when no config has been saved yet.
	if err := logger.Init(*opts.debug || *opts.verbose, logger.WithUnsafeLogs(*opts.unsafeLogs)); err != nil {
		log.Fatalf("Failed to initialize logging: %v", err)
	}
	defer logger.Close()

	logger.Info("Starting Herald...")
	logger.Debug("Debug mode enabled")

	// First-run: if config doesn't exist or is empty, launch the setup wizard.
	if needsOnboarding {
		logger.Info("Launching first-run setup wizard")
		if err := runWizard(resolvedConfig, *opts.experimental); err != nil {
			logger.Error("Setup wizard failed: %v", err)
			log.Fatalf("setup wizard failed: %v", err)
		}
		// Wizard exited — verify config was actually written (user may have cancelled).
		stillNeedsOnboarding, checkErr := configNeedsOnboarding(resolvedConfig)
		if checkErr != nil {
			log.Fatalf("Failed to inspect config %s after setup: %v", resolvedConfig, checkErr)
		}
		if stillNeedsOnboarding {
			fmt.Fprintln(os.Stderr, "Setup cancelled. Run herald again to configure.")
			os.Exit(0)
		}
	}

	// Load configuration
	cfg, release, err := migration.Open(resolvedConfig)
	if err != nil {
		logger.Error("Failed to load config: %v", err)
		log.Fatalf("Failed to load config: %v", err)
	}
	defer release()
	cachePath, err := config.EnsureCacheDatabasePath(resolvedConfig, cfg)
	if err != nil {
		logger.Error("Failed to resolve cache database path: %v", err)
		log.Fatalf("Failed to resolve cache database path: %v", err)
	}

	logger.Info("Configuration loaded successfully")
	logger.Debug("Cache database: %s", cachePath)
	logger.Debug("Server: %s:%d", cfg.Server.Host, cfg.Server.Port)
	logger.Debug("Username: %s", cfg.Credentials.Username)

	// Create AI classifier based on configured provider
	classifier, err := ai.NewFromConfig(cfg)
	if err != nil {
		logger.Error("Failed to create AI client: %v", err)
		log.Fatalf("Failed to create AI client: %v", err)
	}

	// Import classification prompts from config into DB (idempotent by name).
	if len(cfg.Classification.Prompts) > 0 {
		if emailCache, cacheErr := cache.New(cachePath); cacheErr == nil {
			existing, _ := emailCache.GetAllCustomPrompts()
			existingNames := make(map[string]bool, len(existing))
			for _, p := range existing {
				existingNames[p.Name] = true
			}
			for _, cp := range cfg.Classification.Prompts {
				if !existingNames[cp.Name] {
					_ = emailCache.SaveCustomPrompt(&models.CustomPrompt{
						Name:         cp.Name,
						SystemText:   cp.SystemText,
						UserTemplate: cp.UserTemplate,
						OutputVar:    cp.OutputVar,
					})
				}
			}
			closeImportCache(emailCache)
		}
	}

	// Import classification_actions from config into DB as rules (idempotent by name).
	if len(cfg.ClassificationActions) > 0 {
		if emailCache, cacheErr := cache.New(cachePath); cacheErr == nil {
			existing, existErr := emailCache.GetAllRules()
			if existErr != nil {
				logger.Warn("Failed to load existing rules during config import: %v", existErr)
			}
			existingNames := make(map[string]bool, len(existing))
			for _, r := range existing {
				existingNames[r.Name] = true
			}
			for _, ca := range cfg.ClassificationActions {
				if !existingNames[ca.Name] {
					if saveErr := emailCache.SaveRule(&models.Rule{
						Name:         ca.Name,
						TriggerType:  models.RuleTriggerType(ca.TriggerType),
						TriggerValue: ca.TriggerValue,
						Enabled:      ca.Enabled,
						Actions: []models.RuleAction{
							buildRuleAction(ca.ActionType, ca.ActionValue),
						},
					}); saveErr != nil {
						logger.Warn("Failed to seed classification action %q: %v", ca.Name, saveErr)
					}
				}
			}
			closeImportCache(emailCache)
		}
	}

	// Try to connect to the daemon first; fall back to direct LocalBackend.
	var b backend.Backend
	if remoteB := tryConnectDaemon(cfg, resolvedConfig); remoteB != nil {
		logger.Info("Connected to Herald daemon")
		b = remoteB
	} else {
		// Create the backend (pass classifier so semantic search can embed queries)
		mailSourceCount := 0
		for _, source := range cfg.NormalizedSources() {
			if strings.TrimSpace(source.Kind) == "" || source.Kind == string(models.SourceKindMail) {
				mailSourceCount++
			}
		}
		if mailSourceCount > 1 {
			mb, err := backend.NewMultiLocal(cfg, resolvedConfig, classifier)
			if err != nil {
				logger.Error("Failed to create multi-account backend: %v", err)
				log.Fatalf("Failed to create backend: %v", err)
			}
			b = mb
		} else {
			lb, err := backend.NewLocal(cfg, resolvedConfig, classifier)
			if err != nil {
				logger.Error("Failed to create backend: %v", err)
				log.Fatalf("Failed to create backend: %v", err)
			}
			b = lb
		}
	}

	// Create SMTP client for compose/reply
	mailer := appsmtp.New(cfg)

	// Create the TUI application
	model := app.New(b, mailer, configuredEmailAddress(cfg), classifier, *opts.dryRun)
	model.SetPreviewImageMode(imageMode)
	if imageStyle != "" {
		_ = model.SetPreviewImageStyle(imageStyle)
	}
	model.SetConfigPath(resolvedConfig)
	model.SetConfig(cfg)
	model.SetNotifier(notifications.New(notifications.Options{Enabled: cfg.Notifications.Enabled, Sound: cfg.Notifications.Sound}))
	if strings.TrimSpace(*opts.openDeepLink) != "" {
		if err := model.SetInitialDeepLink(*opts.openDeepLink); err != nil {
			logger.Error("Invalid deep link: %v", err)
			log.Fatalf("Invalid --open link: %v", err)
		}
	}
	if err := applyLaunchTheme(model, *opts.theme); err != nil {
		logger.Error("Failed to apply theme override: %v", err)
		log.Fatalf("Failed to apply theme: %v", err)
	}

	// Wire cleanup scheduler if using a local backend and schedule is configured.
	if lb, ok := b.(*backend.LocalBackend); ok && cfg.Cleanup.ScheduleHours > 0 {
		engine := cleanup.NewEngineWithDryRun(lb.Cache(), b, logger.New(), *opts.dryRun)
		sched := cleanup.NewScheduler(engine, cfg.Cleanup.ScheduleHours)
		sched.Start(context.Background())
		model.SetCleanupScheduler(sched)
	}

	logger.Info("Starting TUI application...")

	// Run the application
	p := tea.NewProgram(model, app.ProgramOptions()...)
	if _, err := p.Run(); err != nil {
		logger.Error("Application error: %v", err)
		fmt.Printf("Error running application: %v", err)
		os.Exit(1)
	}

	logger.Info("Application finished successfully")
}

func applyDemoConfigOverrides(cfg *config.Config, configPath string) string {
	if cfg == nil {
		return ""
	}
	configPath = strings.TrimSpace(configPath)
	if configPath == "" || configPath == "~/.herald/conf.yaml" {
		return ""
	}
	resolved, err := config.ExpandPath(configPath)
	if err != nil {
		logger.Warn("Demo config path failed: %v", err)
		return ""
	}
	loaded, err := config.Inspect(resolved)
	if err != nil {
		logger.Warn("Demo config failed to load; using demo defaults: %v", err)
		return ""
	}
	cfg.Keyboard = loaded.Keyboard
	cfg.Theme = loaded.Theme
	cfg.Calendar = loaded.Calendar
	cfg.Compose = loaded.Compose
	cfg.Notifications = loaded.Notifications
	if strings.TrimSpace(loaded.Vendor) != "" {
		cfg.Vendor = loaded.Vendor
	}
	return resolved
}

func configuredEmailAddress(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	if cfg.IsGmailOAuth() && strings.TrimSpace(cfg.Gmail.Email) != "" {
		return strings.TrimSpace(cfg.Gmail.Email)
	}
	if strings.TrimSpace(cfg.Credentials.Username) != "" {
		return strings.TrimSpace(cfg.Credentials.Username)
	}
	return strings.TrimSpace(cfg.Gmail.Email)
}

func parseImageProtocolFlag(value string) (app.PreviewImageMode, error) {
	return app.ParsePreviewImageMode(value)
}

type themeApplicator interface {
	SetLaunchTheme(string) error
}

func applyLaunchTheme(model themeApplicator, themeValue string) error {
	themeValue = strings.TrimSpace(themeValue)
	if themeValue == "" {
		return nil
	}
	return model.SetLaunchTheme(themeValue)
}
