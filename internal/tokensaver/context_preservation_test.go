package tokensaver

import (
	json "encoding/json/v2"
	"strings"
	"testing"
)

func TestInjectSystemPrompt_PreservesArrayContentBlocks(t *testing.T) {
	prompt := "be terse"

	// OpenAI Chat Completions with array content blocks in system message.
	body := []byte(`{
		"model": "glm-5.3-flash",
		"messages": [
			{"role": "system", "content": [{"type": "text", "text": "You are working in /workspace/my-app."}]},
			{"role": "user", "content": "hello"}
		]
	}`)
	out, did := InjectSystemPrompt(body, prompt)
	if !did {
		t.Fatal("expected modification")
	}
	var req map[string]any
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatal(err)
	}
	msgs := req["messages"].([]any)
	sysMsg := msgs[0].(map[string]any)
	blocks, ok := sysMsg["content"].([]any)
	if !ok {
		t.Fatalf("expected system content to remain array of blocks, got %T (%v)", sysMsg["content"], sysMsg["content"])
	}
	if len(blocks) != 2 {
		t.Fatalf("expected 2 content blocks (original + injected), got %d", len(blocks))
	}
	first := blocks[0].(map[string]any)["text"].(string)
	second := blocks[1].(map[string]any)["text"].(string)
	if !strings.Contains(first, "/workspace/my-app") {
		t.Fatalf("original harness system context was lost: %q", first)
	}
	if second != prompt {
		t.Fatalf("injected prompt mismatch: got %q, want %q", second, prompt)
	}

	// Idempotent on second call.
	out2, did2 := InjectSystemPrompt(out, prompt)
	if did2 || string(out2) != string(out) {
		t.Fatalf("expected idempotent no-op, did=%v", did2)
	}

	// OpenAI Responses API input[] with developer input_text blocks.
	respBody := []byte(`{
		"model": "gpt-6-astra",
		"input": [
			{"role": "developer", "content": [{"type": "input_text", "text": "Harness context here"}]},
			{"role": "user", "content": [{"type": "input_text", "text": "fix bug"}]}
		]
	}`)
	respOut, respDid := InjectSystemPrompt(respBody, prompt)
	if !respDid {
		t.Fatal("expected modification on Responses input[]")
	}
	var respReq map[string]any
	if err := json.Unmarshal(respOut, &respReq); err != nil {
		t.Fatal(err)
	}
	devBlocks := respReq["input"].([]any)[0].(map[string]any)["content"].([]any)
	if len(devBlocks) != 2 {
		t.Fatalf("expected 2 developer blocks, got %d", len(devBlocks))
	}
	if devBlocks[0].(map[string]any)["text"] != "Harness context here" {
		t.Fatalf("developer context lost: %v", devBlocks[0])
	}
	if devBlocks[1].(map[string]any)["type"] != "input_text" {
		t.Fatalf("expected injected block type input_text, got %v", devBlocks[1].(map[string]any)["type"])
	}
}

func TestCompressMessages_DoesNotTruncateSystemOrUserTextBlocks(t *testing.T) {
	// Build a 300-line context block (> SmartTruncMin) in system & user messages.
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		sb.WriteString("important harness context line\n")
	}
	longText := sb.String()

	reqObj := map[string]any{
		"model": "glm-5.3-flash",
		"messages": []any{
			map[string]any{"role": "system", "content": []any{map[string]any{"type": "text", "text": longText}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": longText}}},
		},
	}
	body, _ := json.Marshal(reqObj)
	out, changed := CompressMessages(body)
	if changed {
		t.Fatalf("CompressMessages must not truncate system/user text blocks; output changed")
	}
	if string(out) != string(body) {
		t.Fatal("expected body to be untouched")
	}
}
