package chat

import (
	"context"
	"net"

	"9router/proxy/internal/constants"
	"9router/proxy/internal/db"
	"9router/proxy/internal/log"
	"9router/proxy/internal/models"
	"9router/proxy/internal/providers"
	internalproxy "9router/proxy/internal/proxy"
	"9router/proxy/internal/translator"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

// CredentialFallbacks maps search/tool providers to the primary chat provider whose API key can be reused.
var CredentialFallbacks = map[string]string{
	"ollama-search": "ollama",
	"zai-search":    "glm",
	"cline":         "clinepass",
	"clinepass":     "cline",
}
var (
	proxyClientsMu sync.RWMutex
	proxyClients   = make(map[string]*http.Client)
)

// isConnectionModelLocked reports whether the connection is parked for model by
// a previous 429 and should therefore not be dialled again yet.
//
// Both connection paths must ask this. The pinned path used to skip it, which
// meant the account-fallback loop retried an account the lock had just parked:
// the 429 handler wrote the lock, the next iteration ignored it, and every such
// retry first sat out the semaphore's 30s acquire timeout before failing again.
func (h *ChatHandler) isConnectionModelLocked(provider, connectionID, model string) bool {
	if model == "" || h.Repo == nil {
		return false
	}
	lockKey := canonicalLockModel(provider, model)
	if locked, _ := h.Repo.IsConnectionModelLocked(connectionID, lockKey); locked {
		return true
	}
	if lockKey != model {
		if locked, _ := h.Repo.IsConnectionModelLocked(connectionID, model); locked {
			return true
		}
	}
	return false
}

// connectionLockedForModel reports whether an already-loaded connection is
// locked for this model, reading the lock out of the row's own data blob.
//
// This is the batch-safe form of isConnectionModelLocked: that one issues a
// SELECT per connection, so filtering a 1000-account pool through it cost
// ~3.5 ms per request. The caller already holds the parsed rows, and the lock
// lives inside their data column, so no extra query is needed.
func (h *ChatHandler) connectionLockedForModel(provider string, conn *models.ProviderConnection, model string) bool {
	if conn == nil || model == "" {
		return false
	}
	lockKey := canonicalLockModel(provider, model)
	if connModelLocked(conn.Data, lockKey) {
		return true
	}
	if lockKey != model {
		return connModelLocked(conn.Data, model)
	}
	return false
}

// connModelLocked reads a modelLock_<model> entry from a connection's raw data
// blob. Unparseable data counts as unlocked, matching IsConnectionModelLocked.
func connModelLocked(data, model string) bool {
	if data == "" || model == "" {
		return false
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return false
	}
	str, ok := raw["modelLock_"+model].(string)
	if !ok || str == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, str)
	if err != nil {
		return false
	}
	return time.Now().UTC().Before(t)
}

// GetBestConnection retrieves the highest-priority active connection for a provider.
// When connectionID is non-empty, it fetches that specific connection directly.
func (h *ChatHandler) GetBestConnection(provider string, connectionID string, excludeIDs []string, model string) (*models.ProviderConnection, *ConnectionData, error) {
	return h.getBestConnection(provider, connectionID, excludeIDs, model)
}

