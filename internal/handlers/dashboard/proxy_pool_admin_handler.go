package dashboard

import (
	"context"
	"encoding/base64"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/net/proxy"

	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
)

// proxyTestTimeout bounds a single connectivity check. Long enough for a slow
// upstream to answer a CONNECT, short enough that the dashboard's Test button
// does not look hung.
const proxyTestTimeout = 12 * time.Second

// HandleGetProxyPool returns one pool for the edit form.
func (h *Handler) HandleGetProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Missing pool ID")
		return
	}
	pool, err := h.repo.GetProxyPoolDetail(id)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Proxy pool not found")
		return
	}
	// Attach the router's live per-proxy state (cooling down after a refusal,
	// and why). The pool row itself only stores what was configured; this is
	// what the router currently believes, so an operator can see which entries
	// are being skipped instead of guessing from failures.
	if urls := proxyPoolURLs(pool); len(urls) > 0 {
		pool["proxyHealth"] = db.ProxyHealthSnapshot(urls)
	}
	handlerutil.WriteJSON(w, http.StatusOK, pool)
}

// proxyPoolURLs collapses the two stored shapes (single proxyUrl, or a list)
// into one slice, so callers need not care which one the pool was saved with.
func proxyPoolURLs(pool map[string]any) []string {
	if raw, ok := pool["urls"].([]any); ok && len(raw) > 0 {
		out := make([]string, 0, len(raw))
		for _, v := range raw {
			if s, ok := v.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if s, ok := pool["proxyUrl"].(string); ok && s != "" {
		return []string{s}
	}
	return nil
}

// proxyPoolUpdatePayload is the body of PUT /proxy-pools/{id}. Every field is a
// pointer so an omitted field means "leave as stored" rather than "clear it" —
// the inline active toggle sends only isActive.
type proxyPoolUpdatePayload struct {
	Name        *string   `json:"name"`
	ProxyURL    *string   `json:"proxyUrl"`
	List        *string   `json:"list"`
	URLs        *[]string `json:"urls"`
	NoProxy     *string   `json:"noProxy"`
	Type        *string   `json:"type"`
	IsActive    *bool     `json:"isActive"`
	StrictProxy *bool     `json:"strictProxy"`
}

// HandleUpdateProxyPool edits a pool, accepting either a single proxyUrl or a
// pasted list, whichever the caller has.
func (h *Handler) HandleUpdateProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Missing pool ID")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxProxyListBytes+1))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Failed to read body")
		return
	}
	if len(body) > maxProxyListBytes {
		handlerutil.WriteJSONError(w, http.StatusRequestEntityTooLarge, "Proxy list is too large (limit 2 MiB)")
		return
	}
	var payload proxyPoolUpdatePayload
	if err := json.Unmarshal(body, &payload); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return
	}

	// Resolve whichever form of the proxy value was sent into one URL list.
	var urls []string
	urlsProvided := false
	switch {
	case payload.List != nil:
		urlsProvided = true
		entries, _ := db.ParseProxyList(*payload.List)
		urls = entries
	case payload.URLs != nil:
		urlsProvided = true
		for _, e := range *payload.URLs {
			if u, ok := db.NormalizeProxyURL(e); ok {
				urls = append(urls, u)
			}
		}
	case payload.ProxyURL != nil:
		urlsProvided = true
		if u, ok := db.NormalizeProxyURL(*payload.ProxyURL); ok {
			urls = append(urls, u)
		}
	}
	if urlsProvided && len(urls) == 0 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "No usable proxy entries found (expected user:pass@host:port or host:port)")
		return
	}

	if err := h.repo.UpdateProxyPool(id, payload.Name, payload.ProxyURL, payload.NoProxy, payload.Type, urlsIfProvided(urlsProvided, urls), payload.IsActive, payload.StrictProxy); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	pool, err := h.repo.GetProxyPoolDetail(id)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, pool)
}

// urlsIfProvided distinguishes "the caller sent no proxy value" (nil, leave as
// stored) from "the caller sent an empty list" (non-nil empty, which the repo
// treats as a clear).
func urlsIfProvided(provided bool, urls []string) []string {
	if !provided {
		return nil
	}
	if urls == nil {
		return []string{}
	}
	return urls
}

