package ai

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharingConcurrentEmbeddingSettings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"embedding":[1],"data":[{"embedding":[1]}]}`))
	}))
	defer srv.Close()
	for _, client := range []AIClient{New(srv.URL, "test"), NewOpenAICompatClient("synthetic", srv.URL, "test")} {
		start := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			<-start
			for range 500 {
				client.SetEmbeddingModel("updated")
			}
		}()
		close(start)
		_, err := client.Embed("fixture")
		<-done
		if err != nil {
			t.Fatal(err)
		}
	}
}