func (h *ChatHandler) getBestConnection(provider string, connectionID string, excludeIDs []string, model string) (*models.ProviderConnection, *ConnectionData, error) {
	if model != "" && !h.Repo.IsProviderAvailable(provider, model) {
		log.Warn("health", "unhealthy provider", "provider", provider, "model", model)
	}

	var conn *models.ProviderConnection
	var err error

	if connectionID != "" {
		conn, err = h.Repo.GetProviderConnectionByID(connectionID)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to fetch connection %s: %w", connectionID, err)
		}
		if conn == nil {
			return nil, nil, fmt.Errorf("connection %s not found", connectionID)
		}
		// A pinned connection is gated exactly like an unpinned one; see
		// isConnectionModelLocked for why leaving this out defeated the lock.
		if h.isConnectionModelLocked(provider, conn.ID, model) {
			return nil, nil, fmt.Errorf("connection %s is locked for model %s", conn.ID, model)
		}
	} else {
		connections, queryErr := h.Repo.GetProviderConnections(provider, true)
		if queryErr != nil {
			return nil, nil, fmt.Errorf("failed to query connections for %s: %w", provider, queryErr)
		}
		if len(connections) == 0 {
			if fallbackProvider, ok := CredentialFallbacks[provider]; ok {
				fallbackConns, fallbackErr := h.Repo.GetProviderConnections(fallbackProvider, true)
				if fallbackErr == nil && len(fallbackConns) > 0 {
					connections = fallbackConns
				}
			}
		}
		if len(connections) == 0 {
			if cfg, ok := providers.KnownProviders[provider]; ok && cfg.NoAuth {
				// Inject a virtual connection for a no-auth provider, carrying only
				// proxy configuration — there is no credential to store. Mirrors
				// VansRouter src/sse/services/auth.js, which returns
				// { id: "noauth", accessToken: "public", providerSpecificData: {...} }
				// for FREE_PROVIDERS[provider].noAuth.
				connData := h.NewNoAuthConnectionData(provider, "public")
				publicName := "Public"
				conn := &models.ProviderConnection{
					ID:       "noauth",
					Provider: provider,
					Name:     &publicName,
					IsActive: 1,
				}
				return conn, connData, nil
			}
			return nil, nil, fmt.Errorf("no active connections for provider: %s", provider)
		}

		// Apply the provider's account routing strategy. Two settings feed this:
		// fallbackStrategy spreads requests across the provider's own ACCOUNTS
		// (the Round Robin toggle on the provider page), while rotateStrategy
		// spreads them across PROXY POOLS. They are independent, and either one
		// being on is a reason to reorder.
		if len(connections) > 1 && h.Repo != nil {
			if settings, sErr := h.Repo.GetSettings(); sErr == nil && settings != nil && settings.ProviderStrategies != nil {
				if strat, ok := settings.ProviderStrategies[provider]; ok {
					poolRotation := strat.RotateStrategy != "" && strat.RotateStrategy != "none"
					if poolRotation || strat.WantsAccountRoundRobin() {
						connections = h.applyConnectionStrategyFor(provider, model, connections, strat)
					}
				}
			}
		}

		excludeSet := make(map[string]bool, len(excludeIDs))
		for _, id := range excludeIDs {
			excludeSet[id] = true
		}

		conn = nil
		for _, c := range connections {
			if excludeSet[c.ID] {
				continue
			}
			// Skip connections that have an active per-connection model lock
			if h.isConnectionModelLocked(provider, c.ID, model) {
				continue
			}
			if model != "" && provider == "antigravity" && IsAntigravityModelBlocked(c.ID, model) {
				continue
			}
			conn = c
			break
		}
		if conn == nil {
			return nil, nil, fmt.Errorf("no available connections for provider: %s (all excluded)", provider)
		}
	}

	var connData ConnectionData
	if conn.Data != "" {
		if err := json.Unmarshal([]byte(conn.Data), &connData); err != nil {
			return nil, nil, fmt.Errorf("failed to parse connection data: %w", err)
		}
	}
	// An account without its own pool inherits the provider-level pool from
	// Proxy Routing. Without this, a pool attached to an account provider
	// (antigravity, codex, …) was stored but never applied: every request
	// egressed over the host IP.
	if connData.ProxyPoolID == "" && h.Repo != nil {
		if settings, sErr := h.Repo.GetSettings(); sErr == nil && settings != nil {
			if strat, ok := settings.ProviderStrategies[provider]; ok {
				connData.ProxyPoolID = h.resolveNoAuthProxyPoolID(provider, strat)
			}
		}
	}

	return conn, &connData, nil
}

// resolveNoAuthProxyPoolID decides which proxy pool a no-auth provider should
// use for this request. With rotateStrategy "none" (or unset) the statically
// configured pool wins. With any other strategy the pool is chosen from the
// active pools carrying a URL, narrowed by targetProxyPoolIds — mirroring
// VansRouter's pickProxyPoolId(poolIds, strategy, providerId, targets).
//
// A missing or unusable pool resolves to "", which callers treat as a direct
// connection rather than an error.
func (h *ChatHandler) resolveNoAuthProxyPoolID(provider string, strat db.ProviderStrategy) string {
	return resolveProxyPoolID(h.Repo, provider, strat)
}

// resolveProxyPoolID is resolveNoAuthProxyPoolID for callers outside this
// package, so a dashboard probe inherits the same provider-level pool a chat
// request does.
func resolveProxyPoolID(repo *db.Repo, provider string, strat db.ProviderStrategy) string {
	if repo == nil {
		return ""
	}
	strategy := strings.TrimSpace(strat.RotateStrategy)
	if strategy == "" || strategy == "none" {
		if strat.ProxyPoolID != "" && strat.ProxyPoolID != "__none__" {
			return strat.ProxyPoolID
		}
		return ""
	}

	eligible, err := repo.EligibleProxyPoolIDs()
	if err != nil {
		log.Warn("proxy", "list proxy pools failed", "provider", provider, "error", err)
		return ""
	}
	return db.PickProxyPoolID(eligible, strat.TargetProxyPoolIds, strategy, provider)
}

