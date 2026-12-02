// Package web serves the mailotron SPA and a small JSON API for listing
// messages and drafting replies. Local-only: no auth, bound to 127.0.0.1.
package web

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/mxcd/mailotron/internal/config"
	"github.com/mxcd/mailotron/internal/email"
	"github.com/mxcd/mailotron/internal/imapclient"
	"github.com/mxcd/mailotron/internal/llm"
	"github.com/mxcd/mailotron/internal/render"
	"github.com/mxcd/mailotron/internal/store"
	"github.com/mxcd/mailotron/internal/transport"
)

// Mailbox is the subset of imapclient.Client the server needs.
type Mailbox interface {
	ListMessages(folder string, q imapclient.SearchQuery) ([]imapclient.MessageSummary, error)
	ShowMessage(folder string, uid uint32, includeBody bool) (*imapclient.MessageDetail, error)
	Thread(folder string, uid uint32) (*imapclient.ThreadInfo, error)
	AppendMessage(folder string, data []byte, flags []string, internalDate time.Time) (uint32, error)
	Close() error
}

// Server is the mailotron web backend.
type Server struct {
	cfg           *config.Config
	acc           *config.Account
	llm           *llm.Client
	mailboxFactory func() (Mailbox, error)
	static        fs.FS
}

// New builds a Server. mailboxFactory is called per request so each request
// gets a fresh IMAP connection.
func New(cfg *config.Config, acc *config.Account, static fs.FS, mailboxFactory func() (Mailbox, error)) *Server {
	if cfg.LLM == nil {
		cfg.LLM = &config.LLMConfig{}
	}
	return &Server{
		cfg:           cfg,
		acc:           acc,
		llm:           llm.New(cfg.LLM),
		mailboxFactory: mailboxFactory,
		static:        static,
	}
}

// Handler returns the HTTP handler (API + embedded SPA).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/messages", s.handleListMessages)
	mux.HandleFunc("GET /api/messages/{uid}", s.handleShowMessage)
	mux.HandleFunc("POST /api/drafts/reply", s.handleReplyDraft)
	mux.HandleFunc("POST /api/drafts/reply/suggest", s.handleReplySuggest)
	mux.HandleFunc("GET /", s.handleStatic)
	return mux
}

func (s *Server) withMailbox(w http.ResponseWriter, r *http.Request, fn func(mb Mailbox) error) {
	mb, err := s.mailboxFactory()
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	defer mb.Close()
	if err := fn(mb); err != nil {
		writeError(w, http.StatusBadGateway, err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func defaultFolder(q string) string {
	if q == "" {
		return "INBOX"
	}
	return q
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	folder := defaultFolder(r.URL.Query().Get("folder"))
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	s.withMailbox(w, r, func(mb Mailbox) error {
		msgs, err := mb.ListMessages(folder, imapclient.SearchQuery{Limit: limit})
		if err != nil {
			return err
		}
		// Newest first.
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
		return nil
	})
}

func (s *Server) handleShowMessage(w http.ResponseWriter, r *http.Request) {
	uid, err := strconv.ParseUint(r.PathValue("uid"), 10, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad uid"))
		return
	}
	folder := defaultFolder(r.URL.Query().Get("folder"))
	s.withMailbox(w, r, func(mb Mailbox) error {
		msg, err := mb.ShowMessage(folder, uint32(uid), true)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, msg)
		return nil
	})
}

type suggestRequest struct {
	Folder     string `json:"folder"`
	UID        uint32 `json:"uid"`
	Instruction string `json:"instruction"`
}

func (s *Server) handleReplySuggest(w http.ResponseWriter, r *http.Request) {
	var req suggestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.UID == 0 {
		writeError(w, http.StatusBadRequest, errors.New("uid required"))
		return
	}
	folder := defaultFolder(req.Folder)
	s.withMailbox(w, r, func(mb Mailbox) error {
		msg, err := mb.ShowMessage(folder, req.UID, true)
		if err != nil {
			return err
		}
		body := msg.Text
		if body == "" {
			body = msg.HTML
		}
		if len(body) > 6000 {
			body = body[:6000]
		}
		voice := s.llm.VoiceGuide()
		text, err := s.llm.SuggestDraft(r.Context(), voice, msg.Subject, strings.Join(msg.From, ", "), body, req.Instruction)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]string{"suggestion": text})
		return nil
	})
}

type replyRequest struct {
	Folder string `json:"folder"`
	UID    uint32 `json:"uid"`
	Body   string `json:"body"`
	Quote  *bool  `json:"quote"`
}

