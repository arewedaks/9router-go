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

// DeepAI Code 0.3.60 forwards the session affinity as X-Session-Affinity and
// seeds prompt_cache_key from it; it also replays reasoning_content on
// assistant history for reasoning models.
func TestDeepAISessionAffinityAndReasoningReplay(t *testing.T) {
	req := &Request{
		SessionID: "ses_abc123",
		Body: []byte(`{"model":"deepseek-v4.1-flash","messages":[` +
			`{"role":"developer","content":"rules"},` +
			`{"role":"assistant","content":"answer","reasoning":"I thought about it"},` +
			`{"role":"assistant","content":"second","reasoning_details":[{"type":"reasoning.text","text":"part one "},{"type":"reasoning.summary","summary":"part two"}]}` +
			`]}`),
		Config: func() *providers.ProviderConfig { c := providers.KnownProviders["deepai"]; return &c }(),
	}
	req.Config.StaticHeaders = map[string]string{}
	applyDeepAISession(req)
	applyDeepAIReasoningReplay(req)

	if got := req.Config.StaticHeaders["X-Session-Affinity"]; got != "ses_abc123" {
		t.Errorf("X-Session-Affinity = %q", got)
	}
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	if got, _ := body["prompt_cache_key"].(string); got != "ses_abc123" {
		t.Errorf("prompt_cache_key = %q, want ses_abc123", got)
	}
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages = %d", len(msgs))
	}
	if role, _ := msgs[0].(map[string]any)["role"].(string); role != "system" {
		t.Errorf("developer role not folded to system: %q", role)
	}
	if got, _ := msgs[1].(map[string]any)["reasoning_content"].(string); got != "I thought about it" {
		t.Errorf("reasoning_content = %q", got)
	}
	if got, _ := msgs[2].(map[string]any)["reasoning_content"].(string); got != "part one part two" {
		t.Errorf("reasoning_details replay = %q", got)
	}
}

func TestDeepAISessionKeepsExistingPromptCacheKey(t *testing.T) {
	req := &Request{
		SessionID: "ses_abc123",
		Body:      []byte(`{"model":"deepseek-v4.1-flash","prompt_cache_key":"client-key","messages":[{"role":"user","content":"hi"}]}`),
		Config:    func() *providers.ProviderConfig { c := providers.KnownProviders["deepai"]; return &c }(),
	}
	req.Config.StaticHeaders = map[string]string{}
	applyDeepAISession(req)
	var body map[string]any
	_ = json.Unmarshal(req.Body, &body)
	if got, _ := body["prompt_cache_key"].(string); got != "client-key" {
		t.Errorf("prompt_cache_key overwritten: %q", got)
	}
}

func TestForwardDeepAISendsSessionAffinity(t *testing.T) {
	var gotAffinity string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/theos") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"check_in":{"nonce":"0123456789abcdef0123456789abcdef","seconds":600}}`)
			return
		}
		gotAffinity = r.Header.Get("X-Session-Affinity")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer srv.Close()

	cfg := providers.KnownProviders["deepai"]
	cfg.BaseURL = srv.URL + "/deepai_code/chat/completions"
	req := &Request{
		Ctx:       context.Background(),
		Client:    srv.Client(),
		Config:    &cfg,
		APIKey:    "k",
		SessionID: "ses_x",
		Body:      []byte(`{"model":"deepseek-v4.1-flash","messages":[{"role":"user","content":"hi"}]}`),
	}
	if err := ForwardDeepAI(httptest.NewRecorder(), req); err != nil {
		t.Fatalf("ForwardDeepAI: %v", err)
	}
	if gotAffinity != "ses_x" {
		t.Errorf("X-Session-Affinity = %q, want ses_x", gotAffinity)
	}
	if got, _ := gotBody["prompt_cache_key"].(string); got != "ses_x" {
		t.Errorf("prompt_cache_key = %q, want ses_x", got)
	}
}
