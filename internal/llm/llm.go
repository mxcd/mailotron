// Package llm drafts short replies via Ollama's /api/chat, briefed with the
// user's voice guide. Mail text is sent to the configured URL, so it should be
// a local or self-hosted server.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mxcd/mailotron/internal/config"
)

const defaultURL = "http://localhost:11434"

// Client calls Ollama's /api/chat.
type Client struct {
	cfg    *config.LLMConfig
	client *http.Client
}

// New applies defaults to cfg.
func New(cfg *config.LLMConfig) *Client {
	if cfg == nil {
		cfg = &config.LLMConfig{}
	}
	if cfg.URL == "" {
		cfg.URL = defaultURL
	}
	if cfg.VoiceGuide == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cfg.VoiceGuide = filepath.Join(home, ".claude", "mapa-voice", "voice-guide.md")
		}
	}
	return &Client{cfg: cfg, client: &http.Client{Timeout: 5 * time.Minute}}
}

type chatRequest struct {
	Model  string      `json:"model"`
	Stream bool        `json:"stream"`
	Think  bool        `json:"think"`
	Messages []message `json:"messages"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	Error string `json:"error"`
}

// SuggestDraft drafts a reply to the given message. voice is the voice guide
// markdown; instruction is an optional extra hint (e.g. "be brief").
func (c *Client) SuggestDraft(ctx context.Context, voice, subject, from, body, instruction string) (string, error) {
	if c.cfg.Model == "" {
		return "", fmt.Errorf("llm.model is required (set it in ~/.mailotron/config.yml)")
	}
	sys := "You draft short email replies in the user's voice. " +
		"Reply with ONLY the reply body (plain text, markdown-ish), no subject line, no preamble, no signature. " +
		"Match the voice guide exactly: language, tone, length, punctuation. " +
		"Do not invent facts, dates or commitments.\n\n" + voice
	user := fmt.Sprintf("Subject: %s\nFrom: %s\n\n%s", subject, from, body)
	if instruction != "" {
		user += "\n\nInstruction: " + instruction
	}
	reqBody, _ := json.Marshal(chatRequest{
		Model:  c.cfg.Model,
		Stream: false,
		Think:  false,
		Messages: []message{
			{Role: "system", Content: sys},
			{Role: "user", Content: user},
		},
	})
	resp, err := c.client.Post(strings.TrimSuffix(c.cfg.URL, "/")+"/api/chat", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return "", fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama: %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("ollama: bad response: %w", err)
	}
	if out.Error != "" {
		return "", fmt.Errorf("ollama: %s", out.Error)
	}
	text := strings.TrimSpace(out.Message.Content)
	if text == "" {
		return "", fmt.Errorf("ollama: empty reply")
	}
	return text, nil
}

// VoiceGuide reads the configured voice guide file (empty string if missing).
func (c *Client) VoiceGuide() string {
	if c.cfg.VoiceGuide == "" {
		return ""
	}
	b, err := os.ReadFile(c.cfg.VoiceGuide)
	if err != nil {
		return ""
	}
	return string(b)
}