// HandleDeleteProxyPool removes a pool, refusing while any provider still
// selects it. A 409 with the binding count lets the UI explain the refusal
// instead of showing a generic failure.
func (h *Handler) HandleDeleteProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Missing pool ID")
		return
	}
	bound, err := h.repo.DeleteProxyPool(id)
	if errors.Is(err, db.ErrProxyPoolNotFound) {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Proxy pool not found")
		return
	}
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if bound > 0 {
		boundProviders, _ := h.repo.ProxyPoolBoundProviders(id)
		handlerutil.WriteJSON(w, http.StatusConflict, map[string]any{
			"error":                fmt.Sprintf("%d provider(s) still route through this pool: %s. Change their proxy strategy first.", bound, strings.Join(boundProviders, ", ")),
			"boundConnectionCount": bound,
			"boundProviders":       boundProviders,
		})
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

// HandleTestProxyPool dials one proxy from the pool and reports the result.
// The outcome is persisted so the list can show a pool that failed without
// re-testing it on every page load.
// HandleTestProxyPool dials one proxy from the pool and reports the result.
//
// The body may carry {"url": "..."} to test one specific entry, which is what
// the per-entry Test button in the pool details sends. Without it the first
// URL is tested, as before. A single-URL test does not touch the pool's active
// flag: one dead entry must not take the whole pool offline when the pool can
// fail over to the rest.
func (h *Handler) HandleTestProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Missing pool ID")
		return
	}
	pool, err := h.repo.GetProxyPoolDetail(id)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Proxy pool not found")
		return
	}

	var payload struct {
		URL string `json:"url"`
	}
	if r.Body != nil {
		_ = json.Unmarshal(readLimited(r), &payload)
	}

	if target := strings.TrimSpace(payload.URL); target != "" {
		poolType, _ := pool["type"].(string)
		if err := probeProxyTyped(r.Context(), target, poolType); err != nil {
			handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "url": target, "error": err.Error()})
			return
		}
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "url": target})
		return
	}

	target := firstProxyURL(pool)
	if target == "" {
		h.recordAndRespond(w, id, false, "Pool has no proxy URL to test")
		return
	}

	// A test that only opens a TCP socket would pass for a proxy that cannot
	// reach the internet, so the check goes all the way: CONNECT through the
	// proxy to a real host and require a successful tunnel.
	poolType, _ := pool["type"].(string)
	if err := probeProxyTyped(r.Context(), target, poolType); err != nil {
		h.recordAndRespond(w, id, false, err.Error())
		return
	}
	h.recordAndRespond(w, id, true, "")
}

// readLimited reads a small JSON body, bounded so a hostile caller cannot make
// the dashboard buffer an unbounded payload.
func readLimited(r *http.Request) []byte {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		return nil
	}
	return body
}

func (h *Handler) recordAndRespond(w http.ResponseWriter, id string, ok bool, msg string) {
	if err := h.repo.RecordProxyPoolTest(id, ok, msg); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := map[string]any{"ok": ok, "testStatus": map[bool]string{true: "active", false: "error"}[ok]}
	if msg != "" {
		resp["error"] = msg
	}
	handlerutil.WriteJSON(w, http.StatusOK, resp)
}

