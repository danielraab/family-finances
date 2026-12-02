package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"at.draab/familyfinances/internal/config"
)

const themeScript = `document.documentElement.classList.add("dark")`

func securityTestServer(t *testing.T, cfg config.Config, analytics string) http.Handler {
	t.Helper()
	deps := Deps{
		Static: fstest.MapFS{
			"index.html":         {Data: []byte("<html><head><script>" + themeScript + "</script></head><body></body></html>")},
			"assets/app-1234.js": {Data: []byte("x()")},
		},
		DB:              stubPinger{},
		AnalyticsScript: analytics,
	}
	return New(cfg, deps).Handler
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func assertBaselineHeaders(t *testing.T, path string, rec *httptest.ResponseRecorder) {
	t.Helper()
	for k, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "same-origin",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s: %s = %q, want %q", path, k, got, want)
		}
	}
}

func directive(t *testing.T, csp, name string) string {
	t.Helper()
	for _, d := range strings.Split(csp, ";") {
		d = strings.TrimSpace(d)
		if d == name || strings.HasPrefix(d, name+" ") {
			return d
		}
	}
	t.Fatalf("CSP %q has no %s directive", csp, name)
	return ""
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	h := securityTestServer(t, config.Config{}, "")
	for _, path := range []string{"/api/healthz", "/", "/index.html", "/accounts/123", "/api/nope", "/assets/app-1234.js", "/missing.png"} {
		rec := get(t, h, path)
		assertBaselineHeaders(t, path, rec)
		csp := rec.Header().Get("Content-Security-Policy")
		if csp == "" {
			t.Errorf("%s: no Content-Security-Policy header", path)
			continue
		}
		if rec.Header().Get("Content-Security-Policy-Report-Only") != "" {
			t.Errorf("%s: unexpected report-only header in enforce mode", path)
		}
	}
}

func TestSecurityHeadersOnRecoveredPanic(t *testing.T) {
	panicky := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	h := securityHeaders(withMiddleware(panicky, config.RequestLogOff), newSecurityHeaderSet(config.CSPConfig{}, nil))
	rec := get(t, h, "/api/x")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	assertBaselineHeaders(t, "panic", rec)
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("panic response has no CSP")
	}
}

func TestDefaultCSPPolicy(t *testing.T) {
	csp := get(t, securityTestServer(t, config.Config{}, ""), "/").Header().Get("Content-Security-Policy")

	script := directive(t, csp, "script-src")
	if strings.Contains(script, "'unsafe-inline'") || strings.Contains(script, "'unsafe-eval'") {
		t.Errorf("script-src allows unsafe sources: %q", script)
	}
	if !strings.Contains(script, cspHash(themeScript)) {
		t.Errorf("script-src %q lacks the bundle's inline theme script hash %s", script, cspHash(themeScript))
	}
	for name, want := range map[string]string{
		"frame-ancestors": "frame-ancestors 'none'",
		"object-src":      "object-src 'none'",
		"frame-src":       "frame-src 'none'",
		"default-src":     "default-src 'self'",
		"connect-src":     "connect-src 'self'",
		"base-uri":        "base-uri 'self'",
		"form-action":     "form-action 'self'",
	} {
		if got := directive(t, csp, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if img := directive(t, csp, "img-src"); !strings.Contains(img, "data:") || !strings.Contains(img, "https://*.tile.openstreetmap.org") {
		t.Errorf("img-src = %q, want data: and OSM tiles", img)
	}
}

func TestCSPHashesInlineAnalyticsScript(t *testing.T) {
	analytics := `<script async src="https://analytics.example.com/a.js"></script><script>window.track=1;</script>`
	csp := get(t, securityTestServer(t, config.Config{}, analytics), "/").Header().Get("Content-Security-Policy")
	script := directive(t, csp, "script-src")
	if !strings.Contains(script, cspHash("window.track=1;")) || !strings.Contains(script, cspHash(themeScript)) {
		t.Errorf("script-src %q lacks the analytics and/or theme script hashes", script)
	}
	if strings.Contains(script, "analytics.example.com") {
		t.Errorf("script-src %q allows the external analytics origin without CSP_SCRIPT_SRC_EXTRA", script)
	}
}

func TestCSPExtrasAndModes(t *testing.T) {
	cfg := config.Config{CSP: config.CSPConfig{
		Mode:            config.CSPReportOnly,
		ScriptSrcExtra:  []string{"https://analytics.example.com"},
		ConnectSrcExtra: []string{"https://analytics.example.com"},
		ImgSrcExtra:     []string{"https://img.example"},
		StyleSrcExtra:   []string{"https://css.example"},
		FrameSrcExtra:   []string{"https://consent.example"},
	}}
	rec := get(t, securityTestServer(t, cfg, ""), "/")
	if rec.Header().Get("Content-Security-Policy") != "" {
		t.Error("report-only mode sent an enforcing CSP header")
	}
	csp := rec.Header().Get("Content-Security-Policy-Report-Only")
	if !strings.HasSuffix(directive(t, csp, "script-src"), " https://analytics.example.com") ||
		!strings.HasSuffix(directive(t, csp, "connect-src"), " https://analytics.example.com") ||
		!strings.HasSuffix(directive(t, csp, "img-src"), " https://img.example") ||
		!strings.HasSuffix(directive(t, csp, "style-src"), " https://css.example") {
		t.Errorf("extras not appended: %q", csp)
	}
	if got := directive(t, csp, "frame-src"); got != "frame-src https://consent.example" {
		t.Errorf("frame-src = %q, want 'none' replaced by the extra", got)
	}

	off := get(t, securityTestServer(t, config.Config{CSP: config.CSPConfig{Mode: config.CSPOff}}, ""), "/api/healthz")
	if off.Header().Get("Content-Security-Policy") != "" || off.Header().Get("Content-Security-Policy-Report-Only") != "" {
		t.Error("CSP_MODE=off still sent a CSP header")
	}
	assertBaselineHeaders(t, "off", off)
}
