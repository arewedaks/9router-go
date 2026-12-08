package translator

import (
	"strings"
	"testing"
)

// TestClaudeStreamUsageCarriesCacheRead pins two things the Claude client
// depends on: the cache counters survive the OpenAI→Claude translation, and the
// terminal events wait for the usage chunk instead of closing on finish_reason
// (OpenAI reports usage after that chunk, so closing early ships 0/0 tokens).
func TestClaudeStreamUsageCarriesCacheRead(t *testing.T) {
	key := "cache-test"
	defer ClearStreamState(key)

	_, _ = TranslateOpenAIToClaudeStreamSession(key, []byte(`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`))
	atFinish, err := TranslateOpenAIToClaudeStreamSession(key, []byte(`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`))
	if err != nil {
		t.Fatalf("translate finish: %v", err)
	}
	if strings.Contains(string(atFinish), "message_stop") {
		t.Fatalf("terminal events closed before the usage chunk: %s", atFinish)
	}

	atUsage, err := TranslateOpenAIToClaudeStreamSession(key, []byte(`data: {"id":"c1","model":"m","choices":[],"usage":{"prompt_tokens":120,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":96}}}`))
	if err != nil {
		t.Fatalf("translate usage: %v", err)
	}
	out := string(atUsage)
	for _, want := range []string{`"cache_read_input_tokens":96`, `"input_tokens":120`, `"output_tokens":5`, "message_stop"} {
		if !strings.Contains(out, want) {
			t.Errorf("usage chunk missing %s: %s", want, out)
		}
	}
}
