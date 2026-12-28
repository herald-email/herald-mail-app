package cache

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func checkIdentity(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func fixtureMembership(uid uint32) *models.EmailData {
	return &models.EmailData{MessageID: "shared", Folder: "INBOX", UID: uid, UIDValidity: 101, Date: time.Now(), Sender: "test@example.test", Subject: "fixture"}
}
func TestIdentityReset(t *testing.T) {
	for _, id := range []string{"uid-11", "shared"} {
		t.Run(id, func(t *testing.T) {
			c := newTestCache(t)
			e := fixtureMembership(11)
			e.MessageID = id
			checkIdentity(t, c.CacheEmail(e))
			r := e.MessageRef()
			checkIdentity(t, c.PutMessageBodyByRef(r, &models.EmailBody{TextPlain: "former"}, "preserve_all"))
			checkIdentity(t, c.SetClassificationByRef(r, "old"))
			checkIdentity(t, c.StoreEmbeddingByRef(r, []float32{1, 0}, "old"))
			checkIdentity(t, c.StoreEmbeddingChunksByRef(r, makeTestChunks(id, 2)))
			checkIdentity(t, c.ClearFolder("INBOX"))
			e.UIDValidity = 202
			checkIdentity(t, c.CacheEmail(e))
			if body, _ := c.GetAIContextBodyByRef(e.MessageRef()); body != "" {
				t.Error("inherited preview")
			}
			if tags, _ := c.GetClassifications("INBOX"); len(tags) > 0 {
				t.Error("inherited category")
			}
			if ok, _ := c.HasEmbeddingByRef(e.MessageRef()); ok {
				t.Error("inherited embedding")
			}
		})
	}
}
func TestIdentityReplay(t *testing.T) {
	for _, del := range []uint32{11, 12} {
		p := filepath.Join(t.TempDir(), "db")
		c, err := New(p)
		checkIdentity(t, err)
		a, b := fixtureMembership(11), fixtureMembership(12)
		checkIdentity(t, c.BatchCacheEmails([]*models.EmailData{a, b}))
		if del == 12 {
			a, b = b, a
		}
		checkIdentity(t, c.CacheBodyTextByRef(b.MessageRef(), "survivor"))
		checkIdentity(t, c.SetClassificationByRef(b.MessageRef(), "keep"))
		checkIdentity(t, c.StoreEmbeddingByRef(b.MessageRef(), []float32{1, 0}, "hash"))
		checkIdentity(t, c.DeleteEmailsByUIDs("INBOX", []uint32{del}))
		checkIdentity(t, c.Close())
		c, err = New(p)
		checkIdentity(t, err)
		defer c.Close()
		e := fixtureMembership(b.UID)
		checkIdentity(t, c.CacheEmail(e))
		checkIdentity(t, c.BatchCacheEmails([]*models.EmailData{fixtureMembership(b.UID)}))
		rows, err := c.GetEmailsSortedByDate("INBOX")
		checkIdentity(t, err)
		if len(rows) != 1 || rows[0].LocalID != b.LocalID || e.LocalID != b.LocalID {
			t.Errorf("replay produced %d rows or changed identity", len(rows))
		}
		if body, _ := c.GetBodyTextByRef(b.MessageRef()); body != "survivor" {
			t.Error("lost body")
		}
	}
}
func TestIdentityVectors(t *testing.T) {
	for _, reverse := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "db")
		c, err := New(path)
		checkIdentity(t, err)
		a, b, d := fixtureMembership(11), fixtureMembership(12), fixtureMembership(11)
		d.SourceID = "other"
		d.AccountID = "other"
		if reverse {
			a, b = b, a
		}
		rows := []*models.EmailData{a, b, d}
		for i, e := range rows {
			checkIdentity(t, c.CacheEmail(e))
			v := []float32{0, 0, 0}
			v[i] = 1
			checkIdentity(t, c.StoreEmbeddingByRef(e.MessageRef(), v, "hash"))
			checkIdentity(t, c.StoreEmbeddingChunksByRef(e.MessageRef(), []models.EmbeddingChunk{{Embedding: v, ContentHash: "hash"}}))
		}
		checkIdentity(t, c.StoreEmbeddingByRef(models.MessageRef{MessageID: "shared"}, []float32{1, 1, 1}, "legacy"))
		checkIdentity(t, c.StoreEmbeddingChunksByRef(models.MessageRef{MessageID: "shared"}, []models.EmbeddingChunk{{Embedding: []float32{1, 1, 1}}}))
		checkIdentity(t, c.Close())
		c, err = New(path)
		checkIdentity(t, err)
		defer c.Close()
		for i, e := range rows {
			v := []float32{0, 0, 0}
			v[i] = 1
			got, err := c.SearchSemantic("INBOX", v, 5, 0.5)
			checkIdentity(t, err)
			if len(got) != 1 || got[0].LocalID != e.LocalID {
				t.Errorf("wrong whole vector %d", i)
			}
			chunks, err := c.SearchSemanticChunked("INBOX", v, 5, 0.5)
			checkIdentity(t, err)
			if len(chunks) != 1 || chunks[0].Email.LocalID != e.LocalID {
				t.Errorf("wrong chunk %d", i)
			}
		}
	}
}
func TestIdentityPurge(t *testing.T) {
	for _, account := range []bool{false, true} {
		for _, populated := range []bool{false, true} {
			path := filepath.Join(t.TempDir(), "db")
			c, err := New(path)
			checkIdentity(t, err)
			for _, s := range []string{"a", "b"} {
				view := c.ForMailSync(models.SourceID(s), models.AccountID(s))
				checkIdentity(t, view.SetFolderSyncState("INBOX", 101, 15))
				n := 0
				checkIdentity(t, c.RecordMailSync(s, s, "INBOX", "synced", &n))
				if s == "a" || populated {
					e := fixtureMembership(11)
					e.SourceID = models.SourceID(s)
					e.AccountID = models.AccountID(s)
					checkIdentity(t, c.CacheEmail(e))
				}
			}
			if account {
				checkIdentity(t, c.PurgeAccountCache("a", []models.SourceID{"a"}))
			} else {
				checkIdentity(t, c.PurgeSourceCache("a"))
			}
			checkIdentity(t, c.Close())
			c, err = New(path)
			checkIdentity(t, err)
			defer c.Close()
			for _, s := range []string{"a", "b"} {
				v, n, err := c.ForMailSync(models.SourceID(s), models.AccountID(s)).GetFolderSyncState("INBOX")
				checkIdentity(t, err)
				obs, err := c.MailSyncObservation(s, s, "INBOX")
				checkIdentity(t, err)
				if (s == "b" && (v != 101 || n != 15 || obs.State != "synced")) || (s == "a" && (v != 0 || obs.State != "")) {
					t.Errorf("incorrect ownership %s %d/%d %s", s, v, n, obs.State)
				}
			}
		}
	}
}

