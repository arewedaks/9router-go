package executor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"9router/proxy/internal/providers"
)

// writeAttestStub drops a stand-in for the vendor's attestation helper: it
// reads one request line and answers with the hex it was given, which is the
// same contract (one JSON line in, one proof line out).
func writeAttestStub(t *testing.T, answer string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "attest-stub")
	script := "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '" + answer + "'\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	return path
}

const stubProof = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

// TestParseDeepAICheckIn pins the vendor's own validation: only a 32-character
// lowercase-hex nonce with a positive lifetime is a check-in. A body that is not
// one must not be echoed back as a nonce.
func TestParseDeepAICheckIn(t *testing.T) {
	const nonce = "0123456789abcdef0123456789abcdef"

	got, secs := parseDeepAICheckIn([]byte(`{"check_in":{"nonce":"` + nonce + `","seconds":600},"enabled":true}`))
	if got != nonce || secs != 600 {
		t.Errorf("valid check-in parsed as %q/%d", got, secs)
	}

	for name, body := range map[string]string{
		"too short":     `{"check_in":{"nonce":"abc","seconds":600}}`,
		"uppercase hex": `{"check_in":{"nonce":"0123456789ABCDEF0123456789ABCDEF","seconds":600}}`,
		"non-hex":       `{"check_in":{"nonce":"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz","seconds":600}}`,
		"no seconds":    `{"check_in":{"nonce":"` + nonce + `","seconds":0}}`,
		"no check_in":   `{"enabled":true}`,
		"not json":      `not json at all`,
	} {
		if got, _ := parseDeepAICheckIn([]byte(body)); got != "" {
			t.Errorf("%s: parsed a nonce %q, want none", name, got)
		}
	}
}

// TestDeepAIProofValue proves the helper contract and its failure modes. The
// proof is never generated here — it comes from the operator's helper, and every
// way of not having one degrades to "send no Proof header" rather than an error.
func TestDeepAIProofValue(t *testing.T) {
	request := map[string]any{"n": "nonce", "b": "digest"}

	t.Run("no helper configured", func(t *testing.T) {
		t.Setenv(DeepAIAttestHelperEnv, "")
		if _, ok := deepAIProofValue(request); ok {
			t.Error("a proof appeared with no helper configured")
		}
	})

	t.Run("helper answers", func(t *testing.T) {
		t.Setenv(DeepAIAttestHelperEnv, writeAttestStub(t, stubProof))
		got, ok := deepAIProofValue(request)
		if !ok || got != stubProof {
			t.Errorf("proof = %q/%v, want %q/true", got, ok, stubProof)
		}
	})

	t.Run("helper answers nonsense", func(t *testing.T) {
		t.Setenv(DeepAIAttestHelperEnv, writeAttestStub(t, "not-a-proof"))
		if _, ok := deepAIProofValue(request); ok {
			t.Error("a non-proof answer was accepted")
		}
	})

	t.Run("helper missing", func(t *testing.T) {
		t.Setenv(DeepAIAttestHelperEnv, filepath.Join(t.TempDir(), "absent"))
		if _, ok := deepAIProofValue(request); ok {
			t.Error("a proof appeared with no helper binary")
		}
	})
}

// TestDeepAITheosRequest covers both transports: an edge relay carries the
// check-in on its own path header, and a direct lane derives /theos from the
// chat base.
func TestDeepAITheosRequest(t *testing.T) {
	direct := &providers.ProviderConfig{BaseURL: "https://api.deepai.org/deepai_code/chat/completions"}
	url, _, ok := deepAITheosRequest(direct)
	if !ok || url != "https://api.deepai.org/deepai_code/theos" {
		t.Errorf("direct /theos url = %q/%v", url, ok)
	}

	relayed := &providers.ProviderConfig{
		BaseURL:       "https://relay.example.dev",
		StaticHeaders: map[string]string{"x-relay-target": "https://api.deepai.org", "x-relay-path": "/deepai_code/chat/completions"},
	}
	url, headers, ok := deepAITheosRequest(relayed)
	if !ok || url != "https://relay.example.dev" {
		t.Errorf("relayed /theos url = %q/%v", url, ok)
	}
	if headers["x-relay-path"] != "/deepai_code/theos" {
		t.Errorf("relayed /theos path = %q, want /deepai_code/theos", headers["x-relay-path"])
	}
	if headers["x-relay-target"] != "https://api.deepai.org" {
		t.Errorf("relay target must be preserved, got %q", headers["x-relay-target"])
	}
}

