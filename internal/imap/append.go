package imap

import (
	"bytes"
	"fmt"
	"slices"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/commands"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// draftFolderCandidates is the ordered list of well-known Drafts folder names to try.
var draftFolderCandidates = []string{"Drafts", "[Gmail]/Drafts", "INBOX.Drafts", "INBOX/Drafts"}

// findDraftFolder tries known draft folder names and returns the first that exists.
// Caller must hold c.mu.
func (c *Client) findDraftFolder() (string, error) {
	for _, name := range draftFolderCandidates {
		ch := make(chan *imap.MailboxInfo, 1)
		done := make(chan error, 1)
		go func() {
			done <- c.client.List("", name, ch)
		}()
		var found bool
		for range ch {
			found = true
		}
		if err := <-done; err != nil {
			logger.Debug("findDraftFolder: List %q error: %v", name, err)
			continue
		}
		if found {
			logger.Debug("findDraftFolder: found %q", name)
			return name, nil
		}
	}
	return "", fmt.Errorf("no Drafts folder found (tried %v)", draftFolderCandidates)
}

// AppendDraft stores a raw RFC 2822 message in the IMAP Drafts folder.
// Tries "Drafts", "[Gmail]/Drafts", "INBOX.Drafts", "INBOX/Drafts" in order.
// Returns the UID of the appended message (0 if its identity cannot be confirmed).
func (c *Client) AppendDraft(rawMsg []byte) (uint32, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.client == nil {
		return 0, "", fmt.Errorf("not connected")
	}

	folder, err := c.findDraftFolder()
	if err != nil {
		return 0, "", err
	}

	// Capture the UID boundary before APPEND for servers without UIDPLUS.
	before, _ := c.client.Status(folder, []imap.StatusItem{imap.StatusUidNext, imap.StatusUidValidity})
	flags := []string{imap.SeenFlag, imap.DraftFlag}
	status, err := c.client.Execute(&commands.Append{Mailbox: folder, Flags: flags, Date: time.Now(), Message: bytes.NewReader(rawMsg)}, nil)
	if err != nil {
		return 0, "", fmt.Errorf("APPEND to %s: %w", folder, err)
	}
	if err := status.Err(); err != nil {
		return 0, "", fmt.Errorf("APPEND to %s: %w", folder, err)
	}
	logger.Info("AppendDraft: appended draft to %s (%d bytes)", folder, len(rawMsg))
	if status.Code == "APPENDUID" && len(status.Arguments) == 2 {
		validity, validityErr := imap.ParseNumber(status.Arguments[0])
		uid, uidErr := imap.ParseNumber(status.Arguments[1])
		if validityErr == nil && uidErr == nil && validity != 0 && uid != 0 {
			return uid, folder, nil
		}
	}

	// A highest-UID guess can identify another client's draft. An unknown UID
	// is safer than a wrong one; the append itself already succeeded.
	if before == nil || before.UidNext == 0 || before.UidValidity == 0 {
		return 0, folder, nil
	}
	after, err := c.client.Select(folder, true)
	if err != nil || after.UidValidity != before.UidValidity {
		return 0, folder, nil
	}
	criteria := imap.NewSearchCriteria()
	criteria.WithFlags = []string{imap.DraftFlag}
	criteria.WithoutFlags = []string{imap.DeletedFlag}
	criteria.Uid = new(imap.SeqSet)
	criteria.Uid.AddRange(before.UidNext, 0)
	uids, err := c.client.UidSearch(criteria)
	if err != nil {
		return 0, folder, nil
	}
	return uniqueAppendedDraftUID(before.UidNext, uids), folder, nil
}

// uniqueAppendedDraftUID returns a UID only when exactly one candidate was
// assigned at or after the pre-append UIDNEXT boundary.
func uniqueAppendedDraftUID(next uint32, uids []uint32) uint32 {
	if next == 0 {
		return 0
	}
	var found uint32
	for _, uid := range uids {
		if uid < next {
			continue
		}
		if found != 0 {
			return 0
		}
		found = uid
	}
	return found
}

// ListDrafts returns all draft messages from the Drafts folder as models.Draft slices.
func (c *Client) ListDrafts() ([]*models.Draft, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.client == nil {
		return nil, fmt.Errorf("not connected")
	}

	folder, err := c.findDraftFolder()
	if err != nil {
		// No drafts folder — return empty list, not an error
		logger.Debug("ListDrafts: %v", err)
		return nil, nil
	}

	mbox, err := c.client.Select(folder, true)
	if err != nil {
		return nil, fmt.Errorf("select %s: %w", folder, err)
	}
	if mbox.Messages == 0 {
		return nil, nil
	}

	seqset := new(imap.SeqSet)
	seqset.AddRange(1, mbox.Messages)

	messages := make(chan *imap.Message, 10)
	done := make(chan error, 1)
	go func() {
		done <- c.client.Fetch(seqset, []imap.FetchItem{imap.FetchEnvelope, imap.FetchUid, imap.FetchFlags}, messages)
	}()

	var drafts []*models.Draft
	for msg := range messages {
		if msg.Envelope == nil || slices.Contains(msg.Flags, imap.DeletedFlag) {
			continue
		}
		d := &models.Draft{
			UID:    msg.Uid,
			Folder: folder,
			Date:   msg.Envelope.Date,
		}
		if msg.Envelope.Subject != "" {
			d.Subject = msg.Envelope.Subject
		}
		if len(msg.Envelope.To) > 0 && msg.Envelope.To[0] != nil {
			addr := msg.Envelope.To[0]
			if addr.MailboxName != "" && addr.HostName != "" {
				d.To = addr.MailboxName + "@" + addr.HostName
			}
		}
		drafts = append(drafts, d)
	}

	if err := <-done; err != nil {
		return nil, fmt.Errorf("fetch drafts: %w", err)
	}

	return drafts, nil
}

// DeleteDraft UID-stores \Deleted on the given uid in the given folder, then expunges.
func (c *Client) DeleteDraft(uid uint32, folder string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.client == nil {
		return fmt.Errorf("not connected")
	}

	if _, err := c.client.Select(folder, false); err != nil {
		return fmt.Errorf("select %s: %w", folder, err)
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	uidPlus, err := c.client.Support("UIDPLUS")
	if err != nil {
		return fmt.Errorf("check UIDPLUS: %w", err)
	}
	// EXPUNGE on servers without UIDPLUS would also remove other clients'
	// pending deletions. Fail before modifying the target if any are present.
	deleted := imap.NewSearchCriteria()
	deleted.WithFlags = []string{imap.DeletedFlag}
	targetWasDeleted := false
	if !uidPlus {
		uids, err := c.client.UidSearch(deleted)
		if err != nil {
			return fmt.Errorf("check pending draft deletions: %w", err)
		}
		for _, other := range uids {
			if other != uid {
				return fmt.Errorf("cannot safely expunge draft: another message is already marked deleted")
			}
			targetWasDeleted = true
		}
	}

	if err := c.client.UidStore(seqset,
		imap.FormatFlagsOp(imap.AddFlags, true),
		[]interface{}{imap.DeletedFlag},
		nil,
	); err != nil {
		return fmt.Errorf("uid store \\Deleted on uid %d: %w", uid, err)
	}

	if uidPlus {
		status, err := c.client.Execute(&commands.Uid{Cmd: &imap.Command{Name: "EXPUNGE", Arguments: []interface{}{seqset}}}, nil)
		if err != nil {
			return fmt.Errorf("expunge draft uid %d: %w", uid, err)
		}
		if err := status.Err(); err != nil {
			return fmt.Errorf("expunge draft uid %d: %w", uid, err)
		}
	} else {
		uids, err := c.client.UidSearch(deleted)
		if err != nil || len(uids) != 1 || uids[0] != uid {
			if !targetWasDeleted {
				if undoErr := c.client.UidStore(seqset, imap.FormatFlagsOp(imap.RemoveFlags, true), []interface{}{imap.DeletedFlag}, nil); undoErr != nil {
					return fmt.Errorf("cannot safely expunge draft; restoring its deletion flag failed: %w", undoErr)
				}
			}
			return fmt.Errorf("cannot safely expunge draft: pending deletions changed")
		}
		if err := c.client.Expunge(nil); err != nil {
			return fmt.Errorf("expunge draft uid %d: %w", uid, err)
		}
	}

	logger.Info("DeleteDraft: removed draft uid %d from %s", uid, folder)
	return nil
}
