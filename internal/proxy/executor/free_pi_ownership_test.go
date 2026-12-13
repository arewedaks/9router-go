package executor

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"9router/proxy/internal/proxy"
)

// stubbedVersionClient pins GET /client-version so the replay tests stay off
// the network and can tell a refresh apart from a memo hit.
type stubbedVersionClient struct {
	latest string
	hits   atomic.Int32
}

func (s *stubbedVersionClient) RoundTrip(*http.Request) (*http.Response, error) {
	s.hits.Add(1)
	body := `{"latest":"` + s.latest + `","min":"` + s.latest + `"}`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func stubFreePiVersion(t *testing.T, latest string) *stubbedVersionClient {
	t.Helper()
	stub := &stubbedVersionClient{latest: latest}
	freePiVersionMu.Lock()
	oldClient, oldCache, oldExpiry := freePiVersionClient, freePiVersionCache, freePiVersionExpiry
	freePiVersionClient = &http.Client{Transport: stub}
	freePiVersionCache, freePiVersionExpiry = "", time.Time{}
	freePiVersionMu.Unlock()
	t.Cleanup(func() {
		freePiVersionMu.Lock()
		freePiVersionClient, freePiVersionCache, freePiVersionExpiry = oldClient, oldCache, oldExpiry
		freePiVersionMu.Unlock()
	})
	return stub
}

// The refusal is a 200 whose assistant content is the notice and whose usage is
// zero: it must not be handed to the client as the model's answer. The account
// is healthy, so the same account is retried once on a different session.
func TestFreePiForward_OwnershipRefusalReplaysOnFreshSession(t *testing.T) {
	stubFreePiVersion(t, "0.9.0")
	resetFreePiCooldownsForTest()

	var calls atomic.Int32
	var sessions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessions = append(sessions, r.Header.Get("x-session-id"))
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"This conversation belongs to another user/session."},"finish_reason":"stop"}],"usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}}`)
			return
		}
		_, _ = io.WriteString(w, freePiJSONCompletion)
	}))
	defer srv.Close()

	req := freePiTestRequest(t, srv, freePiTestToken("user_owned"), nil, false)
	rec := httptest.NewRecorder()

	if err := ForwardFreePi(rec, req); err != nil {
		t.Fatalf("ForwardFreePi: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls = %d, want 2 (refusal + one replay)", calls.Load())
	}
	if len(sessions) == 2 && sessions[0] == sessions[1] {
		t.Errorf("replay reused x-session-id %q; the conversation is claimed by that session", sessions[0])
	}
	if !strings.Contains(rec.Body.String(), `"content":"hi"`) {
		t.Errorf("client did not receive the replayed completion: %s", rec.Body.String())
	}
}

// A second refusal means the conversation really is gone: report it, don't loop
// and don't write the notice as a success.
func TestFreePiForward_OwnershipRefusalTwiceIsA403(t *testing.T) {
	stubFreePiVersion(t, "0.9.0")
	resetFreePiCooldownsForTest()

	notice := `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"This conversation belongs to another user/session."},"finish_reason":"stop"}],"usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}}`
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, notice)
	}))
	defer srv.Close()

	req := freePiTestRequest(t, srv, freePiTestToken("user_owned2"), nil, false)
	rec := httptest.NewRecorder()

	err := ForwardFreePi(rec, req)
	var ue *proxy.UpstreamError
	if !asUpstreamError(err, &ue) {
		t.Fatalf("error = %v, want an upstream error", err)
	}
	if ue.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", ue.StatusCode)
	}
	if calls.Load() != 2 {
		t.Errorf("upstream calls = %d, want exactly 2 (one retry, no loop)", calls.Load())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("a refusal must not be written as a success: %q", rec.Body.String())
	}
}

// Streaming shape of the same refusal: the notice arrives as an SSE delta with
// a zero-usage stop chunk. The peek must catch it before text/event-stream is
// committed, otherwise the notice becomes the visible answer.
func TestFreePiForward_OwnershipRefusalReplaysStream(t *testing.T) {
	stubFreePiVersion(t, "0.9.0")
	resetFreePiCooldownsForTest()

	const noticeStream = "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"This conversation belongs to another user/session.\"},\"finish_reason\":null}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"choices\":[],\"usage\":{\"prompt_tokens\":0,\"completion_tokens\":0,\"total_tokens\":0}}\n\ndata: [DONE]\n\n"

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, noticeStream)
			return
		}
		_, _ = io.WriteString(w, freePiSSEStream)
	}))
	defer srv.Close()

	req := freePiTestRequest(t, srv, freePiTestToken("user_owned_stream"), nil, true)
	rec := httptest.NewRecorder()

	if err := ForwardFreePi(rec, req); err != nil {
		t.Fatalf("ForwardFreePi: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls = %d, want 2", calls.Load())
	}
	body := rec.Body.String()
	if strings.Contains(body, "belongs to another") {
		t.Errorf("refusal was streamed to the client: %s", body)
	}
	if !strings.Contains(body, `"content":"hi"`) {
		t.Errorf("replayed stream missing: %s", body)
	}
}