func TestIdentityFTSUpgrade(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mail.db")
	c, err := New(p)
	checkIdentity(t, err)
	if ok, _ := c.tableExists("emails_fts"); !ok {
		c.Close()
		t.Skip("requires sqlite_fts5")
	}
	e := fixtureMembership(11)
	checkIdentity(t, c.CacheEmail(e))
	r := e.MessageRef()
	checkIdentity(t, c.CacheBodyTextByRef(r, "retainedtoken"))
	checkIdentity(t, c.SetClassificationByRef(r, "kept"))
	checkIdentity(t, c.StoreEmbeddingByRef(r, []float32{1, 0}, "hash"))
	checkIdentity(t, c.StoreEmbeddingChunksByRef(r, makeTestChunks(e.MessageID, 2)))
	checkIdentity(t, c.SetFolderSyncState(e.Folder, 101, 12))
	checkIdentity(t, c.PutMessageBodyByRef(r, &models.EmailBody{TextPlain: "preview"}, "preserve_all"))
	_, err = c.db.Exec(`PRAGMA recursive_triggers=OFF;
 INSERT INTO emails(rowid,local_id,message_id,folder,body_text) VALUES (9,'replaced','replaced','INBOX','losttoken');
 INSERT OR REPLACE INTO emails(rowid,local_id,message_id,folder,body_text) VALUES (17,'replaced','replaced','INBOX','liveword')`)
	checkIdentity(t, err)
	if _, err = c.db.Exec("INSERT INTO emails_fts(emails_fts,rank) VALUES('integrity-check',1)"); err == nil {
		t.Fatal("expected corrupt fixture")
	}
	checkIdentity(t, c.Close())
	c, err = New(p)
	checkIdentity(t, err)
	_, err = c.db.Exec(`INSERT INTO emails(rowid,local_id,message_id,folder,body_text) VALUES (9,'new','new','INBOX','freshword')`)
	checkIdentity(t, err)
	for _, token := range []string{"losttoken", "liveword", "freshword", "preview"} {
		var n int
		checkIdentity(t, c.db.QueryRow("SELECT count(*) FROM emails_fts WHERE emails_fts MATCH ?", token).Scan(&n))
		if (n == 1) != (token != "losttoken") {
			t.Errorf("unexpected match %s %d", token, n)
		}
	}
	checkIdentity(t, c.Close())
	c, err = New(p)
	checkIdentity(t, err)
	defer c.Close()
	_, err = c.db.Exec("INSERT INTO emails_fts(emails_fts,rank) VALUES('integrity-check',1)")
	checkIdentity(t, err)
	if v, n, _ := c.GetFolderSyncState("INBOX"); v != 101 || n != 12 {
		t.Fatal("state lost")
	}
	if b, _ := c.GetPreviewBodyByRef(r); b == nil || b.TextPlain != "preview" {
		t.Fatal("preview lost")
	}
	if tags, _ := c.GetClassifications("INBOX"); tags[r.LocalID] != "kept" {
		t.Fatal("tag lost")
	}
	if countChunkRows(t, c, e.MessageID) != 2 {
		t.Fatal("chunks lost")
	}
	if rows, err := c.SearchSemantic("INBOX", []float32{1, 0}, 1, .9); err != nil || len(rows) != 1 {
		t.Fatal("vector lost", err)
	}
}

func TestRepairPreviouslyReplayedCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "previous.db")
	c, err := New(path)
	checkIdentity(t, err)
	a, b := fixtureMembership(11), fixtureMembership(12)
	checkIdentity(t, c.BatchCacheEmails([]*models.EmailData{a, b}))
	checkIdentity(t, c.CacheBodyTextByRef(b.MessageRef(), "survivor"))
	_, err = c.db.Exec("UPDATE emails SET uid=12 WHERE local_id=?", a.LocalID)
	checkIdentity(t, err)
	checkIdentity(t, c.Close())
	c, err = New(path)
	checkIdentity(t, err)
	defer c.Close()
	e, err := c.ResolveUniqueRef(models.MessageRef{MessageID: "shared", Folder: "INBOX"})
	if err != nil || e.LocalID != b.LocalID {
		t.Fatal("duplicate after restart", err)
	}
	if body, _ := c.GetBodyTextByRef(b.MessageRef()); body != "survivor" {
		t.Fatal("lost body")
	}
}
func TestMembershipCategoryPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "categories.db")
	c, err := New(path)
	checkIdentity(t, err)
	a, b, d := fixtureMembership(11), fixtureMembership(12), fixtureMembership(11)
	d.SourceID = "other"
	d.AccountID = "other"
	checkIdentity(t, c.BatchCacheEmails([]*models.EmailData{a, b, d}))
	checkIdentity(t, c.SetClassificationByRef(models.MessageRef{MessageID: a.MessageID}, "legacy"))
	for _, e := range []*models.EmailData{a, b, d} {
		checkIdentity(t, c.SetClassificationByRef(e.MessageRef(), e.LocalID))
	}
	checkIdentity(t, c.Close())
	c, err = New(path)
	checkIdentity(t, err)
	defer c.Close()
	tags, err := c.MembershipClassifications("INBOX")
	checkIdentity(t, err)
	if len(tags) != 3 || tags[a.LocalID] != a.LocalID || tags[b.LocalID] != b.LocalID || tags[d.LocalID] != d.LocalID {
		t.Fatal(tags)
	}
}

func TestEmptyDefaultGenerationSurvivesOtherPurge(t *testing.T) {
	c := newTestCache(t)
	e := fixtureMembership(11)
	e.SourceID = "other"
	e.AccountID = "other"
	checkIdentity(t, c.CacheEmail(e))
	view := c.ForMailSync(models.DefaultMailSourceID, models.DefaultAccountID)
	checkIdentity(t, view.SetFolderSyncState("INBOX", 9, 12))
	checkIdentity(t, c.PurgeSourceCache("other"))
	if v, n, err := view.GetFolderSyncState("INBOX"); v != 9 || n != 12 || err != nil {
		t.Fatal(v, n, err)
	}
}
