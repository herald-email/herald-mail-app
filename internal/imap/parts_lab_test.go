package imap

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func partMail(parts ...string) []byte {
	var b bytes.Buffer
	b.WriteString("From: a@herald.test\r\nTo: b@herald.test\r\nMessage-ID: <collision@herald.test>\r\nSubject: test\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=parts\r\n\r\n")
	for _, s := range parts {
		fmt.Fprintf(&b, "--parts\r\nContent-Type: text/plain; name=same.txt\r\nContent-Disposition: attachment; filename=same.txt\r\nContent-Transfer-Encoding: 7bit\r\n\r\n%s\r\n", s)
	}
	b.WriteString("--parts--\r\n")
	return b.Bytes()
}

func TestBoundedPartsMailLab(t *testing.T) {
	lab := testmail.Start(t)
	a := lab.Account(testmail.DefaultAliceAddress)
	for _, folder := range []string{"INBOX", "Archive"} {
		a.AppendEML(folder, partMail("unrelated", folder))
	}
	db, err := cache.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := a.Config("")
	c := New(cfg, "", db, make(chan models.ProgressInfo, 100))
	defer c.Close()
	if err = c.Connect(); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"INBOX", "Archive"} {
		if err = c.ProcessEmailsIncremental(folder); err != nil {
			t.Fatal(err)
		}
		e, err := db.ResolveUniqueRef(models.MessageRef{Folder: folder, MessageID: "<collision@herald.test>"})
		if err != nil {
			t.Fatal(err)
		}
		ref := e.MessageRef()
		original, flags := a.SourceSnapshot(folder, e.UID)
		for _, policy := range []string{config.CacheStoragePolicyLightweight, config.CacheStoragePolicyNoAttachments, config.CacheStoragePolicyPreserveAll} {
			cfg.Cache.StoragePolicy = policy
			trace := a.TraceFetch()
			parts, err := c.ReadParts(t.Context(), ref, []models.PartSelector{{ID: "2"}})
			items := trace()
			if err != nil || len(parts) != 1 || string(parts[0].Data) != folder {
				t.Fatal("wrong part", err, items)
			}
			if !slices.Contains(items, "BODY.PEEK[2]") {
				t.Fatal("missing scoped fetch", items)
			}
			for _, item := range items {
				if item != "UID" && item != "BODYSTRUCTURE" && item != "BODY.PEEK[2]" {
					t.Fatal("unexpected item", item)
				}
			}
			if b, err := db.GetPreviewBodyByRef(ref); err != nil || b != nil || cfg.Cache.StoragePolicy != policy {
				t.Fatal("cache changed")
			}
			if body, after := a.SourceSnapshot(folder, e.UID); len(original) == 0 || !bytes.Equal(body, original) || !slices.Equal(after, flags) {
				t.Fatal("message changed")
			}
		}
		ref.UIDValidity++
		if out, err := c.ReadParts(t.Context(), ref, []models.PartSelector{{ID: "1"}}); err == nil || len(out) != 0 {
			t.Fatal("stale UID accepted")
		}
	}
}

func TestAggregatePartsMailLab(t *testing.T) {
	if testing.Short() {
		t.Skip("large synthetic message")
	}
	lab := testmail.Start(t)
	a := lab.Account(testmail.DefaultAliceAddress)
	chunk := strings.Repeat("x", 7<<20)
	a.AppendEML("INBOX", partMail(chunk, chunk, chunk))
	db, err := cache.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(a.Config(""), "", db, make(chan models.ProgressInfo, 100))
	defer c.Close()
	if err = c.Connect(); err != nil {
		t.Fatal(err)
	}
	if err = c.ProcessEmailsIncremental("INBOX"); err != nil {
		t.Fatal(err)
	}
	e, err := db.ResolveUniqueRef(models.MessageRef{MessageID: "<collision@herald.test>"})
	if err != nil {
		t.Fatal(err)
	}
	trace := a.TraceFetch()
	out, err := c.ReadParts(t.Context(), e.MessageRef(), []models.PartSelector{{ID: "1"}, {ID: "2"}, {ID: "3"}})
	items := trace()
	if err == nil || out != nil || !slices.Contains(items, "BODY.PEEK[3]") {
		t.Fatal("expected aggregate refusal", items)
	}
}
