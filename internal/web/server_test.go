package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mxcd/mailotron/internal/config"
	"github.com/mxcd/mailotron/internal/imapclient"
)

type fakeMailbox struct {
	msgs []imapclient.MessageSummary
	detail *imapclient.MessageDetail
	thread *imapclient.ThreadInfo
	appended [][]byte
}

func (f *fakeMailbox) ListMessages(folder string, q imapclient.SearchQuery) ([]imapclient.MessageSummary, error) {
	return f.msgs, nil
}
func (f *fakeMailbox) ShowMessage(folder string, uid uint32, includeBody bool) (*imapclient.MessageDetail, error) {
	if f.detail == nil {
		return nil, errors.New("not found")
	}
	return f.detail, nil
}
func (f *fakeMailbox) Thread(folder string, uid uint32) (*imapclient.ThreadInfo, error) {
	if f.thread == nil {
		return nil, errors.New("not found")
	}
	return f.thread, nil
}
func (f *fakeMailbox) AppendMessage(folder string, data []byte, flags []string, internalDate time.Time) (uint32, error) {
	f.appended = append(f.appended, data)
	return 1, nil
}
func (f *fakeMailbox) Close() error { return nil }

func testServer(t *testing.T, mb Mailbox) *Server {
	t.Helper()
	cfg := &config.Config{
		Defaults: config.Defaults{Account: "test"},
		Accounts: map[string]*config.Account{
			"test": {From: "max@example.com", IMAP: &config.IMAP{Host: "h", Port: 993, TLS: "tls", Username: "u", Password: "p"}},
		},
	}
	acc, err := cfg.Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, acc, nil, func() (Mailbox, error) { return mb, nil })
}

func TestListMessages(t *testing.T) {
	mb := &fakeMailbox{msgs: []imapclient.MessageSummary{
		{UID: 1, Subject: "a", Folder: "INBOX"},
		{UID: 2, Subject: "b", Folder: "INBOX"},
	}}
	s := testServer(t, mb)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/messages?limit=10", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Messages []imapclient.MessageSummary `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Messages) != 2 {
		t.Fatalf("got %d messages", len(out.Messages))
	}
	// Newest first: UID 2 before UID 1.
	if out.Messages[0].UID != 2 {
		t.Errorf("order wrong: %+v", out.Messages)
	}
}

func TestShowMessageBadUID(t *testing.T) {
	s := testServer(t, &fakeMailbox{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/messages/notanumber", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status %d", rec.Code)
	}
}

func TestSuggestMissingUID(t *testing.T) {
	s := testServer(t, &fakeMailbox{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/drafts/reply/suggest", strings.NewReader(`{}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status %d", rec.Code)
	}
}

func TestStaticFallback(t *testing.T) {
	s := testServer(t, &fakeMailbox{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/some/deep/link", nil)
	s.Handler().ServeHTTP(rec, req)
	// No static FS -> 404 with helpful error.
	if rec.Code != http.StatusNotFound {
		t.Errorf("status %d", rec.Code)
	}
}
