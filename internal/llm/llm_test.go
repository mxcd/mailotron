package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mxcd/mailotron/internal/config"
)

func TestSuggestDraft(t *testing.T) {
	var gotReq map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]string{"role": "assistant", "content": "Thanks, got it."},
		})
	}))
	defer srv.Close()

	c := New(&config.LLMConfig{URL: srv.URL, Model: "test-model"})
	out, err := c.SuggestDraft(context.Background(), "voice guide text", "Subject", "Jane <jane@example.com>", "Body text", "")
	if err != nil {
		t.Fatalf("SuggestDraft: %v", err)
	}
	if out != "Thanks, got it." {
		t.Errorf("got %q", out)
	}
	msgs := gotReq["messages"].([]any)
	sys := msgs[0].(map[string]any)["content"].(string)
	if !strings.Contains(sys, "voice guide text") {
		t.Errorf("system prompt missing voice guide: %q", sys)
	}
	user := msgs[1].(map[string]any)["content"].(string)
	if !strings.Contains(user, "Subject: Subject") || !strings.Contains(user, "Body text") {
		t.Errorf("user prompt missing message: %q", user)
	}
}

func TestSuggestDraftError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()
	c := New(&config.LLMConfig{URL: srv.URL, Model: "test-model"})
	if _, err := c.SuggestDraft(context.Background(), "", "s", "f", "b", ""); err == nil {
		t.Error("want error")
	}
}

func TestSuggestDraftMissingModel(t *testing.T) {
	c := New(&config.LLMConfig{})
	if _, err := c.SuggestDraft(context.Background(), "", "s", "f", "b", ""); err == nil {
		t.Error("want error")
	}
}
