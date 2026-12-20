package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/filesafe"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func expandTilde(path string) string {
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// saveAttachmentCmd returns a tea.Cmd that writes attachment data to destPath.
func saveAttachmentCmd(b backend.Backend, ref models.MessageRef, att *models.Attachment, destPath string, contacts bool) tea.Cmd {
	return func() tea.Msg {
		result := AttachmentSavedMsg{Contacts: contacts, Filename: att.Filename, Path: destPath}
		toSave := att
		if len(att.Data) == 0 && (ref.MessageID != "" || ref.UID != 0) {
			toSave, result.Err = fetchReaderAttachment(b, ref, att)
			if result.Err != nil {
				return result
			}
			if toSave == nil {
				result.Err = fmt.Errorf("attachment %q unavailable", att.Filename)
				return result
			}
		}
		result.Err = b.SaveAttachment(toSave, destPath)
		return result
	}
}

// A Message-ID alone need not be unique across accounts. Use the same
// scoped source as the reader, falling back only on older backends.
func fetchReaderAttachment(b backend.Backend, ref models.MessageRef, att *models.Attachment) (*models.Attachment, error) {
	part := strings.TrimSpace(att.PartPath)
	if scoped, ok := b.(messageBodyServiceBackend); ok {
		result, err := scoped.GetMessage(context.Background(), ref)
		if err != nil || result.Body == nil {
			return nil, err
		}
		var match *models.Attachment
		for i := range result.Body.Attachments {
			file := &result.Body.Attachments[i]
			if (part != "" && file.PartPath == part) || (part == "" && file.Filename == att.Filename) {
				if match != nil {
					return nil, fmt.Errorf("ambiguous attachment %q", att.Filename)
				}
				match = file
			}
		}
		return match, nil
	}
	if part == "" {
		part = att.Filename
	}
	return b.GetAttachment(ref.MessageID, part)
}

func attachmentSaveCollision(path string) (suggested string, warning string, blocked bool) {
	suggested, exists, err := filesafe.SuggestIfExists(path)
	if err != nil {
		return path, fmt.Sprintf("Cannot check destination: %v", err), true
	}
	if !exists {
		return path, "", false
	}
	return suggested, fmt.Sprintf("%s already exists. Suggested: %s", path, suggested), true
}

// addAttachmentCmd reads a file from path and returns an AttachmentAddedMsg.
func addAttachmentCmd(path string) tea.Cmd {
	return func() tea.Msg {
		info, err := os.Stat(path)
		if err != nil {
			return AttachmentAddedMsg{Err: fmt.Errorf("cannot read %s: %w", path, err)}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return AttachmentAddedMsg{Err: err}
		}
		return AttachmentAddedMsg{
			Attachment: models.ComposeAttachment{
				Path:     path,
				Filename: filepath.Base(path),
				Size:     info.Size(),
				Data:     data,
			},
		}
	}
}

func unsubscribeCmd(body *models.EmailBody) tea.Cmd {
	return planUnsubscribe(body).command(context.Background())
}

func (m *Model) unsubscribeAction(sender string, plan unsubscribePlan) tea.Cmd {
	if m.unsubscribeCtx == nil {
		m.unsubscribeCtx, m.stopUnsubscribe = context.WithCancel(context.Background())
	}
	ctx := m.unsubscribeCtx
	action := plan.command(ctx)
	return func() tea.Msg {
		result := action().(UnsubscribeResultMsg)
		result.sender = sender
		result.accountContext = ctx
		return result
	}
}

func (m *Model) cancelUnsubscribe() {
	if m.stopUnsubscribe != nil {
		m.stopUnsubscribe()
	}
	m.unsubscribeCtx, m.stopUnsubscribe = nil, nil
	m.closeUnsubscribeReview()
}

// createHideFutureMailCmd enables the Hide Future Mail sender rule.
func createHideFutureMailCmd(b backend.Backend, sender string) tea.Cmd {
	return func() tea.Msg {
		err := b.SoftUnsubscribeSender(sender, "")
		return SoftUnsubResultMsg{Sender: sender, Err: err}
	}
}

