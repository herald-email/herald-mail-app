package ai

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func openAIOKResponse(content string) openAIChatResponse {
	return openAIChatResponse{
		Choices: []struct {
			Message struct {
				Content   string           `json:"content"`
				ToolCalls []openAIToolCall `json:"tool_calls"`
			} `json:"message"`
		}{{Message: struct {
			Content   string           `json:"content"`
			ToolCalls []openAIToolCall `json:"tool_calls"`
		}{Content: content}}},
	}
}

func openAIEmbedOKResponse(vec []float32) openAIEmbedResponse {
	return openAIEmbedResponse{
		Data: []struct {
			Embedding []float32 `json:"embedding"`
		}{{Embedding: vec}},
	}
}

func newTestOpenAIClient(srvURL string) *OpenAICompatClient {
	return NewOpenAICompatClient("test-key", srvURL, "gpt-5-mini")
}

func TestOpenAICompatClientChat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("expected Bearer test-key, got %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(openAIOKResponse("Hello from OpenAI"))
	}))
	defer srv.Close()

	c := newTestOpenAIClient(srv.URL)
	reply, err := c.Chat([]ChatMessage{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	if reply != "Hello from OpenAI" {
		t.Errorf("got %q", reply)
	}
}

func TestOpenAICompatClientEmbed(t *testing.T) {
	expected := []float32{0.1, 0.2, 0.3}
	var gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openAIEmbedRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotModel = req.Model
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(openAIEmbedOKResponse(expected))
	}))
	defer srv.Close()

	c := newTestOpenAIClient(srv.URL)
	c.SetEmbeddingModel("text-embedding-3-large")
	vec, err := c.Embed("test text")
	if err != nil {
		t.Fatal(err)
	}
	if gotModel != "text-embedding-3-large" {
		t.Fatalf("embedding model = %q, want text-embedding-3-large", gotModel)
	}
	if len(vec) != len(expected) {
		t.Fatalf("expected %d floats, got %d", len(expected), len(vec))
	}
	for i := range expected {
		if vec[i] != expected[i] {
			t.Errorf("vec[%d] = %v, want %v", i, vec[i], expected[i])
		}
	}
}

func TestOpenAICompatClientClassify(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(openAIOKResponse("txn"))
	}))
	defer srv.Close()

	c := newTestOpenAIClient(srv.URL)
	cat, err := c.Classify("store@shop.com", "Your order has shipped")
	if err != nil {
		t.Fatal(err)
	}
	if cat != CategoryTransactional {
		t.Errorf("expected txn, got %q", cat)
	}
}

func TestOpenAICompatClientHasVisionModel(t *testing.T) {
	c := NewOpenAICompatClient("key", "", "")
	if !c.HasVisionModel() {
		t.Error("OpenAI should always report HasVisionModel=true")
	}
}

func TestOpenAICompatClientDefaultsApplied(t *testing.T) {
	c := NewOpenAICompatClient("", "", "")
	if c.baseURL != "https://api.openai.com/v1" {
		t.Errorf("unexpected baseURL: %q", c.baseURL)
	}
	if c.model != "gpt-5.6-terra" {
		t.Errorf("unexpected model: %q", c.model)
	}
	if c.embeddingModel != "text-embedding-3-small" {
		t.Errorf("unexpected embeddingModel: %q", c.embeddingModel)
	}
}

func TestOpenAICompatClientRequestModel(t *testing.T) {
	for _, tt := range []struct {
		name, model, want string
	}{
		{"default", "", "gpt-5.6-terra"},
		{"explicit legacy model", "gpt-5-mini", "gpt-5-mini"},
		{"compatible provider model", "local-model", "local-model"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" {
					t.Errorf("request path = %q", r.URL.Path)
				}
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read request: %v", err)
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				var req openAIChatRequest
				if err := json.Unmarshal(raw, &req); err != nil {
					t.Errorf("decode request: %v", err)
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if req.Model != tt.want {
					t.Errorf("request model = %q, want %q", req.Model, tt.want)
				}
				var payload map[string]any
				if err := json.Unmarshal(raw, &payload); err != nil || payload["store"] != false {
					t.Errorf("chat request store = %#v, want false", payload["store"])
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(openAIOKResponse("txn"))
			}))
			defer srv.Close()

			client := NewOpenAICompatClient("test-key", srv.URL+"/v1/", tt.model)
			if _, err := client.Chat([]ChatMessage{{Role: "user", Content: "hi"}}); err != nil {
				t.Fatal(err)
			}
			if _, err := client.Classify("store@example.com", "Order shipped"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
