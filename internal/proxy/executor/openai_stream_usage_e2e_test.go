package executor

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/providers"
)

// TestForwardOpenAIDropsStreamUsageOnAnonymous400 pins the safety net: a strict
// gateway that answers 400 without naming the field would otherwise fail the
// turn, so the executor retries once without the optional extension.
func TestForwardOpenAIDropsStreamUsageOnAnonymous400(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		bodies = append(bodies, m)
		if _, ok := m["stream_options"]; ok {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid request"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := providers.KnownProviders["openai"]
	cfg.BaseURL = srv.URL + "/chat/completions"
	rec := httptest.NewRecorder()
	req := &Request{
		Ctx:      context.Background(),
		Client:   http.DefaultClient,
		Config:   &cfg,
		APIKey:   "k",
		IsStream: true,
		Body:     []byte(`{"model":"gpt-x","messages":[{"role":"user","content":"hi"}],"stream":true}`),
	}
	if err := ForwardOpenAI(rec, req); err != nil {
		t.Fatalf("ForwardOpenAI should retry without the optional field: %v", err)
	}
	if len(bodies) != 2 {
		t.Fatalf("want 2 upstream attempts, got %d", len(bodies))
	}
	if _, ok := bodies[1]["stream_options"]; ok {
		t.Error("retry still carried stream_options")
	}
	if _, ok := bodies[1]["messages"]; !ok {
		t.Error("retry dropped messages")
	}
}

// TestForwardOpenAIAsksForStreamUsage pins the fix end to end: the body the
// upstream actually receives must carry stream_options.include_usage, because
// OpenAI omits usage on a streamed turn otherwise and cached_tokens then logs
// as zero. The fake upstream answers the way OpenAI does once asked: a final
// usage-only chunk, which the client must still receive.
func TestForwardOpenAIAsksForStreamUsage(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":null}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":2,\"prompt_tokens_details\":{\"cached_tokens\":64}}}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := providers.KnownProviders["openai"]
	cfg.BaseURL = srv.URL + "/chat/completions"

	rec := httptest.NewRecorder()
	req := &Request{
		Ctx:      context.Background(),
		Client:   http.DefaultClient,
		Config:   &cfg,
		APIKey:   "k",
		IsStream: true,
		Body:     []byte(`{"model":"gpt-x","messages":[{"role":"user","content":"hi"}],"stream":true}`),
	}
	if err := ForwardOpenAI(rec, req); err != nil {
		t.Fatalf("ForwardOpenAI: %v", err)
	}

	opts, ok := got["stream_options"].(map[string]any)
	if !ok || opts["include_usage"] != true {
		t.Fatalf("upstream did not receive include_usage: %v", got["stream_options"])
	}
	if body := rec.Body.String(); !strings.Contains(body, `"cached_tokens":64`) {
		t.Errorf("client stream lost the usage chunk: %q", body)
	}
}
