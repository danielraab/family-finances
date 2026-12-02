package auth

import (
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RenderError writes a JSON error response with the right status for a
// (possibly wrapped) sentinel error. package main wires httpapi.WriteError in
// so auth's sentinels are mapped to status codes in the one place that owns
// that table.
type RenderError func(w http.ResponseWriter, r *http.Request, err error)

// HandlerOptions configures NewHandler.
type HandlerOptions struct {
	// RenderError is required.
	RenderError RenderError
	// CookieSecure sets the Secure attribute on the session cookie.
	CookieSecure bool
	// ClientIP resolves the client address recorded on new sessions and used
	// as the per-IP rate-limit key — internal/clientip's trusted-proxy
	// resolver in production. Nil uses the request's direct peer.
	ClientIP func(*http.Request) string
	// IPLimiter throttles the unauthenticated sign-in endpoints per client
	// IP, one budget shared across all of them. Nil disables it.
	IPLimiter Limiter
}

// Handler is the auth HTTP surface, mounted by internal/httpapi at
// /api/auth/. It maps requests to Service calls and Service results (or
// sentinel errors) to responses; it holds no logic of its own.
type Handler struct {
	svc          *Service
	renderError  RenderError
	cookieSecure bool
	clientIP     func(*http.Request) string
	ipLimiter    Limiter
	mux          *http.ServeMux
}

// NewHandler builds the auth handler. opts.RenderError must be non-nil.
func NewHandler(svc *Service, opts HandlerOptions) *Handler {
	if opts.RenderError == nil {
		panic("auth: HandlerOptions.RenderError is required")
	}
	h := &Handler{
		svc:          svc,
		renderError:  opts.RenderError,
		cookieSecure: opts.CookieSecure,
		clientIP:     opts.ClientIP,
		ipLimiter:    opts.IPLimiter,
		mux:          http.NewServeMux(),
	}
	if h.clientIP == nil {
		h.clientIP = peerIP
	}

	h.mux.HandleFunc("POST /api/auth/email/start", h.throttle(h.emailStart))
	h.mux.HandleFunc("GET /api/auth/email/callback", h.throttle(h.emailCallback))
	h.mux.HandleFunc("GET /api/auth/oidc/start", h.throttle(h.oidcStart))
	h.mux.HandleFunc("GET /api/auth/oidc/callback", h.throttle(h.oidcCallback))
	h.mux.HandleFunc("GET /api/auth/config", h.config)
	h.mux.HandleFunc("GET /api/auth/me", h.me)
	h.mux.HandleFunc("PATCH /api/auth/me", h.patchMe)
	h.mux.HandleFunc("POST /api/auth/logout", h.logout)
	h.mux.HandleFunc("POST /api/auth/invites", h.createInvite)
	h.mux.HandleFunc("GET /api/auth/invites", h.listInvites)
	h.mux.HandleFunc("GET /api/auth/invites/mine", h.listMyInvites)
	h.mux.HandleFunc("GET /api/auth/invites/accept", h.throttle(h.acceptInvite))
	h.mux.HandleFunc("POST /api/auth/invites/{id}/revoke", h.revokeInvite)
	h.mux.HandleFunc("DELETE /api/auth/invites/{id}", h.deleteInvite)
	h.mux.HandleFunc("GET /api/auth/users", h.listUsers)
	h.mux.HandleFunc("POST /api/auth/users/{id}/disable", h.disableUser)
	h.mux.HandleFunc("POST /api/auth/users/{id}/enable", h.enableUser)
	h.mux.HandleFunc("DELETE /api/auth/users/{id}", h.deleteUser)
	h.mux.HandleFunc("GET /api/auth/passkeys", h.listPasskeys)
	h.mux.HandleFunc("DELETE /api/auth/passkeys/{id}", h.deletePasskey)
	h.mux.HandleFunc("POST /api/auth/passkeys/register/start", h.passkeyRegisterStart)
	h.mux.HandleFunc("POST /api/auth/passkeys/register/finish", h.passkeyRegisterFinish)
	h.mux.HandleFunc("POST /api/auth/passkeys/login/start", h.throttle(h.passkeyLoginStart))
	h.mux.HandleFunc("POST /api/auth/passkeys/login/finish", h.throttle(h.passkeyLoginFinish))

	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Never let a browser, proxy, or shared-device disk cache reuse a
	// response carrying a session cookie or another user's account data.
	w.Header().Set("Cache-Control", "no-store")
	h.mux.ServeHTTP(w, r)
}

// --- magic link ---------------------------------------------------------

func (h *Handler) emailStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &body); err != nil {
		h.renderError(w, r, ErrInvalidEmail)
		return
	}

	// Always 200, regardless of whether a mail goes out — no account
	// enumeration. An internal failure is logged by the service's caller; the
	// response is still 200.
	if err := h.svc.StartEmailLogin(r.Context(), body.Email); err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) emailCallback(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		h.renderError(w, r, ErrTokenInvalid)
		return
	}
	jsonClient := wantsJSON(r)
	user, session, err := h.svc.CompleteEmailLogin(r.Context(), token, h.sessionContext(r, jsonClient))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	h.completeSignIn(w, r, user, session, jsonClient, "")
}

