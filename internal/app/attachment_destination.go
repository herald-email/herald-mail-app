package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/filesafe"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

// Keep the editable spelling (including ~/), not just the expanded disk path.
type attachmentSaveAttempt struct {
	ref    models.MessageRef
	file   *models.Attachment
	input  string
	cursor int
}

type attachmentSaveIssue struct {
	attachmentSaveWarning string
	component             string
	detail                string
}

func existingDestination() attachmentSaveIssue {
	return attachmentSaveIssue{attachmentSaveWarning: "File already exists. Try this name."}
}

// Suggest a numbered sibling at prompt entry or on Enter. The writer still
// opens exclusively, since a destination can appear after this check.
func checkAttachmentDestination(path string, submit bool) (string, attachmentSaveIssue) {
	if strings.TrimSpace(path) == "" {
		return path, attachmentSaveIssue{attachmentSaveWarning: "Enter a filename."}
	}
	suggested, exists, err := filesafe.SuggestIfExists(path)
	if err != nil {
		return path, attachmentPathFailure(path, err)
	}
	if exists {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return path, attachmentSaveIssue{attachmentSaveWarning: "Choose a file inside this folder.", component: filepath.Base(path), detail: "The destination is a directory."}
		}
		return suggested, existingDestination()
	}
	if submit {
		if filepath.Base(path) == "." || os.IsPathSeparator(path[len(path)-1]) {
			return path, attachmentSaveIssue{attachmentSaveWarning: "Add a filename after the folder."}
		}
		if _, err := os.Stat(filepath.Dir(path)); err != nil {
			return path, attachmentPathFailure(path, err)
		}
	}
	return path, attachmentSaveIssue{}
}

// A stat of a long destination puts the actionable OS reason last. Keep it
// first in Help and show just the culprit and correction in the editor.
func attachmentPathFailure(path string, err error) attachmentSaveIssue {
	issue := attachmentSaveIssue{attachmentSaveWarning: "Cannot save here. Try another path.", detail: err.Error()}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		issue.detail = pathErr.Op + ": " + pathErr.Err.Error()
	}
	switch {
	case errors.Is(err, syscall.ENOTDIR), errors.Is(err, fs.ErrNotExist):
		issue.attachmentSaveWarning = "Missing folder. Choose another."
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			info, statErr := os.Stat(dir)
			if statErr == nil {
				if !info.IsDir() {
					issue.attachmentSaveWarning = "Parent is a file. Choose a folder."
					issue.component = filepath.Base(dir)
				}
				break
			}
			if errors.Is(statErr, fs.ErrNotExist) {
				issue.component = filepath.Base(dir)
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	case errors.Is(err, fs.ErrPermission):
		issue.attachmentSaveWarning = "Access denied. Try another folder."
	case errors.Is(err, syscall.ENAMETOOLONG):
		issue.attachmentSaveWarning = "Name too long. Shorten the path."
	case errors.Is(err, storageguard.ErrUnverified):
		issue.attachmentSaveWarning = "Use verified encrypted storage."
	}
	return issue
}

// A delayed disk error can offer correction only while the reader still
// owns input. Neither a modal confirmation nor another editor may lose focus.
func (m *Model) canResumeAttachmentSave(contacts bool) bool {
	if m.topDialog() != dialogNone || m.showSettings || m.showLogs || m.mailMove != nil || m.mailLabels != nil ||
		m.pendingDeleteConfirm || m.calendarInvitation.Active || m.questionMarkBelongsToTextInput() {
		return false
	}
	if contacts {
		return m.contactsHasAttachments()
	}
	return !m.timeline.quickReplyOpen && (m.focusedPanel == panelPreview || m.timeline.fullScreen) && m.timelineHasAttachments()
}

// Only a real Help close can return control to a reader. Recheck ownership
// then, because the underlying message or focus may have changed meanwhile.
func (m *Model) resumeAttachmentSaveAfterHelp() {
	for _, f := range []*readerAttachments{&m.timeline.readerAttachments, &m.contactFiles} {
		if result := f.failureAfterHelp; result != nil {
			f.failureAfterHelp = nil
			m.applyAttachmentSaveResult(*result)
		}
	}
}

const attachmentSavedPrefix = "Saved: "

func (m *Model) applyAttachmentSaveResult(msg AttachmentSavedMsg) {
	f := &m.timeline.readerAttachments
	email, body := m.timeline.selectedEmail, m.timeline.body
	active := m.activeTab == tabTimeline
	if msg.Contacts {
		f = &m.contactFiles
		email, body = m.contactPreviewEmail, m.contactPreviewBody
		active = m.activeTab == tabContacts
	}
	if job := msg.attempt; job != nil {
		// A delayed failure must not reopen the editor over a different file,
		// message, draft, or a newer attempt on the same destination.
		if f.pendingSave != job {
			return
		}
		idx := f.selectedAttachment
		if !active || f.attachmentSavePrompt || email == nil || email.MessageRef() != job.ref || body == nil ||
			idx < 0 || idx >= len(body.Attachments) || &body.Attachments[idx] != job.file {
			f.pendingSave = nil
			return
		}
		if msg.Err != nil && m.showHelp {
			f.failureAfterHelp = &msg
			return
		}
		f.pendingSave = nil
		if msg.Err != nil && !m.canResumeAttachmentSave(msg.Contacts) {
			return
		}
		if msg.Err != nil && !msg.sourceFailed {
			var pathErr *os.PathError
			existing, collision := filesafe.AsExistingFileError(msg.Err)
			if collision || errors.As(msg.Err, &pathErr) || errors.Is(msg.Err, storageguard.ErrUnverified) {
				f.saveRef, f.saveFile = job.ref, job.file
				f.attachmentSavePrompt = true
				f.attachmentSaveInput.Focus()
				if collision && existing.SuggestedPath != "" {
					f.attachmentSaveInput.SetValue(existing.SuggestedPath)
					f.attachmentSaveInput.CursorEnd()
					f.attachmentSaveIssue = existingDestination()
				} else {
					f.attachmentSaveInput.SetValue(job.input)
					f.attachmentSaveInput.SetCursor(job.cursor)
					f.attachmentSaveIssue = attachmentPathFailure(msg.Path, msg.Err)
				}
				return
			}
		}
	}
	status := attachmentSavedPrefix + msg.Path
	if msg.Err == backend.ErrDemoAttachmentSave {
		status = demoAttachmentSaveNotice
	} else if msg.Err != nil {
		status = fmt.Sprintf("Save failed: %v", msg.Err)
	}
	if msg.Contacts {
		m.contactStatusMessage = status
	} else {
		m.statusMessage = status
	}
}