// firstProxyURL picks the URL to test, collapsing the two stored shapes.
func firstProxyURL(pool map[string]any) string {
	if urls, ok := pool["urls"].([]any); ok {
		for _, u := range urls {
			if s, ok := u.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	if s, ok := pool["proxyUrl"].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// probeProxy opens a CONNECT tunnel through proxyAddr to a well-known HTTPS
// host and completes a TLS handshake. Returns nil only when the proxy actually
// forwards traffic.
func probeProxy(ctx context.Context, proxyAddr string) error {
	return probeProxyTyped(ctx, proxyAddr, "")
}

// probeEdgeRelay checks an edge relay (Vercel/Cloudflare/Deno) the way it is
// actually used at request time: the URL is rewritten to carry x-relay-target
// and is called directly over HTTPS, with no CONNECT tunnel. Probing one as a
// forward proxy fails for a healthy relay, which is what made the Test button
// report a working Worker as broken.
//
// ponytail: any HTTP answer proves the Worker is deployed and routing. Reading
// the forwarded payload would need a target host and credentials, and the relay
// only forwards paths it was configured for.
func probeEdgeRelay(ctx context.Context, relayAddr string) error {
	normalised, ok := db.NormalizeProxyURL(relayAddr)
	if !ok {
		return fmt.Errorf("invalid proxy url %q", relayAddr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	client := &http.Client{Timeout: proxyTestTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalised, nil)
	if err != nil {
		return fmt.Errorf("invalid proxy url: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach relay: %w", err)
	}
	defer resp.Body.Close()
	// A Worker that answers at all is deployed and reachable. 400/404 from the
	// relay itself still proves egress; 5xx and 52x mean the Worker is broken.
	if resp.StatusCode >= 500 {
		return fmt.Errorf("relay answered %d", resp.StatusCode)
	}
	return nil
}

// isEdgeRelayType reports whether a stored pool type names an edge relay, which
// must be probed by request rather than by CONNECT tunnel.
func isEdgeRelayType(poolType string) bool {
	switch strings.ToLower(strings.TrimSpace(poolType)) {
	case "vercel", "cloudflare", "deno":
		return true
	}
	return false
}

// probeProxyTyped picks the probe that matches how the pool is used at request
// time. A forward proxy is tunnelled; an edge relay is called directly.
func probeProxyTyped(ctx context.Context, proxyAddr, poolType string) error {
	if isEdgeRelayType(poolType) {
		return probeEdgeRelay(ctx, proxyAddr)
	}
	normalised, ok := db.NormalizeProxyURL(proxyAddr)
	if !ok {
		return fmt.Errorf("invalid proxy url %q", proxyAddr)
	}
	parsed, err := url.Parse(normalised)
	if err != nil {
		return fmt.Errorf("invalid proxy url: %w", err)
	}

	host := parsed.Hostname()
	port := parsed.Port()
	scheme := strings.ToLower(parsed.Scheme)
	if port == "" {
		switch scheme {
		case "socks5", "socks5h":
			port = "1080"
		case "https":
			port = "443"
		default:
			port = "80"
		}
	}

	if scheme == "socks5" || scheme == "socks5h" {
		return probeSocks5Proxy(ctx, parsed, net.JoinHostPort(host, port))
	}

	dialer := &net.Dialer{Timeout: proxyTestTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return fmt.Errorf("cannot reach proxy: %w", err)
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(proxyTestTimeout))
	}

	// The tunnel target only proves egress; the host is public and the response
	// is discarded, so nothing here depends on the caller's network policy.
	const probeHost = "www.gstatic.com:443"
	req := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n", probeHost, probeHost)
	if parsed.User != nil {
		pass, _ := parsed.User.Password()
		token := base64.StdEncoding.EncodeToString([]byte(parsed.User.Username() + ":" + pass))
		req += "Proxy-Authorization: Basic " + token + "\r\n"
	}
	req += "\r\n"

	if _, err := io.WriteString(conn, req); err != nil {
		return fmt.Errorf("proxy write failed: %w", err)
	}

	// Read just the status line. A proxy that accepts CONNECT answers
	// "HTTP/1.1 200"; anything else (407, 403, 502) is the real diagnosis and is
	// worth surfacing verbatim.
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		return fmt.Errorf("proxy did not answer: %w", err)
	}
	line := strings.SplitN(string(buf[:n]), "\r\n", 2)[0]
	if !strings.Contains(line, " 200") {
		if len(line) > 120 {
			line = line[:120]
		}
		return fmt.Errorf("proxy refused the tunnel: %s", line)
	}
	return nil
}

// probeSocks5Proxy verifies a SOCKS5 / SOCKS5H proxy by performing an actual
// RFC 1928 handshake (including username/password auth when configured) and
// opening a tunnel to the public probe host. Sending HTTP CONNECT to a pure
// SOCKS5 server causes an immediate EOF.
func probeSocks5Proxy(ctx context.Context, parsed *url.URL, addr string) error {
	var auth *proxy.Auth
	if parsed.User != nil {
		pass, _ := parsed.User.Password()
		auth = &proxy.Auth{
			User:     parsed.User.Username(),
			Password: pass,
		}
	}
	baseDialer := &net.Dialer{Timeout: proxyTestTimeout}
	dialer, err := proxy.SOCKS5("tcp", addr, auth, baseDialer)
	if err != nil {
		return fmt.Errorf("invalid socks5 proxy: %w", err)
	}
	const probeHost = "www.gstatic.com:443"
	var conn net.Conn
	if ctxDialer, ok := dialer.(proxy.ContextDialer); ok {
		conn, err = ctxDialer.DialContext(ctx, "tcp", probeHost)
	} else {
		conn, err = dialer.Dial("tcp", probeHost)
	}
	if err != nil {
		return fmt.Errorf("socks5 tunnel failed: %w", err)
	}
	_ = conn.Close()
	return nil
}

// handleHealthCheckResult is one pool's outcome in the bulk health-check
// response.
type handleHealthCheckResult struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// HandleHealthCheckProxyPools probes every pool concurrently and returns the
// per-pool outcome. Concurrency is bounded so a page of dead proxies cannot
// open hundreds of sockets at once; each probe still runs the full CONNECT
// tunnel check via the same path as the single-pool test.
func (h *Handler) HandleHealthCheckProxyPools(w http.ResponseWriter, r *http.Request) {
	pools, err := h.repo.ListProxyPools(false)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	type job struct {
		id   string
		name string
	}
	jobs := make(chan job)
	results := make(chan handleHealthCheckResult)
	var wg sync.WaitGroup

	workers := 8
	if len(pools) < workers {
		workers = len(pools)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				detail, err := h.repo.GetProxyPoolDetail(j.id)
				if err != nil {
					results <- handleHealthCheckResult{ID: j.id, Name: j.name, OK: false, Error: "pool not found"}
					continue
				}
				target := firstProxyURL(detail)
				if target == "" {
					results <- handleHealthCheckResult{ID: j.id, Name: j.name, OK: false, Error: "Pool has no proxy URL to test"}
					continue
				}
				probeCtx, cancel := context.WithTimeout(r.Context(), proxyTestTimeout)
				if err := probeProxy(probeCtx, target); err != nil {
					results <- handleHealthCheckResult{ID: j.id, Name: j.name, OK: false, Error: err.Error()}
				} else {
					results <- handleHealthCheckResult{ID: j.id, Name: j.name, OK: true}
				}
				cancel()
			}
		}()
	}

	go func() {
		for _, p := range pools {
			jobs <- job{id: p.ID, name: p.Name}
		}
		close(jobs)
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	out := make([]handleHealthCheckResult, 0, len(pools))
	for res := range results {
		// Same persistence path as the single test: status, error and the
		// auto-deactivate behaviour all come along for free.
		msg := res.Error
		if err := h.repo.RecordProxyPoolTest(res.ID, res.OK, msg); err != nil {
			res.Error = msg + " (persist failed: " + err.Error() + ")"
		}
		out = append(out, res)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })

	alive := 0
	for _, res := range out {
		if res.OK {
			alive++
		}
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"results": out,
		"total":   len(out),
		"alive":   alive,
		"dead":    len(out) - alive,
	})
}

