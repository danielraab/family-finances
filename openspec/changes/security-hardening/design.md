## Context

A codebase security review (see `proposal.md`) found three problems that this
change fixes together:

1. **OIDC login CSRF.** `StartOIDC` persists `state`/`nonce`/PKCE verifier in
   `oidc_login_state`, but nothing ties them to the browser that started the
   flow. `oidcCallback` passes `currentUserID(r)` (any session on the callback
   request) into `CompleteOIDC`, and `ResolveLink` attaches a new identity to
   that user. The callback is a top-level `GET`, so the `SameSite=Lax`
   `ff_session` cookie is sent with it, even from a link on another site.

   ```
   attacker: /oidc/start ─▶ IdP ─▶ 302 callback?state&code   (stops here)
                                          │ link / redirect
                                          ▼
   victim:   GET callback + ff_session ─▶ ActionAttach(victim) ─▶ takeover
   ```

2. **STARTTLS downgrade.** `mailer.connect` upgrades only
   `if client.Extension("STARTTLS")` is true, and otherwise continues in
   plaintext. `smtp.PlainAuth` refuses credentials without TLS, so this only
   leaks when `SMTP_USERNAME` is empty, but magic-link tokens are bearer
   credentials.

3. **No security headers.** `httpapi.withMiddleware` sets only
   `X-Request-Id`.

Constraints: standard library only (no new dependencies without a proposal),
`os.Getenv` only in `internal/config`, routing and middleware in
`internal/httpapi`, domain packages without `net/http` status logic.

## Goals / Non-Goals

**Goals:**
- An OIDC callback can complete only in the browser that started the flow, and
  can attach an identity only to the user who started it.
- `SMTP_TLS=starttls` never sends message data in cleartext.
- Every response carries baseline security headers and a strict CSP that the
  current frontend bundle and an operator's `ANALYTICS_SCRIPT` can live with.

