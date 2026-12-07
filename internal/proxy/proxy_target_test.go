package proxy

import (
	"net/http"
	"net/url"
	"testing"
)

type poolLikeTransport struct{ proxy string }

func (p poolLikeTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, nil }
func (p poolLikeTransport) ProxyForTarget(*url.URL) (string, bool)          { return p.proxy, true }

// The opencode free-lane stealth client builds its own TLS stack, so it reads
// the proxy off the client. A pool client exposes a rotating transport, not an
// *http.Transport; missing it made that lane dial directly and ignore the pool.
func TestProxyURLForTargetReadsPoolTransport(t *testing.T) {
	target, _ := url.Parse("https://opencode.ai")
	client := &http.Client{Transport: poolLikeTransport{proxy: "socks5://10.0.0.2:1945/"}}
	if got := ProxyURLForTarget(client, target); got != "socks5://10.0.0.2:1945" {
		t.Fatalf("want pool proxy, got %q", got)
	}
}

func TestProxyURLForTargetFallsBackToHTTPTransport(t *testing.T) {
	target, _ := url.Parse("https://opencode.ai")
	client := &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: "127.0.0.1:8080"}),
	}}
	if got := ProxyURLForTarget(client, target); got != "http://127.0.0.1:8080" {
		t.Fatalf("want fixed proxy, got %q", got)
	}
}

func TestProxyURLForTargetDirectWhenUnset(t *testing.T) {
	target, _ := url.Parse("https://opencode.ai")
	if got := ProxyURLForTarget(&http.Client{}, target); got != "" {
		t.Fatalf("want no proxy, got %q", got)
	}
	if got := ProxyURLForTarget(nil, target); got != "" {
		t.Fatalf("want no proxy for nil client, got %q", got)
	}
}

func TestProxyURLForTargetLooksThroughFallbackTransport(t *testing.T) {
	target, _ := url.Parse("https://opencode.ai")
	inner := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: "127.0.0.1:3128"})}
	client := &http.Client{Transport: NewFallbackTransport(inner)}
	if got := ProxyURLForTarget(client, target); got != "http://127.0.0.1:3128" {
		t.Fatalf("want wrapped proxy, got %q", got)
	}
}
