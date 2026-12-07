package executor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"9router/proxy/internal/proxy"
)

// Gate tokens the OpenCode free lane answers with. Matched as tokens, not
// prose: the message has been reworded before.
const (
	openCodeUsageLimitToken = "FreeUsageLimitError"
	openCodeRefusalToken    = "FreeTierError"
)

// forwardOpenCodeRotating sends one free-lane request and, when the gate
// refuses it on session grounds, rotates the upstream session and repeats once.
//
// The rotation has to happen on the response, not only on the error: the gate
// answers 429 FreeUsageLimitError as an ordinary HTTP response, so a wrapper
// that inspected only send()'s error never rotated and every later request on
// that connection inherited the spent session. The retry goes back through send
// (the stealth TLS path) rather than a plain HTTP replay: a plain replay drops
// the Bun ClientHello and is refused with 403 FreeTierError even when the budget
// is fine. It also re-resolves the proxy, so the retry can leave through a
// different pool entry than the one that was refused.
func forwardOpenCodeRotating(ctx context.Context, send func() (*http.Response, error),
	rotate func()) (*http.Response, error) {

	resp, err := send()
	if err != nil {
		var ue *proxy.UpstreamError
		if !errors.As(err, &ue) || !isOpenCodeGateBody(ue.StatusCode, ue.Body) {
			return nil, err
		}
		if rotate != nil {
			rotate()
		}
		return send()
	}
	if !gateRefusalStatus(resp.StatusCode) {
		return resp, nil
	}

	// Read and put the body back: a 429/403 that turns out not to be the gate's
	// verdict must reach the caller exactly as upstream sent it.
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if readErr != nil || !isOpenCodeGateBody(resp.StatusCode, body) {
		return resp, nil
	}
	resp.Body.Close()

	if rotate != nil {
		rotate()
	}
	if ctx != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
	}
	return send()
}

func gateRefusalStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusForbidden
}

// isOpenCodeGateBody reports whether a 429/403 body carries a gate token: a
// spent session budget (FreeUsageLimitError) or a refused request identity
// (FreeTierError). Both mean the session this request travelled on is done; only
// the identity refusal is terminal for the egress, and the caller still gets the
// real error when the retry brings it back.
func isOpenCodeGateBody(status int, body []byte) bool {
	if !gateRefusalStatus(status) {
		return false
	}
	s := string(body)
	return strings.Contains(s, openCodeUsageLimitToken) || strings.Contains(s, openCodeRefusalToken)
}
