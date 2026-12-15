package executor

import (
	json "encoding/json/v2"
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
