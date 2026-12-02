package dashboard

import (
	"net/http/httptest"
	"testing"
)

func TestNowInRequestTZ(t *testing.T) {
	// WIB (UTC+7) reports getTimezoneOffset() == -420.
	req := httptest.NewRequest("GET", "/api/dashboard/usage/stats?period=today&tzOffset=-420", nil)
	got := nowInRequestTZ(req)
	_, offset := got.Zone()
	if offset != 7*3600 {
		t.Fatalf("WIB offset = %d, want %d", offset, 7*3600)
	}

	// Out-of-range offset must safely fall back to server local timezone.
	bad := httptest.NewRequest("GET", "/api/dashboard/usage/stats?period=today&tzOffset=99999", nil)
	gotBad := nowInRequestTZ(bad)
	if gotBad.Location() == nil {
		t.Fatal("expected valid fallback location")
	}
}
