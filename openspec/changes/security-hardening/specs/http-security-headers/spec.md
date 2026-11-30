## ADDED Requirements

### Requirement: Baseline security headers on every response

The backend SHALL set the following headers on every HTTP response
(`/api/...` routes, the static frontend, the SPA fallback, and error
responses):

- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Referrer-Policy: same-origin`

These headers SHALL NOT depend on `CSP_MODE`.

#### Scenario: API response carries baseline headers

- **WHEN** a client requests `GET /api/healthz`
- **THEN** the response carries `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, and `Referrer-Policy: same-origin`

#### Scenario: Static response carries baseline headers

- **WHEN** a client requests `/` or a client route such as `/accounts`
- **THEN** the response carries the same three headers

#### Scenario: Baseline headers survive CSP off

- **WHEN** the backend runs with `CSP_MODE=off`
- **THEN** responses still carry the three baseline headers

### Requirement: Content-Security-Policy on every response

Unless `CSP_MODE=off`, every response SHALL carry a Content-Security-Policy,
computed once at startup. Its base directives SHALL be:

```
default-src 'self';
script-src 'self' <inline-script hashes>;
style-src 'self' 'unsafe-inline';
img-src 'self' data: https://*.tile.openstreetmap.org;
connect-src 'self';
font-src 'self' data:;
frame-src 'none';
frame-ancestors 'none';
base-uri 'self';
form-action 'self';
object-src 'none'
```

`script-src` SHALL NOT contain `'unsafe-inline'` or `'unsafe-eval'` unless an
operator adds them through `CSP_SCRIPT_SRC_EXTRA`.

#### Scenario: Default policy is enforced

- **WHEN** the backend runs with no `CSP_*` variables set
- **THEN** every response carries a `Content-Security-Policy` header
  containing `frame-ancestors 'none'`, `object-src 'none'`, and a
  `script-src` that does not contain `'unsafe-inline'`

#### Scenario: The bundled frontend works under the default policy

- **WHEN** the production frontend bundle is served under the default policy
  and a user opens the login page, the dashboard, and a location picker map
- **THEN** the browser reports no CSP violations

### Requirement: Inline scripts in index.html are allowed by hash

The backend SHALL, at startup and after `ANALYTICS_SCRIPT` has been spliced
into `index.html`, find every inline `<script>` element (one with no `src`
attribute) in the served `index.html`, compute the SHA-256 of its exact
content, and add each as a `'sha256-<base64>'` source to `script-src`. This
SHALL cover both the bundle's own inline scripts (such as the pre-paint theme
script) and inline scripts in `ANALYTICS_SCRIPT`. The hashes SHALL be computed
from the same bytes that are served.

#### Scenario: Bundle's pre-paint theme script is allowed

- **WHEN** the bundled `index.html` contains an inline theme script
- **THEN** `script-src` contains the `'sha256-…'` hash of exactly that
  script's content

#### Scenario: Inline analytics script is allowed

- **WHEN** `ANALYTICS_SCRIPT` contains an inline `<script>` element
- **THEN** `script-src` contains that script's hash, and the browser executes
  it without a CSP violation

#### Scenario: Changed inline script is blocked

- **WHEN** an inline script whose content differs from any served inline
  script is injected into the page at runtime
- **THEN** the browser refuses to execute it

### Requirement: Operator-configurable CSP mode and extra sources

The CSP SHALL be configurable from the environment, read in `internal/config`
and documented in `backend/.env.example`:

- `CSP_MODE`: `enforce` (default) sends `Content-Security-Policy`;
  `report-only` sends the same policy as
  `Content-Security-Policy-Report-Only`; `off` sends neither. Any other value
  SHALL make `config.Load()` fail.
- `CSP_SCRIPT_SRC_EXTRA`, `CSP_CONNECT_SRC_EXTRA`, `CSP_IMG_SRC_EXTRA`,
  `CSP_STYLE_SRC_EXTRA`, `CSP_FRAME_SRC_EXTRA`: space-separated source
  expressions appended to `script-src`, `connect-src`, `img-src`,
  `style-src`, and `frame-src` respectively. When `CSP_FRAME_SRC_EXTRA` is
  set, `'none'` SHALL be dropped from `frame-src`.

A source expression containing `;`, `,`, or a newline SHALL make
`config.Load()` fail, so an extra value cannot inject another directive.

#### Scenario: External analytics origin is added

- **WHEN** `CSP_SCRIPT_SRC_EXTRA=https://analytics.example.com` and
  `CSP_CONNECT_SRC_EXTRA=https://analytics.example.com`
- **THEN** `script-src` and `connect-src` each end with
  `https://analytics.example.com`

#### Scenario: Report-only mode

- **WHEN** `CSP_MODE=report-only`
- **THEN** responses carry `Content-Security-Policy-Report-Only` with the
  policy and no `Content-Security-Policy` header

#### Scenario: CSP off

- **WHEN** `CSP_MODE=off`
- **THEN** responses carry neither CSP header

#### Scenario: Directive injection is rejected

- **WHEN** `CSP_SCRIPT_SRC_EXTRA` is `https://a.example; script-src *`
- **THEN** `config.Load()` returns an error and the server does not start

#### Scenario: Unknown mode is rejected

- **WHEN** `CSP_MODE=permissive`
- **THEN** `config.Load()` returns an error and the server does not start
