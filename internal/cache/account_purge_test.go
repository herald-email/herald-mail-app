package cache

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestAccountPurgeContactProvenanceAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	for _, item := range []struct{ account, address, name string }{
		{"work", "only@example.test", "Private"},
		{"work", "shared@example.test", "Private"},
		{"home", "shared@example.test", "Public"},
		{"home", "nonly@example.test", "Home"},
	} {
		id := item.address + item.account
		msg := &models.EmailData{MessageID: id, Sender: item.name + " <" + item.address + ">", Subject: item.account + " subject", AccountID: models.AccountID(item.account), SourceID: models.SourceID(item.account + "-mail"), Folder: "INBOX", Date: time.Now()}
		if err := c.CacheEmail(msg); err != nil {
			t.Fatal(err)
		}
		seedContact(t, c, item.address, item.name, 1)
		if err := c.UpdateContactEnrichment(item.address, "Company", []string{"topic"}); err != nil {
			t.Fatal(err)
		}
		if err := c.UpdateContactEmbedding(item.address, []float32{1, 0}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.db.Exec("INSERT INTO custom_categories VALUES (?,1,?,CURRENT_TIMESTAMP)", id, item.account); err != nil {
			t.Fatal(err)
		}
		if _, err := c.db.Exec("INSERT INTO rule_action_log(rule_id,message_id,action_type,status,detail,executed_at) VALUES(1,?,'label','ok',?,CURRENT_TIMESTAMP)", id, item.account); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.db.Exec("UPDATE contacts SET notes='keep' WHERE email='shared@example.test'"); err != nil {
		t.Fatal(err)
	}
	if err := c.PurgeAccountCache("work", []models.SourceID{"work-mail"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c, err = New(path)
	if err != nil {
		t.Fatal(err)
	}
	get := func(email string) *models.ContactData {
		t.Helper()
		v, err := c.GetContactByEmail(email + "@example.test")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if get("only") != nil {
		t.Error("removed account's contact remains")
	}
	if shared := get("shared"); shared == nil || shared.DisplayName != "Public" || shared.EmailCount != 1 || shared.Company != "" || shared.Notes != "keep" || len(shared.Topics) != 0 {
		t.Errorf("shared contact = %#v", shared)
	}
	if kept := get("nonly"); kept == nil || kept.Company != "Company" || len(kept.Topics) != 1 {
		t.Errorf("unrelated contact = %#v", kept)
	}
	results, err := c.SearchContactsSemantic([]float32{1, 0}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Contact.Email != "nonly@example.test" {
		t.Errorf("remaining semantic hits = %#v", results)
	}
	for _, table := range []string{"emails", "rule_action_log", "custom_categories"} {
		if countRowsWhere(t, c, table, "message_id LIKE '%work'") != 0 || countRowsWhere(t, c, table, "message_id LIKE '%home'") != 2 {
			t.Errorf("wrong retention in %s", table)
		}
	}
}

func TestAccountPurgeScopedRecipientsWithoutCachedMail(t *testing.T) {
	c := newTestCache(t)
	for _, account := range []string{"work", "home"} {
		addrs := []models.ContactAddr{{Email: account + "@example.test"}, {Email: "shared@example.test", Name: account}}
		if err := c.UpsertSourceContacts(models.AccountID(account), models.SourceID(account+"-mail"), addrs, "to"); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.SetMetadata("gmail_api_history:work-mail:work:INBOX", "123"); err != nil {
		t.Fatal(err)
	}
	if err := c.PurgeAccountCache("work", []models.SourceID{"work-mail"}); err != nil {
		t.Fatal(err)
	}
	if got, err := c.GetContactByEmail("work@example.test"); err != nil || got != nil {
		t.Fatal("removed recipient remains", err)
	}
	if got, err := c.GetContactByEmail("shared@example.test"); err != nil || got == nil || got.SentCount != 1 || got.DisplayName != "home" {
		t.Errorf("wrong shared recipient: %#v, %v", got, err)
	}
	if _, ok, err := c.GetMetadata("gmail_api_history:work-mail:work:INBOX"); err != nil || ok {
		t.Fatal("removed cursor remains", err)
	}
}

func TestAccountPurgeDerivesLegacyFolderOwnership(t *testing.T) {
	c := newTestCache(t)
	for _, owner := range []string{"work", "home"} {
		for _, folder := range []string{"INBOX", owner + "-private"} {
			if err := c.CacheEmail(&models.EmailData{SourceID: models.SourceID(owner + "-mail"), AccountID: models.AccountID(owner), MessageID: owner + folder, Folder: folder, Date: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if err := c.SetFolderSyncState(folder, 1, 1); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := c.StoreFolderList([]string{"INBOX", "work-private", "home-private"}); err != nil {
		t.Fatal(err)
	}
	if err := c.PurgeAccountCache("work", []models.SourceID{"work-mail"}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"folder_list_cache", "folder_sync_state"} {
		if countRowsWhere(t, c, table, "folder='work-private'") != 0 || countRowsWhere(t, c, table, "folder IN ('INBOX','home-private')") != 2 {
			t.Errorf("wrong ownership retained in %s", table)
		}
	}
}

func TestAccountPurgeEnrichmentUsesOnlyExactContact(t *testing.T) {
	c := newTestCache(t)
	for i, sender := range []string{"Alice <alice@example.test>", "xalice@example.test", "alice@example.test <bob@example.test>"} {
		owner := models.AccountID("removed")
		if i == 0 {
			owner = "kept"
		}
		if err := c.CacheEmail(&models.EmailData{MessageID: sender, Sender: sender, Subject: string(owner), AccountID: owner, SourceID: models.SourceID(owner), Date: time.Now().Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	subjects, err := c.GetRecentSubjectsByContact("ALICE@example.test", 1)
	if err != nil || len(subjects) != 1 || subjects[0] != "kept" {
		t.Fatal("unrelated address contaminates enrichment before cleanup", subjects, err)
	}
}
