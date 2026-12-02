## Why

A security review of the codebase found one high-severity and one medium-severity
vulnerability, plus missing browser hardening:

- **OIDC login CSRF leading to account takeover (high).** The OIDC `state` is
  stored only server-side and is not bound to the browser that started the
  flow, and the callback attaches a new provider identity to *whoever's*
  session cookie arrives with it. An attacker can complete the provider login
  with their own identity, stop before the callback, and get a signed-in victim
  to open that callback URL. The attacker's `(issuer, subject)` is then
  attached to the victim's account, and the attacker can sign in as the victim
  from then on.
- **SMTP STARTTLS silently downgrades to plaintext (medium).** With
  `SMTP_TLS=starttls` (the default), a relay that does not advertise
  `STARTTLS`, or a network attacker who strips it, causes mail to be sent in
  cleartext. Magic-link and invite mails carry bearer sign-in tokens.
- **No browser security headers.** No response sets `Content-Security-Policy`,
  `X-Frame-Options`, `X-Content-Type-Options`, or `Referrer-Policy`, so the app
  can be framed (clickjacking) and has no defense-in-depth against script
  injection.

## What Changes

- **OIDC state is bound to the browser.** `GET /api/auth/oidc/start` sets a
  short-lived `ff_oidc_state` cookie carrying the issued `state`.
  `GET /api/auth/oidc/callback` rejects the request unless that cookie matches
  the `state` query parameter, and always clears the cookie.
- **OIDC linking intent is captured at start, not at callback.** The OIDC
  login state records the user who was signed in when the flow *started*
  (`link_user_id`, new nullable column). The callback attaches the new identity
  to the current user only when that recorded user equals the user signed in
  at callback time. Otherwise the callback resolves the identity exactly as an
  anonymous sign-in would. Explicit linking still works for a signed-in user
  who starts the OIDC flow themselves.
- **BREAKING (OIDC clients without cookies):** an OIDC flow whose start and
  callback are not made by the same cookie-carrying browser no longer
  completes. No such client exists in this repository.
- **STARTTLS is enforced.** In `SMTP_TLS=starttls` mode, sending fails with an
  error (logged at `Error`) when the server does not advertise `STARTTLS`.
  Plaintext delivery is possible only with an explicit `SMTP_TLS=none`.
- **BREAKING (operators):** a deployment whose relay never offered STARTTLS
  under the default `SMTP_TLS=starttls` stops sending mail until it sets
  `SMTP_TLS=none` (or fixes the relay).
- **Security headers on every response:** `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, `Referrer-Policy: same-origin`, and a strict
  `Content-Security-Policy` (self-only scripts, `frame-ancestors 'none'`,
  OpenStreetMap tiles and `data:` images allowed).
- **Inline scripts in `index.html` are allowed by hash.** The SHA-256 of every
  inline `<script>` in the served `index.html` (the bundle's own pre-paint
  theme script and any inline script in `ANALYTICS_SCRIPT`) is computed once at
  startup and added to `script-src`.
- **CSP escape hatch for analytics:** new environment variables
  `CSP_MODE` (`enforce` | `report-only` | `off`, default `enforce`) and
  `CSP_SCRIPT_SRC_EXTRA`, `CSP_CONNECT_SRC_EXTRA`, `CSP_IMG_SRC_EXTRA`,
  `CSP_STYLE_SRC_EXTRA`, `CSP_FRAME_SRC_EXTRA` (space-separated sources
  appended to the matching directive).
- **BREAKING (operators):** a deployment whose `ANALYTICS_SCRIPT` loads an
  external script or contacts a third-party origin must add those origins via
  the `CSP_*_EXTRA` variables, or set `CSP_MODE=report-only`/`off`.

Out of scope: a confirm page for magic-link and invite links (GET consumption
by mail scanners, login CSRF into the attacker's own account), UI copy about
category and tag share visibility, and the default Postgres password in
`docker-compose.yml` (documentation only).

## Capabilities

### New Capabilities
- `http-security-headers`: response security headers and the
  Content-Security-Policy served on every backend response, including inline
  script hashing and the operator-configurable CSP mode and extra sources.

### Modified Capabilities
- `authentication`: the OIDC flow binds `state` to the browser with a cookie;
  "explicit link while authenticated" requires that the same user started and
  completed the flow; `SMTP_TLS=starttls` refuses to send without STARTTLS.

## Impact

- **Backend code:** `internal/auth` (`handler.go` OIDC start/callback cookie
  handling, `service.go` `StartOIDC`/`CompleteOIDC`, `OIDCState` type),
  `internal/storage/postgres` (new migration
  `0033_oidc_state_link_user.sql`, `auth.go` OIDC state queries),
  `internal/storage/memory` (OIDC state store), `internal/mailer` (STARTTLS
  enforcement), `internal/httpapi` (new security-headers middleware, inline
  script hashing next to `static.go`), `internal/config` (CSP variables),
  `main.go` wiring.
- **Configuration:** new `CSP_*` variables documented in
  `backend/.env.example`. The `SMTP_TLS` documentation changes.
- **API contract:** `openapi/openapi.yaml` documents the `ff_oidc_state`
  cookie and the new rejection case on `/api/auth/oidc/callback`. Regenerate
  `backend/openapi.yaml` and `frontend/src/api/schema.d.ts`.
- **Frontend:** no code change expected. The CSP has been checked against the
  current bundle: the inline theme script in `index.html` (hashed), Leaflet's
  inline styles (`style-src 'unsafe-inline'`), OSM tiles
  (`https://*.tile.openstreetmap.org`), and passkey provider icons as `data:`
  SVG URIs.
- **Dependencies:** none added.
