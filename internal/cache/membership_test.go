package cache

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestMailboxMembershipMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	db, err := sql.Open(privateSQLiteDriver, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE emails(message_id TEXT PRIMARY KEY,uid INTEGER,sender TEXT,subject TEXT,date DATETIME,size INTEGER,has_attachments INTEGER,folder TEXT,last_updated DATETIME,body_text TEXT);
 INSERT INTO emails VALUES('shared',11,'sender','newsletter','2026-01-01',1,0,'INBOX',NULL,'original')`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	all := &models.EmailData{MessageID: "shared", Folder: "All Mail", UID: 82, UIDValidity: 202, Date: time.Now()}
	other := &models.EmailData{MessageID: "shared", Folder: "INBOX", SourceID: "work", AccountID: "second", UID: 11, Date: time.Now()}
	if err = c.CacheEmail(all); err != nil {
		t.Fatal(err)
	}
	if err = c.BatchCacheEmails([]*models.EmailData{other, all}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	c, err = New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if n := countRowsWhere(t, c, "emails", "message_id='shared'"); n != 3 {
		t.Fatalf("got %d memberships, want 3", n)
	}
	for _, e := range []*models.EmailData{all, other, {MessageID: "shared", Folder: "INBOX", UID: 11}} {
		got, err := c.GetEmailByRef(e.MessageRef())
		if err != nil || got.UID != e.UID || got.LocalID != e.MessageRef().LocalID || got.UIDValidity != e.UIDValidity {
			t.Fatalf("%+v: %+v %v", e, got, err)
		}
	}
	if err = c.PurgeSourceCache("work"); err != nil {
		t.Fatal(err)
	}
	if err = c.DeleteEmailsByUIDs("All Mail", []uint32{82}); err != nil {
		t.Fatal(err)
	}
	if body, err := c.GetBodyText("shared"); err != nil || body != "original" {
		t.Fatalf("body %q %v", body, err)
	}
}

func TestMailboxMembershipDataIsolation(t *testing.T) {
	c := newTestCache(t)
	var refs []models.MessageRef
	for _, folder := range []string{"INBOX", "All Mail"} {
		e := &models.EmailData{MessageID: "shared", Folder: folder, UID: 11, UIDValidity: 42, Date: time.Now()}
		if err := c.CacheEmail(e); err != nil {
			t.Fatal(err)
		}
		r := e.MessageRef()
		refs = append(refs, r)
		if err := c.PutMessageBodyByRef(r, &models.EmailBody{TextPlain: folder}, "preserve_all"); err != nil {
			t.Fatal(err)
		}
		if err := c.CacheBodyTextByRef(r, folder); err != nil {
			t.Fatal(err)
		}
		if err := c.SetClassificationByRef(r, folder); err != nil {
			t.Fatal(err)
		}
		if err := c.StoreEmbeddingChunksByRef(r, makeTestChunks("shared", 1)); err != nil {
			t.Fatal(err)
		}
		if err := c.CacheEmail(e); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range refs {
		body, err := c.GetMessageBodyByRef(r)
		if err != nil || body == nil || body.TextPlain != r.Folder {
			t.Fatalf("%s preview %+v %v", r.Folder, body, err)
		}
		cats, err := c.GetClassifications(r.Folder)
		if err != nil || cats[r.LocalID] != r.Folder {
			t.Fatalf("categories %v %v", cats, err)
		}
	}
	if err := c.InvalidateMessageByRef(refs[0]); err != nil {
		t.Fatal(err)
	}
	if body, err := c.GetBodyTextByRef(refs[1]); err != nil || body != "All Mail" {
		t.Fatalf("remaining body %q %v", body, err)
	}
	if body, err := c.GetMessageBodyByRef(refs[0]); err != nil || body != nil {
		t.Fatalf("invalidated preview %+v %v", body, err)
	}
}

func TestMailboxMembershipScopeMaintenance(t *testing.T) {
	c := newTestCache(t)
	for i, source := range []models.SourceID{"home", "work"} {
		view := c.ForMailSync(source, "owner")
		e := &models.EmailData{SourceID: source, AccountID: "owner", MessageID: "shared", Folder: "INBOX", UID: 42, UIDValidity: uint32(i + 1), Subject: "newsletter", Date: time.Now()}
		if err := view.CacheEmail(e); err != nil {
			t.Fatal(err)
		}
		if err := view.SetFolderSyncState(e.Folder, e.UIDValidity, 43); err != nil {
			t.Fatal(err)
		}
		if err := view.CacheBodyTextByRef(e.MessageRef(), "fixture "+string(source)); err != nil {
			t.Fatal(err)
		}
	}
	work := c.ForMailSync("work", "owner")
	grouped, err := work.GetAllEmails("INBOX", false)
	if err != nil || len(grouped[""]) != 1 || grouped[""][0].SourceID != "work" {
		t.Errorf("scoped sender count = %d, want one work email: %v", len(grouped[""]), err)
	}
	if err := work.BatchUpdateEmailFlagsByUID("INBOX", []EmailFlagState{{UID: 42, IsRead: true}}); err != nil {
		t.Fatal(err)
	}
	if err := work.DeleteEmailsByUIDs("INBOX", []uint32{42}); err != nil {
		t.Fatal(err)
	}
	home := c.ForMailSync("home", "owner")
	if v, _, err := home.GetFolderSyncState("INBOX"); err != nil || v != 1 {
		t.Fatalf("home UIDVALIDITY %d %v", v, err)
	}
	e, err := c.GetEmailByRef(models.MessageRef{SourceID: "home", AccountID: "owner", MessageID: "shared", Folder: "INBOX"})
	if err != nil || e.IsRead {
		t.Fatalf("home flags %+v %v", e, err)
	}
	if ok, err := c.tableExists("emails_fts"); err != nil {
		t.Fatal(err)
	} else if ok {
		rows, err := c.SearchEmailsFTS("INBOX", "fixture")
		if err != nil || len(rows) != 1 || rows[0].SourceID != "home" {
			t.Fatalf("FTS: %+v %v", rows, err)
		}
	}
}
