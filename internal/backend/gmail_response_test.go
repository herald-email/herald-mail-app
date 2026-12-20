package backend

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
)

type gmailResponseBody struct {
	io.Reader
	err    error
	closed bool
}

func (b *gmailResponseBody) Close() error {
	b.closed = true
	return b.err
}

func TestGmailResponseFailuresPreserveStatus(t *testing.T) {
	for _, tc := range []struct {
		name              string
		status            int
		readErr, closeErr error
		wantBody          string
	}{
		{"complete", 400, nil, nil, "test detail"},
		{"oversized", 400, nil, nil, ""},
		{"read failure", 400, io.ErrUnexpectedEOF, nil, ""},
		{"close failure", 400, nil, errors.New("private reason"), ""},
		{"already sent", 200, io.ErrUnexpectedEOF, errors.New("private reason"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &gmailResponseBody{Reader: strings.NewReader("test detail"), err: tc.closeErr}
			if tc.name == "oversized" {
				body.Reader = strings.NewReader(strings.Repeat("x", 1025))
			}
			if tc.readErr != nil {
				body.Reader = io.MultiReader(body.Reader, iotest.ErrReader(tc.readErr))
			}
			calls := 0
			source := &GmailAPIMailSource{client: &http.Client{Transport: responseRoundTrip(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, Body: body}, nil
			})}}
			defer source.Close()
			req, err := http.NewRequest(http.MethodPost, "https://gmail.invalid/send", nil)
			if err != nil {
				t.Fatal(err)
			}
			err = source.doJSON(req, nil)
			if calls != 1 || !body.closed {
				t.Fatal("expected a single request and body cleanup")
			}
			if tc.status == 200 {
				if err != nil {
					t.Fatal("an acknowledged send must not be retried")
				}
				return
			}
			var result gmailAPIHTTPError
			if !errors.As(err, &result) || result.StatusCode != tc.status || result.Body != tc.wantBody {
				t.Fatal("expected the original status and only complete provider details")
			}
		})
	}
}