// --- OIDC -------------------------------------------------------------

func (h *Handler) oidcStart(w http.ResponseWriter, r *http.Request) {
	start, err := h.svc.BeginOIDC(r.Context(), safeRelativePath(r.URL.Query().Get("redirect_to")), currentUserID(r))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	h.setOIDCStateCookie(w, start.State)
	http.Redirect(w, r, start.RedirectURL, http.StatusFound)
}

func (h *Handler) oidcCallback(w http.ResponseWriter, r *http.Request) {
	// The state cookie is single-use whatever the outcome.
	h.clearOIDCStateCookie(w)
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		h.renderError(w, r, ErrTokenInvalid)
		return
	}
	state, code := q.Get("state"), q.Get("code")
	if state == "" || code == "" {
		h.renderError(w, r, ErrTokenInvalid)
		return
	}
	// Double-submit check: the callback must arrive in the browser that
	// started the flow. Without it, an attacker could hand their own
	// callback URL to a signed-in victim (login CSRF). Checked before the
	// stored state is consumed, so a forged request burns nothing.
	if c, err := r.Cookie(OIDCStateCookieName); err != nil ||
		subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		h.renderError(w, r, ErrTokenInvalid)
		return
	}
	jsonClient := wantsJSON(r)
	user, session, returnTo, err := h.svc.CompleteOIDC(r.Context(), state, code, currentUserID(r), h.sessionContext(r, jsonClient))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	h.completeSignIn(w, r, user, session, jsonClient, returnTo)
}

// --- session endpoints ------------------------------------------------

// config reports which sign-in methods the client should offer. It needs no
// authentication — the login page is viewed by anonymous visitors. The only
// field today is oidc: an object with the button label and the start path when
// an OIDC provider is configured, or null. It exposes no provider secrets.
func (h *Handler) config(w http.ResponseWriter, r *http.Request) {
	type oidcLogin struct {
		Label     string `json:"label"`
		StartPath string `json:"start_path"`
	}
	body := struct {
		OIDC *oidcLogin `json:"oidc"`
	}{}
	if label, ok := h.svc.OIDCLogin(); ok {
		body.OIDC = &oidcLogin{Label: label, StartPath: "/api/auth/oidc/start"}
	}
	writeJSON(w, http.StatusOK, body)
}

// meResponse embeds User and adds the raw (unresolved) language preference —
// see internal/settings' design note on why /api/auth/me carries the raw
// value while GET /api/settings carries the resolved one.
type meResponse struct {
	User
	Language *string    `json:"language"`
	Session  *meSession `json:"session"`
}

// meSession describes the requesting session, so the client can explain the
// passkey re-authentication rule: a passkey may be registered until
// PasskeyRegistrationUntil (null for an API session, which never may).
type meSession struct {
	CreatedAt                time.Time     `json:"created_at"`
	Client                   SessionClient `json:"client"`
	PasskeyRegistrationUntil *time.Time    `json:"passkey_registration_until"`
}

func (h *Handler) meSession(r *http.Request) *meSession {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		return nil
	}
	return &meSession{
		CreatedAt:                sess.CreatedAt,
		Client:                   sess.Client,
		PasskeyRegistrationUntil: h.svc.PasskeyRegistrationUntil(sess),
	}
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return
	}
	writeJSON(w, http.StatusOK, meResponse{
		User:     user,
		Language: h.svc.UserLanguage(r.Context(), user.ID),
		Session:  h.meSession(r),
	})
}

