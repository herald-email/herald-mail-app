package daemon

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/logger"
)

type failedCleanupWriter struct {
	*httptest.ResponseRecorder
	writes int
}

func (w *failedCleanupWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, errors.New("private transport detail")
}

func TestCleanupResultDelivery(t *testing.T) {
	s, _ := newTestServer(t, nil)
	s.backend = backend.NewDemoBackend()
	req := httptest.NewRequest(http.MethodPost, "/v1/cleanup-rules/run", nil)
	var warnings []string
	logger.SetLogCallback(func(level, message string) {
		if level == "WARN" {
			warnings = append(warnings, message)
		}
	})
	t.Cleanup(func() { logger.SetLogCallback(nil) })

	ok := httptest.NewRecorder()
	s.handleRunCleanupRules(ok, req)
	var result struct{ Total *int }
	if ok.Code != http.StatusOK || json.Unmarshal(ok.Body.Bytes(), &result) != nil || result.Total == nil || *result.Total != 0 || len(warnings) != 0 {
		t.Fatal("expected a successful empty cleanup result")
	}

	failed := &failedCleanupWriter{ResponseRecorder: httptest.NewRecorder()}
	s.handleRunCleanupRules(failed, req)
	if failed.writes != 1 || len(warnings) != 1 || !strings.Contains(warnings[0], "response") || strings.Contains(warnings[0], "private") {
		t.Fatal("expected one failed write and one generic response warning")
	}
}