// 426 means the minimum moved after our value resolved. Refresh the memo and
// retry once, so the account keeps working without an operator restart.
func TestFreePiForward_426RefreshesVersionOnce(t *testing.T) {
	stub := stubFreePiVersion(t, "0.9.9")
	resetFreePiCooldownsForTest()

	var calls atomic.Int32
	var versions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		versions = append(versions, r.Header.Get("x-client-version"))
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusUpgradeRequired)
			_, _ = io.WriteString(w, `{"code":"upgrade_required","message":"cli too old"}`)
			return
		}
		_, _ = io.WriteString(w, freePiJSONCompletion)
	}))
	defer srv.Close()

	req := freePiTestRequest(t, srv, freePiTestToken("user_426"), nil, false)
	rec := httptest.NewRecorder()

	if err := ForwardFreePi(rec, req); err != nil {
		t.Fatalf("ForwardFreePi: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls = %d, want 2", calls.Load())
	}
	if stub.hits.Load() < 2 {
		t.Errorf("client version was not re-read after 426 (hits = %d)", stub.hits.Load())
	}
	if len(versions) == 2 && versions[1] != "0.9.9" {
		t.Errorf("retry sent x-client-version %q, want the refreshed 0.9.9", versions[1])
	}
	if !strings.Contains(rec.Body.String(), `"content":"hi"`) {
		t.Errorf("client did not receive the retried completion: %s", rec.Body.String())
	}
}

// A manual pin is authoritative: the operator asked for that exact value, so a
// 426 is surfaced rather than retried behind their back.
func TestFreePiForward_426WithManualPinIsSurfaced(t *testing.T) {
	stub := stubFreePiVersion(t, "0.9.9")
	resetFreePiCooldownsForTest()

	var calls atomic.Int32
	var version string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		version = r.Header.Get("x-client-version")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUpgradeRequired)
		_, _ = io.WriteString(w, `{"code":"upgrade_required","message":"cli too old"}`)
	}))
	defer srv.Close()

	req := freePiTestRequest(t, srv, freePiTestToken("user_pin"),
		map[string]any{"freePiClientVersionOverride": "0.6.18"}, false)
	rec := httptest.NewRecorder()

	err := ForwardFreePi(rec, req)
	var ue *proxy.UpstreamError
	if !asUpstreamError(err, &ue) {
		t.Fatalf("error = %v, want the 426 surfaced", err)
	}
	if ue.StatusCode != http.StatusUpgradeRequired {
		t.Errorf("status = %d, want 426", ue.StatusCode)
	}
	if calls.Load() != 1 {
		t.Errorf("upstream calls = %d, want 1: a pin is not retried", calls.Load())
	}
	if version != "0.6.18" {
		t.Errorf("x-client-version = %q, want the pinned 0.6.18", version)
	}
	if stub.hits.Load() != 0 {
		t.Errorf("live catalogue consulted for a pinned version (hits = %d)", stub.hits.Load())
	}
}

// The same notice with real billed tokens is a model quoting it, not a refusal.
func TestFreePiOwnershipRefusalBodyRequiresZeroUsage(t *testing.T) {
	quoted := `{"choices":[{"message":{"content":"This conversation belongs to another user/session."}}],"usage":{"prompt_tokens":12,"completion_tokens":8,"total_tokens":20}}`
	if got := freePiOwnershipRefusalBody([]byte(quoted)); got != "" {
		t.Errorf("billed answer was treated as a refusal: %q", got)
	}
	real := `{"choices":[{"message":{"content":"This conversation belongs to another user/session."}}],"usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}}`
	if got := freePiOwnershipRefusalBody([]byte(real)); !strings.Contains(got, "belongs to another") {
		t.Errorf("zero-usage notice not recognised: %q", got)
	}
	if got := freePiOwnershipRefusalBody([]byte(freePiJSONCompletion)); got != "" {
		t.Errorf("normal completion treated as a refusal: %q", got)
	}
}

// Step 0 must be the plain account id, so ordinary requests stay byte-identical
// to what shipped before the variant existed.
func TestFreePiSessionVariantKeepsStepZeroStable(t *testing.T) {
	base := FreePiSessionID(freePiTestToken("user_variant"))
	if base == "" {
		t.Fatal("empty session id")
	}
	if got := freePiSessionVariant(base, 0); got != base {
		t.Errorf("variant step 0 = %q, want the base %q", got, base)
	}
	if got := freePiSessionVariant(base, 1); got == base {
		t.Error("variant step 1 must differ from the base")
	}
	if freePiSessionVariant(base, 1) != freePiSessionVariant(base, 1) {
		t.Error("variants must be deterministic")
	}
}
