package backend

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/models"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestGmailDraftUpdateKeepsProviderIdentity(t *testing.T) {
	var methods []string
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/drafts" {
			json.NewEncoder(w).Encode(map[string]any{"drafts": []any{map[string]any{"id": "stable-draft", "message": map[string]string{"id": "updated-message"}}}})
			return
		}
		var payload struct {
			Message struct {
				Raw string `json:"raw"`
			} `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(payload.Message.Raw)
		bodies = append(bodies, string(raw))
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPut || r.URL.Path != "/gmail/v1/users/me/drafts/stable-draft" {
			http.Error(w, "unexpected request", 400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": "stable-draft", "message": map[string]string{"id": "updated-message"}})
	}))
	defer server.Close()
	c, err := cache.New(filepath.Join(t.TempDir(), "draft.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	source := newTestGmailAPIMailSource(t, server.URL, c)
	source.rememberDraft(42, "stable-draft")
	updater, ok := any(source).(interface {
		UpdateDraft(context.Context, uint32, string, []byte) (uint32, string, error)
	})
	if !ok {
		t.Fatal("Gmail draft source cannot update an existing provider draft")
	}
	uid, folder, err := updater.UpdateDraft(context.Background(), 42, "DRAFT", []byte("Subject: v2\r\n\r\nnew body"))
	if err != nil {
		t.Fatal(err)
	}
	if uid == 0 || folder != "DRAFT" {
		t.Fatalf("updated identity=%d/%s", uid, folder)
	}
	if id, err := source.draftIDForUID(context.Background(), uid, folder); err != nil || id != "stable-draft" {
		t.Fatalf("draft identity lost: %s %v", id, err)
	}
	if len(methods) != 1 || len(bodies) != 1 || bodies[0] != "Subject: v2\r\n\r\nnew body" {
		t.Fatalf("calls=%v bodies=%v", methods, bodies)
	}
	// A refreshed cache must let a fresh source resume the same provider draft.
	email, err := source.emailDataFromMessage("DRAFT", gmailAPIMessage{ID: "updated-message", LabelIDs: []string{"DRAFT"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CacheEmail(email); err != nil {
		t.Fatal(err)
	}
	restarted := newTestGmailAPIMailSource(t, server.URL, c)
	if _, _, err := restarted.UpdateDraft(context.Background(), uid, folder, []byte("Subject: v3\r\n\r\nlatest body")); err != nil {
		t.Fatal(err)
	}
	if len(methods) != 3 || methods[1] != "GET /gmail/v1/users/me/drafts" || methods[2] != "PUT /gmail/v1/users/me/drafts/stable-draft" || bodies[1] != "Subject: v3\r\n\r\nlatest body" {
		t.Fatalf("restart calls=%v bodies=%v", methods, bodies)
	}

}

type recordingDraftUpdater struct {
	*DemoBackend
	source models.SourceID
	calls  int
}

func (b *recordingDraftUpdater) UpdateRawDraftForAccount(source models.SourceID, uid uint32, folder string, raw []byte) (uint32, string, error) {
	b.source = source
	b.calls++
	return uid, folder, nil
}
func TestMultiBackendDraftUpdateRoutesExplicitAccount(t *testing.T) {
	work := &recordingDraftUpdater{DemoBackend: NewDemoBackend()}
	personal := &recordingDraftUpdater{DemoBackend: NewDemoBackend()}
	b, err := NewMultiBackend([]AccountBackend{
		{Info: AccountInfo{SourceID: "work", AccountID: "work"}, Backend: work},
		{Info: AccountInfo{SourceID: "personal", AccountID: "personal"}, Backend: personal},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = b.UpdateRawDraftForAccount("personal", 42, "DRAFT", []byte("raw")); err != nil {
		t.Fatal(err)
	}
	if work.calls != 0 || personal.calls != 1 || personal.source != "personal" {
		t.Fatalf("wrong account: work=%d personal=%d/%s", work.calls, personal.calls, personal.source)
	}
	if _, _, err = b.UpdateRawDraftForAccount("missing", 42, "DRAFT", nil); err == nil {
		t.Fatal("unknown source silently routed")
	}
	if work.calls != 0 || personal.calls != 1 {
		t.Fatal("unknown account mutated draft")
	}
}
