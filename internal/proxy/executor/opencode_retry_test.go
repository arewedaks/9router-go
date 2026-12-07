package executor

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"9router/proxy/internal/proxy"
)

func stubResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func readAllBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	if resp == nil || resp.Body == nil {
		t.Fatalf("nil response body")
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

// The gate answers 429 on the response, not in the error position. Rotation
// must still fire, or every later request on that connection inherits the spent
// session.
func TestForwardOpenCodeRotatingRotatesOnUsageLimitResponse(t *testing.T) {
	calls := 0
	rotated := 0
	resp, err := forwardOpenCodeRotating(context.Background(), func() (*http.Response, error) {
		calls++
		if calls == 1 {
			return stubResponse(http.StatusTooManyRequests,
				`{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`), nil
		}
		return stubResponse(http.StatusOK, `data: {"ok":true}`+"\n\n"), nil
	}, func() { rotated++ })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 2 {
		t.Fatalf("want 2 send calls, got %d", calls)
	}
	if rotated != 1 {
		t.Fatalf("want 1 rotation, got %d", rotated)
	}
	if got := readAllBody(t, resp); !strings.Contains(got, `"ok":true`) {
		t.Fatalf("retry response body not returned: %q", got)
	}
}

// A 429 without a gate token is a plain rate limit: rotate nothing and hand the
// real upstream answer back untouched.
func TestForwardOpenCodeRotatingLeavesPlainRateLimitAlone(t *testing.T) {
	rotated := 0
	resp, err := forwardOpenCodeRotating(context.Background(), func() (*http.Response, error) {
		return stubResponse(http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`), nil
	}, func() { rotated++ })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rotated != 0 {
		t.Fatalf("want no rotation, got %d", rotated)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("want 429 passthrough, got %d", resp.StatusCode)
	}
	if got := readAllBody(t, resp); !strings.Contains(got, "slow down") {
		t.Fatalf("body not preserved: %q", got)
	}
}

// A 403 FreeTierError (refused identity) also retires the session; the retry
// decides whether another egress can carry the request.
func TestForwardOpenCodeRotatingRotatesOnFreeTierRefusal(t *testing.T) {
	calls, rotated := 0, 0
	resp, err := forwardOpenCodeRotating(context.Background(), func() (*http.Response, error) {
		calls++
		if calls == 1 {
			return stubResponse(http.StatusForbidden,
				`{"type":"error","error":{"type":"FreeTierError","message":"Download OpenCode."}}`), nil
		}
		return stubResponse(http.StatusOK, `{}`), nil
	}, func() { rotated++ })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 2 || rotated != 1 {
		t.Fatalf("want retry after rotation, calls=%d rotated=%d", calls, rotated)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want retry status, got %d", resp.StatusCode)
	}
}

// A gate refusal lifted into the error position takes the same path.
func TestForwardOpenCodeRotatingRotatesOnUsageLimitError(t *testing.T) {
	calls, rotated := 0, 0
	resp, err := forwardOpenCodeRotating(context.Background(), func() (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, &proxy.UpstreamError{StatusCode: http.StatusTooManyRequests,
				Body: []byte(`{"type":"error","error":{"type":"FreeUsageLimitError","message":"limit"}}`)}
		}
		return stubResponse(http.StatusOK, `{}`), nil
	}, func() { rotated++ })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 2 || rotated != 1 {
		t.Fatalf("want retry after rotation, calls=%d rotated=%d", calls, rotated)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want retry status, got %d", resp.StatusCode)
	}
}
