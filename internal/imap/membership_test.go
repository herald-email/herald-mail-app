//go:build !race

package imap

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestMailboxMembershipSync(t *testing.T) {
	const user = "test@example.com"
	msg := func(id string) []byte {
		return []byte("From: sender@example.com\r\nTo: test@example.com\r\nSubject: newsletter\r\nMessage-ID: <" + id + "@example.com>\r\n\r\nfixture\r\n")
	}
	lab := testmail.Start(t, testmail.WithAccount(user, "password"), testmail.WithEML(user, "All Mail", msg("extra")), testmail.WithEML(user, "All Mail", msg("shared")), testmail.WithEML(user, "INBOX", msg("shared")))
	defer lab.Close()
	for _, order := range [][]string{{"INBOX", "All Mail"}, {"All Mail", "INBOX"}} {
		t.Run(order[0], func(t *testing.T) {
			db, err := cache.New(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			c := New(lab.Account(user).Config(""), "", db, make(chan models.ProgressInfo, 100))
			defer c.Close()
			if err := c.Connect(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				for _, folder := range order {
					if err := c.ProcessEmailsIncremental(folder); err != nil {
						t.Fatal(err)
					}
					done := make(chan map[string]bool, 1)
					c.StartBackgroundReconcile(folder, done)
					for range done {
					}
				}
			}
			for folder, n := range map[string]int{"INBOX": 1, "All Mail": 2} {
				rows, err := db.SearchEmails(folder, "newsletter")
				if err != nil || len(rows) != n {
					t.Errorf("%s got %d want %d: %v", folder, len(rows), n, err)
				}
			}
		})
	}
}

func TestMailboxMembershipRecoveryWithNewMail(t *testing.T) {
	lab := testmail.Start(t)
	defer lab.Close()
	a := lab.Account(testmail.DefaultAliceAddress)
	db, err := cache.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(a.Config(""), "", db, make(chan models.ProgressInfo, 100))
	defer c.Close()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"old", "new"} {
		a.AppendEML("INBOX", []byte("From: sender@example.com\r\nSubject: newsletter\r\nMessage-ID: <"+id+"@example.com>\r\n\r\nfixture\r\n"))
		if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
			t.Fatal(err)
		}
		if id == "old" {
			if err := db.ClearFolder("INBOX"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if n, err := db.CountEmailsInFolder("INBOX"); err != nil || n != 2 {
		t.Fatalf("recovered %d, want 2: %v", n, err)
	}
}

func TestMailboxMembershipDuplicateWithinFolder(t *testing.T) {
	lab := testmail.Start(t)
	defer lab.Close()
	a := lab.Account(testmail.DefaultAliceAddress)
	db, err := cache.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(a.Config(""), "", db, nil)
	defer c.Close()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		a.AppendEML("INBOX", []byte("From: sender@example.com\r\nSubject: newsletter\r\nMessage-ID: <shared@example.com>\r\n\r\nfixture\r\n"))
		if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.GetEmailsSortedByDate("INBOX")
	if err != nil || len(rows) != 2 || rows[0].UID == rows[1].UID || rows[0].LocalID == rows[1].LocalID {
		t.Fatalf("got %d rows, want two distinct UIDs: %v", len(rows), err)
	}
	for _, e := range rows {
		parsed, ok := models.MessageRefFromLocalID(e.LocalID)
		if !ok || parsed.MessageID != e.MessageID {
			t.Fatal("lost RFC Message-ID")
		}
	}
	if err := c.DeleteEmailsByRef([]models.MessageRef{rows[0].MessageRef()}); err != nil {
		t.Fatal(err)
	}
	if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetEmailsSortedByDate("INBOX"); err != nil || len(got) != 1 || got[0].UID != rows[1].UID {
		t.Fatalf("remaining rows %d %v", len(got), err)
	}
}

// Matching counts alone cannot prove that a mailbox is complete.
func TestMailboxMembershipRepairsMissingUIDAtEqualCount(t *testing.T) {
	lab := testmail.Start(t)
	defer lab.Close()
	a := lab.Account(testmail.DefaultAliceAddress)
	a.AppendEML("INBOX", []byte("From: sender@example.com\r\nSubject: newsletter\r\nMessage-ID: <actual@example.com>\r\n\r\nfixture\r\n"))
	db, err := cache.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(a.Config(""), "", db, nil)
	defer c.Close()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
		t.Fatal(err)
	}
	if err := db.ClearFolder("INBOX"); err != nil {
		t.Fatal(err)
	}
	v, _, _ := db.GetFolderSyncState("INBOX")
	if err := db.CacheEmail(&models.EmailData{Folder: "INBOX", UIDValidity: v, UID: 999, MessageID: "stale"}); err != nil {
		t.Fatal(err)
	}
	if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.SearchEmails("INBOX", "newsletter"); err != nil || len(rows) != 1 {
		t.Fatalf("missing current UID: %d %v", len(rows), err)
	}
	obs, err := db.MailSyncObservation("default-mail", "default", "INBOX")
	if err != nil || obs.State != "partial" || obs.ServerCount == nil || *obs.ServerCount != 1 {
		t.Fatalf("stale row must report partial: %+v %v", obs, err)
	}
	done := make(chan map[string]bool, 1)
	c.StartBackgroundReconcile("INBOX", done)
	for range done {
	}
	if n, err := db.CountEmailsInFolder("INBOX"); err != nil || n != 1 {
		t.Fatalf("after reconcile %d %v", n, err)
	}
}

func TestGenerationBeforePollAndSync(t *testing.T) {
	lab := testmail.Start(t)
	defer lab.Close()
	a := lab.Account(testmail.DefaultAliceAddress)
	a.AppendEML("INBOX", []byte("From: sender@example.com\r\nSubject: current\r\nMessage-ID: <same@example.com>\r\n\r\nnew\r\n"))
	db, err := cache.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(a.Config(""), "", db, nil)
	defer c.Close()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	e := &models.EmailData{Folder: "INBOX", UID: 1, UIDValidity: 999, MessageID: "<same@example.com>", Subject: "old"}
	if err := db.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	if err := db.CacheBodyTextByRef(e.MessageRef(), "stale"); err != nil {
		t.Fatal(err)
	}
	rows, err := c.PollForNewEmails("INBOX", e.Date)
	if err != nil || len(rows) != 1 {
		t.Errorf("poll skipped reused UID %d %v", len(rows), err)
	}
	if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetEmailByFolderUID("INBOX", 1)
	if err != nil || got.Subject != "current" || got.UIDValidity == 999 {
		t.Fatalf("wrong generation %+v %v", got, err)
	}
}

func TestStateCommitFailureAndRecovery(t *testing.T) {
	lab := testmail.Start(t)
	defer lab.Close()
	a := lab.Account(testmail.DefaultAliceAddress)
	a.AppendEML("INBOX", []byte("From: test@example.test\r\nSubject: missing ID\r\n\r\nfixture\r\n"))
	path := filepath.Join(t.TempDir(), "mail.db")
	db, err := cache.New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec("CREATE TRIGGER fail_state BEFORE INSERT ON folder_sync_state WHEN NEW.uidnext>0 BEGIN SELECT RAISE(FAIL,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	c := New(a.Config(""), "", db, nil)
	defer c.Close()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := c.ProcessEmailsIncremental("INBOX"); err == nil {
		t.Fatal("reported success")
	}
	obs, err := db.MailSyncObservation("default-mail", "default", "INBOX")
	if err != nil || obs.State != "error" {
		t.Fatal("lost error observation", err, obs)
	}
	if _, err := raw.Exec("DROP TRIGGER fail_state"); err != nil {
		t.Fatal(err)
	}
	if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
		t.Fatal(err)
	}
	obs, err = db.MailSyncObservation("default-mail", "default", "INBOX")
	if err != nil || obs.State != "synced" {
		t.Fatal("failed recovery", err, obs)
	}
}
