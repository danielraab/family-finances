## 1. OIDC state binding and link intent

- [x] 1.1 Add migration `backend/internal/storage/postgres/migrations/0033_oidc_state_link_user.sql`: `ALTER TABLE oidc_login_state ADD COLUMN link_user_id uuid NULL REFERENCES users(id) ON DELETE CASCADE`
- [x] 1.2 Add `LinkUserID string` to `auth.OIDCState`. Persist and read it in `storage/postgres/auth.go` (`CreateOIDCState`/`ConsumeOIDCState`) and in `storage/memory`
- [x] 1.3 Change `Service.StartOIDC` to take `linkUserID` and store it. In `CompleteOIDC`, pass `currentUserID` to `resolveIdentity` only when it equals `st.LinkUserID` (non-empty), otherwise pass `""`
- [x] 1.4 Add `oidcStateCookieName = "ff_oidc_state"` and set/clear helpers in `internal/auth/handler.go` (`HttpOnly`, `SameSite=Lax`, `Path=/api/auth/oidc/`, `Max-Age` = `oidcStateTTL`, `Secure` = `cookieSecure`). Have `StartOIDC` return the state (or expose it) so `oidcStart` can set the cookie
- [x] 1.5 In `oidcCallback`, always clear the cookie. Reject with `ErrTokenInvalid` before `CompleteOIDC` when the cookie is missing or `subtle.ConstantTimeCompare(cookie, state) != 1`
- [x] 1.6 Handler tests: start sets the cookie with the right attributes; callback without the cookie gives 400 and leaves the state unconsumed; a mismatched cookie gives 400; a matching cookie succeeds; every callback response clears the cookie
- [x] 1.7 Service tests: started anonymously then completed while signed in as B, the identity is not attached to B; started and completed as A, it is attached to A; started as A and completed as B, it resolves anonymously
- [x] 1.8 Postgres integration test for the `link_user_id` round trip (`storage/postgres/auth_test.go`)

## 2. STARTTLS enforcement

- [x] 2.1 In `internal/mailer/mailer.go` `connect`, for `TLSStartTLS`, close the client and return a wrapped `ErrStartTLSUnavailable` when `STARTTLS` is not advertised. Log at `Error`, mentioning `SMTP_TLS=none`
- [x] 2.2 Mailer tests with a fake SMTP server: STARTTLS not advertised fails with no `MAIL FROM`/`RCPT`/`DATA` sent; `SMTP_TLS=none` still delivers
- [x] 2.3 Update the `SMTP_TLS` documentation in `backend/.env.example` (starttls fails closed; `none` is the explicit plaintext opt-in)

## 3. CSP configuration

- [x] 3.1 Add `config.CSPConfig` (`Mode` enforce|report-only|off, default enforce; `ScriptSrcExtra`, `ConnectSrcExtra`, `ImgSrcExtra`, `StyleSrcExtra`, `FrameSrcExtra`) loaded from `CSP_MODE`, `CSP_SCRIPT_SRC_EXTRA`, `CSP_CONNECT_SRC_EXTRA`, `CSP_IMG_SRC_EXTRA`, `CSP_STYLE_SRC_EXTRA`, `CSP_FRAME_SRC_EXTRA`. Split on whitespace. Reject an unknown mode or a token containing `;`, `,`, `\r`, `\n`
- [x] 3.2 Config tests: defaults, each extra variable, invalid mode, directive-injection rejection
- [x] 3.3 Document every `CSP_*` variable in `backend/.env.example` next to `ANALYTICS_SCRIPT`, with an analytics example

## 4. Inline script hashing

- [x] 4.1 Extract index building from `staticHandler` into `buildIndex(fsys, analyticsScript) (body []byte, inlineScriptHashes []string)`. `staticHandler` serves the returned body unchanged
- [x] 4.2 Implement a standard-library inline-`<script>` scanner (case-insensitive tags, quoted attributes containing `>`, skip `src=`, raw content up to `</script`) and `'sha256-<base64>'` hashing of the exact served bytes
- [x] 4.3 Scanner tests: the real `frontend/index.html` theme script, an analytics snippet with an inline plus an external script, uppercase tags, multiple scripts, no scripts

## 5. Security headers middleware

- [x] 5.1 Add `internal/httpapi/security.go`: `buildCSP(cfg config.CSPConfig, hashes []string) string` implementing the base policy from the design (D6) plus extras; `frame-src` drops `'none'` when extras are set
- [x] 5.2 Add `securityHeaders` middleware that sets `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, and, by mode, `Content-Security-Policy` or `Content-Security-Policy-Report-Only`. Wire it in `withMiddleware` inside `requestContext` so 404, 500 and panic responses carry it. Pass the CSP config through `httpapi.New`/`Deps`
- [x] 5.3 Middleware tests: headers on `/api/healthz`, static `/`, SPA fallback, `/api/` 404, a recovered panic; `report-only` and `off` modes; the hash of the bundle's theme script appears in `script-src`
- [x] 5.4 Wire the config into `main.go` (wiring only)

## 6. Contract, docs, verification

- [x] 6.1 Document the `ff_oidc_state` cookie (set on `/api/auth/oidc/start`) and the 400 for a missing or mismatched cookie on `/api/auth/oidc/callback` in `openapi/openapi.yaml`. Run `cd backend && go generate ./...` and `cd frontend && pnpm generate:api`
- [x] 6.2 Update `backend/AGENTS.md` (Authentication: OIDC state cookie and link intent; new "Security headers" section) and add a note to `frontend/AGENTS.md`: new external origins or inline scripts need CSP review
- [x] 6.3 Add a CHANGELOG entry flagging the operator-breaking changes (`SMTP_TLS=starttls` fails closed; CSP enforced by default; `CSP_*_EXTRA`/`report-only` for analytics)
- [ ] 6.4 Build the Docker image and load login, dashboard, location picker map, and passkey list under the default CSP. Confirm no CSP violations in the browser console
- [x] 6.5 `cd backend && gofmt -l . && go vet ./... && go test ./...`, plus the postgres integration tests against `docker compose up -d db`
