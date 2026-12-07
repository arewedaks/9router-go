package oauth

import (
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// agy-acp rides the antigravity Google client but must never write an
// antigravity row: the flow carries its own provider and loopback path.
func TestAGYACPAuthorize_UsesOwnCallbackAndProvider(t *testing.T) {
	h := &OAuthHandler{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/oauth/agy-acp/authorize", nil)

	h.HandleAGYACPAuthorize(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		AuthURL     string `json:"authUrl"`
		State       string `json:"state"`
		RedirectURI string `json:"redirectUri"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	parsed, err := url.Parse(out.AuthURL)
	if err != nil {
		t.Fatalf("parse authUrl: %v", err)
	}
	if got := parsed.Query().Get("client_id"); got == "" {
		t.Error("missing client_id")
	}
	if !strings.HasSuffix(out.RedirectURI, "/oauth/agy-acp/callback") {
		t.Errorf("redirectUri = %q, want the agy-acp callback", out.RedirectURI)
	}

	flow, ok := takeAntigravityFlow(out.State)
	if !ok {
		t.Fatal("pending flow was not stored")
	}
	if flow.provider != "agy-acp" {
		t.Errorf("flow provider = %q, want agy-acp (an antigravity row would be written)", flow.provider)
	}
}
