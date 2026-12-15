package executor

import (
	"context"
	json "encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/providers"
)

// Perch's hosted-model gate refuses callers that do not look like its own
// client. The official CLI (perchai-cli 2.4.150) sends a versioned User-Agent,
// x-perch-locale, x-perch-call-delta, and a ticketClient marker in the ticket
// body; this pins all four so a refactor cannot quietly drop the fingerprint.
func TestPerchForwardSendsOfficialClientFingerprint(t *testing.T) {
	var (
		ticketBody   map[string]any
		ticketUA     string
		ticketLocale string
		callUA       string
		callLocale   string
		callDelta    string
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/perch-terminal/turn-ticket", func(w http.ResponseWriter, r *http.Request) {
		ticketUA = r.Header.Get("User-Agent")
		ticketLocale = r.Header.Get("x-perch-locale")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &ticketBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"ticket":"TICKET-1","runId":"tkt-cli-42-deadbeef","surface":"cli"}`))
	})
	mux.HandleFunc("/api/perch-terminal/model-call", func(w http.ResponseWriter, r *http.Request) {
		callUA = r.Header.Get("User-Agent")
		callLocale = r.Header.Get("x-perch-locale")
		callDelta = r.Header.Get("x-perch-call-delta")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"text":"hi","finishReason":"stop"}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := providers.KnownProviders["perch"]
	cfg.BaseURL = srv.URL + "/api/perch-terminal/model-call"

	rec := httptest.NewRecorder()
	req := &Request{
		Ctx:    context.Background(),
		Client: srv.Client(),
		Config: &cfg,
		APIKey: "tok",
		Body:   []byte(`{"model":"deepseek-flash-starter","messages":[{"role":"user","content":"hi"}]}`),
	}
	if err := ForwardPerch(rec, req); err != nil {
		t.Fatalf("ForwardPerch: %v", err)
	}

	if got, _ := ticketBody["ticketClient"].(float64); got != 2 {
		t.Errorf("ticket body ticketClient = %v, want 2", ticketBody["ticketClient"])
	}
	if ticketBody["surface"] != "cli" {
		t.Errorf("ticket body surface = %v, want cli", ticketBody["surface"])
	}
	if ticketUA != providers.PerchUserAgent || strings.HasSuffix(ticketUA, "/unknown") {
		t.Errorf("ticket User-Agent = %q, want %q", ticketUA, providers.PerchUserAgent)
	}
	if callUA != providers.PerchUserAgent {
		t.Errorf("model-call User-Agent = %q, want %q", callUA, providers.PerchUserAgent)
	}
	if ticketLocale != "en" {
		t.Errorf("ticket x-perch-locale = %q, want en", ticketLocale)
	}
	if callLocale != "en" {
		t.Errorf("model-call x-perch-locale = %q, want en", callLocale)
	}
	if callDelta != "1" {
		t.Errorf("model-call x-perch-call-delta = %q, want 1", callDelta)
	}
}
