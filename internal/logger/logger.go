package logger

import (
	"crypto/rand"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

const privateMask = "?????????"
const closeWarning = "Could not close the log file. Some entries may be missing."

var (
	stateMu     sync.RWMutex
	infoLogger  *log.Logger
	errorLogger *log.Logger
	debugLogger *log.Logger
	logFile     *os.File
	logPath     string
	debugMode   bool
	unsafeLogs  bool
	logCallback func(level, message string)

	// Provider text is unstructured. Drop it entirely, preserving status.
	providerPayloadPattern   = regexp.MustCompile(`(?is)(\b(?:(?:returned|status|http)\s+[1-5]\d\d|(?:openai|claude|anthropic|ollama|provider)(?: embed| api)? error)\s*:\s*).+`)
	headerPattern            = regexp.MustCompile(`(?im)(\b(?:authorization|proxy-authorization|x-api-key|api[_ -]?key|cookie|set-cookie|body|prompt|snippet)\s*[:=]\s*).+`)
	urlSecretPattern         = regexp.MustCompile(`(?i)\b(https?://)[^/\s]+@`)
	urlQueryPattern          = regexp.MustCompile(`(?i)\b(https?://[^?\s"]+\?)[^\s"]+`)
	bearerPattern            = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[a-z0-9._+/=~-]+`)
	emailPattern             = regexp.MustCompile(`(?i)\b[A-Z0-9._%+\-']+@[A-Z0-9.\-]+\.[A-Z]{2,}\b`)
	homePathPattern          = regexp.MustCompile(`(?i)(?:/Users|/home|/private/var/folders|/var/folders)/[^\s"')]+`)
	sensitiveLinePattern     = regexp.MustCompile(`(?im)^(\s*(?:folder|local[_ -]?id|message[_ -]?id|sender|subject)\s*:\s*).+$`)
	sensitiveKeyValuePattern = regexp.MustCompile(`(?i)\b(email|username|user|sender|from|to|cc|bcc|reply[_ -]?to|subject|folder|mailbox|label|message[_ -]?id|local[_ -]?id|config[_ -]?path|log[_ -]?file|cache[_ -]?(?:database|path)|path|password|passwd|secret|token|access[_ -]?token|refresh[_ -]?token|authorization|auth|api[_ -]?key|x-api-key|client[_ -]?secret|id[_ -]?token|body|prompt|snippet)("?\s*[:=]\s*)(?:"(?:[^"\\]|\\.)*"|'[^']*'|<[^>]*>|[^\s,;]+)`)
)

type options struct {
	unsafeLogs bool
}

// Option customizes logger initialization.
type Option func(*options)

// WithUnsafeLogs disables privacy masking for log output. This should only be
// used for explicit local diagnostics because private mailbox data may appear.
func WithUnsafeLogs(enabled bool) Option {
	return func(o *options) {
		o.unsafeLogs = enabled
	}
}

// Init initializes the logging system
func Init(debug bool, opts ...Option) error {
	settings := options{}
	for _, opt := range opts {
		if opt != nil {
			opt(&settings)
		}
	}

	// Create log file with timestamp
	timestamp := time.Now().Format("20060102_150405")
	filename := fmt.Sprintf("herald_%s.log", timestamp)

	logDir, err := defaultLogDir()
	if err != nil {
		return err
	}
	if err := storageguard.Check(logDir); err != nil {
		return err
	}
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return fmt.Errorf("failed to create log directory %s: %w", logDir, err)
	}

	// Multiple clients can start in the same second. Never append to a
	// pre-existing entry, even if it appears to be a private regular file.
	root, err := os.OpenRoot(logDir)
	if err != nil {
		return fmt.Errorf("failed to open log directory: %w", err)
	}
	defer root.Close()
	const flags = os.O_CREATE | os.O_EXCL | os.O_WRONLY | os.O_APPEND
	file, err := root.OpenFile(filename, flags, 0o600)
	if os.IsExist(err) {
		filename = fmt.Sprintf("herald_%s_%s.log", timestamp, rand.Text())
		file, err = root.OpenFile(filename, flags, 0o600)
	}
	if err != nil {
		return fmt.Errorf("failed to open log file: %w", err)
	}
	path := filepath.Join(logDir, filename)

	var closeErr error
	stateMu.Lock()
	if logFile != nil {
		closeErr = logFile.Close()
	}
	logFile, logPath = file, path
	debugMode, unsafeLogs = debug, settings.unsafeLogs
	infoLogger = log.New(file, "INFO  ", log.Ldate|log.Ltime|log.Lshortfile)
	errorLogger = log.New(file, "ERROR ", log.Ldate|log.Ltime|log.Lshortfile)
	debugLogger = log.New(file, "DEBUG ", log.Ldate|log.Ltime|log.Lshortfile)
	stateMu.Unlock()

	Info("=== Herald Started ===")
	if closeErr != nil {
		// A file error can include the full private path.
		Warn(closeWarning)
	}
	Info("Logging to file: %s", path)
	if debug {
		Info("Debug mode enabled - detailed logging active")
	}
	if settings.unsafeLogs {
		Warn("Unsafe logs enabled - private mailbox data may be written unredacted")
	}

	return nil
}

// Path returns the active log file path, when logging has been initialized.
func Path() string {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return logPath
}

// Directory resolves the log destination without creating a directory or file.
func Directory() (string, error) { return defaultLogDir() }

func defaultLogDir() (string, error) {
	if override := os.Getenv("HERALD_LOG_DIR"); override != "" {
		return override, nil
	}

	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to resolve home directory for logs: %w", err)
		}
		return filepath.Join(home, "Library", "Logs", "Herald"), nil
	case "windows":
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			return filepath.Join(localAppData, "Herald", "Logs"), nil
		}
	default:
		if stateHome := os.Getenv("XDG_STATE_HOME"); stateHome != "" {
			return filepath.Join(stateHome, "herald", "logs"), nil
		}
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".local", "state", "herald", "logs"), nil
		}
	}

	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve user log directory: %w", err)
	}
	return filepath.Join(cacheDir, "herald", "logs"), nil
}