// NewNoAuthConnectionData builds the virtual connection for a provider that
// authenticates with no user-supplied credential.
//
// The proxy pool is resolved here rather than left to the caller because a
// no-auth provider owns no connection row: this struct is the *only* carrier
// of its proxy configuration. Building it without ProxyPoolID silently sends
// every request out over the host's own IP even though the dashboard shows a
// pool attached — which is precisely the leak a pool exists to prevent.
func (h *ChatHandler) NewNoAuthConnectionData(provider, apiKey string) *ConnectionData {
	connData := &ConnectionData{APIKey: apiKey, AccessToken: apiKey}
	if h.Repo == nil {
		return connData
	}
	settings, err := h.Repo.GetSettings()
	if err != nil || settings == nil {
		return connData
	}
	if strat, ok := settings.ProviderStrategies[provider]; ok {
		connData.ProxyPoolID = h.resolveNoAuthProxyPoolID(provider, strat)
	}
	return connData
}

// GetProviderConfig returns the upstream configuration for a provider.
func (h *ChatHandler) GetProviderConfig(provider string, connData *ConnectionData) (*providers.ProviderConfig, error) {
	return h.getProviderConfig(provider, connData)
}

func (h *ChatHandler) getProviderConfig(provider string, connData *ConnectionData) (*providers.ProviderConfig, error) {
	var baseCfg *providers.ProviderConfig

	if connData != nil && connData.BaseURL != "" {
		if cfg, ok := providers.KnownProviders[provider]; ok {
			cloned := cfg
			cloned.BaseURL = connData.BaseURL
			baseCfg = &cloned
		} else {
			baseCfg = &providers.ProviderConfig{
				BaseURL:    connData.BaseURL,
				AuthHeader: constants.HeaderAuthorization,
				AuthScheme: constants.AuthSchemeBearer,
			}
		}
	} else if baseURL := providers.AccountScopedBaseURL(provider, connData.ProviderSpecificData); baseURL != "" {
		// Cloudflare Workers AI puts the account id in the URL path, so its base
		// URL is per-connection and cannot live in the static registry. Without
		// this the request went to /accounts//ai/v1/chat/completions and 404ed.
		cloned := providers.KnownProviders[provider]
		cloned.BaseURL = baseURL
		baseCfg = &cloned
	} else if cfg, ok := providers.KnownProviders[provider]; ok {
		// Clone config so per-request headers don't mutate global registry
		cloned := cfg
		baseCfg = &cloned
	} else {
		node, nodeData, err := h.Repo.GetProviderNodeByID(provider)
		if err != nil {
			return nil, fmt.Errorf("failed to look up provider node %s: %w", provider, err)
		}
		if node != nil && nodeData != nil && nodeData.BaseURL != "" {
			baseURL := nodeData.BaseURL
			if !strings.HasSuffix(baseURL, "/chat/completions") {
				if strings.HasSuffix(baseURL, "/v1") || strings.HasSuffix(baseURL, "/v1/") {
					baseURL = strings.TrimRight(baseURL, "/") + "/chat/completions"
				} else {
					baseURL = strings.TrimRight(baseURL, "/") + "/v1/chat/completions"
				}
			}
			baseCfg = &providers.ProviderConfig{
				BaseURL:    baseURL,
				AuthHeader: constants.HeaderAuthorization,
				AuthScheme: constants.AuthSchemeBearer,
			}
		}
	}

	if baseCfg == nil {
		return nil, fmt.Errorf("provider %q has no baseUrl in connection data and is not in KnownProviders", provider)
	}

	// Antigravity engines share one backend but two official client identities
	// (IDE vs CLI). The profile is a provider-wide setting: it says which official
	// client we imitate, which has nothing to do with the individual account, so
	// it is read once from settings rather than per connection. Resolving it into
	// a User-Agent here keeps every downstream caller (chat, quota, search)
	// presenting the same identity.
	if provider == "antigravity" {
		profile := providers.AntigravityProfileIDE
		if settings, err := h.Repo.GetSettings(); err == nil && settings != nil {
			profile = providers.NormalizeAntigravityClientProfile(settings.AntigravityClientProfile)
		}
		cloned := *baseCfg
		if cloned.StaticHeaders == nil {
			cloned.StaticHeaders = map[string]string{}
		} else {
			hdrs := make(map[string]string, len(cloned.StaticHeaders)+1)
			for k, v := range cloned.StaticHeaders {
				hdrs[k] = v
			}
			cloned.StaticHeaders = hdrs
		}
		cloned.StaticHeaders["User-Agent"] = providers.AntigravityUserAgent(profile)
		baseCfg = &cloned
	}

	// Check if this connection uses an Edge Relay Proxy Pool (Vercel, Cloudflare, Deno)
	if connData != nil {
		var relayURL string
		var noProxy string

		if connData.ProxyPoolID != "" {
			if pool, err := h.Repo.GetProxyPool(connData.ProxyPoolID); err == nil && pool != nil && pool.IsActive {
				if pool.Type == "vercel" || pool.Type == "cloudflare" || pool.Type == "deno" {
					relayURL = pool.NextURL()
					noProxy = pool.NoProxy
				}
			}
		}
		if relayURL == "" && connData.ProviderSpecificData != nil {
			if u, ok := connData.ProviderSpecificData["vercelRelayUrl"].(string); ok && u != "" {
				relayURL = u
				if np, ok := connData.ProviderSpecificData["connectionNoProxy"].(string); ok {
					noProxy = np
				}
			}
		}

		if relayURL != "" && !internalproxy.ShouldBypassNoProxy(baseCfg.BaseURL, noProxy) {
			cloned := *baseCfg
			cloned.StaticHeaders = internalproxy.BuildEdgeRelayHeaders(baseCfg.BaseURL, cloned.StaticHeaders)
			cloned.BaseURL = relayURL
			return &cloned, nil
		}
	}

	return baseCfg, nil
}

