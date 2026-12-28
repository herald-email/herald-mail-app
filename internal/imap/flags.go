package imap

import (
	"fmt"

	"github.com/emersion/go-imap"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// MarkRead sets the \Seen flag on a message by UID in the given folder.
func (c *Client) MarkRead(uid uint32, folder string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil
	}
	if _, err := c.client.Select(folder, false); err != nil {
		return err
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	return c.client.UidStore(seqset,
		imap.FormatFlagsOp(imap.AddFlags, true),
		[]interface{}{imap.SeenFlag},
		nil,
	)
}

// MarkUnread removes the \Seen flag from a message by UID in the given folder.
func (c *Client) MarkUnread(uid uint32, folder string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil
	}
	if _, err := c.client.Select(folder, false); err != nil {
		return err
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	return c.client.UidStore(seqset,
		imap.FormatFlagsOp(imap.RemoveFlags, true),
		[]interface{}{imap.SeenFlag},
		nil,
	)
}

// MarkStarred sets the \Flagged flag on a message by UID in the given folder.
func (c *Client) MarkStarred(uid uint32, folder string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil
	}
	if _, err := c.client.Select(folder, false); err != nil {
		return err
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	return c.client.UidStore(seqset,
		imap.FormatFlagsOp(imap.AddFlags, true),
		[]interface{}{imap.FlaggedFlag},
		nil,
	)
}

// UnmarkStarred removes the \Flagged flag from a message by UID in the given folder.
func (c *Client) UnmarkStarred(uid uint32, folder string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil
	}
	if _, err := c.client.Select(folder, false); err != nil {
		return err
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	return c.client.UidStore(seqset,
		imap.FormatFlagsOp(imap.RemoveFlags, true),
		[]interface{}{imap.FlaggedFlag},
		nil,
	)
}

// SetMembershipFlag keeps SELECT, validation and UID STORE on one connection.
func (c *Client) SetMembershipFlag(ref models.MessageRef, star, add bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	src, acct := c.sourceScope()
	if c.client == nil || ref.SourceID != src || ref.AccountID != acct || ref.UID == 0 || ref.UIDValidity == 0 {
		return fmt.Errorf("unavailable message identity")
	}
	box, err := c.client.Select(ref.Folder, false)
	if err != nil {
		return err
	}
	if box.UidValidity != ref.UIDValidity {
		return fmt.Errorf("stale mailbox generation")
	}
	set := new(imap.SeqSet)
	set.AddNum(ref.UID)
	criteria := imap.NewSearchCriteria()
	criteria.Uid = set
	uids, err := c.client.UidSearch(criteria)
	if err != nil {
		return err
	}
	if len(uids) != 1 || uids[0] != ref.UID {
		return fmt.Errorf("missing message UID")
	}
	flag := imap.SeenFlag
	if star {
		flag = imap.FlaggedFlag
	}
	var op imap.FlagsOp = imap.RemoveFlags
	if add {
		op = imap.AddFlags
	}
	return c.client.UidStore(set, imap.FormatFlagsOp(op, true), []interface{}{flag}, nil)
}
