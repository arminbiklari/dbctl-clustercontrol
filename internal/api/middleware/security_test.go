package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func TestSecurityHeadersSet(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/clusters", nil)
	rec := httptest.NewRecorder()
	SecurityHeaders(okHandler()).ServeHTTP(rec, req)

	want := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Cache-Control":          "no-store",
	}
	for h, v := range want {
		if got := rec.Header().Get(h); got != v {
			t.Errorf("header %s = %q, want %q", h, got, v)
		}
	}
	// HSTS must not be sent over plain HTTP.
	if got := rec.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("unexpected HSTS over HTTP: %q", got)
	}
}

func TestRateLimitBlocksAfterBurst(t *testing.T) {
	// rps very low, burst 2 → first 2 allowed, 3rd blocked.
	h := RateLimit(0.001, 2)(okHandler())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req.RemoteAddr = "10.0.0.1:1234"

	codes := []int{}
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		codes = append(codes, rec.Code)
	}
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Errorf("expected first two requests allowed, got %v", codes)
	}
	if codes[2] != http.StatusTooManyRequests {
		t.Errorf("expected 3rd request to be 429, got %d", codes[2])
	}
}

func TestRateLimitPerClientIsolation(t *testing.T) {
	h := RateLimit(0.001, 1)(okHandler())

	send := func(ip string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
		req.RemoteAddr = ip + ":1000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	// Each distinct IP gets its own bucket.
	if c := send("10.0.0.1"); c != http.StatusOK {
		t.Errorf("client A first request = %d", c)
	}
	if c := send("10.0.0.2"); c != http.StatusOK {
		t.Errorf("client B first request = %d", c)
	}
	if c := send("10.0.0.1"); c != http.StatusTooManyRequests {
		t.Errorf("client A second request = %d, want 429", c)
	}
}

func TestCORSAllowsConfiguredOrigin(t *testing.T) {
	h := CORS([]string{"https://app.example.com"})(okHandler())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Errorf("allowed origin header = %q", got)
	}

	// Disallowed origin gets no ACAO header.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req2.Header.Set("Origin", "https://evil.example.com")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if got := rec2.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected no ACAO for disallowed origin, got %q", got)
	}
}

// BenchmarkRateLimiterAllow measures the per-request cost of the rate-limiter's
// token-bucket check under concurrent access across many distinct principals,
// approximating production where each authenticated user has its own bucket.
func BenchmarkRateLimiterAllow(b *testing.B) {
	rl := &rateLimiter{
		clients: make(map[string]*clientBucket),
		rate:    1e9, // effectively unlimited so Allow never blocks the bench
		burst:   1e9,
	}
	keys := make([]string, 256)
	for i := range keys {
		keys[i] = "user:bench-" + itoaBench(i)
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			rl.allow(keys[i%len(keys)])
			i++
		}
	})
}

func itoaBench(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
