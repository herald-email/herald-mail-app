package cache

import (
	"database/sql"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestGeneratedQueriesKeepValuesSeparate(t *testing.T) {
	c := newTestCache(t)
	const folder = "O'Brien_50%"
	const owner = "O'Brien"
	const source = "personal's mail"
	for i, id := range []string{"<O'Brien@example.test>", "<team@example.test>", "<other@example.test>"} {
		email := &models.EmailData{MessageID: id, UID: uint32(i + 1), Folder: folder, Sender: "Mail <mail@example.test>", Date: time.Now(), Subject: "Quarterly report", AccountID: owner, SourceID: source}
		if i == 2 {
			email.AccountID = "other"
			email.Folder = "OBrienA50"
			email.Subject = "Other report"
		}
		if err := c.CacheEmail(email); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := c.SearchByDate(folder, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil || len(rows) != 2 {
		t.Fatalf("folder and date filters: %d rows, %v", len(rows), err)
	}
	rows, err = c.SearchEmails(folder, "quarterly report")
	if err != nil || len(rows) != 2 {
		t.Fatalf("folder and term groups: %d rows, %v", len(rows), err)
	}
	ref := models.MessageRef{AccountID: owner, SourceID: source, MessageID: "<O'Brien@example.test>", Folder: folder}
	if _, err := c.GetEmailByRef(ref); err != nil {
		t.Fatal(err)
	}
	if err := c.CacheBodyTextByRef(ref, "O'Brien"); err != nil {
		t.Fatal(err)
	}
	var matches int
	if err := c.db.QueryRow("SELECT COUNT(*) FROM emails WHERE body_text = ?", "O'Brien").Scan(&matches); err != nil || matches != 1 {
		t.Fatalf("body update: %d rows, %v", matches, err)
	}
	if err := c.DeleteEmailsByMessageIDs(folder, []string{ref.MessageID, "missing's id"}); err != nil {
		t.Fatal(err)
	}
	ids, err := c.GetCachedIDs(folder)
	if err != nil || len(ids) != 1 || !ids["<team@example.test>"] {
		t.Fatalf("message selection: %v", err)
	}
	if err := c.DeleteEmailsByUIDs(folder, []uint32{3, 4}); err != nil {
		t.Fatal(err)
	}
	if err := c.PurgeAccountCache(owner, []models.SourceID{source}); err != nil {
		t.Fatal(err)
	}
	ids, err = c.GetCachedIDs("OBrienA50")
	if err != nil || len(ids) != 1 || !ids["<other@example.test>"] {
		t.Fatalf("other account lost its message: %v", err)
	}
	ids, err = c.GetCachedIDs(folder)
	if err != nil || len(ids) != 0 {
		t.Fatalf("purge did not remove exactly the selected owner: %v", err)
	}
}

func TestContactOrderUsesKnownChoicesOnly(t *testing.T) {
	c := newTestCache(t)
	seedContact(t, c, "alpha@example.test", "A", 1)
	seedContact(t, c, "beta@example.test", "B", 5)
	for _, order := range []string{"name", "email_count", "Last week's contacts", ""} {
		rows, err := c.ListContacts(1, order)
		if err != nil || len(rows) != 1 {
			t.Fatalf("order %q: %v", order, err)
		}
		if order == "name" && rows[0].Email != "alpha@example.test" || order == "email_count" && rows[0].Email != "beta@example.test" {
			t.Fatalf("incorrect order for %q", order)
		}
	}
}

func TestMailboxQueriesRequireMatchingIdentifiers(t *testing.T) {
	c := newTestCache(t)
	const folder = "Today's mail"
	const id = "shared's@example.test"
	for _, owner := range []models.AccountID{"personal", "work"} {
		e := &models.EmailData{SourceID: "mail", AccountID: owner, Folder: folder, UID: 12, UIDValidity: 7, MessageID: id, Date: time.Now()}
		if err := c.CacheEmail(e); err != nil {
			t.Fatal(err)
		}
	}
	ref := models.MessageRef{SourceID: "mail", AccountID: "work", Folder: folder, UID: 12, UIDValidity: 7}
	got, err := c.GetEmailByRef(ref)
	if err != nil || got.AccountID != "work" {
		t.Fatalf("lookup by UID: %+v, %v", got, err)
	}
	ref.LocalID = got.LocalID
	ref.MessageID = id
	for _, change := range []func(*models.MessageRef){
		func(r *models.MessageRef) { r.MessageID = "other" },
		func(r *models.MessageRef) { r.AccountID = "personal" },
		func(r *models.MessageRef) { r.SourceID = "other" },
		func(r *models.MessageRef) { r.Folder = "other" },
		func(r *models.MessageRef) { r.UID++ },
		func(r *models.MessageRef) { r.UIDValidity++ },
	} {
		wrong := ref
		change(&wrong)
		if _, err := c.GetEmailByRef(wrong); err != sql.ErrNoRows {
			t.Fatalf("mismatched ref %+v: %v", wrong, err)
		}
	}
	work := c.ForMailSync("mail", "work")
	if err := work.DeleteEmailsByMessageIDs(folder, []string{id, "missing"}); err != nil {
		t.Fatal(err)
	}
	if n, err := work.CountEmailsInFolder(folder); err != nil || n != 0 {
		t.Fatalf("work rows: %d, %v", n, err)
	}
	if n, err := c.CountEmailsInFolder(folder); err != nil || n != 1 {
		t.Fatalf("remaining rows: %d, %v", n, err)
	}
}
