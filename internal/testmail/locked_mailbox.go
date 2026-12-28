package testmail

import (
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend"
	"sync"
	"time"
)

// go-imap's in-memory backend assumes serial access. All sessions and
// out-of-band deliveries must use the same per-account lock.
type labUser struct {
	backend.User
	mu      *sync.Mutex
	account *Account
}

func (u *labUser) GetMailbox(name string) (backend.Mailbox, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	m, err := u.User.GetMailbox(name)
	if err != nil {
		return nil, err
	}
	return &labMailbox{m, u.mu, u.account}, nil
}

func (u *labUser) ListMailboxes(subscribed bool) ([]backend.Mailbox, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	boxes, err := u.User.ListMailboxes(subscribed)
	for i, m := range boxes {
		boxes[i] = &labMailbox{m, u.mu, u.account}
	}
	return boxes, err
}

type labMailbox struct {
	backend.Mailbox
	mu      *sync.Mutex
	account *Account
}

func (m *labMailbox) ListMessages(uid bool, set *imap.SeqSet, items []imap.FetchItem, out chan<- *imap.Message) error {
	defer close(out)
	// Copy the mutable flags before releasing the mailbox. Do not hold the
	// account lock while the server waits on a slow client.
	m.mu.Lock()
	if m.account != nil && m.account.fetchTrace != nil {
		for _, item := range items {
			*m.account.fetchTrace = append(*m.account.fetchTrace, string(item))
		}
	}
	var messages []*imap.Message
	ch := make(chan *imap.Message)
	done := make(chan error, 1)
	go func() { done <- m.Mailbox.ListMessages(uid, set, items, ch) }()
	for msg := range ch {
		msg.Flags = append([]string(nil), msg.Flags...)
		messages = append(messages, msg)
	}
	err := <-done
	m.mu.Unlock()
	for _, msg := range messages {
		out <- msg
	}
	return err
}

func (b *labUser) CreateMailbox(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.User.CreateMailbox(name)
}

func (b *labUser) DeleteMailbox(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.User.DeleteMailbox(name)
}

func (b *labUser) RenameMailbox(old string, newName string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.User.RenameMailbox(old, newName)
}

func (b *labMailbox) Status(items []imap.StatusItem) (*imap.MailboxStatus, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.Status(items)
}

func (b *labMailbox) Info() (*imap.MailboxInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.Info()
}

func (b *labMailbox) SetSubscribed(v bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.SetSubscribed(v)
}

func (b *labMailbox) SearchMessages(uid bool, c *imap.SearchCriteria) ([]uint32, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.SearchMessages(uid, c)
}

func (b *labMailbox) CreateMessage(flags []string, date time.Time, body imap.Literal) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.CreateMessage(flags, date, body)
}

func (b *labMailbox) UpdateMessagesFlags(uid bool, set *imap.SeqSet, op imap.FlagsOp, flags []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.UpdateMessagesFlags(uid, set, op, flags)
}

func (b *labMailbox) CopyMessages(uid bool, set *imap.SeqSet, dest string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.CopyMessages(uid, set, dest)
}

func (b *labMailbox) Expunge() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Mailbox.Expunge()
}