func (s *Server) handleReplyDraft(w http.ResponseWriter, r *http.Request) {
	var req replyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.UID == 0 {
		writeError(w, http.StatusBadRequest, errors.New("uid required"))
		return
	}
	if strings.TrimSpace(req.Body) == "" {
		writeError(w, http.StatusBadRequest, errors.New("body required"))
		return
	}
	folder := defaultFolder(req.Folder)
	quote := true
	if req.Quote != nil {
		quote = *req.Quote
	}
	s.withMailbox(w, r, func(mb Mailbox) error {
		parent, err := mb.Thread(folder, req.UID)
		if err != nil {
			return err
		}
		detail, err := mb.ShowMessage(folder, req.UID, true)
		if err != nil {
			return err
		}
		subject := parent.ReplySubject()
		in, err := s.composeInput(req.Body, subject)
		if err != nil {
			return err
		}
		out, err := render.Render(in)
		if err != nil {
			return err
		}
		msg := &email.Message{
			From:    s.acc.From,
			To:      []string{strings.Join(detail.From, ", ")},
			Subject: subject,
			HTML:    out.HTML,
			Text:    out.Text,
		}
		if irt, refs := parent.ReplyHeaders(); irt != "" {
			msg.Headers = map[string]string{"In-Reply-To": irt, "References": refs}
		}
		if quote {
			msg.HTML, msg.Text = render.Quote(msg.HTML, msg.Text, render.Parent{
				From: strings.Join(detail.From, ", "),
				Date: detail.When(),
				Text: detail.Text,
				HTML: detail.HTML,
			})
		}
		raw, messageID, err := transport.BuildMIME(msg)
		if err != nil {
			return err
		}
		draftFolder := s.acc.IMAP.DraftsOrDefault()
		uid, err := mb.AppendMessage(draftFolder, raw, []string{`\Draft`, `\Seen`}, time.Now())
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"drafted": true, "folder": draftFolder, "uid": uid, "messageId": messageID})
		return nil
	})
}

// composeInput loads the account's template/signature and assembles render.Input.
func (s *Server) composeInput(body, subject string) (render.Input, error) {
	st, err := store.New()
	if err != nil {
		return render.Input{}, err
	}
	templateName := firstNonEmpty(s.acc.Template, s.cfg.Defaults.Template)
	if templateName == "" {
		return render.Input{}, errors.New("no template configured")
	}
	frame, err := st.ReadTemplate(templateName)
	if err != nil {
		return render.Input{}, err
	}
	sigName := firstNonEmpty(s.acc.Signature, s.cfg.Defaults.Signature)
	var sig string
	if sigName != "" && st.HasSignature(sigName) {
		signature, err := st.ReadSignature(sigName)
		if err != nil {
			return render.Input{}, err
		}
		sig = signature.MJML
	}
	return render.Input{
		Frame:      frame,
		Signature:  sig,
		Body:       body,
		BodyFormat: render.BodyMarkdown,
		Subject:    subject,
		Align:      render.AlignLeft,
	}, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if s.static == nil {
		writeError(w, http.StatusNotFound, errors.New("UI not built: run `bun run build` in ui/"))
		return
	}
	if r.URL.Path == "/" {
		r.URL.Path = "/index.html"
	}
	p := path.Clean("/" + r.URL.Path)
	if p == "/" || p == "/index.html" {
		p = "/index.html"
	}
	data, err := fs.ReadFile(s.static, "dist/"+strings.TrimPrefix(p, "/"))
	if err != nil {
		// SPA fallback: unknown paths serve index.html.
		data, err = fs.ReadFile(s.static, "dist/index.html")
		if err != nil {
			writeError(w, http.StatusNotFound, errors.New("UI not built: run `bun run build` in ui/"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
		return
	}
	ctype := "application/octet-stream"
	switch strings.ToLower(path.Ext(p)) {
	case ".html":
		ctype = "text/html; charset=utf-8"
	case ".js":
		ctype = "text/javascript; charset=utf-8"
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".json":
		ctype = "application/json"
	case ".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico":
		ctype = "image/" + strings.TrimPrefix(path.Ext(p), ".")
	case ".woff", ".woff2":
		ctype = "font/woff2"
	}
	w.Header().Set("Content-Type", ctype)
	w.Write(data)
}

// ListenAndServe binds and serves. Blocks until the server stops.
func (s *Server) ListenAndServe(addr string) error {
	srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

