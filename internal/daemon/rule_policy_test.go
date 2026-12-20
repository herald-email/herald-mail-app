package daemon

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/backend"
)

func TestDaemonRuleEnableRequiresApproval(t *testing.T) {
	t.Setenv("HERALD_DAEMON_ALLOW_RULE_ENABLE", "")
	s := &Server{backend: backend.NewDemoBackend()}
	r := httptest.NewRequest(http.MethodPost, "/v1/rules", strings.NewReader(`{"Enabled":true,"Actions":[{"type":"delete"}]}`))
	w := httptest.NewRecorder()
	s.handleSaveRule(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("unapproved rule enable returned %d", w.Code)
	}
}

func TestDaemonRuleCreationViaSoftUnsubscribeRequiresApproval(t *testing.T) {
	t.Setenv("HERALD_DAEMON_ALLOW_RULE_ENABLE", "")
	s := newBulkTestServer(t)
	r := httptest.NewRequest(http.MethodPost, "/v1/senders/news@example.test/soft-unsubscribe", strings.NewReader("{}"))
	r.SetPathValue("sender", "news@example.test")
	w := httptest.NewRecorder()
	s.handleSoftUnsubscribeSender(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("unapproved soft-unsubscribe rule returned %d", w.Code)
	}
}
