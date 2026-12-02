package proxy

import "testing"

func TestCanonicalizeJSONBody(t *testing.T) {
	a := []byte(`{"z":1,"a":{"d":4,"b":2},"m":true}`)
	b := []byte(`{"m":true,"a":{"b":2,"d":4},"z":1}`)

	ca := canonicalizeJSONBody(nil, a)
	cb := canonicalizeJSONBody(nil, b)
	if string(ca) != string(cb) {
		t.Fatalf("expected identical canonical JSON:\n  a=%s\n  b=%s", ca, cb)
	}

	// Non-JSON or pre-compressed bodies must pass through untouched.
	raw := []byte(`{"z":1,"a":2}`)
	if got := canonicalizeJSONBody(map[string]string{"Content-Encoding": "gzip"}, raw); string(got) != string(raw) {
		t.Fatalf("gzip body should not be modified, got %s", got)
	}
	if got := canonicalizeJSONBody(map[string]string{"Content-Type": "text/plain"}, raw); string(got) != string(raw) {
		t.Fatalf("text/plain body should not be modified, got %s", got)
	}
}
