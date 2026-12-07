package proxy

import (
	"net/http"
	"net/url"
	"strings"
)

// ProxyForTargeter is implemented by transports that pick a proxy per
// destination rather than exposing one fixed proxy URL. The proxy-pool
// transport is the case that matters: it holds N proxies and rotates them, so
// there is no single URL a caller could read off the transport.
type ProxyForTargeter interface {
	ProxyForTarget(target *url.URL) (string, bool)
}

// ProxyURLForTarget resolves the proxy a client would egress through for
// target, or "" when it would dial directly.
//
// Callers that build their own transport (the opencode free-lane stealth TLS
// client does) cannot reuse client.Transport: they need the proxy URL itself.
// Reading only *http.Transport there silently dropped a configured proxy pool,
// so the request left from the host's own address — which upstream rate-limits
// differently from the operator's residential egress.
func ProxyURLForTarget(client *http.Client, target *url.URL) string {
	if client == nil || target == nil {
		return ""
	}
	return proxyURLFromTransport(client.Transport, target, 0)
}

func proxyURLFromTransport(rt http.RoundTripper, target *url.URL, depth int) string {
	if rt == nil || depth > 4 {
		return ""
	}
	switch t := rt.(type) {
	case ProxyForTargeter:
		if u, ok := t.ProxyForTarget(target); ok {
			return strings.TrimRight(u, "/")
		}
		return ""
	case *fallbackTransport:
		return proxyURLFromTransport(t.base, target, depth+1)
	case *http.Transport:
		if t.Proxy == nil {
			return ""
		}
		u, err := t.Proxy(&http.Request{URL: target})
		if err != nil || u == nil {
			return ""
		}
		return strings.TrimRight(u.String(), "/")
	}
	return ""
}