// ExtractAPIKey gets the API key from a connection's data.
func ExtractAPIKey(connData *ConnectionData) string {
	return extractAPIKey(connData)
}

func extractAPIKey(connData *ConnectionData) string {
	if connData.APIKey != "" {
		return connData.APIKey
	}
	if connData.AccessToken != "" {
		return connData.AccessToken
	}
	// Refresh-token-only connections (TwinMind's Firebase credential): the
	// refresh path runs after this point and swaps the stored refresh token for
	// a fresh access token, so returning the refresh token here just gives the
	// in-flight request something until the store persists the real one.
	return connData.RefreshToken
}

// NormalizeProviderToken normalizes credentials for providers with specific token requirements
// (e.g. Cline OAuth tokens require workos: prefix, whereas API keys ride plain Bearer).
func NormalizeProviderToken(provider, token string) string {
	if (provider == "cline" || provider == "clinepass") && token != "" {
		t := strings.TrimSpace(token)
		if !strings.HasPrefix(t, "workos:") && !strings.HasPrefix(t, "sk_") {
			return "workos:" + t
		}
		return t
	}
	return token
}

// GetClientForConnection returns an http.Client configured with ProxyPool transport if set.
func (h *ChatHandler) GetClientForConnection(connData *ConnectionData) *http.Client {
	return h.getClientForConnection(connData)
}

func (h *ChatHandler) getClientForConnection(connData *ConnectionData) *http.Client {
	return clientForConnection(h.Repo, h.Client, connData)
}

// ClientForConnection is the chat path's client builder for callers outside
// this package — the dashboard's account test and quota probes. They have to
// leave from the same egress a model call does: a pool that works for chat
// otherwise shows a dead credential (or the host IP leaks) the moment the
// operator tests or meters the row.
//
// provider matters only when the connection carries no pool of its own: the
// provider-level pool from Proxy Routing is inherited, exactly as the chat path
// inherits it.
func ClientForConnection(repo *db.Repo, base *http.Client, provider string, connData *ConnectionData) *http.Client {
	if connData == nil {
		return base
	}
	if connData.ProxyPoolID == "" && repo != nil && provider != "" {
		if settings, err := repo.GetSettings(); err == nil && settings != nil {
			if strat, ok := settings.ProviderStrategies[provider]; ok {
				inherited := *connData
				inherited.ProxyPoolID = resolveProxyPoolID(repo, provider, strat)
				connData = &inherited
			}
		}
	}
	return clientForConnection(repo, base, connData)
}

