// Package config loads the backend's runtime configuration from the
// environment. It is the only place in the module that reads environment
// variables — every configurable value is a field on Config, passed down to
// the code that needs it. Documented in backend/.env.example.
package config

import (
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds the backend's runtime configuration.
type Config struct {
	// Port is the TCP port the HTTP server listens on.
	Port string

	// DatabaseURL is the PostgreSQL connection string (libpq/pgx DSN or URL).
	// It has no default: the backend fails fast at startup when it is unset.
	DatabaseURL string

	// Auth holds authentication and session policy.
	Auth AuthConfig

	// SMTP holds the outbound mail configuration used for magic-link and
	// invite emails.
	SMTP SMTPConfig

	// OIDC holds the single configured OpenID Connect provider.
	OIDC OIDCConfig

	// Log controls log output: the global level and the per-request access
	// log.
	Log LogConfig

	// RateLimit holds the in-process limits on unauthenticated sign-in
	// requests (per client IP) and on magic-link mails (per recipient).
	RateLimit RateLimitConfig

	// AnalyticsScript is an optional, raw HTML snippet (e.g. a
	// <script>...</script> tag) injected into the served index.html
	// immediately before </head>. Empty (the default) leaves index.html
	// byte-identical to the bundled original. Not validated or sanitized —
	// trusted the same way SMTP_PASSWORD or OIDC_CLIENT_SECRET are.
	AnalyticsScript string

	// CSP configures the Content-Security-Policy the backend sends on every
	// response (internal/httpapi), including the escape hatches an
	// AnalyticsScript that loads third-party code needs.
	CSP CSPConfig
}

// CSPMode is one of the accepted CSP_MODE values.
type CSPMode string

const (
	// CSPEnforce sends Content-Security-Policy (the default).
	CSPEnforce CSPMode = "enforce"
	// CSPReportOnly sends the same policy as
	// Content-Security-Policy-Report-Only: violations are reported in the
	// browser console but nothing is blocked.
	CSPReportOnly CSPMode = "report-only"
	// CSPOff sends no CSP header at all.
	CSPOff CSPMode = "off"
)

// CSPConfig is the operator-tunable part of the Content-Security-Policy. The
// base policy itself is fixed in internal/httpapi; these only switch it or
// append extra sources to individual directives.
type CSPConfig struct {
	Mode CSPMode

	// Extra source expressions appended to script-src, connect-src,
	// img-src, style-src and frame-src respectively (CSP_*_EXTRA, each a
	// space-separated list).
	ScriptSrcExtra  []string
	ConnectSrcExtra []string
	ImgSrcExtra     []string
	StyleSrcExtra   []string
	FrameSrcExtra   []string
}

// AuthConfig is the authentication and session policy, all env-driven.
type AuthConfig struct {
	// BaseURL is the externally reachable origin of this backend, e.g.
	// https://finances.example.com. It builds magic-link URLs and the OIDC
	// redirect_uri. No default.
	BaseURL string

	// SessionTTL is the sliding lifetime of a session, extended on use.
	SessionTTL time.Duration

	// SessionMaxTTL is the absolute cap on a session's age regardless of
	// activity.
	SessionMaxTTL time.Duration

	// CookieSecure sets the Secure attribute on the ff_session cookie. Only
	// disable it for local http development.
	CookieSecure bool

	// SignupEnabled gates account creation. Invite acceptance and the
	// zero-users bootstrap ignore it.
	SignupEnabled bool

	// AllowedEmailDomains, when non-empty, restricts account creation to these
	// domains (case-insensitive). Empty means any domain.
	AllowedEmailDomains []string

	// InviteEnabled governs whether authenticated users can create invites
	// once SignupEnabled is false; while signup is enabled, inviting is always
	// on.
	InviteEnabled bool

	// InviteTTL is how long an invite acceptance link stays valid.
	InviteTTL time.Duration

	// MagicLinkTTL is how long a magic-link token stays valid.
	MagicLinkTTL time.Duration

	// PasskeyReauthWindow is the maximum age of a web session that may
	// register a new passkey — a stolen cookie must not be able to plant a
	// credential. Defaults to 5m; must be positive.
	PasskeyReauthWindow time.Duration

	// TrustedProxies are the reverse proxies whose X-Forwarded-For is
	// believed when resolving a client's IP. Empty (the default) means the
	// header is ignored and the direct peer is the client.
	TrustedProxies []netip.Prefix

	// CleanupInterval is how often expired sessions, used or expired tokens,
	// stale OIDC state and passkey challenges are deleted. Defaults to 15m.
	CleanupInterval time.Duration
}

// RequestLogMode selects which HTTP requests get an access-log line.
type RequestLogMode string

const (
	// RequestLogAll logs every request (the default).
	RequestLogAll RequestLogMode = "all"
	// RequestLogErrors logs only responses with status 400 or above.
	RequestLogErrors RequestLogMode = "errors"
	// RequestLogOff logs no request lines.
	RequestLogOff RequestLogMode = "off"
)

// LogConfig is the logging configuration.
type LogConfig struct {
	// Level is the minimum level of all log output (LOG_LEVEL, default info).
	// Access lines are Info, so a higher level hides them too.
	Level slog.Level
	// Requests selects which requests are logged (LOG_REQUESTS, default all).
	Requests RequestLogMode
}

// RateLimitConfig is the in-process rate limiting of sign-in endpoints.
// Limits are per process: several replicas multiply them.
type RateLimitConfig struct {
	// IPEnabled turns per-IP limiting on (the default).
	IPEnabled bool
	// IPRequests sign-in requests are allowed per client IP per IPWindow.
	IPRequests int
	IPWindow   time.Duration
	// EmailRequests magic-link mails are sent per recipient per EmailWindow.
	EmailRequests int
	EmailWindow   time.Duration
}

// SMTPTLSMode is one of the accepted SMTP_TLS values.
type SMTPTLSMode string

const (
	SMTPTLSStartTLS SMTPTLSMode = "starttls"
	SMTPTLSImplicit SMTPTLSMode = "implicit"
	SMTPTLSNone     SMTPTLSMode = "none"
)

// SMTPConfig is the outbound mail configuration.
type SMTPConfig struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
	TLS      SMTPTLSMode
}

