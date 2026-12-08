package translator

import (
	"strings"
	"testing"
)

// TestClaudeStreamUsageCarriesCacheRead pins that a cache hit survives the
// OpenAI→Claude translation: the client reads cache_read_input_tokens, and
// emitting only input/output told every client its cache never hit.
func TestClaudeStreamUsageCarriesCacheRead(t *testing.T) {
	key := "cache-test"
	defer ClearStreamState(key)

	// Reasoning-free text delta, then the usage-only terminal chunk OpenAI
	// sends when include_usage is requested.
	_, _ = TranslateOpenAIToClaudeStreamSession(key, []byte(`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`))
	out, err := TranslateOpenAIToClaudeStreamSession(key, []byte(`data: {"id":"c1","model":"m","choices":[],"usage":{"prompt_tokens":120,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":96}}}`))
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	out2, err := TranslateOpenAIToClaudeStreamSession(key, []byte(`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`))
	if err != nil {
		t.Fatalf("translate finish: %v", err)
	}
	all := string(out) + string(out2)
	if !strings.Contains(all, `"cache_read_input_tokens":96`) {
		t.Errorf("message_delta lost the cache read: %s", all)
	}
	if !strings.Contains(all, `"input_tokens":120`) {
		t.Errorf("message_delta lost the prompt count: %s", all)
	}
}
