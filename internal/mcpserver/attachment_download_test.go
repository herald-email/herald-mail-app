package mcpserver

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestPartTransportEscapingAndLimits(t *testing.T) {
	ref := models.MessageRef{MessageID: "msg/123", Folder: "INBOX", UID: 1, UIDValidity: 9}.WithDefaults()
	sel := models.PartSelector{Filename: "invoice #1.pdf"}
	d := testDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mode") == "list" {
			w.(http.Flusher).Flush()
			io.WriteString(w, strings.Repeat(" ", 256<<10))
			json.NewEncoder(w).Encode(models.PartResponse{Ref: ref})
			return
		}
		if r.URL.EscapedPath() != "/v1/emails/msg%2F123/parts" || r.URL.Query().Get("filename") != sel.Filename || r.URL.Query().Has("dest_path") {
			t.Error("wrong scoped request")
		}
		json.NewEncoder(w).Encode(models.PartResponse{Ref: ref, Parts: []models.Attachment{{Filename: sel.Filename, PartPath: "2", Size: 1, Data: []byte{42}}}})
	}))
	parts, err := daemonapi.ReadParts(t.Context(), d.client, d.baseURL, ref, sel, false, false, false)
	if err != nil || len(parts) != 1 || parts[0].Data[0] != 42 {
		t.Fatal(err)
	}
	if _, err := daemonapi.ReadParts(t.Context(), d.client, d.baseURL, ref, sel, true, false, false); err == nil {
		t.Fatal("accepted oversized chunked response")
	}
}