**Non-Goals:**
- Magic-link or invite confirm pages (GET consumption, login CSRF into the
  attacker's own account): deferred.
- CSP violation reporting endpoints (`report-uri`/`report-to`).
- Nonce-based CSP (needs per-request HTML rendering, which conflicts with the
  "rendered once at startup" rule in `backend-static-serving`).
- HSTS: a TLS-terminating reverse proxy is the right place to set it, and
  setting it from the app would break plain-HTTP local setups.

## Decisions

### D1. Bind OIDC `state` with a dedicated cookie (double submit)

`oidcStart` sets `ff_oidc_state=<state>`: `HttpOnly`, `SameSite=Lax` (the IdP
redirect is a cross-site top-level navigation, so `Strict` would drop it),
`Path=/api/auth/oidc/`, `Max-Age=600` (= `oidcStateTTL`), `Secure` from
`AUTH_COOKIE_SECURE`. `oidcCallback` always clears the cookie, then requires
`subtle.ConstantTimeCompare(cookie, state) == 1` **before** calling
`CompleteOIDC`. A mismatch maps to `ErrTokenInvalid` (400) without consuming
the stored state.

The check lives in the handler, because cookies are an HTTP concern. The
service stays transport-agnostic.

*Alternatives:* store a hash of a separate random value instead of `state`
itself. That adds nothing: `state` is already 256-bit random and the cookie is
`HttpOnly` and path-scoped. An HMAC-signed state with no DB row was also
considered, but it would replace a working mechanism for no security gain.

*Concurrent flows:* starting OIDC in two tabs overwrites the cookie, so the
first tab's callback fails. This is acceptable. The user retries.

### D2. Record linking intent at start (`link_user_id`)

`StartOIDC(ctx, returnTo, linkUserID string)` stores
`OIDCState.LinkUserID` (new column `oidc_login_state.link_user_id uuid NULL`,
`REFERENCES users(id) ON DELETE CASCADE`, migration
`0033_oidc_state_link_user.sql`). `oidcStart` passes `currentUserID(r)`.

In `CompleteOIDC`, the effective current user is:

```
linkUser := ""
if st.LinkUserID != "" && st.LinkUserID == currentUserID { linkUser = currentUserID }
```

and `identityInput.currentUserID = linkUser`. A mismatch (for example signed
out, or a different user) falls back to anonymous resolution rather than an
error. That matches what a fresh, unauthenticated sign-in would do and keeps
the flow usable.

D1 alone stops the attack as described. D2 is defense in depth: it also covers
a session swap between start and callback in the same browser, and makes the
spec rule ("only the initiator may link") hold without relying on cookie
mechanics.

*Alternative:* remove implicit linking and add an explicit authenticated
`POST /api/auth/oidc/link`. Rejected for now: it needs frontend work, and A
keeps current behavior.

### D3. STARTTLS fails closed

In `connect`, for `TLSStartTLS`: when `STARTTLS` is not advertised, return
`ErrStartTLSUnavailable` (wrapped, closing the client) instead of continuing.
`send` already propagates errors: `POST /api/auth/email/start` returns them
through `renderError` (a 5xx, as for any mail failure today), so the HTTP
behavior does not change. Add an explicit `slog.Error` in `connect` naming
`SMTP_TLS=none` as the opt-out, so operators see the reason. `TLSNone` stays plaintext, and `TLSImplicit` is unchanged.

*Alternative:* a startup probe. Rejected because it adds a network dial at
boot and the relay can change later. Per-send enforcement is the actual
guarantee.

### D4. Security headers as outer middleware with a precomputed CSP

New `internal/httpapi/security.go` adds `securityHeaders(next, policy)`,
placed in `withMiddleware` right inside `requestContext`, so panics (500) and
the `/api/` 404 also carry the headers. The headers are set before `next`
runs. Handlers do not override them.

The policy string is built once in `New()` from `config.CSP` plus the inline
script hashes. The middleware only does `Header().Set`, with no per-request
work.

The CSP applies to every response, JSON included. On non-HTML responses it
has no effect, and a single code path is simpler and safer than
content-type sniffing.

### D5. Inline script hashing at startup

`staticHandler` already computes the final `indexBody` once (after the
`ANALYTICS_SCRIPT` splice). Extract that into an exported-in-package step,
`buildIndex(fsys, analytics) (body []byte, inlineHashes []string)`, so
`New()` can feed the hashes into the CSP builder and the static handler serves
the exact same bytes.

Script extraction: scan `indexBody` with `golang.org/x/net/html`? No, that is
a new dependency. Use a small, careful scanner over the standard library: find
`<script` tags case-insensitively, parse the attribute section up to `>`, skip
tags with a `src` attribute, and take the content up to the next
`</script` (case-insensitive). Hash the raw bytes between `>` and `</script`
exactly as served, which is what browsers hash. Unit-test the scanner on the
real `frontend/index.html` shape, on attributes containing `>` inside quotes,
on uppercase tags, and on multiple scripts.

*Alternative:* move the theme script into an external file
(`/theme-init.js`). That avoids hashing for the bundle, but analytics snippets
still need it, so one mechanism covers both. The inline script also must stay
inline to run before first paint without an extra request.

### D6. Base policy and its derivation from the bundle

| Directive | Value | Why |
|---|---|---|
| `default-src` | `'self'` | fallback |
| `script-src` | `'self'` + hashes + extra | Vite emits external module scripts only. Inline scripts are hashed |
| `style-src` | `'self' 'unsafe-inline'` + extra | Leaflet and React set `style=` attributes. Low risk: no script execution via CSS in modern browsers |
| `img-src` | `'self' data: https://*.tile.openstreetmap.org` + extra | OSM tiles, Vite-inlined small images, passkey provider `data:image/svg+xml` icons |
| `font-src` | `'self' data:` | `@fontsource-variable/geist*`. Vite may inline small subsets as `data:` |
| `connect-src` | `'self'` + extra | relative `/api/...` only |
| `frame-src` | `'none'`, replaced by extra when set | no iframes. Consent managers may need one |
| `frame-ancestors` | `'none'` | clickjacking. `X-Frame-Options: DENY` covers old browsers |
| `base-uri` / `form-action` | `'self'` | |
| `object-src` | `'none'` | |

The OSM attribution link (`https://www.openstreetmap.org`) is a navigation,
not a fetch, so CSP does not restrict it.

### D7. Configuration

`config.CSPConfig{Mode, ScriptSrcExtra, ConnectSrcExtra, ImgSrcExtra,
StyleSrcExtra, FrameSrcExtra []string}`. Extras are split on whitespace. A
token containing `;`, `,`, `\r`, or `\n` makes `Load()` fail. `Mode` is
validated like `SMTP_TLS`.

## Risks / Trade-offs

- [The default `CSP_MODE=enforce` breaks existing analytics that load external
  scripts] → `.env.example` and the changelog explain the `CSP_*_EXTRA`
  variables and `report-only`. The proposal marks this as operator-breaking.
- [The SMTP change stops mail for deployments relying on a plaintext relay
  under the default] → The error log names the fix (`SMTP_TLS=none`). Marked
  breaking in the proposal and changelog.
- [Cookie-less OIDC clients break] → None exist in the repo. The API contract
  documents the cookie.
- [The hand-rolled script scanner misses an inline script, so the browser
  blocks it (fail closed, visible in the console)] → Tests on real inputs.
  `report-only` lets operators diagnose.
- [A frontend change adds an inline script or a new external origin and
  silently breaks under CSP] → Inline scripts are hashed automatically. Add a
  note to `frontend/AGENTS.md` that new external origins need a matching CSP
  entry in `internal/httpapi/security.go`.
- [Two tabs starting OIDC] → The second flow wins, and the first gets 400.
  Acceptable.

## Migration Plan

1. Migration `0033` adds a nullable column, so there is no backfill. Rows that
   are mid-flight at deploy have `link_user_id` NULL and no cookie, so those
   callbacks fail once and the user retries.
2. Deploy. Operators using `ANALYTICS_SCRIPT` with external sources set the
   `CSP_*_EXTRA` variables first, or deploy with `CSP_MODE=report-only` and
   tighten afterwards.
3. Rollback: the previous image ignores the new column and cookie. The
   migration is forward-only, and the extra column is harmless.

## Open Questions

- Should `ErrStartTLSUnavailable` also be surfaced to admins (for example a
  health-check flag), or are logs enough? The proposal assumes logs are
  enough.
