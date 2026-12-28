package daemonapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func ReadParts(ctx context.Context, transport *http.Client, baseURL string, ref models.MessageRef, sel models.PartSelector, list, multi, source bool) ([]models.Attachment, error) {
	q := url.Values{"source_id": {string(ref.SourceID)}, "account_id": {string(ref.AccountID)}, "folder": {ref.Folder}, "local_id": {ref.LocalID}, "uid": {fmt.Sprint(ref.UID)}, "uid_validity": {fmt.Sprint(ref.UIDValidity)}, "mode": {"list"}}
	limit := 256 << 10
	if !list {
		q.Set("mode", "read")
		q.Set("part_id", sel.ID)
		q.Set("filename", sel.Filename)
		limit = 14 << 20
	}
	path := "/v1/emails/" + url.PathEscape(ref.MessageID) + "/parts?" + q.Encode()
	if multi {
		if source {
			q.Set("cache", "source")
		}
		path = "/v1/mcp-read/" + url.PathEscape(ref.MessageID) + "/parts?" + q.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return nil, models.ErrPartUnavailable
	}
	client := *transport
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(request)
	if err != nil {
		return nil, models.ErrPartUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > int64(limit) {
		return nil, models.ErrPartUnavailable
	}
	b, err := models.ReadBounded(res.Body, limit)
	var reply models.PartResponse
	if err != nil || !utf8.Valid(b) || json.Unmarshal(b, &reply) != nil || reply.Ref != ref {
		return nil, models.ErrPartUnavailable
	}
	if !list && (len(reply.Parts) != 1 || !sel.Matches(reply.Parts[0])) {
		return nil, models.ErrPartUnavailable
	}
	for _, a := range reply.Parts {
		if a.PartPath == "" || len(a.Filename) > 1024 || len(a.MIMEType) > 256 || len(a.PartPath) > 128 || a.Size < 0 || list && len(a.Data) > 0 || !list && (len(a.Data) != a.Size || a.Size > models.PartLimit(a.MIMEType)) {
			return nil, models.ErrPartUnavailable
		}
	}
	return reply.Parts, nil
}
