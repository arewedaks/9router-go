package dashboard

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// OpenCode publishes limits as a nested object, not flat fields. The fetcher
// used to read only flat context_length/context_window, so every OpenCode model
// imported with ContextLength=0 and MaxOutput=0.
func TestOpencodeModelFetchReadsNestedLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[` +
			`{"id":"big-pickle","name":"Big Pickle","limit":{"context":200000,"input":160000,"output":32000}},` +
			`{"id":"deepseek-v4.1-flash-free","name":"DeepSeek","limit":{"context":200000,"output":32000}}` +
			`]}`))
	}))
	defer srv.Close()

	orig, had := knownModelFetchers["opencode"]
	f := orig
	f.url = srv.URL
	knownModelFetchers["opencode"] = f
	defer func() {
		if had {
			knownModelFetchers["opencode"] = orig
		} else {
			delete(knownModelFetchers, "opencode")
		}
	}()

	h, _, _ := setupTestDashboard(t)
	res, err := h.fetchUpstreamModels("opencode", "", 10*time.Second)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(res.Models) != 2 {
		t.Fatalf("models = %d, want 2", len(res.Models))
	}
	if res.Models[0].ContextLength != 200000 || res.Models[0].MaxOutput != 32000 {
		t.Errorf("big-pickle limits = (%d, %d), want (200000, 32000)", res.Models[0].ContextLength, res.Models[0].MaxOutput)
	}
	if res.Models[1].ContextLength != 200000 || res.Models[1].MaxOutput != 32000 {
		t.Errorf("deepseek limits = (%d, %d), want (200000, 32000)", res.Models[1].ContextLength, res.Models[1].MaxOutput)
	}
}