func clientForConnection(repo *db.Repo, base *http.Client, connData *ConnectionData) *http.Client {
	if connData == nil {
		return base
	}

	var proxyURLStr string
	var proxyType string
	var strictProxy bool
	var pool *db.ProxyPool

	// 1. Resolve from ProxyPool
	if connData.ProxyPoolID != "" && repo != nil {
		if p, err := repo.GetProxyPool(connData.ProxyPoolID); err == nil && p != nil && p.IsActive {
			pool = p
			proxyType = p.Type
			strictProxy = p.StrictProxy
		}
	}

	// A pool keeps rotating inside its own transport so a dead entry fails over
	// to a live one instead of failing the request. Handled before the
	// single-URL path below, which cannot fail over.
	if pool != nil && len(pool.URLs) > 0 && !isRelayType(proxyType) {
		return poolClientFor(base, pool)
	}
	if pool != nil {
		proxyURLStr = pool.NextURL()
	}

	// 2. Fallback to legacy connection proxy
	if proxyURLStr == "" {
		proxyEnabled := connData.ConnectionProxyEnabled
		proxyURL := connData.ConnectionProxyURL
		if !proxyEnabled && connData.ProviderSpecificData != nil {
			if en, ok := connData.ProviderSpecificData["connectionProxyEnabled"].(bool); ok {
				proxyEnabled = en
			}
			if u, ok := connData.ProviderSpecificData["connectionProxyUrl"].(string); ok {
				proxyURL = u
			}
			if sp, ok := connData.ProviderSpecificData["strictProxy"].(bool); ok {
				strictProxy = sp
			}
		}
		if proxyEnabled && proxyURL != "" {
			proxyURLStr = proxyURL
			proxyType = "http"
		}
	}

	if proxyURLStr == "" {
		// Falling back to the host's own IP is a routing decision the operator
		// cannot see from the dashboard, which keeps showing the pool attached.
		// Say it out loud so "why is my egress direct?" has an answer in the log.
		if connData.ProxyPoolID != "" {
			log.Warn("proxy", "configured pool not applied; request egresses directly",
				"pool", connData.ProxyPoolID, "reason", proxyPoolSkipReason(repo, connData.ProxyPoolID))
		}
		return base
	}

	parsedURL, err := url.Parse(proxyURLStr)
	if err != nil {
		log.Warn("proxy", "invalid proxy pool url", "pool", connData.ProxyPoolID, "url", proxyURLStr, "error", err)
		if strictProxy {
			log.Error("proxy", "strict proxy enabled but proxy url invalid", "url", proxyURLStr)
		}
		return base
	}

	// Edge Relays rewrite the request URL and add x-relay headers per request,
	// so they deliberately ride the standard client. Everything else that
	// NormalizeProxyURL accepts is a forward proxy and must get a proxied
	// transport; classifying by stored type alone is what let an "https" or
	// "socks5" pool egress over the host's own IP without a single warning.
	switch proxyType {
	case "vercel", "cloudflare", "deno":
		// fall through to the relay return below
	default:
		if isProxyScheme(parsedURL.Scheme) {
			proxyClientsMu.RLock()
			client, ok := proxyClients[proxyURLStr]
			proxyClientsMu.RUnlock()
			if ok {
				return client
			}

			proxyClientsMu.Lock()
			defer proxyClientsMu.Unlock()
			if client, ok = proxyClients[proxyURLStr]; ok {
				return client
			}

			baseTransport := http.DefaultTransport.(*http.Transport).Clone()
			if dialer, ok := proxyDialer(parsedURL); ok {
				// SOCKS proxies are negotiated by the dialer, not by the transport's
				// Proxy hook — http.Transport.Proxy only speaks HTTP CONNECT. Setting
				// both would send the SOCKS CONNECT to the SOCKS port as HTTP.
				baseTransport.Proxy = nil
				baseTransport.DialContext = dialer
			} else {
				baseTransport.Proxy = http.ProxyURL(parsedURL)
			}
			client = &http.Client{
				Transport: baseTransport,
				Timeout:   base.Timeout,
			}
			proxyClients[proxyURLStr] = client
			return client
		}
	}

	// For Edge Relays (vercel, cloudflare, deno), standard client is used because
	// URL rewriting and x-relay headers are handled at request time.
	return base
}

// isProxyScheme reports whether a URL scheme names a forward proxy this client
// can speak. It is what keeps a pool whose stored type drifted from its URL from
// silently egressing directly.
func isProxyScheme(scheme string) bool {
	switch scheme {
	case "http", "https", "socks5", "socks5h", "socks4":
		return true
	}
	return false
}

