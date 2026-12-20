package dashboard

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// DeepAI rotates and retires model ids, so importing its live catalogue must
// also drop previously imported ids that are no longer listed. Otherwise the
// router keeps advertising dead ids (and their stale 0/0 limits) after every
// import. Custom models are not in the live catalogue and must survive.
func TestDeepAIImportPrunesRetiredModels(t *testing.T) {
	_, repo, r := setupTestDashboard(t)

	if _, err := repo.DB().Exec(
		`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt)
		 VALUES ('dai-1','deepai','apikey','DeepAI',1,1,?,?,?)`,
		`{"apiKey":"sk-test"}`, "2026-07-18T00:00:00Z", "2026-07-18T00:00:00Z",
	); err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	for id, owner := range map[string]string{"keep": "imported", "retired": "imported", "mine": "custom"} {
		if err := repo.AddCachedModelWithName("dai", id, "llm", owner, ""); err != nil {
			t.Fatalf("seed cached model %s: %v", id, err)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"id":"keep","contextWindow":320000,"maxTokens":131072},{"id":"fresh","contextWindow":320000,"maxTokens":64000}],"default":"keep"}`))
	}))
	defer srv.Close()
	old := knownModelFetchers["deepai"]
	patched := old
	patched.url = srv.URL
	knownModelFetchers["deepai"] = patched
	defer func() { knownModelFetchers["deepai"] = old }()

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/dashboard/providers/deepai/models?save=1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("import status = %d, want 200 (%s)", w.Code, w.Body.String())
	}

	models, err := repo.ListCachedModels("dai")
	if err != nil {
		t.Fatalf("list cached: %v", err)
	}
	got := map[string]bool{}
	for _, m := range models {
		got[m.ModelID] = true
	}
	if !got["keep"] || !got["fresh"] {
		t.Errorf("live models missing after import: %v", got)
	}
	if got["retired"] {
		t.Error("retired imported model survived the import")
	}
	if !got["mine"] {
		t.Error("custom model was pruned; only imported rows may be removed")
	}
}