// patchMe updates the authenticated user's profile — today just the display
// name. The body is validated in the service; an invalid value maps to 400
// via ErrInvalidDisplayName. The response mirrors me so the client can replace
// its whole user record.
func (h *Handler) patchMe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return
	}
	var body struct {
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		h.renderError(w, r, ErrInvalidDisplayName)
		return
	}
	updated, err := h.svc.SetDisplayName(r.Context(), user.ID, body.DisplayName)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, meResponse{
		User:     updated,
		Language: h.svc.UserLanguage(r.Context(), updated.ID),
		Session:  h.meSession(r),
	})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if _, ok := UserFromContext(r.Context()); !ok {
		writeUnauthorized(w)
		return
	}
	if err := h.svc.Logout(r.Context(), tokenFromRequest(r)); err != nil {
		h.renderError(w, r, err)
		return
	}
	if _, err := r.Cookie(CookieName); err == nil {
		h.clearCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- invites --------------------------------------------------------

func (h *Handler) createInvite(w http.ResponseWriter, r *http.Request) {
	inviter, ok := UserFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &body); err != nil {
		h.renderError(w, r, ErrInvalidEmail)
		return
	}
	inv, err := h.svc.CreateInvite(r.Context(), inviter.ID, body.Email)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, InviteInfo{
		ID:    inv.ID,
		Email: inv.Email,
		InvitedBy: InviteInviter{
			ID:          inviter.ID,
			Email:       inviter.Email,
			DisplayName: inviter.DisplayName,
		},
		CreatedAt:  inv.CreatedAt,
		ExpiresAt:  inv.ExpiresAt,
		AcceptedAt: inv.AcceptedAt,
	})
}

func (h *Handler) listInvites(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	invites, err := h.svc.ListInvites(r.Context())
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, invites)
}

func (h *Handler) listMyInvites(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return
	}
	invites, err := h.svc.ListMyInvites(r.Context(), user.ID)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, invites)
}

func (h *Handler) revokeInvite(w http.ResponseWriter, r *http.Request) {
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return
	}
	inv, err := h.svc.RevokeInvite(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (h *Handler) deleteInvite(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if err := h.svc.SoftDeleteInvite(r.Context(), r.PathValue("id")); err != nil {
		h.renderError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- admin: users ----------------------------------------------------

// requireAdmin returns the authenticated admin user, or writes 401/403 and
// returns ok=false. The first real use of is_admin as an authorization
// boundary in the backend.
func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) (User, bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return User{}, false
	}
	if !user.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return User{}, false
	}
	return user, true
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	users, err := h.svc.ListUsers(r.Context())
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	out := make([]AdminUser, len(users))
	for i, u := range users {
		out[i] = toAdminUser(u)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) disableUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	u, err := h.svc.DisableUser(r.Context(), r.PathValue("id"))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAdminUser(u))
}

func (h *Handler) enableUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	u, err := h.svc.EnableUser(r.Context(), r.PathValue("id"))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAdminUser(u))
}

func (h *Handler) deleteUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if err := h.svc.SoftDeleteUser(r.Context(), r.PathValue("id")); err != nil {
		h.renderError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) acceptInvite(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		h.renderError(w, r, ErrInviteInvalid)
		return
	}
	jsonClient := wantsJSON(r)
	user, session, err := h.svc.AcceptInvite(r.Context(), token, h.sessionContext(r, jsonClient))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	h.completeSignIn(w, r, user, session, jsonClient, "")
}

// --- passkeys ----------------------------------------------------------

// sessionUser is the authenticated user and the session they authenticated
// with, or a 401 already written.
func (h *Handler) sessionUser(w http.ResponseWriter, r *http.Request) (User, Session, bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return User{}, Session{}, false
	}
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return User{}, Session{}, false
	}
	return user, sess, true
}

