package chat

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"9router/proxy/internal/translator"
)

// splitReader yields at most chunkSize bytes per Read to exercise SSE line
// reassembly across TCP read boundaries.
type splitReader struct {
	data      []byte
	chunkSize int
	pos       int
}

func (r *splitReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := r.chunkSize
	if n > len(p) {
		n = len(p)
	}
	if rem := len(r.data) - r.pos; n > rem {
		n = rem
	}
	copy(p, r.data[r.pos:r.pos+n])
	r.pos += n
	return n, nil
}

// Regression: handleStreamResponse (!translate) previously passed raw SSE
// chunks straight through without extracting upstream usage, so every custom
// openai-compatible node logged cached_tokens=0 and estimated prompt/completion
// tokens even when the upstream returned real cached_tokens in the stream.
func TestHandleStreamResponse_CapturesSplitUsageAndCachedTokens(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"1","choices":[{"delta":{"content":"OK"},"finish_reason":"stop"}]}`,
		"",
		`data: {"id":"1","choices":[],"usage":{"prompt_tokens":4758,"completion_tokens":16,"total_tokens":4774,"prompt_tokens_details":{"cached_tokens":4352}}}`,
		"",
		`data: [DONE]`,
		"",
	}, "\n")

	ctx := translator.WithUsageCapture(context.Background())
	rec := httptest.NewRecorder()
	metrics := &streamMetrics{}
	h := &ChatHandler{}

	// Force tiny 17-byte reads so the usage JSON line is split across many chunks.
	sr := &splitReader{data: []byte(sse), chunkSize: 17}
	if err := h.handleStreamResponse(ctx, rec, sr, false, time.Now(), metrics); err != nil {
		t.Fatalf("handleStreamResponse: %v", err)
	}
	if !bytes.Equal(rec.Body.Bytes(), []byte(sse)) {
		t.Fatalf("stream body was mutated")
	}

	u := translator.GetAndClearUsage(ctx)
	if u == nil {
		t.Fatal("expected usage to be captured on passthrough SSE stream")
	}
	if u.PromptTokens != 4758 || u.CompletionTokens != 16 || u.GetCachedTokens() != 4352 {
		t.Fatalf("usage = prompt:%d comp:%d cached:%d, want 4758/16/4352",
			u.PromptTokens, u.CompletionTokens, u.GetCachedTokens())
	}
}
