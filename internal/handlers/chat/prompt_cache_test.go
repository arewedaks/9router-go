package chat

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"9router/proxy/internal/promptcache"
)

func TestPromptCache_HitAndMiss(t *testing.T) {
	h := &ChatHandler{
		PromptCache: promptcache.New(100, 10*time.Minute),
	}

	reqBody := []byte(`{"model":"test-model","messages":[{"role":"user","content":"Hello world"}]}`)

	// First call: cache miss
	rec1 := httptest.NewRecorder()
	hit1 := h.tryServeFromCache(rec1, "test-model", reqBody, false)
	if hit1 {
		t.Fatal("expected first call to be a cache miss")
	}

	// Simulate successful upstream response and caching
	hash, ok := promptcache.HashRequest("test-model", reqBody)
	if !ok {
		t.Fatalf("failed to calculate hash")
	}

	cw := newCachingResponseWriter(rec1, "test-model", hash, h.PromptCache, false)
	cw.Header().Set("Content-Type", "application/json")
	cw.WriteHeader(http.StatusOK)
	cw.Write([]byte(`{"id":"cmpl-123","choices":[{"message":{"content":"Hi there!"}}]}`))
	cw.Finalize()

	// Second call: must be a cache hit
	rec2 := httptest.NewRecorder()
	hit2 := h.tryServeFromCache(rec2, "test-model", reqBody, false)
	if !hit2 {
		t.Fatalf("expected second call to be a cache hit")
	}

	if rec2.Header().Get("X-9Router-Cache") != "HIT" {
		t.Errorf("expected X-9Router-Cache: HIT, got %q", rec2.Header().Get("X-9Router-Cache"))
	}

	wantBody := `{"id":"cmpl-123","choices":[{"message":{"content":"Hi there!"}}]}`
	if !bytes.Equal(rec2.Body.Bytes(), []byte(wantBody)) {
		t.Errorf("cached body mismatch:\n got:  %s\n want: %s", rec2.Body.String(), wantBody)
	}
}

func TestPromptCache_StreamingReplay(t *testing.T) {
	h := &ChatHandler{
		PromptCache: promptcache.New(100, 10*time.Minute),
	}

	reqBody := []byte(`{"model":"stream-model","stream":true,"messages":[{"role":"user","content":"Stream test"}]}`)
	hash, _ := promptcache.HashRequest("stream-model", reqBody)

	rec1 := httptest.NewRecorder()
	cw := newCachingResponseWriter(rec1, "stream-model", hash, h.PromptCache, true)
	cw.Header().Set("Content-Type", "text/event-stream")
	cw.WriteHeader(http.StatusOK)

	chunks := []string{
		"data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\" World\"}}]}\n\n",
		"data: [DONE]\n\n",
	}

	for _, c := range chunks {
		cw.Write([]byte(c))
	}
	cw.Finalize()

	// Second call (client stream request) -> instant replay from cache
	rec2 := httptest.NewRecorder()
	if !h.tryServeFromCache(rec2, "stream-model", reqBody, true) {
		t.Fatal("expected streaming cache hit")
	}

	if rec2.Header().Get("X-9Router-Cache") != "HIT" {
		t.Errorf("expected X-9Router-Cache: HIT, got %q", rec2.Header().Get("X-9Router-Cache"))
	}
	if rec2.Header().Get("Content-Type") != "text/event-stream" {
		t.Errorf("expected Content-Type: text/event-stream, got %q", rec2.Header().Get("Content-Type"))
	}

	got := rec2.Body.String()
	want := strings.Join(chunks, "")
	if got != want {
		t.Errorf("stream replay mismatch:\n got:  %q\n want: %q", got, want)
	}
}

// Regression: when a response exceeds MaxEntryBytes, cachingResponseWriter
// previously stopped appending to buf but still called cache.Set(buf) in
// Finalize(), poisoning the cache with a truncated SSE stream missing [DONE].
func TestPromptCache_OverflowDoesNotCacheTruncatedStream(t *testing.T) {
	cache := promptcache.NewWithConfig(promptcache.Config{
		Capacity:      10,
		TTL:           10 * time.Minute,
		MaxEntryBytes: 256,
		MaxBytes:      4096,
	})
	h := &ChatHandler{PromptCache: cache}

	reqBody := []byte(`{"model":"deepai","stream":true,"messages":[{"role":"user","content":"compact"}]}`)
	hash, _ := promptcache.HashRequest("deepai", reqBody)

	rec1 := httptest.NewRecorder()
	cw := newCachingResponseWriter(rec1, "deepai", hash, cache, true)
	cw.Header().Set("Content-Type", "text/event-stream")
	cw.WriteHeader(http.StatusOK)

	chunk := "data: {\"choices\":[{\"delta\":{\"content\":\"" + strings.Repeat("x", 100) + "\"}}]}\n\n"
	for i := 0; i < 4; i++ {
		_, _ = cw.Write([]byte(chunk))
	}
	_, _ = cw.Write([]byte("data: [DONE]\n\n"))
	cw.Finalize()

	rec2 := httptest.NewRecorder()
	if h.tryServeFromCache(rec2, "deepai", reqBody, true) {
		t.Fatalf("overflowed response must not be cached; got truncated %d bytes", rec2.Body.Len())
	}
}

// Regression: an aborted SSE stream (client canceled mid-way without [DONE])
// must not be cached and replayed to subsequent retries.
func TestPromptCache_IncompleteStreamNotCached(t *testing.T) {
	h := &ChatHandler{
		PromptCache: promptcache.New(10, 10*time.Minute),
	}

	reqBody := []byte(`{"model":"deepai","stream":true,"messages":[{"role":"user","content":"abort"}]}`)
	hash, _ := promptcache.HashRequest("deepai", reqBody)

	rec1 := httptest.NewRecorder()
	cw := newCachingResponseWriter(rec1, "deepai", hash, h.PromptCache, true)
	cw.Header().Set("Content-Type", "text/event-stream")
	cw.WriteHeader(http.StatusOK)
	_, _ = cw.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"thinking...\"}}]}\n\n"))
	cw.Finalize()

	rec2 := httptest.NewRecorder()
	if h.tryServeFromCache(rec2, "deepai", reqBody, true) {
		t.Fatal("incomplete SSE stream without [DONE] must not be cached")
	}
}