// Close closes the log file
func Close() {
	stateMu.Lock()
	if logFile == nil {
		stateMu.Unlock()
		return
	}
	const message = "=== Herald Finished ==="
	infoLogger.Print(message)
	callback := logCallback
	closeErr := logFile.Close()
	logFile, infoLogger, errorLogger, debugLogger = nil, nil, nil, nil
	debugMode, unsafeLogs = false, false
	stateMu.Unlock()
	if callback != nil {
		if closeErr != nil {
			callback("WARN", closeWarning)
		}
		callback("INFO", message)
	}
}

// SetLogCallback replaces the sink. In-flight callbacks may still finish.
// Callers must accept messages concurrently, including from background workers.
func SetLogCallback(callback func(level, message string)) {
	stateMu.Lock()
	logCallback = callback
	stateMu.Unlock()
}

// Redact masks private mailbox and local-account data in a string.
func Redact(message string) string {
	message = providerPayloadPattern.ReplaceAllString(message, "${1}"+privateMask)
	message = headerPattern.ReplaceAllString(message, "${1}"+privateMask)
	message = urlSecretPattern.ReplaceAllString(message, "${1}"+privateMask+"@")
	message = urlQueryPattern.ReplaceAllString(message, "${1}"+privateMask)
	message = bearerPattern.ReplaceAllString(message, "${1} "+privateMask)
	message = sensitiveLinePattern.ReplaceAllString(message, "${1}"+privateMask)
	message = maskSensitiveKeyValues(message)
	message = emailPattern.ReplaceAllString(message, privateMask)
	message = homePathPattern.ReplaceAllString(message, privateMask)
	return message
}

func maskSensitiveKeyValues(message string) string {
	return sensitiveKeyValuePattern.ReplaceAllStringFunc(message, func(match string) string {
		parts := sensitiveKeyValuePattern.FindStringSubmatchIndex(match)
		if len(parts) < 6 || parts[2] < 0 || parts[4] < 0 {
			return privateMask
		}
		return match[parts[2]:parts[3]] + match[parts[4]:parts[5]] + privateMask
	})
}

// Never call application code (including String methods or the log viewer)
// under the state lock. File writes and callback delivery share one redaction.
func write(level, message string) {
	stateMu.RLock()
	if !unsafeLogs {
		message = Redact(message)
	}
	sink, prefix := infoLogger, ""
	switch level {
	case "ERROR":
		sink = errorLogger
	case "WARN":
		prefix = "WARN: "
	case "DEBUG":
		sink = debugLogger
	}
	if sink != nil {
		sink.Print(prefix + message)
	}
	callback := logCallback
	stateMu.RUnlock()
	if callback != nil {
		callback(level, message)
	}
}

// Info logs an info message.
func Info(format string, args ...interface{}) {
	write("INFO", fmt.Sprintf(format, args...))
}

// Error logs an error message.
func Error(format string, args ...interface{}) {
	write("ERROR", fmt.Sprintf(format, args...))
}

// Debug logs a debug message when enabled.
func Debug(format string, args ...interface{}) {
	if IsDebugMode() {
		write("DEBUG", fmt.Sprintf(format, args...))
	}
}

// Warn logs a warning message.
func Warn(format string, args ...interface{}) {
	write("WARN", fmt.Sprintf(format, args...))
}

// IsDebugMode returns true if debug mode is enabled.
func IsDebugMode() bool {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return debugMode
}

// Logger is an injectable logger that delegates to the package-level logger.
// A nil *Logger is safe to use; all methods are no-ops on nil.
type Logger struct{}

// New returns a Logger that delegates to the package-level logger functions.
func New() *Logger { return &Logger{} }

// Debug logs a debug message via the package-level Debug function.
func (l *Logger) Debug(format string, args ...interface{}) {
	if l == nil {
		return
	}
	Debug(format, args...)
}

// Info logs an info message via the package-level Info function.
func (l *Logger) Info(format string, args ...interface{}) {
	if l == nil {
		return
	}
	Info(format, args...)
}