// proxyDialer returns a CONNECT-time dialer for SOCKS proxies. The second result
// is false for HTTP proxies, which use the transport's Proxy hook instead.
func proxyDialer(u *url.URL) (func(ctx context.Context, network, addr string) (net.Conn, error), bool) {
	scheme := strings.ToLower(u.Scheme)
	if !strings.HasPrefix(scheme, "socks") {
		return nil, false
	}
	// x/net/proxy reads credentials from the URL itself; strip them so the
	// address it dials is host:port.
	addr := u.Host
	var auth *proxy.Auth
	if u.User != nil {
		if pass, ok := u.User.Password(); ok {
			auth = &proxy.Auth{User: u.User.Username(), Password: pass}
		} else {
			auth = &proxy.Auth{User: u.User.Username()}
		}
	}
	d, err := proxy.SOCKS5("tcp", addr, auth, proxy.Direct)
	if err != nil {
		return nil, false
	}
	cd, ok := d.(proxy.ContextDialer)
	if !ok {
		return nil, false
	}
	return cd.DialContext, true
}

// isRelayType reports whether the pool is an Edge Relay rather than a forward
// proxy. Relays rewrite the request URL per request and carry no proxy address,
// so they never take the rotating transport.
func isRelayType(proxyType string) bool {
	switch proxyType {
	case "vercel", "cloudflare", "deno":
		return true
	}
	return false
}

// proxyPoolSkipReason explains why a configured pool did not produce a client.
// The distinction matters: a missing pool row is a deleted pool, an inactive one
// is a pool the health check failed (or that was paused), and an empty URL list
// is a pool that was stored without addresses.
func proxyPoolSkipReason(repo *db.Repo, poolID string) string {
	if repo == nil {
		return "pool not found"
	}
	pool, err := repo.GetProxyPool(poolID)
	if err != nil || pool == nil {
		return "pool not found"
	}
	if !pool.IsActive {
		return "pool is inactive (paused, or failed its last health check)"
	}
	if len(pool.URLs) == 0 {
		return "pool has no proxy URLs"
	}
	return "unknown"
}

// canonicalLockModel normalizes model names for providers sharing a backend
// quota/capacity pool (such as Antigravity gemini-3.8-flash-low/high -> gemini-3.8-flash-tiered).
func canonicalLockModel(provider, model string) string {
	if model == "" {
		return ""
	}
	if provider == "antigravity" {
		return translator.NormalizeAntigravityModel(model)
	}
	return model
}

// ApplyConnectionStrategy rotates candidate connections according to the provider's configured strategy.
func (h *ChatHandler) ApplyConnectionStrategy(provider string, conns []*models.ProviderConnection, strat db.ProviderStrategy) []*models.ProviderConnection {
	return h.applyConnectionStrategy(provider, conns, strat)
}

// applyConnectionStrategy rotates the whole pool, ignoring model locks. Used
// when there is no model to scope by (tests, pool-level inspection).
func (h *ChatHandler) applyConnectionStrategy(provider string, conns []*models.ProviderConnection, strat db.ProviderStrategy) []*models.ProviderConnection {
	return h.applyConnectionStrategyFor(provider, "", conns, strat)
}

// applyConnectionStrategyFor rotates over the accounts that can actually serve
// model. Ordering the locked ones too is not harmless: rotateConnectionsSticky
// writes lastUsedAt for the account it *chooses*, while the caller then skips
// that account because of the lock and serves a later one. The chosen account's
// timestamp advances without it ever serving, so it stops looking "oldest" and
// the walk hands the same free account every turn — with most of a large pool
// locked, one account serves everything and the rest never rotate (measured:
// 15 of 20 locked -> one account served 16 turns in a row, while prod showed
// 273 active accounts with only 1 ever used).
func (h *ChatHandler) applyConnectionStrategyFor(provider, model string, conns []*models.ProviderConnection, strat db.ProviderStrategy) []*models.ProviderConnection {
	if len(conns) <= 1 {
		return conns
	}

	if model != "" && h.Repo != nil {
		available := make([]*models.ProviderConnection, 0, len(conns))
		for _, c := range conns {
			if h.connectionLockedForModel(provider, c, model) {
				continue
			}
			if provider == "antigravity" && IsAntigravityModelBlocked(c.ID, model) {
				continue
			}
			available = append(available, c)
		}
		if len(available) > 0 {
			conns = available
		} else {
			// Everything is locked: keep the full list so the caller can report
			// the real reason instead of "no connections".
			return conns
		}
	}

	// Account rotation is a separate switch from proxy-pool rotation. When the
	// operator turns on Round Robin for a provider but leaves rotateStrategy at
	// its default, the pool setting must not decide how accounts rotate —
	// "sticky" for pools would otherwise pin every request to the same account.
	switch strat.AccountMode() {
	case "fill-first":
		// Priority order, no rotation: the historical default.
		return conns
	case "round-robin", "sticky":
		// Same sticky walk: round-robin is sticky with limit 1 (see
		// combo.go), sticky keeps one account for AccountStickyLimit requests.
		return h.rotateConnectionsSticky(provider, conns, strat.AccountStickyLimit())
	case "fastest":
		// Lowest measured latency first. Accounts that have never answered go
		// first so each one is sampled once and the ranking can self-correct.
		return orderConnectionsByLatency(conns)
	}

	strategy := strings.ToLower(strings.TrimSpace(strat.RotateStrategy))
	stickyLimit := strat.StickyLimit
	if strat.WantsAccountRoundRobin() {
		strategy = "round-robin"
		stickyLimit = strat.AccountStickyLimit()
	}

	switch strategy {
	case "round-robin", "roundrobin":
		if stickyLimit <= 0 {
			stickyLimit = 1
		}
		return h.rotateConnectionsSticky(provider, conns, stickyLimit)

	case "sticky":
		// Legacy pool value, kept working: same walk, honouring the limit.
		if stickyLimit <= 0 {
			stickyLimit = 1
		}
		return h.rotateConnectionsSticky(provider, conns, stickyLimit)

	default:
		// "none", "fallback", or empty: keep DB priority order
		return conns
	}
}

