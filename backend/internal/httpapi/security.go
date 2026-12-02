package httpapi

import (
	"net/http"
	"strings"

	"at.draab/familyfinances/internal/config"
)

// securityHeaderSet is the precomputed set of security headers sent on every
// response. It is built once at startup (New); the middleware only copies it.
type securityHeaderSet struct {
	cspHeader string // "" when CSP_MODE=off
	csp       string
}

// newSecurityHeaderSet builds the headers for cfg, allowing the given inline
// script hashes (see inlineScriptHashes) in script-src.
func newSecurityHeaderSet(cfg config.CSPConfig, inlineScriptHashes []string) securityHeaderSet {
	switch cfg.Mode {
	case config.CSPOff:
		return securityHeaderSet{}
	case config.CSPReportOnly:
		return securityHeaderSet{cspHeader: "Content-Security-Policy-Report-Only", csp: buildCSP(cfg, inlineScriptHashes)}
	default:
		return securityHeaderSet{cspHeader: "Content-Security-Policy", csp: buildCSP(cfg, inlineScriptHashes)}
	}
}

// buildCSP renders the Content-Security-Policy. The base policy matches what
// the frontend bundle needs (see openspec security-hardening design D6):
//
//   - script-src: the bundle's external module scripts ('self') plus the
//     hash of every inline script in the served index.html — no
//     'unsafe-inline'.
//   - style-src 'unsafe-inline': Leaflet and React set style attributes.
//   - img-src data: + OSM tiles: Vite-inlined images, passkey provider
//     icons (data:image/svg+xml), and the location map's tiles.
//   - font-src data:: Vite may inline small font subsets.
//   - frame-ancestors 'none': no framing (clickjacking).
//
// A frontend change that adds a new external origin must add it here.
func buildCSP(cfg config.CSPConfig, inlineScriptHashes []string) string {
	frameSrc := []string{"'none'"}
	if len(cfg.FrameSrcExtra) > 0 {
		frameSrc = cfg.FrameSrcExtra
	}
	directives := []struct {
		name    string
		sources []string
	}{
		{"default-src", []string{"'self'"}},
		{"script-src", concat([]string{"'self'"}, inlineScriptHashes, cfg.ScriptSrcExtra)},
		{"style-src", concat([]string{"'self'", "'unsafe-inline'"}, cfg.StyleSrcExtra)},
		{"img-src", concat([]string{"'self'", "data:", "https://*.tile.openstreetmap.org"}, cfg.ImgSrcExtra)},
		{"font-src", []string{"'self'", "data:"}},
		{"connect-src", concat([]string{"'self'"}, cfg.ConnectSrcExtra)},
		{"frame-src", frameSrc},
		{"frame-ancestors", []string{"'none'"}},
		{"base-uri", []string{"'self'"}},
		{"form-action", []string{"'self'"}},
		{"object-src", []string{"'none'"}},
	}
	parts := make([]string, len(directives))
	for i, d := range directives {
		parts[i] = d.name + " " + strings.Join(d.sources, " ")
	}
	return strings.Join(parts, "; ")
}

func concat(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

// securityHeaders sets the baseline security headers — in every CSP mode —
// and, unless CSP_MODE=off, the CSP header, before calling next. It runs
// outermost, so error, 404 and recovered-panic responses carry them too.
func securityHeaders(next http.Handler, set securityHeaderSet) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		if set.cspHeader != "" {
			h.Set(set.cspHeader, set.csp)
		}
		next.ServeHTTP(w, r)
	})
}
