package executor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"9router/proxy/internal/acp/agy"
	"9router/proxy/internal/providers"
)

// buildFakeAGY compiles a minimal ACP-speaking binary used as AGY_PATH. Unknown
// methods get an empty result so the real turn.go can handshake, open a
// session, set a model and run MCP setup without special-casing each call.
func buildFakeAGY(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	r := bufio.NewReader(os.Stdin)
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()
	sid := "s-1"
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		method, _ := m["method"].(string)
		id := m["id"]
		switch method {
		case "initialize":
			fmt.Fprintf(w, "{\"jsonrpc\":\"2.0\",\"id\":%v,\"result\":{\"protocolVersion\":1,\"agentInfo\":{\"name\":\"fake\",\"version\":\"1\"}}}\n", id)
		case "session/new":
			fmt.Fprintf(w, "{\"jsonrpc\":\"2.0\",\"id\":%v,\"result\":{\"sessionId\":\"%s\",\"models\":{\"availableModels\":[{\"modelId\":\"gemini-4-hydrogen-high\",\"name\":\"H\"}]}}}\n", id, sid)
		case "session/prompt":
			if p := os.Getenv("AGY_ACP_PROMPT_CAPTURE"); p != "" {
				b, _ := json.Marshal(m["params"])
				_ = os.WriteFile(p, b, 0o600)
			}
			fmt.Fprintf(w, "{\"jsonrpc\":\"2.0\",\"method\":\"session/update\",\"params\":{\"sessionId\":\"%s\",\"update\":{\"sessionUpdate\":\"agent_message_chunk\",\"content\":{\"type\":\"text\",\"text\":\"PONG\"}}}}\n", sid)
			w.Flush()
			fmt.Fprintf(w, "{\"jsonrpc\":\"2.0\",\"id\":%v,\"result\":{\"stopReason\":\"end_turn\",\"content\":[{\"type\":\"text\",\"text\":\"PONG\"}]}}\n", id)
		default:
			fmt.Fprintf(w, "{\"jsonrpc\":\"2.0\",\"id\":%v,\"result\":{}}\n", id)
		}
		w.Flush()
	}
}
`
	srcPath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "fakeagy")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, srcPath).CombinedOutput(); err != nil {
		t.Fatalf("build fake agy: %v: %s", err, out)
	}
	return bin
}

func fakeReq(t *testing.T, body []byte, stream bool) *Request {
	return &Request{
		Ctx:          context.Background(),
		Config:       &providers.ProviderConfig{BaseURL: "agy-acp://acp/stdio"},
		Provider:     "agy-acp",
		Body:         body,
		IsStream:     stream,
		ConnectionID: "conn-1",
		ConnData:     map[string]any{},
		ACPCredentials: func(context.Context, map[string]any, string) (string, string, time.Time, error) {
			return "access", "refresh", time.Now().Add(time.Hour), nil
		},
	}
}

func TestForwardAGYACPNonStream(t *testing.T) {
	t.Cleanup(agy.DefaultPool().Close)
	t.Setenv("AGY_PATH", buildFakeAGY(t))
	body, _ := json.Marshal(map[string]any{
		"model":    "gemini-4-hydrogen-high",
		"messages": []map[string]any{{"role": "user", "content": "ping"}},
		"stream":   false,
	})
	rec := httptest.NewRecorder()
	if err := ForwardAGYACP(rec, fakeReq(t, body, false)); err != nil {
		t.Fatalf("ForwardAGYACP: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Object  string `json:"object"`
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v: %s", err, rec.Body.String())
	}
	if out.Object != "chat.completion" || len(out.Choices) != 1 {
		t.Fatalf("unexpected shape: %s", rec.Body.String())
	}
	if !strings.Contains(out.Choices[0].Message.Content, "PONG") {
		t.Errorf("content = %q, want PONG", out.Choices[0].Message.Content)
	}
	if out.Choices[0].FinishReason != "stop" {
		t.Errorf("finish_reason = %q", out.Choices[0].FinishReason)
	}
}

func TestForwardAGYACPStream(t *testing.T) {
	t.Cleanup(agy.DefaultPool().Close)
	t.Setenv("AGY_PATH", buildFakeAGY(t))
	body, _ := json.Marshal(map[string]any{
		"model":    "gemini-4-hydrogen-high",
		"messages": []map[string]any{{"role": "user", "content": "ping"}},
		"stream":   true,
	})
	rec := httptest.NewRecorder()
	if err := ForwardAGYACP(rec, fakeReq(t, body, true)); err != nil {
		t.Fatalf("ForwardAGYACP: %v", err)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content-type = %q", ct)
	}
	raw := rec.Body.String()
	if !strings.Contains(raw, "PONG") || !strings.Contains(raw, "[DONE]") {
		t.Errorf("stream missing content/DONE: %s", raw)
	}
	if !strings.Contains(raw, `"object":"chat.completion.chunk"`) {
		t.Errorf("not chat chunks: %s", raw)
	}
}
