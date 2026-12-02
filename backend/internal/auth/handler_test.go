package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"at.draab/familyfinances/internal/aaguid"
	"at.draab/familyfinances/internal/auth"
	"at.draab/familyfinances/internal/clientip"
	"at.draab/familyfinances/internal/httpapi"
	"at.draab/familyfinances/internal/openapicheck"
	"at.draab/familyfinances/internal/passkeyauth"
	"at.draab/familyfinances/internal/ratelimit"
	"at.draab/familyfinances/internal/storage/memory"
)

// conforms asserts the recorded response matches the operation documented for
// method+target in openapi/openapi.yaml.
func conforms(t *testing.T, method, target string, rec *httptest.ResponseRecorder) {
	t.Helper()
	openapicheck.AssertResponse(t, method, target, rec.Code, rec.Header(), rec.Body.Bytes())
}

type harness struct {
	h      *auth.Handler
	svc    *auth.Service
	store  *memory.AuthStore
	mailer *stubMailer
	clock  *clock
}

func newHarness(t *testing.T, opts ...svcOpt) *harness {
	t.Helper()
	store := memory.NewAuthStore()
	mailer := &stubMailer{}
	cfg := svcConfig{clock: &clock{now: time.Now()}}
	for _, o := range opts {
		o(&cfg)
	}
	p := baseParams()
	p.OIDCLabel = cfg.label
	if cfg.reauthWindow != 0 {
		p.PasskeyReauthWindow = cfg.reauthWindow
	}
	wa, err := passkeyauth.New(p.BaseURL)
	if err != nil {
		t.Fatalf("passkeyauth.New: %v", err)
	}
	svcOpts := []auth.Option{auth.WithClock(cfg.clock.Now), auth.WithWebAuthn(wa), auth.WithPasskeyProviders(providerLookup)}
	if cfg.mailLimit > 0 {
		svcOpts = append(svcOpts, auth.WithMailLimiter(ratelimit.New(cfg.mailLimit, 15*time.Minute, cfg.clock.Now)))
	}
	svc := auth.NewService(store, mailer, cfg.oidc, p, svcOpts...)
	hopts := auth.HandlerOptions{
		RenderError:  httpapi.WriteError,
		CookieSecure: true,
		ClientIP:     clientip.Resolver{Trusted: cfg.trusted}.String,
	}
	if cfg.ipLimit > 0 {
		hopts.IPLimiter = ratelimit.New(cfg.ipLimit, time.Minute, cfg.clock.Now)
	}
	h := auth.NewHandler(svc, hopts)
	return &harness{h: h, svc: svc, store: store, mailer: mailer, clock: cfg.clock}
}

// providerLookup is main.go's adapter over the real embedded AAGUID list.
func providerLookup(id []byte) (auth.PasskeyProvider, bool) {
	p, ok := aaguid.Lookup(id)
	return auth.PasskeyProvider{Name: p.Name, IconLight: p.IconLight, IconDark: p.IconDark}, ok
}

// do runs req as user (anonymous when nil). A user gets a fresh web session
// on the context too, as the httpapi middleware would attach; tests that
// need a real, stored session use doToken instead.
func (hr *harness) do(t *testing.T, req *http.Request, user *auth.User) *httptest.ResponseRecorder {
	t.Helper()
	if user != nil {
		ctx := auth.WithUser(req.Context(), *user)
		ctx = auth.WithSession(ctx, auth.Session{
			ID: "test-session", UserID: user.ID, Client: auth.ClientWeb, CreatedAt: hr.clock.Now(),
		})
		req = req.WithContext(ctx)
	}
	rec := httptest.NewRecorder()
	hr.h.ServeHTTP(rec, req)
	return rec
}

func TestHandlerEmailStartAlways200(t *testing.T) {
	hr := newHarness(t)

	req := httptest.NewRequest("POST", "/api/auth/email/start", strings.NewReader(`{"email":"x@nowhere.test"}`))
	rec := hr.do(t, req, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	conforms(t, "POST", "/api/auth/email/start", rec)

	// Malformed body is the one case that is not 200.
	bad := httptest.NewRequest("POST", "/api/auth/email/start", strings.NewReader(`not json`))
	badRec := hr.do(t, bad, nil)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad body status = %d, want 400", badRec.Code)
	}
	conforms(t, "POST", "/api/auth/email/start", badRec)
}

