package oauth

import "net/http"

// agy-acp signs in with the same Google consumer OAuth client antigravity uses
// (the agy CLI accepts those tokens), but it stores its own connection rows:
// a login here never writes an antigravity row and vice versa. Sharing one
// account between the two providers stays an explicit per-connection
// `sourceConnection` reference, which resolveACPCredentials honours.
//
// The flow itself is the antigravity one (PKCE, loopback redirect, pasted
// callback URL fallback); only the provider id — and therefore the connection
// prefix `agcpy-` — differs.

// HandleAGYACPAuthorize starts the Google consent flow for agy-acp.
// GET /api/oauth/agy-acp/authorize
func (h *OAuthHandler) HandleAGYACPAuthorize(w http.ResponseWriter, r *http.Request) {
	h.startGoogleAuthorize(w, r, "agy-acp", "/oauth/agy-acp/callback")
}

// HandleAGYACPExchange finishes the flow and stores an agy-acp connection that
// carries its own accessToken/refreshToken.
// POST /api/oauth/agy-acp/exchange
func (h *OAuthHandler) HandleAGYACPExchange(w http.ResponseWriter, r *http.Request) {
	h.finishGoogleExchange(w, r, "agy-acp")
}

// HandleAGYACPCallback is the browser redirect target for the loopback flow.
// GET /oauth/agy-acp/callback
func (h *OAuthHandler) HandleAGYACPCallback(w http.ResponseWriter, r *http.Request) {
	h.finishGoogleCallback(w, r)
}
