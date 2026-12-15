package executor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/providers"
)

// The Claude lane (/v1/messages) translates the request to OpenAI before the
// executor sees it and sets TranslateResp so the answer goes back in Claude
// shape. Perch used to write its own OpenAI JSON/SSE regardless, so a Claude
// Code-style client got the wrong envelope.
func TestPerchForwardTranslatesForClaudeLane(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"text":"hi","model":"deepseek-v4.1-flash-1214","finishReason":"stop","usage":{"inputTokens":3,"outputTokens":1}}`)
	}))
	defer srv.Close()

	cfg := providers.KnownProviders["perch"]
	cfg.BaseURL = srv.URL

	rec := httptest.NewRecorder()
	req := &Request{
		Ctx:           context.Background(),
		Client:        srv.Client(),
		Config:        &cfg,
		APIKey:        "tok",
		Body:          []byte(`{"model":"deepseek-flash-starter","messages":[{"role":"user","content":"hi"}]}`),
		TranslateResp: true,
	}
	if err := ForwardPerch(rec, req); err != nil {
		t.Fatalf("ForwardPerch: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"type":"message"`) || !strings.Contains(body, `"text":"hi"`) {
		t.Errorf("Claude lane did not get a Claude message: %s", body)
	}
}

func TestPerchStreamTranslatesForClaudeLane(t *testing.T) {
	const upstream = "data: {\"type\":\"answer_delta\",\"text\":\"hi\"}\n\n" +
		"data: {\"type\":\"done\",\"ok\":true,\"finishReason\":\"stop\",\"usage\":{\"inputTokens\":3,\"outputTokens\":1}}\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, upstream)
	}))
	defer srv.Close()

	cfg := providers.KnownProviders["perch"]
	cfg.BaseURL = srv.URL

	rec := httptest.NewRecorder()
	req := &Request{
		Ctx:           context.Background(),
		Client:        srv.Client(),
		Config:        &cfg,
		APIKey:        "tok",
		Body:          []byte(`{"model":"deepseek-flash-starter","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
		IsStream:      true,
		TranslateResp: true,
	}
	if err := ForwardPerch(rec, req); err != nil {
		t.Fatalf("ForwardPerch: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "message_start") || !strings.Contains(body, `"text":"hi"`) {
		t.Errorf("Claude lane did not get Claude stream events: %s", body)
	}
}
