package dashboard

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"9router/proxy/internal/db"
	"9router/proxy/internal/models"
)

// TestQuotaClientLeavesThroughProxyPool proves a quota read egresses through
// the provider's proxy pool, the same way a model call does. The pool points at
// a local stand-in proxy that answers the request itself, so a direct client
// (which would have to resolve the upstream host) can never produce this reply.
func TestQuotaClientLeavesThroughProxyPool(t *testing.T) {
	h, repo, _ := setupTestDashboard(t)

	var proxied bool
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = true
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer proxySrv.Close()

	pool, err := repo.InsertProxyPool(db.ProxyPoolData{
		Name:     "local-proxy",
		ProxyURL: proxySrv.URL,
		Type:     "http",
	})
	if err != nil {
		t.Fatalf("insert pool: %v", err)
	}
	poolID, _ := pool["id"].(string)
	if err := repo.SetProviderStrategy("openai", db.ProviderStrategy{ProxyPoolID: poolID, RotateStrategy: "none"}); err != nil {
		t.Fatalf("set strategy: %v", err)
	}

	client := h.quotaClientFor(&models.ProviderConnection{
		ID:       "conn-quota",
		Provider: "openai",
		Data:     `{"apiKey":"k"}`,
	})
	resp, err := client.Get("http://upstream-does-not-resolve.invalid/v1/usage")
	if err != nil {
		t.Fatalf("quota client did not reach the pool: %v", err)
	}
	resp.Body.Close()
	if !proxied {
		t.Fatal("quota request egressed directly instead of through the proxy pool")
	}
}

// TestTestClientLeavesThroughProxyPool pins the account-test path: a probe must
// leave from the same egress a model call does, or a pool-only account reports
// a dead credential while chat serves it fine.
func TestTestClientLeavesThroughProxyPool(t *testing.T) {
	h, repo, _ := setupTestDashboard(t)

	var proxied bool
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = true
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer proxySrv.Close()

	pool, err := repo.InsertProxyPool(db.ProxyPoolData{
		Name:     "local-probe-proxy",
		ProxyURL: proxySrv.URL,
		Type:     "http",
	})
	if err != nil {
		t.Fatalf("insert pool: %v", err)
	}
	poolID, _ := pool["id"].(string)
	if err := repo.SetProviderStrategy("openrouter", db.ProviderStrategy{ProxyPoolID: poolID, RotateStrategy: "none"}); err != nil {
		t.Fatalf("set strategy: %v", err)
	}

	client := h.httpClientForTestConn("openrouter", map[string]any{"apiKey": "k"})
	resp, err := client.Get("http://upstream-does-not-resolve.invalid/api/v1/key")
	if err != nil {
		t.Fatalf("probe client did not reach the pool: %v", err)
	}
	resp.Body.Close()
	if !proxied {
		t.Fatal("account probe egressed directly instead of through the proxy pool")
	}
}
