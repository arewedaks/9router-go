package executor

import (
	"encoding/json/v2"
	"testing"
)

func TestInjectStreamUsageAddsIncludeUsage(t *testing.T) {
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"stream":true}`)
	out, injected := injectStreamUsage(body, false)
	if !injected {
		t.Fatal("expected injection on a streaming chat body")
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	opts, ok := m["stream_options"].(map[string]any)
	if !ok || opts["include_usage"] != true {
		t.Fatalf("stream_options not set: %v", m["stream_options"])
	}
	if _, ok := m["messages"]; !ok {
		t.Error("messages were dropped")
	}
}

func TestInjectStreamUsageLeavesCallerChoice(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		claude bool
	}{
		"non-stream":       {body: `{"model":"m","messages":[],"stream":false}`},
		"no stream field":  {body: `{"model":"m","messages":[]}`},
		"caller opted in":  {body: `{"model":"m","messages":[],"stream":true,"stream_options":{"include_usage":true}}`},
		"caller opted out": {body: `{"model":"m","messages":[],"stream":true,"stream_options":{"include_usage":false}}`},
		"claude upstream":  {body: `{"model":"m","messages":[],"stream":true}`, claude: true},
		"not chat":         {body: `{"model":"m","input":"hi","stream":true}`},
	} {
		if _, injected := injectStreamUsage([]byte(tc.body), tc.claude); injected {
			t.Errorf("%s: should not inject", name)
		}
	}
}

func TestInjectStreamUsageIgnoresMalformed(t *testing.T) {
	if _, injected := injectStreamUsage([]byte(`not json`), false); injected {
		t.Fatal("malformed body must pass through")
	}
	if _, injected := injectStreamUsage(nil, false); injected {
		t.Fatal("empty body must pass through")
	}
}
