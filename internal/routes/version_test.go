package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVersionNegotiation(t *testing.T) {
	for _, tc := range []struct{ client, build, want string }{
		{"", "0.39.0", "0.39.0"},
		{"0.38.0rc1", "0.39.0", "0.38.0"},
		{"0.38.4", "0.40.0", "0.38.0"},
		{"0.39.0", "0.40.0", "0.40.0"},
		{"0.37.0", "0.39.0", "0.39.0"},
		{"0.38.0", "1.0.0", "1.0.0"},
		{"0.38.0", "dev", "dev"},
		{"0.38.1 garbage", "0.39.0", "0.39.0"},
	} {
		r := httptest.NewRequest("GET", "/api/server/info", nil)
		r.Header.Set("X-Qatlas-Client-Version", tc.client)
		h := http.Header{}
		h.Set("Vary", "Origin")
		SetVersionHeaders(h, r, tc.build)
		if h.Get("X-Qatlas-Server-Version") != tc.want || h.Get("X-Qatlas-Server-Build") != tc.build || h.Get("X-Qatlas-Min-Client-Version") != "0.38.0" || strings.Join(h.Values("Vary"), ",") != "Origin,X-Qatlas-Client-Version" {
			t.Errorf("client %q, build %q: %v", tc.client, tc.build, h)
		}
	}
}