// orderConnectionsByLatency puts the account that starts answering soonest
// first. Connections that have never served a request (latency 0) are tried
// before the measured ones, otherwise a brand new account could never win a
// turn and stay unranked forever. Ties keep the DB priority order.
//
// Deliberate simplification: no cooldown or failure weighting here. An account
// that starts failing is demoted by the fallback path (it errors and the next
// connection is tried), not by this ranking; add health-aware scoring when
// accounts start flapping rather than dying outright.
func orderConnectionsByLatency(conns []*models.ProviderConnection) []*models.ProviderConnection {
	ordered := make([]*models.ProviderConnection, len(conns))
	copy(ordered, conns)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		aUnmeasured, bUnmeasured := a.LatencyMs <= 0, b.LatencyMs <= 0
		if aUnmeasured != bUnmeasured {
			return aUnmeasured
		}
		if !aUnmeasured && a.LatencyMs != b.LatencyMs {
			return a.LatencyMs < b.LatencyMs
		}
		return priorityOf(a) < priorityOf(b)
	})
	return ordered
}

// lastUsedTime parses a connection's lastUsedAt for chronological comparison.
//
// It must NOT be compared as a raw string: lastUsedAt is written with
// time.RFC3339Nano, which trims trailing zeros from the fractional second, so
// "….12345678Z" (780 ns) sorts *after* "….123456789Z" (789 ns) lexically while
// being genuinely earlier. Comparing strings therefore picks the newer account
// as "oldest" whenever the timestamps land in that shape — rare, but it
// silently stalls the rotation for one round each time it happens.
//
// ok is false when the value is empty or unparseable (a never-used account, or
// a row written by an older build); callers treat that as "oldest of all".
func lastUsedTime(conn *models.ProviderConnection) (time.Time, bool) {
	if conn == nil || conn.LastUsedAt == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, conn.LastUsedAt)
	if err != nil {
		// Fall back to the other precision in use (RFC3339 writes no fractional
		// part when the nanosecond field is zero).
		t, err = time.Parse(time.RFC3339, conn.LastUsedAt)
		if err != nil {
			return time.Time{}, false
		}
	}
	return t, true
}