// TestApplyDeepAIProof_CheckInThenTag is the lane-8 shape end to end: the model
// call is tagged with a proof over the body it sends, the check-in is renewed
// once through /theos carrying the beacon, and a second call reuses the cached
// nonce instead of checking in again.
func TestApplyDeepAIProof_CheckInThenTag(t *testing.T) {
	ResetDeepAICheckIns()
	t.Setenv(DeepAIAttestHelperEnv, writeAttestStub(t, stubProof))

	const nonce = "0123456789abcdef0123456789abcdef"
	var theosCalls int
	var theosHeaders http.Header
	var theosPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/theos") {
			theosCalls++
			theosHeaders = r.Header.Clone()
			theosPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"check_in":{"nonce":"` + nonce + `","seconds":600},"enabled":true}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[]}`))
	}))
	defer server.Close()

	newReq := func() *Request {
		return &Request{
			Ctx:          context.Background(),
			Client:       server.Client(),
			APIKey:       "dai-key",
			ConnectionID: "conn-1",
			Body:         []byte(`{"model":"glm-5.3-flash","messages":[]}`),
			Config: &providers.ProviderConfig{
				BaseURL:    server.URL + "/deepai_code/chat/completions",
				AuthHeader: "Api-Key",
				AuthScheme: "raw",
			},
		}
	}

	first := newReq()
	applyDeepAIHeaders(first)
	applyDeepAIProof(first.Ctx, first)

	if theosPath != "/deepai_code/theos" {
		t.Errorf("check-in went to %q, want /deepai_code/theos", theosPath)
	}
	if got := theosHeaders.Get(DeepAIBeaconHeader); !strings.HasPrefix(got, "v="+DeepAIClientVersion+";up=") {
		t.Errorf("beacon = %q, want v=%s;up=...", got, DeepAIClientVersion)
	}
	if got := theosHeaders.Get(DeepAIProofHeader); got != stubProof {
		t.Errorf("check-in proof = %q, want the helper answer", got)
	}
	if got := theosHeaders.Get(DeepAICheckInHeader); got != "" {
		t.Errorf("a first check-in presents no nonce, got %q", got)
	}
	if got := first.Config.StaticHeaders[DeepAIProofHeader]; got != stubProof {
		t.Errorf("model call proof = %q, want the helper answer", got)
	}
	// Only /theos carries the check-in; a model call carries the proof alone.
	if got := first.Config.StaticHeaders[DeepAICheckInHeader]; got != "" {
		t.Errorf("model call must not carry %s, got %q", DeepAICheckInHeader, got)
	}

	second := newReq()
	applyDeepAIHeaders(second)
	applyDeepAIProof(second.Ctx, second)
	if theosCalls != 1 {
		t.Errorf("check-in ran %d times, want 1 (the nonce is cached)", theosCalls)
	}
	if got := second.Config.StaticHeaders[DeepAIProofHeader]; got != stubProof {
		t.Errorf("second model call proof = %q, want the helper answer", got)
	}
}

// TestApplyDeepAIProof_NoHelperStillForwards proves a lane-8 build without the
// attestation helper still sends the call — the header is simply absent, which
// is the state the vendor's own client is in while its helper is down.
func TestApplyDeepAIProof_NoHelperStillForwards(t *testing.T) {
	ResetDeepAICheckIns()
	t.Setenv(DeepAIAttestHelperEnv, "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"check_in":{"nonce":"0123456789abcdef0123456789abcdef","seconds":600}}`))
	}))
	defer server.Close()

	req := &Request{
		Ctx:          context.Background(),
		Client:       server.Client(),
		APIKey:       "dai-key",
		ConnectionID: "conn-2",
		Body:         []byte(`{"model":"glm-5.3-flash","messages":[]}`),
		Config:       &providers.ProviderConfig{BaseURL: server.URL + "/chat/completions"},
	}
	applyDeepAIProof(req.Ctx, req)

	if got := req.Config.StaticHeaders[DeepAIProofHeader]; got != "" {
		t.Errorf("proof = %q with no helper, want none", got)
	}
}