// HandlePruneProxyPool probes every URL inside one pool, drops the ones that
// do not forward traffic, and writes the survivors back.
//
// The existing health check answers "is this pool usable" from its first entry
// alone, which is the right question for the Test button but the wrong one
// here: a pasted vendor list is mostly dead, and a single dead first entry is
// what makes the whole pool report "error" even when thirty of its members
// work. Pruning needs every entry tested, so it is a separate endpoint rather
// than a flag on that one.
//
// A pool whose members are all dead is left untouched and reported as such:
// emptying the list would make the pool resolve to no proxy at all, which
// silently sends traffic from the host IP — the opposite of what a proxy pool
// exists for.
func (h *Handler) HandlePruneProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Missing pool ID")
		return
	}

	detail, err := h.repo.GetProxyPoolDetail(id)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Proxy pool not found")
		return
	}

	var urls []string
	switch raw := detail["urls"].(type) {
	case []any:
		for _, u := range raw {
			if s, ok := u.(string); ok && strings.TrimSpace(s) != "" {
				urls = append(urls, s)
			}
		}
	case []string:
		urls = append(urls, raw...)
	}
	if len(urls) == 0 {
		if single, ok := detail["proxyUrl"].(string); ok && strings.TrimSpace(single) != "" {
			urls = []string{single}
		}
	}
	if len(urls) == 0 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Pool has no proxy URLs to check")
		return
	}

	type outcome struct {
		URL string `json:"url"`
		OK  bool   `json:"ok"`
	}
	outcomes := make([]outcome, len(urls))
	// Bounded like the pool-level health check: a 100-entry paste must not open
	// 100 sockets at once, but serial probing would take 100 * proxyTestTimeout.
	var wg sync.WaitGroup
	workers := 8
	if len(urls) < workers {
		workers = len(urls)
	}
	indexes := make(chan int)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range indexes {
				probeCtx, cancel := context.WithTimeout(r.Context(), proxyTestTimeout)
				err := probeProxy(probeCtx, urls[i])
				cancel()
				outcomes[i] = outcome{URL: urls[i], OK: err == nil}
			}
		}()
	}
	for i := range urls {
		indexes <- i
	}
	close(indexes)
	wg.Wait()

	var alive []string
	for _, o := range outcomes {
		if o.OK {
			alive = append(alive, o.URL)
		}
	}
	if len(alive) == 0 {
		_ = h.repo.RecordProxyPoolTest(id, false, "every proxy in the pool failed the connectivity check")
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":       false,
			"checked":  len(urls),
			"kept":     0,
			"removed":  0,
			"error":    "every proxy failed the check; pool left unchanged",
			"outcomes": outcomes,
		})
		return
	}

	if err := h.repo.UpdateProxyPool(id, nil, nil, nil, nil, alive, nil, nil); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Record the result against the surviving set so the pool's status matches
	// what the next request will actually use.
	_ = h.repo.RecordProxyPoolTest(id, true, "")

	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"checked":  len(urls),
		"kept":     len(alive),
		"removed":  len(urls) - len(alive),
		"urls":     alive,
		"outcomes": outcomes,
	})
}
