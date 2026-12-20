package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

const composeExternalEditorShortcut = "ctrl+x"

type composeExternalEditorFinishedMsg struct {
	Body string
	Err  error
}

func composeExternalEditorCommand() (string, []string) {
	for _, env := range []string{"VISUAL", "EDITOR"} {
		if editor := strings.TrimSpace(os.Getenv(env)); editor != "" {
			parts := strings.Fields(editor)
			if len(parts) > 0 {
				return parts[0], parts[1:]
			}
		}
	}
	return "nano", nil
}

func (m *Model) openComposeExternalEditorCmd() tea.Cmd {
	body := m.composeBody.Value()
	editor, args := composeExternalEditorCommand()
	// Editors may replace their input atomically. Confine the replacement to a
	// fresh directory rather than requiring the original inode to survive.
	dir, err := newEditorDraft(body)
	if err != nil {
		return func() tea.Msg { return composeExternalEditorFinishedMsg{Err: err} }
	}
	path := filepath.Join(dir, editorDraftName)
	cmd := exec.Command(editor, append(args, path)...) // #nosec G204 -- VISUAL or EDITOR is chosen by the operator. The only added argument is an absolute, generated path.
	return tea.ExecProcess(cmd, func(runErr error) tea.Msg {
		defer os.RemoveAll(dir)
		if runErr != nil {
			return composeExternalEditorFinishedMsg{Err: runErr}
		}
		content, err := readEditorDraft(dir)
		return composeExternalEditorFinishedMsg{Body: string(content), Err: err}
	})
}

const editorDraftName = "draft.md"

func newEditorDraft(body string) (string, error) {
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	if err := storageguard.Check(tmp); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(tmp, "herald-compose-*")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, editorDraftName), []byte(body), 0600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func readEditorDraft(dir string) ([]byte, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("editor draft directory unavailable")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	draft, err := root.Lstat(editorDraftName)
	if err != nil {
		return nil, err
	}
	if !draft.Mode().IsRegular() {
		return nil, errors.New("editor draft must be a regular file")
	}
	return root.ReadFile(editorDraftName)
}

func (m *Model) applyComposeExternalEditorResult(msg composeExternalEditorFinishedMsg) {
	if msg.Err != nil {
		m.composeStatus = "Editor failed: " + msg.Err.Error()
		return
	}
	m.composeBody.SetValue(msg.Body)
	m.composeField = composeFieldBody
	m.composeBody.Focus()
	m.composeAIInput.Blur()
	m.composeAIResponse.Blur()
	m.composeStatus = "Compose body updated from editor"
	m.refreshComposeLayout()
}