// markReadCmd fires and forgets — marks the email as read on IMAP and in cache.
func markReadCmd(b backend.Backend, messageID, folder string) tea.Cmd {
	return func() tea.Msg {
		if err := b.MarkRead(messageID, folder); err != nil {
			logger.Warn("markReadCmd failed for %s: %v", messageID, err)
		}
		return nil
	}
}

func markReadEmailCmd(b backend.Backend, email *models.EmailData) tea.Cmd {
	if email == nil {
		return nil
	}
	messageID := email.MessageID
	folder := email.Folder
	ref := email.MessageRef()
	return func() tea.Msg {
		var err error
		if scoped, ok := b.(interface{ MarkReadByRef(models.MessageRef) error }); ok && ref.SourceID != "" {
			err = scoped.MarkReadByRef(ref)
		} else {
			err = b.MarkRead(messageID, folder)
		}
		if err != nil {
			logger.Warn("markReadEmailCmd failed for %s: %v", messageID, err)
		}
		return nil
	}
}

// markUnreadCmd fires and forgets; marks the email as unread on IMAP and in cache.
func markUnreadCmd(b backend.Backend, messageID, folder string) tea.Cmd {
	return func() tea.Msg {
		if err := b.MarkUnread(messageID, folder); err != nil {
			logger.Warn("markUnreadCmd failed for %s: %v", messageID, err)
		}
		return nil
	}
}

func markUnreadEmailCmd(b backend.Backend, email *models.EmailData) tea.Cmd {
	if email == nil {
		return nil
	}
	messageID := email.MessageID
	folder := email.Folder
	ref := email.MessageRef()
	return func() tea.Msg {
		var err error
		if scoped, ok := b.(interface{ MarkUnreadByRef(models.MessageRef) error }); ok && ref.SourceID != "" {
			err = scoped.MarkUnreadByRef(ref)
		} else {
			err = b.MarkUnread(messageID, folder)
		}
		if err != nil {
			logger.Warn("markUnreadEmailCmd failed for %s: %v", messageID, err)
		}
		return nil
	}
}

// toggleStarCmd toggles the \Flagged IMAP flag and returns a StarResultMsg.
func (m *Model) toggleStarCmd(email *models.EmailData) tea.Cmd {
	b := m.backend
	messageID := email.MessageID
	folder := email.Folder
	ref := email.MessageRef()
	starred := !email.IsStarred
	return func() tea.Msg {
		var err error
		if starred {
			if scoped, ok := b.(interface{ MarkStarredByRef(models.MessageRef) error }); ok && ref.SourceID != "" {
				err = scoped.MarkStarredByRef(ref)
			} else {
				err = b.MarkStarred(messageID, folder)
			}
		} else {
			if scoped, ok := b.(interface{ UnmarkStarredByRef(models.MessageRef) error }); ok && ref.SourceID != "" {
				err = scoped.UnmarkStarredByRef(ref)
			} else {
				err = b.UnmarkStarred(messageID, folder)
			}
		}
		if err != nil {
			return StarResultMsg{MessageID: messageID, Err: err}
		}
		return StarResultMsg{MessageID: messageID, Starred: starred}
	}
}

// cacheUnsubscribeHeadersCmd stores List-Unsubscribe headers in the cache.
func cacheUnsubscribeHeadersCmd(b backend.Backend, messageID, listUnsub, listUnsubPost string) tea.Cmd {
	return func() tea.Msg {
		if err := b.UpdateUnsubscribeHeaders(messageID, listUnsub, listUnsubPost); err != nil {
			logger.Warn("cacheUnsubscribeHeadersCmd failed for %s: %v", messageID, err)
		}
		return nil
	}
}

// copyToClipboard returns a tea.Cmd that writes text to the system clipboard.
// Tries pbcopy (macOS), wl-copy (Wayland), then xclip (X11). Failures are
// logged and silently dropped so the TUI keeps running.
func copyToClipboard(text string) tea.Cmd {
	return func() tea.Msg {
		if err := copyPlainTextToClipboard(text); err != nil {
			logger.Warn("clipboard copy failed: %v", err)
		}
		return nil
	}
}

func copyPlainTextToClipboard(text string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			cmd = exec.Command("wl-copy")
		} else {
			cmd = exec.Command("xclip", "-sel", "clip")
		}
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