// OIDCConfig is the single configured OpenID Connect provider.
type OIDCConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Scopes       []string

	// Label is the human-facing text for the OIDC sign-in button on the login
	// page (e.g. "Continue with Google"). Defaults to "Single sign-on".
	Label string
}

// Load reads configuration from the environment, applying documented defaults
// for anything unset. It returns an error only for a value that is set but
// unparseable (a bad duration, a bad bool, an unknown SMTP_TLS or CSP_MODE
// mode, a CSP source that could inject a directive); values
// without a documented default (e.g. DatabaseURL, AUTH_BASE_URL) are returned
// as-is and the caller is responsible for rejecting an empty value.
func Load() (Config, error) {
	cfg := Config{
		Port:            getenv("PORT", "8080"),
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		AnalyticsScript: os.Getenv("ANALYTICS_SCRIPT"),
		Auth: AuthConfig{
			BaseURL:             os.Getenv("AUTH_BASE_URL"),
			CookieSecure:        true,
			SignupEnabled:       true,
			InviteEnabled:       true,
			AllowedEmailDomains: splitList(os.Getenv("AUTH_ALLOWED_EMAIL_DOMAINS")),
		},
		SMTP: SMTPConfig{
			Host:     os.Getenv("SMTP_HOST"),
			Port:     getenv("SMTP_PORT", "587"),
			Username: os.Getenv("SMTP_USERNAME"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     os.Getenv("SMTP_FROM"),
		},
		OIDC: OIDCConfig{
			Issuer:       os.Getenv("OIDC_ISSUER"),
			ClientID:     os.Getenv("OIDC_CLIENT_ID"),
			ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"),
			Scopes:       splitListDefault(os.Getenv("OIDC_SCOPES"), []string{"openid", "email", "profile"}),
			Label:        getenv("OIDC_LABEL", "Single sign-on"),
		},
	}

	var err error
	if cfg.Auth.SessionTTL, err = durationEnv("AUTH_SESSION_TTL", 720*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.Auth.SessionMaxTTL, err = durationEnv("AUTH_SESSION_MAX_TTL", 2160*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.Auth.InviteTTL, err = durationEnv("AUTH_INVITE_TTL", 168*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.Auth.MagicLinkTTL, err = durationEnv("AUTH_MAGIC_LINK_TTL", 15*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.Auth.PasskeyReauthWindow, err = positiveDurationEnv("AUTH_PASSKEY_REAUTH_WINDOW", 5*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.Log.Level, err = logLevelEnv("LOG_LEVEL"); err != nil {
		return Config{}, err
	}
	if cfg.Log.Requests, err = requestLogEnv("LOG_REQUESTS"); err != nil {
		return Config{}, err
	}
	if cfg.Auth.CleanupInterval, err = positiveDurationEnv("AUTH_CLEANUP_INTERVAL", 15*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.Auth.TrustedProxies, err = prefixListEnv("AUTH_TRUSTED_PROXIES"); err != nil {
		return Config{}, err
	}
	if cfg.RateLimit.IPEnabled, err = boolEnv("RATE_LIMIT_IP_ENABLED", true); err != nil {
		return Config{}, err
	}
	if cfg.RateLimit.IPRequests, err = positiveIntEnv("RATE_LIMIT_IP_REQUESTS", 20); err != nil {
		return Config{}, err
	}
	if cfg.RateLimit.IPWindow, err = positiveDurationEnv("RATE_LIMIT_IP_WINDOW", time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.RateLimit.EmailRequests, err = positiveIntEnv("RATE_LIMIT_EMAIL_REQUESTS", 5); err != nil {
		return Config{}, err
	}
	if cfg.RateLimit.EmailWindow, err = positiveDurationEnv("RATE_LIMIT_EMAIL_WINDOW", 15*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.Auth.CookieSecure, err = boolEnv("AUTH_COOKIE_SECURE", true); err != nil {
		return Config{}, err
	}
	if cfg.Auth.SignupEnabled, err = boolEnv("AUTH_SIGNUP_ENABLED", true); err != nil {
		return Config{}, err
	}
	if cfg.Auth.InviteEnabled, err = boolEnv("AUTH_INVITE_ENABLED", true); err != nil {
		return Config{}, err
	}
	if cfg.SMTP.TLS, err = smtpTLSEnv("SMTP_TLS", SMTPTLSStartTLS); err != nil {
		return Config{}, err
	}
	if cfg.CSP.Mode, err = cspModeEnv("CSP_MODE"); err != nil {
		return Config{}, err
	}
	for _, x := range []struct {
		key string
		dst *[]string
	}{
		{"CSP_SCRIPT_SRC_EXTRA", &cfg.CSP.ScriptSrcExtra},
		{"CSP_CONNECT_SRC_EXTRA", &cfg.CSP.ConnectSrcExtra},
		{"CSP_IMG_SRC_EXTRA", &cfg.CSP.ImgSrcExtra},
		{"CSP_STYLE_SRC_EXTRA", &cfg.CSP.StyleSrcExtra},
		{"CSP_FRAME_SRC_EXTRA", &cfg.CSP.FrameSrcExtra},
	} {
		if *x.dst, err = cspSourcesEnv(x.key); err != nil {
			return Config{}, err
		}
	}

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// splitList parses a comma-separated list, trimming whitespace and dropping
// empty entries. An empty or unset value yields a nil slice.
func splitList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func splitListDefault(raw string, fallback []string) []string {
	if list := splitList(raw); list != nil {
		return list
	}
	return fallback
}

func durationEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("config: %s: %w", key, err)
	}
	return d, nil
}

// positiveDurationEnv is durationEnv for settings where zero or a negative
// value would be meaningless rather than "disabled".
func positiveDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	d, err := durationEnv(key, fallback)
	if err != nil {
		return 0, err
	}
	if d <= 0 {
		return 0, fmt.Errorf("config: %s: must be a positive duration, got %s", key, d)
	}
	return d, nil
}

func logLevelEnv(key string) (slog.Level, error) {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("config: %s: must be one of debug|info|warn|error, got %q", key, raw)
	}
}

func requestLogEnv(key string) (RequestLogMode, error) {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch RequestLogMode(raw) {
	case "", RequestLogAll:
		return RequestLogAll, nil
	case RequestLogErrors, RequestLogOff:
		return RequestLogMode(raw), nil
	default:
		return "", fmt.Errorf("config: %s: must be one of all|errors|off, got %q", key, raw)
	}
}

func positiveIntEnv(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("config: %s: must be a positive integer, got %q", key, raw)
	}
	return n, nil
}

// prefixListEnv parses a comma-separated list of CIDRs; a bare IP is taken
// as a single-host prefix (/32 or /128).
func prefixListEnv(key string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range splitList(os.Getenv(key)) {
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, fmt.Errorf("config: %s: %w", key, err)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("config: %s: %w", key, err)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

func boolEnv(key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	switch strings.ToLower(raw) {
	case "1", "t", "true", "yes", "on":
		return true, nil
	case "0", "f", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("config: %s: invalid bool %q", key, raw)
	}
}

func smtpTLSEnv(key string, fallback SMTPTLSMode) (SMTPTLSMode, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	switch SMTPTLSMode(strings.ToLower(raw)) {
	case SMTPTLSStartTLS:
		return SMTPTLSStartTLS, nil
	case SMTPTLSImplicit:
		return SMTPTLSImplicit, nil
	case SMTPTLSNone:
		return SMTPTLSNone, nil
	default:
		return "", fmt.Errorf("config: %s: must be one of starttls|implicit|none, got %q", key, raw)
	}
}

func cspModeEnv(key string) (CSPMode, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return CSPEnforce, nil
	}
	switch m := CSPMode(strings.ToLower(raw)); m {
	case CSPEnforce, CSPReportOnly, CSPOff:
		return m, nil
	default:
		return "", fmt.Errorf("config: %s: must be one of enforce|report-only|off, got %q", key, raw)
	}
}

// cspSourcesEnv splits a space-separated list of CSP source expressions. A
// token containing ';' or ',' (or a control character) is rejected: it could
// end the directive and smuggle in another one (e.g. "x; script-src *").
func cspSourcesEnv(key string) ([]string, error) {
	fields := strings.Fields(os.Getenv(key))
	for _, f := range fields {
		if strings.ContainsAny(f, ";,") || strings.IndexFunc(f, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return nil, fmt.Errorf("config: %s: source %q must not contain ';', ',' or control characters", key, f)
		}
	}
	return fields, nil
}