func TestHandlerEmailCallbackBrowserSetsCookieAndRedirects(t *testing.T) {
	hr := newHarness(t)
	if err := hr.svc.StartEmailLogin(context.Background(), "browser@example.com"); err != nil {
		t.Fatal(err)
	}
	m, _ := hr.mailer.last()
	tok := tokenFromLink(t, m.link)

	req := httptest.NewRequest("GET", "/api/auth/email/callback?token="+tok, nil)
	rec := hr.do(t, req, nil)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	cookie := rec.Result().Cookies()
	if len(cookie) == 0 || cookie[0].Name != auth.CookieName {
		t.Fatalf("no %s cookie set: %+v", auth.CookieName, cookie)
	}
	c := cookie[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || !c.Secure || c.Path != "/" {
		t.Fatalf("cookie attrs wrong: %+v", c)
	}
}

func TestHandlerEmailCallbackJSONClientGetsToken(t *testing.T) {
	hr := newHarness(t)
	if err := hr.svc.StartEmailLogin(context.Background(), "api@example.com"); err != nil {
		t.Fatal(err)
	}
	m, _ := hr.mailer.last()

	req := httptest.NewRequest("GET", "/api/auth/email/callback?token="+tokenFromLink(t, m.link), nil)
	req.Header.Set("Accept", "application/json")
	rec := hr.do(t, req, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("JSON client should not get a cookie")
	}
	var body struct {
		SessionToken string    `json:"session_token"`
		User         auth.User `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.SessionToken == "" || body.User.Email != "api@example.com" {
		t.Fatalf("body = %+v", body)
	}
}

func TestHandlerEmailCallbackBadToken(t *testing.T) {
	hr := newHarness(t)
	req := httptest.NewRequest("GET", "/api/auth/email/callback?token=nope", nil)
	req.Header.Set("Accept", "application/json")
	rec := hr.do(t, req, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (ErrTokenInvalid)", rec.Code)
	}
}

func TestHandlerConfig(t *testing.T) {
	// Unconfigured -> oidc: null, 200, no session required.
	unset := newHarness(t)
	rec := unset.do(t, httptest.NewRequest("GET", "/api/auth/config", nil), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	conforms(t, "GET", "/api/auth/config", rec)

	var body struct {
		OIDC *struct {
			Label     string `json:"label"`
			StartPath string `json:"start_path"`
		} `json:"oidc"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.OIDC != nil {
		t.Fatalf("oidc = %+v, want null when unconfigured", body.OIDC)
	}

	// Configured -> oidc object with the label and the start path.
	on := newHarness(t, withOIDC(&stubOIDC{}), withOIDCLabel("Continue with Google"))
	rec = on.do(t, httptest.NewRequest("GET", "/api/auth/config", nil), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("configured status = %d, want 200", rec.Code)
	}
	conforms(t, "GET", "/api/auth/config", rec)

	body.OIDC = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.OIDC == nil || body.OIDC.Label != "Continue with Google" ||
		body.OIDC.StartPath != "/api/auth/oidc/start" {
		t.Fatalf("oidc = %+v, want {Continue with Google, /api/auth/oidc/start}", body.OIDC)
	}
	if s := rec.Body.String(); strings.Contains(s, "idp.example") {
		t.Fatalf("config leaked provider detail: %s", s)
	}
}

func TestHandlerMe(t *testing.T) {
	hr := newHarness(t)

	anon := hr.do(t, httptest.NewRequest("GET", "/api/auth/me", nil), nil)
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anon status = %d, want 401", anon.Code)
	}
	conforms(t, "GET", "/api/auth/me", anon)

	user := auth.User{ID: "u1", Email: "me@example.com"}
	rec := hr.do(t, httptest.NewRequest("GET", "/api/auth/me", nil), &user)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got auth.User
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Email != "me@example.com" {
		t.Fatalf("body = %s err %v", rec.Body.String(), err)
	}
	conforms(t, "GET", "/api/auth/me", rec)
}

func TestHandlerPatchMe(t *testing.T) {
	hr := newHarness(t)
	user, _ := signInEmail(t, hr.svc, hr.mailer, "patch@example.com")

	patch := func(t *testing.T, u *auth.User, body string) *httptest.ResponseRecorder {
		t.Helper()
		return hr.do(t, httptest.NewRequest("PATCH", "/api/auth/me", strings.NewReader(body)), u)
	}

	// No session → 401.
	anon := patch(t, nil, `{"display_name":"Jane Doe"}`)
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anon status = %d, want 401", anon.Code)
	}
	conforms(t, "PATCH", "/api/auth/me", anon)

	// Happy path: trims and returns the updated user with a language field.
	rec := patch(t, &user, `{"display_name":"  Jane O'Brien-Doe  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body)
	}
	var got struct {
		DisplayName string  `json:"display_name"`
		Language    *string `json:"language"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.DisplayName != "Jane O'Brien-Doe" {
		t.Fatalf("display_name = %q, want %q", got.DisplayName, "Jane O'Brien-Doe")
	}
	conforms(t, "PATCH", "/api/auth/me", rec)

	// Empty string clears the name (omitted from JSON via omitempty).
	rec = patch(t, &user, `{"display_name":"   "}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "display_name") {
		t.Fatalf("clear: status %d body %s", rec.Code, rec.Body)
	}
	conforms(t, "PATCH", "/api/auth/me", rec)

	// Disallowed character → 400.
	rec = patch(t, &user, `{"display_name":"Jane <b>Doe</b>"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid char status = %d, want 400", rec.Code)
	}
	conforms(t, "PATCH", "/api/auth/me", rec)

	// Malformed body → 400.
	rec = patch(t, &user, `not json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed status = %d, want 400", rec.Code)
	}
	conforms(t, "PATCH", "/api/auth/me", rec)
}

func TestHandlerLogout(t *testing.T) {
	hr := newHarness(t)
	user, tok := signInEmail(t, hr.svc, hr.mailer, "logmeout@example.com")

	anon := hr.do(t, httptest.NewRequest("POST", "/api/auth/logout", nil), nil)
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anon logout = %d, want 401", anon.Code)
	}
	conforms(t, "POST", "/api/auth/logout", anon)

	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := hr.do(t, req, &user)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	conforms(t, "POST", "/api/auth/logout", rec)
	if _, err := hr.svc.Authenticate(context.Background(), tok); err == nil {
		t.Fatal("session still valid after logout")
	}
}

func TestHandlerCreateInvite(t *testing.T) {
	hr := newHarness(t)
	inviter, _ := signInEmail(t, hr.svc, hr.mailer, "host@example.com")

	anon := hr.do(t, httptest.NewRequest("POST", "/api/auth/invites", strings.NewReader(`{"email":"g@example.com"}`)), nil)
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anon invite = %d, want 401", anon.Code)
	}
	conforms(t, "POST", "/api/auth/invites", anon)

	req := httptest.NewRequest("POST", "/api/auth/invites", strings.NewReader(`{"email":"guest@example.com"}`))
	rec := hr.do(t, req, &inviter)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", rec.Code, rec.Body.String())
	}
	conforms(t, "POST", "/api/auth/invites", rec)
	if strings.Contains(strings.ToLower(rec.Body.String()), "token") {
		t.Fatalf("invite response leaked a token: %s", rec.Body.String())
	}
	if m, ok := hr.mailer.last(); !ok || m.kind != "invite" || m.addr != "guest@example.com" {
		t.Fatalf("invite mail not sent: %+v", m)
	}
}

func TestHandlerOIDCStartNotConfigured(t *testing.T) {
	hr := newHarness(t) // no OIDC stub
	rec := hr.do(t, httptest.NewRequest("GET", "/api/auth/oidc/start", nil), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (ErrOIDCNotConfigured)", rec.Code)
	}
}

func TestHandlerOIDCFlow(t *testing.T) {
	oidc := &stubOIDC{claims: auth.OIDCClaims{Issuer: "https://idp.example", Subject: "s-1", Email: "oidc@example.com", EmailVerified: true}}
	hr := newHarness(t, withOIDC(oidc))

	start := hr.do(t, httptest.NewRequest("GET", "/api/auth/oidc/start", nil), nil)
	if start.Code != http.StatusFound {
		t.Fatalf("start status = %d, want 302", start.Code)
	}
	loc := start.Header().Get("Location")
	state := loc[strings.Index(loc, "state=")+len("state="):]

	c := oidcStateCookie(t, start)
	if c.Value != state || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/api/auth/oidc/" || c.MaxAge <= 0 {
		t.Fatalf("state cookie = %+v, want value=state, HttpOnly, Lax, Path=/api/auth/oidc/, MaxAge>0", c)
	}

	cb := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state+"&code=abc", nil)
	cb.Header.Set("Accept", "application/json")
	cb.AddCookie(&http.Cookie{Name: auth.OIDCStateCookieName, Value: state})
	rec := hr.do(t, cb, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("callback status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	if c := oidcStateCookie(t, rec); c.MaxAge >= 0 {
		t.Fatalf("callback did not clear the state cookie: %+v", c)
	}
}

// oidcStateCookie returns the ff_oidc_state Set-Cookie on rec, failing if absent.
func oidcStateCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.OIDCStateCookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie set; headers %v", auth.OIDCStateCookieName, rec.Header())
	return nil
}

func TestHandlerOIDCCallbackRequiresStateCookie(t *testing.T) {
	cases := []struct {
		name   string
		cookie string // "" = no cookie
	}{
		{name: "missing cookie"},
		{name: "mismatched cookie", cookie: "someone-elses-state"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oidc := &stubOIDC{claims: auth.OIDCClaims{Issuer: "https://idp.example", Subject: "s-csrf", Email: "attacker@example.com", EmailVerified: true}}
			hr := newHarness(t, withOIDC(oidc))
			victim, _ := signInEmail(t, hr.svc, hr.mailer, "victim@example.com")

			// The attacker starts the flow in their own browser…
			start := hr.do(t, httptest.NewRequest("GET", "/api/auth/oidc/start", nil), nil)
			loc := start.Header().Get("Location")
			state := loc[strings.Index(loc, "state=")+len("state="):]

			// …and the victim's browser opens the callback.
			cb := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state+"&code=abc", nil)
			if tc.cookie != "" {
				cb.AddCookie(&http.Cookie{Name: auth.OIDCStateCookieName, Value: tc.cookie})
			}
			rec := hr.do(t, cb, &victim)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
			}
			if c := oidcStateCookie(t, rec); c.MaxAge >= 0 {
				t.Fatalf("rejected callback did not clear the state cookie: %+v", c)
			}
			if _, err := hr.store.IdentityByProviderSubject(context.Background(), "https://idp.example", "s-csrf"); err == nil {
				t.Fatal("identity was created or attached despite the missing/mismatched state cookie")
			}

			// The stored state was not consumed: the real browser can still finish.
			ok := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state+"&code=abc", nil)
			ok.Header.Set("Accept", "application/json")
			ok.AddCookie(&http.Cookie{Name: auth.OIDCStateCookieName, Value: state})
			if rec := hr.do(t, ok, nil); rec.Code != http.StatusOK {
				t.Fatalf("legit callback after rejected one: status = %d, want 200; body %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlerInviteAccept(t *testing.T) {
	hr := newHarness(t)
	inviter, _ := signInEmail(t, hr.svc, hr.mailer, "host@example.com")
	if _, err := hr.svc.CreateInvite(context.Background(), inviter.ID, "invited@example.com"); err != nil {
		t.Fatal(err)
	}
	m, _ := hr.mailer.last()

	req := httptest.NewRequest("GET", "/api/auth/invites/accept?token="+tokenFromLink(t, m.link), nil)
	req.Header.Set("Accept", "application/json")
	rec := hr.do(t, req, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}

	// Second use of the same link is rejected.
	req2 := httptest.NewRequest("GET", "/api/auth/invites/accept?token="+tokenFromLink(t, m.link), nil)
	req2.Header.Set("Accept", "application/json")
	if rec := hr.do(t, req2, nil); rec.Code == http.StatusOK {
		t.Fatal("invite link reused successfully; want rejection")
	}
}
