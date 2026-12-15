package executor

import (
	"context"
	json "encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"9router/proxy/internal/providers"
)

// TestPerchDeltaProtocol drives two turns of one conversation and asserts the
// second call is a held-message delta: same cached ticket/runId, no full
// messages array, and messagesDelta carrying only the new tail.
func TestPerchDeltaProtocol(t *testing.T) {
	var (
		mu          sync.Mutex
		ticketMints int
		calls       []map[string]any
		held        []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/perch-terminal/turn-ticket", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ticketMints++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"ticket":"T1","runId":"run-1","expiresAt":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}`)
	})
	mux.HandleFunc("/api/perch-terminal/model-call", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		calls = append(calls, body)
		mu.Unlock()

		// Reconstruct the message list the server holds: whole body or delta
		// spliced onto the previous held list.
		msgs := perchMessagesFromBody(body, held)
		digests := perchMessageDigests(msgs)
		mu.Lock()
		held = digests
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-perch-call-delta", "1")
		w.Header().Set(perchHeldLengthHeader, strconv.Itoa(len(digests)))
		w.Header().Set(perchHeldDigestHeader, perchPrefixDigest(digests, len(digests)))
		_, _ = io.WriteString(w, `{"ok":true,"text":"ok","finishReason":"stop"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := providers.KnownProviders["perch"]
	cfg.BaseURL = srv.URL + "/api/perch-terminal/model-call"

	first := `{"model":"deepseek-flash-starter","messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"}]}`
	second := `{"model":"deepseek-flash-starter","messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"},{"role":"assistant","content":"ok"},{"role":"user","content":"next"}]}`

	for i, body := range []string{first, second} {
		req := &Request{
			Ctx:       context.Background(),
			Client:    srv.Client(),
			Config:    &cfg,
			APIKey:    "tok",
			Body:      []byte(body),
			SessionID: "conv-1",
		}
		if err := ForwardPerch(httptest.NewRecorder(), req); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}

	if ticketMints != 1 {
		t.Errorf("ticket mints = %d, want 1 (cached per conversation)", ticketMints)
	}
	if len(calls) != 2 {
		t.Fatalf("model calls = %d, want 2", len(calls))
	}
	if _, has := calls[0]["messagesDelta"]; has {
		t.Error("first call must be a whole body")
	}
	delta, ok := calls[1]["messagesDelta"].(map[string]any)
	if !ok {
		t.Fatalf("second call is not a delta: %v", calls[1])
	}
	if got, _ := delta["baseLength"].(float64); got != 2 {
		t.Errorf("baseLength = %v, want 2", delta["baseLength"])
	}
	if got, _ := delta["baseDigest"].(string); len(got) != 64 {
		t.Errorf("baseDigest = %q, want a 64-char hex digest", got)
	}
	if newMsgs, _ := delta["newMessages"].([]any); len(newMsgs) != 2 {
		t.Errorf("newMessages = %d, want 2", len(newMsgs))
	}
	if reqMap, _ := calls[1]["request"].(map[string]any); reqMap["messages"] != nil {
		t.Error("delta request must omit the full messages array")
	}
}

// A 409 on a delta means the server lost the base: resend the whole body once.
func TestPerchDeltaRefusedResendsWhole(t *testing.T) {
	var (
		mu    sync.Mutex
		calls []map[string]any
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/perch-terminal/turn-ticket", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"ticket":"T1","runId":"run-2","expiresAt":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}`)
	})
	mux.HandleFunc("/api/perch-terminal/model-call", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		calls = append(calls, body)
		n := len(calls)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-perch-call-delta", "1")
		if n == 2 {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"ok":false,"error":"base lost"}`)
			return
		}
		msgs := perchMessagesFromBody(body, nil)
		digests := perchMessageDigests(msgs)
		w.Header().Set(perchHeldLengthHeader, strconv.Itoa(len(digests)))
		w.Header().Set(perchHeldDigestHeader, perchPrefixDigest(digests, len(digests)))
		_, _ = io.WriteString(w, `{"ok":true,"text":"ok","finishReason":"stop"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := providers.KnownProviders["perch"]
	cfg.BaseURL = srv.URL + "/api/perch-terminal/model-call"

	first := `{"model":"deepseek-flash-starter","messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"}]}`
	second := `{"model":"deepseek-flash-starter","messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"},{"role":"assistant","content":"ok"},{"role":"user","content":"next"}]}`
	for i, body := range []string{first, second} {
		req := &Request{
			Ctx:       context.Background(),
			Client:    srv.Client(),
			Config:    &cfg,
			APIKey:    "tok",
			Body:      []byte(body),
			SessionID: "conv-2",
		}
		if err := ForwardPerch(httptest.NewRecorder(), req); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}

	// call 1 whole, call 2 delta (409), call 3 whole retry.
	if len(calls) != 3 {
		t.Fatalf("model calls = %d, want 3", len(calls))
	}
	if _, has := calls[1]["messagesDelta"]; !has {
		t.Error("second call should have been a delta")
	}
	if _, has := calls[2]["messagesDelta"]; has {
		t.Error("retry after 409 must be a whole body")
	}
	if reqMap, _ := calls[2]["request"].(map[string]any); len(reqMap["messages"].([]any)) != 4 {
		t.Errorf("whole retry should carry all 4 messages, got %v", reqMap["messages"])
	}
}

func perchMessagesFromBody(body map[string]any, held []string) []perchMessage {
	reqMap, _ := body["request"].(map[string]any)
	var msgs []perchMessage
	if raw, ok := reqMap["messages"]; ok {
		b, _ := json.Marshal(raw)
		_ = json.Unmarshal(b, &msgs)
		return msgs
	}
	// Delta: the test only needs the new tail appended to the held count.
	if delta, ok := body["messagesDelta"].(map[string]any); ok {
		if raw, ok := delta["newMessages"]; ok {
			b, _ := json.Marshal(raw)
			var tail []perchMessage
			_ = json.Unmarshal(b, &tail)
			msgs = append(msgs, make([]perchMessage, len(held))...)
			msgs = append(msgs[:len(held)], tail...)
		}
	}
	return msgs
}
