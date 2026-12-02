package chat

import (
	"bytes"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"time"

	"9router/proxy/internal/log"
	"9router/proxy/internal/promptcache"
)

// NoCacheHeader lets a caller opt out of the prompt cache for one request. The
// dashboard model test uses it: its probe body is byte-identical on every run,
// so without this the second test would be answered from cache in a few ms and
// report a latency that says nothing about the upstream.
const NoCacheHeader = "X-9Router-No-Cache"

// noCacheRequested reports whether the request opts out of the prompt cache.
func noCacheRequested(h http.Header) bool {
	return h.Get(NoCacheHeader) != ""
}

// tryServeFromCache checks if the exact request has a valid cached entry.
// If found, it replays the response immediately with 0 ms latency and sets
// the X-9Router-Cache: HIT header.
func (h *ChatHandler) tryServeFromCache(w http.ResponseWriter, model string, body []byte, isStream bool) bool {
	if h.PromptCache == nil {
		return false
	}

	hash, ok := promptcache.HashRequest(model, body)
	if !ok {
		return false
	}

	entry, found := h.PromptCache.Get(hash)
	if !found {
		return false
	}

	// Serve cache hit
	w.Header().Set("X-9Router-Cache", "HIT")
	w.Header().Set("X-9Router-Cache-Age", fmt.Sprintf("%.1fs", time.Since(entry.CreatedAt).Seconds()))
	if entry.ContentType != "" {
		w.Header().Set("Content-Type", entry.ContentType)
	}

	statusCode := entry.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	w.WriteHeader(statusCode)

	w.Write(entry.Body)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}

	log.Info("promptcache", "cache hit served", "model", model, "hash", hash[:12], "bytes", len(entry.Body), "isStream", isStream)
	return true
}

// cachingResponseWriter intercepts and records successful HTTP 200 responses
// so they can be placed into the prompt cache once the upstream stream or payload completes.
type cachingResponseWriter struct {
	http.ResponseWriter
	model       string
	hash        string
	cache       *promptcache.Cache
	isStream    bool
	buf         bytes.Buffer
	statusCode  int
	contentType string
	committed   bool
	overflowed  bool
}

func newCachingResponseWriter(w http.ResponseWriter, model, hash string, cache *promptcache.Cache, isStream bool) *cachingResponseWriter {
	return &cachingResponseWriter{
		ResponseWriter: w,
		model:          model,
		hash:           hash,
		cache:          cache,
		isStream:       isStream,
		statusCode:     http.StatusOK,
	}
}

func (c *cachingResponseWriter) WriteHeader(code int) {
	c.statusCode = code
	c.committed = true
	c.ResponseWriter.Header().Set("X-9Router-Cache", "MISS")
	c.ResponseWriter.WriteHeader(code)
}

func (c *cachingResponseWriter) Write(b []byte) (int, error) {
	if !c.committed {
		c.WriteHeader(http.StatusOK)
	}
	if c.contentType == "" {
		c.contentType = c.ResponseWriter.Header().Get("Content-Type")
	}
	// Buffer successful 2xx responses up to the cache's own per-entry cap, so
	// the buffer and the cache cannot disagree about what fits. Once a response
	// exceeds the cap we mark it overflowed and drop the buffer so Finalize
	// never caches a truncated payload or half-finished SSE stream.
	if c.statusCode >= 200 && c.statusCode < 300 && !c.overflowed {
		if int64(c.buf.Len()+len(b)) <= c.maxEntryBytes() {
			c.buf.Write(b)
		} else {
			c.overflowed = true
			c.buf.Reset()
		}
	}
	return c.ResponseWriter.Write(b)
}

// maxEntryBytes reports the cache's per-entry limit. A nil cache (or one built
// without a limit) falls back to the package default rather than to no limit.
func (c *cachingResponseWriter) maxEntryBytes() int64 {
	if c.cache == nil {
		return promptcache.DefaultMaxEntryBytes
	}
	return c.cache.MaxEntryBytes()
}

func (c *cachingResponseWriter) Flush() {
	if flusher, ok := c.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// streamLooksComplete guards against caching an SSE stream that was cut off
// mid-flight (client cancel, upstream drop) without a terminal event.
func streamLooksComplete(b []byte) bool {
	return bytes.Contains(b, []byte("data: [DONE]")) ||
		bytes.Contains(b, []byte("data:[DONE]")) ||
		bytes.Contains(b, []byte("event: message_stop")) ||
		bytes.Contains(b, []byte("event: response.completed")) ||
		bytes.Contains(b, []byte(`"type":"response.completed"`))
}

// Finalize records the cached payload if the response succeeded without error.
func (c *cachingResponseWriter) Finalize() {
	if c.overflowed || c.cache == nil || c.hash == "" || c.buf.Len() == 0 {
		return
	}
	if c.isStream && !streamLooksComplete(c.buf.Bytes()) {
		return
	}
	if c.statusCode >= 200 && c.statusCode < 300 {
		c.cache.Set(c.hash, c.model, c.contentType, c.statusCode, c.buf.Bytes(), c.isStream)
		log.Debug("promptcache", "cached response", "model", c.model, "hash", c.hash[:12], "bytes", c.buf.Len(), "isStream", c.isStream)
	}
}

// HandleCacheStats returns the current statistics of the in-memory prompt cache.
func (h *ChatHandler) HandleCacheStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.PromptCache == nil {
		w.Write([]byte(`{"enabled":false}`))
		return
	}

	entries, bytes, maxBytes, hits, misses := h.PromptCache.StatsDetail()
	total := hits + misses
	var hitRatio float64
	if total > 0 {
		hitRatio = float64(hits) / float64(total) * 100.0
	}

	// bytes/maxBytes are reported because the entry count alone cannot tell an
	// operator whether the cache is holding a few small responses or most of the
	// process heap — the failure this endpoint exists to make visible.
	resp := map[string]any{
		"enabled":  true,
		"count":    entries,
		"bytes":    bytes,
		"maxBytes": maxBytes,
		"hits":     hits,
		"misses":   misses,
		"hitRate":  fmt.Sprintf("%.1f%%", hitRatio),
	}

	data, _ := json.Marshal(resp)
	w.Write(data)
}

// HandleCacheClear empties the prompt cache.
func (h *ChatHandler) HandleCacheClear(w http.ResponseWriter, r *http.Request) {
	if h.PromptCache != nil {
		h.PromptCache.Clear()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","cleared":true}`))
}
