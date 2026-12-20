package app

import (
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// LogEntry represents a single log entry
type LogEntry struct {
	Timestamp time.Time
	Level     string
	Message   string
}

// LogViewer manages log display in the TUI
type LogViewer struct {
	viewport viewport.Model
	logs     []LogEntry
	dirty    bool
	mutex    sync.RWMutex
	styles   LogStyles
}

// LogStyles contains styling for different log levels
type LogStyles struct {
	info  lipgloss.Style
	warn  lipgloss.Style
	error lipgloss.Style
	debug lipgloss.Style
}

// NewLogViewer creates a new log viewer
func NewLogViewer(width, height int) *LogViewer {
	vp := viewport.New(viewport.WithWidth(width), viewport.WithHeight(height))
	vp.YPosition = 0

	lv := &LogViewer{
		viewport: vp,
		logs:     make([]LogEntry, 0),
	}
	lv.ApplyTheme(defaultTheme)
	return lv
}

func (lv *LogViewer) ApplyTheme(theme Theme) {
	lv.styles = LogStyles{
		info:  lipgloss.NewStyle().Foreground(theme.Logs.Info.ForegroundColor()),
		warn:  lipgloss.NewStyle().Foreground(theme.Logs.Warn.ForegroundColor()),
		error: lipgloss.NewStyle().Foreground(theme.Logs.Error.ForegroundColor()),
		debug: lipgloss.NewStyle().Foreground(theme.Logs.Debug.ForegroundColor()),
	}
	lv.mutex.Lock()
	lv.dirty = true
	lv.mutex.Unlock()
}

// AddLog accepts worker callbacks. Only the Bubble Tea loop touches the
// viewport, including its styles and scroll position.
func (lv *LogViewer) AddLog(level, message string) {
	lv.mutex.Lock()
	defer lv.mutex.Unlock()

	entry := LogEntry{
		Timestamp: time.Now(),
		Level:     level,
		Message:   message,
	}

	lv.logs = append(lv.logs, entry)

	// Keep only last 1000 entries to prevent memory issues
	if len(lv.logs) >= 1000 {
		lv.logs = lv.logs[len(lv.logs)-1000:]
	}

	lv.dirty = true
}

// Snapshot the batch once per refresh so rendering cannot block workers.
func (lv *LogViewer) updateContent() {
	lv.mutex.Lock()
	if !lv.dirty {
		lv.mutex.Unlock()
		return
	}
	logs := append([]LogEntry(nil), lv.logs...)
	lv.dirty = false
	lv.mutex.Unlock()

	var content strings.Builder
	for _, entry := range logs {
		timestamp := entry.Timestamp.Format("15:04:05")

		var styledLine string
		switch entry.Level {
		case "ERROR":
			styledLine = lv.styles.error.Render(timestamp + " ERROR: " + entry.Message)
		case "WARN":
			styledLine = lv.styles.warn.Render(timestamp + " WARN:  " + entry.Message)
		case "DEBUG":
			styledLine = lv.styles.debug.Render(timestamp + " DEBUG: " + entry.Message)
		default:
			styledLine = lv.styles.info.Render(timestamp + " INFO:  " + entry.Message)
		}

		content.WriteString(styledLine + "\n")
	}

	lv.viewport.SetContent(content.String())
	lv.viewport.GotoBottom()
}

// Init implements tea.Model
func (lv *LogViewer) Init() tea.Cmd {
	return nil
}

// Update handles viewport updates
func (lv *LogViewer) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	lv.updateContent()
	var cmd tea.Cmd
	lv.viewport, cmd = lv.viewport.Update(msg)
	return lv, cmd
}

// View renders the log viewer
func (lv *LogViewer) View() tea.View {
	lv.updateContent()
	return newHeraldView(lv.viewport.View())
}

// SetSize updates the viewport size
func (lv *LogViewer) SetSize(width, height int) {
	lv.viewport.SetWidth(width)
	lv.viewport.SetHeight(height)
}

// GetLogCount returns the number of logs
func (lv *LogViewer) GetLogCount() int {
	lv.mutex.RLock()
	defer lv.mutex.RUnlock()
	return len(lv.logs)
}

func (lv *LogViewer) LastEntries(n int) []LogEntry {
	if lv == nil || n <= 0 {
		return nil
	}
	lv.mutex.RLock()
	defer lv.mutex.RUnlock()
	start := len(lv.logs) - n
	if start < 0 {
		start = 0
	}
	out := make([]LogEntry, len(lv.logs[start:]))
	copy(out, lv.logs[start:])
	return out
}