// rotateConnectionsSticky orders conns so the account that should serve next is
// first. The choice follows VansRouter's auth.js: sort by lastUsedAt, stay on
// the most recent account while it has served fewer than stickyLimit requests,
// otherwise hand over to the least recently used one.
//
// The state lives in the providerConnections row, not in memory, so a restart
// does not reset the rotation to the highest-priority account and starve the
// rest. lastUsedAt is written here rather than by the caller so the ordering and
// the bookkeeping cannot disagree.
func (h *ChatHandler) rotateConnectionsSticky(provider string, conns []*models.ProviderConnection, stickyLimit int) []*models.ProviderConnection {
	if len(conns) <= 1 {
		return conns
	}
	if stickyLimit <= 0 {
		stickyLimit = 1
	}

	// Without a Repo there is nowhere to persist lastUsedAt — the nop handler and
	// some tests run this way — so fall back to rotating by index in memory.
	// That order resets on restart, which is why it is not the default path.
	if h.Repo == nil {
		return h.rotateConnectionsInMemory(provider, conns, stickyLimit)
	}

	// Sort by recency. Never-used connections sort last so they claim a turn
	// before anyone who has already served. Comparison is on parsed instants,
	// not the RFC3339Nano strings (see lastUsedTime).
	byOldest := make([]*models.ProviderConnection, len(conns))
	copy(byOldest, conns)
	sort.SliceStable(byOldest, func(i, j int) bool {
		a, b := byOldest[i], byOldest[j]
		ta, aOK := lastUsedTime(a)
		tb, bOK := lastUsedTime(b)
		if !aOK && !bOK {
			return priorityOf(a) < priorityOf(b)
		}
		if !aOK {
			return true
		}
		if !bOK {
			return false
		}
		if !ta.Equal(tb) {
			return ta.Before(tb)
		}
		return priorityOf(a) < priorityOf(b)
	})

	// Stay put while the current account still has budget in its run. "Current"
	// is the most recently used; if that one just handed over, it is the oldest
	// that goes next.
	var chosen *models.ProviderConnection
	mostRecent := byOldest[len(byOldest)-1]
	if mostRecent != nil && mostRecent.LastUsedAt != "" && mostRecent.ConsecutiveUseCount < stickyLimit {
		chosen = mostRecent
	} else {
		chosen = byOldest[0]
	}

	if chosen != nil && h.Repo != nil {
		// One write records both the timestamp and the run length: SQLite bumps
		// consecutiveUseCount, and a handover resets it so the new account starts
		// its own run. Doing the arithmetic here as well would double-count, and
		// the in-memory copy is a stale snapshot by the next request anyway.
		handover := chosen != mostRecent || chosen.LastUsedAt == ""
		if err := h.Repo.UpdateConnectionLastUsed(chosen.ID, handover); err != nil {
			log.Warn("round-robin", "not recorded; rotation will repeat this account",
				"provider", provider, "connection", chosen.ID, "error", err)
		}
		// Keep the caller's copy consistent with what was just written, so a
		// second call in the same request does not repeat the same account.
		chosen.LastUsedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if handover {
			chosen.ConsecutiveUseCount = 1
		} else {
			chosen.ConsecutiveUseCount++
		}
	}

	// Put the chosen connection first and keep the rest in their existing order,
	// so a caller that walks the slice falls back predictably.
	rotated := make([]*models.ProviderConnection, 0, len(conns))
	if chosen != nil {
		rotated = append(rotated, chosen)
	}
	for _, c := range conns {
		if chosen == nil || c.ID != chosen.ID {
			rotated = append(rotated, c)
		}
	}
	return rotated
}

// rotateConnectionsInMemory advances a per-provider index, used only when there
// is no Repo to persist to. The state is lost on restart.
func (h *ChatHandler) rotateConnectionsInMemory(provider string, conns []*models.ProviderConnection, stickyLimit int) []*models.ProviderConnection {
	h.stickyMu.Lock()
	defer h.stickyMu.Unlock()
	if h.stickyState == nil {
		h.stickyState = make(map[string]*comboStickyState)
	}

	key := "conn:" + provider
	state, exists := h.stickyState[key]
	if !exists {
		state = &comboStickyState{Index: 0, ConsecutiveUseCount: 0}
		h.stickyState[key] = state
	}

	servingIndex := state.Index % len(conns)
	state.ConsecutiveUseCount++
	if state.ConsecutiveUseCount >= stickyLimit {
		state.Index = (servingIndex + 1) % len(conns)
		state.ConsecutiveUseCount = 0
	}
	state.ServingIndex = servingIndex

	rotated := make([]*models.ProviderConnection, len(conns))
	for i := range conns {
		rotated[i] = conns[(servingIndex+i)%len(conns)]
	}
	return rotated
}

// priorityOf reads a connection's priority, treating an unset value as lowest.
func priorityOf(c *models.ProviderConnection) int {
	if c == nil || c.Priority == nil {
		return 999999
	}
	return *c.Priority
}

// ResetConnectionState clears rotation state for a provider (or all providers if provider="").
func (h *ChatHandler) ResetConnectionState(provider string) {
	h.stickyMu.Lock()
	defer h.stickyMu.Unlock()
	if h.stickyState == nil {
		return
	}
	if provider == "" {
		for k := range h.stickyState {
			if strings.HasPrefix(k, "conn:") {
				delete(h.stickyState, k)
			}
		}
		return
	}
	delete(h.stickyState, "conn:"+provider)
}
