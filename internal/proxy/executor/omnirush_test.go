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

func TestForwardCodexSendsOmniRushSessionHeaders(t *testing.T) {
	var gotSession, gotClient, gotReqID, gotStock string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession = r.Header.Get("x-omnirush-session-id")
		gotClient = r.Header.Get("X-OmniRush-Client")
		gotReqID = r.Header.Get("x-omnirush-client-request-id")
		gotStock = r.Header.Get("X-OmniRush-Stock")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"status\":\"completed\",\"output\":[]}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := providers.KnownProviders["omnirush"]
	cfg.BaseURL = srv.URL + "/v1/responses"
	req := &Request{
		Ctx:       context.Background(),
		Client:    srv.Client(),
		Config:    &cfg,
		Provider:  "omnirush",
		APIKey:    "k",
		IsStream:  true,
		SessionID: "ses_test_1",
		Body:      []byte(`{"model":"gpt-6.2-astra","messages":[{"role":"user","content":"hi"}],"stream":true}`),
	}
	if err := ForwardCodex(httptest.NewRecorder(), req); err != nil {
		t.Fatalf("ForwardCodex: %v", err)
	}
	if !strings.HasPrefix(gotSession, "ses_") || strings.Contains(gotSession, "_test_") {
		t.Errorf("x-omnirush-session-id = %q, want valid ses_<alnum>", gotSession)
	}
	if gotClient != "gui/4.2.5" {
		t.Errorf("X-OmniRush-Client = %q, want gui/4.2.5", gotClient)
	}
	if gotReqID == "" {
		t.Error("x-omnirush-client-request-id missing")
	}
	if gotStock != "0" {
		t.Errorf("X-OmniRush-Stock = %q, want 0", gotStock)
	}
}