func (h *Handler) listPasskeys(w http.ResponseWriter, r *http.Request) {
	user, sess, ok := h.sessionUser(w, r)
	if !ok {
		return
	}
	list, err := h.svc.ListPasskeys(r.Context(), user.ID, sess)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// deletePasskey needs no fresh session: removing a passkey must always be
// possible. Deleting the passkey behind the current session signs it out.
func (h *Handler) deletePasskey(w http.ResponseWriter, r *http.Request) {
	user, sess, ok := h.sessionUser(w, r)
	if !ok {
		return
	}
	endedCurrent, err := h.svc.DeletePasskey(r.Context(), user.ID, r.PathValue("id"), sess)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	if endedCurrent {
		if _, err := r.Cookie(CookieName); err == nil {
			h.clearCookie(w)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) passkeyRegisterStart(w http.ResponseWriter, r *http.Request) {
	user, sess, ok := h.sessionUser(w, r)
	if !ok {
		return
	}
	ceremony, err := h.svc.StartPasskeyRegistration(r.Context(), user, sess)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ceremony)
}

func (h *Handler) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	user, sess, ok := h.sessionUser(w, r)
	if !ok {
		return
	}
	var body struct {
		CeremonyID string          `json:"ceremony_id"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := decodeJSON(r, &body); err != nil {
		h.renderError(w, r, ErrPasskeyInvalid)
		return
	}
	info, err := h.svc.FinishPasskeyRegistration(r.Context(), user, sess, body.CeremonyID, body.Name, body.Credential)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

func (h *Handler) passkeyLoginStart(w http.ResponseWriter, r *http.Request) {
	ceremony, err := h.svc.StartPasskeyLogin(r.Context())
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ceremony)
}

// passkeyLoginFinish always establishes a cookie session — the ceremony is
// browser-only — and answers 200 with the user, since it is called by fetch
// rather than navigated to. A session cookie already on the request is
// revoked once the new one is issued: re-authenticating replaces the
// session instead of stacking a second one.
func (h *Handler) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CeremonyID string          `json:"ceremony_id"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := decodeJSON(r, &body); err != nil {
		h.renderError(w, r, ErrPasskeyAuthFailed)
		return
	}
	user, token, err := h.svc.CompletePasskeyLogin(r.Context(), body.CeremonyID, body.Credential, h.sessionContext(r, false))
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	if old, err := r.Cookie(CookieName); err == nil && old.Value != "" {
		_ = h.svc.Logout(r.Context(), old.Value)
	}
	h.setSessionCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

// --- shared helpers -------------------------------------------------

// completeSignIn finishes a sign-in flow: a JSON client gets the token and the
// user in the body; a browser gets the ff_session cookie and a redirect to a
// validated in-app path.
func (h *Handler) completeSignIn(w http.ResponseWriter, r *http.Request, user User, session string, jsonClient bool, returnTo string) {
	if jsonClient {
		writeJSON(w, http.StatusOK, map[string]any{
			"session_token": session,
			"user":          user,
		})
		return
	}
	h.setSessionCookie(w, session)
	http.Redirect(w, r, safeRelativePathOrRoot(returnTo), http.StatusFound)
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, session string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    session,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// oidcStatePath scopes the OIDC state cookie to the two OIDC routes.
const oidcStatePath = "/api/auth/oidc/"

// setOIDCStateCookie binds an OIDC flow's state to this browser. SameSite=Lax
// (not Strict) because the provider's redirect back is a cross-site top-level
// navigation.
func (h *Handler) setOIDCStateCookie(w http.ResponseWriter, state string) {
	http.SetCookie(w, &http.Cookie{
		Name:     OIDCStateCookieName,
		Value:    state,
		Path:     oidcStatePath,
		MaxAge:   int(oidcStateTTL / time.Second),
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearOIDCStateCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     OIDCStateCookieName,
		Value:    "",
		Path:     oidcStatePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// wantsJSON is the browser-vs-API client discriminator: an explicit client=api
// query marker, or an Accept header asking for JSON.
func wantsJSON(r *http.Request) bool {
	if r.URL.Query().Get("client") == "api" {
		return true
	}
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// throttle applies the per-IP limit to an unauthenticated sign-in endpoint.
// It runs before the body is read, so a refused request has no side effect.
func (h *Handler) throttle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.ipLimiter != nil {
			ip := h.clientIP(r)
			if ok, retryAfter := h.ipLimiter.Allow("ip:" + ip); !ok {
				secs := int(math.Ceil(retryAfter.Seconds()))
				if secs < 1 {
					secs = 1
				}
				// The resolved client IP (behind trusted proxies, the
				// forwarded one), so an operator can see who is hammering
				// sign-in — the counterpart of the per-recipient log line.
				slog.InfoContext(r.Context(), "sign-in request refused: client IP rate limit",
					"ip", ip, "method", r.Method, "path", r.URL.Path, "retry_after_s", secs)
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				h.renderError(w, r, ErrRateLimited)
				return
			}
		}
		next(w, r)
	}
}

func (h *Handler) sessionContext(r *http.Request, jsonClient bool) SessionContext {
	client := ClientWeb
	if jsonClient {
		client = ClientAPI
	}
	return SessionContext{Client: client, UserAgent: r.UserAgent(), IP: h.clientIP(r)}
}

// peerIP is the default ClientIP: the direct peer, no proxy headers.
func peerIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// currentUserID is the id of the already-authenticated user on the request, or
// "" — the seam that turns any sign-in flow into an explicit account link.
func currentUserID(r *http.Request) string {
	if u, ok := UserFromContext(r.Context()); ok {
		return u.ID
	}
	return ""
}

func tokenFromRequest(r *http.Request) string {
	const prefix = "Bearer "
	if h := r.Header.Get("Authorization"); len(h) > len(prefix) && strings.EqualFold(h[:len(prefix)], prefix) {
		return strings.TrimSpace(h[len(prefix):])
	}
	if c, err := r.Cookie(CookieName); err == nil {
		return c.Value
	}
	return ""
}

// safeRelativePath returns target only if it is a same-origin relative path
// ("/x", no scheme, no host, no "//" prefix); otherwise "".
func safeRelativePath(target string) string {
	if target == "" || !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return ""
	}
	return target
}

func safeRelativePathOrRoot(target string) string {
	if p := safeRelativePath(target); p != "" {
		return p
	}
	return "/"
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeUnauthorized(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
}
