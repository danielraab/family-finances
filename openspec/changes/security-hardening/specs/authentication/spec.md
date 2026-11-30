## MODIFIED Requirements

### Requirement: User accounts with linkable sign-in identities

The backend SHALL model a `user` account separately from the means used to sign
in to it. Each user SHALL have one or more `identity` records; every identity
SHALL be of kind `email` or `oidc` and SHALL belong to exactly one user. An
`email` identity SHALL carry the verified email address. An `oidc` identity
SHALL carry the provider issuer and the provider subject (`sub`) and SHALL be
unique on that pair. An `email` identity SHALL be unique on its address.

A user's `email` address SHALL be normalized (trimmed, lower-cased) before
storage and comparison.

#### Scenario: New person signs in and an account is created

- **WHEN** a person completes a sign-in flow for an email or provider subject
  that matches no existing identity, and account creation is permitted
- **THEN** a new `user` is created with exactly one `identity` recording that
  sign-in method

#### Scenario: Second method links to the same account

- **WHEN** a person who already has an account completes a second sign-in flow
  whose verified email matches their existing account
- **THEN** a new `identity` of the second kind is attached to that same `user`
  and no second account is created

#### Scenario: Explicit link while authenticated

- **WHEN** an authenticated user starts the OIDC sign-in flow and then, still
  authenticated as that same user, completes it for a provider identity not
  yet attached to any user
- **THEN** that identity is attached to the authenticated user's account

#### Scenario: Callback session alone never authorizes a link

- **WHEN** an OIDC flow is started with no session (or with a session of user
  A) and the callback is completed while authenticated as a different user B,
  for a provider identity not yet attached to any user
- **THEN** the identity is NOT attached to user B; it is resolved as an
  anonymous sign-in would resolve it (attach by verified email, or create, or
  reject under the registration policy)

Explicit linking SHALL be authorized only by the user who was authenticated
when `GET /api/auth/oidc/start` was called, recorded with the server-side OIDC
login state. A session present only at callback time SHALL NOT authorize
attaching an identity, because the callback URL can be delivered to a
different, signed-in browser (login CSRF).

This applies to OIDC only. Magic-link and invite-acceptance completion SHALL
NOT consult any session already present on the request: a magic link proves
control of one specific address and an invite names one specific address, so
completing either SHALL always resolve to (or create) that address's own
account — never merge into an unrelated account the browser happens to still
be signed into. (Without this restriction, a stale or shared session cookie —
e.g. a device or browser reused across staging test accounts — would cause a
person following their own magic-link or invite email to be silently signed
in as whoever that leftover session belonged to.)

#### Scenario: Identity uniqueness is enforced

- **WHEN** a sign-in would attach an `oidc` identity whose `(issuer, subject)`
  already belongs to another user, or an `email` identity whose address already
  belongs to another user
- **THEN** the operation does not move or duplicate the identity; the person is
  signed in as the owning user

### Requirement: Magic-link sign-in over SMTP

`POST /api/auth/email/start` SHALL accept an email address and SHALL always
respond `200` regardless of whether an account exists or an email is sent, to
prevent account enumeration. An email SHALL be sent only when the address is
permitted: it belongs to an existing, non-disabled, non-deleted user, OR
signup is enabled and the address passes the domain allow-list, OR the
address has an unexpired invite.

When an email is sent it SHALL contain a link to `GET /api/auth/email/callback`
carrying a single-use token of at least 256 bits of entropy, stored hashed,
expiring after `AUTH_MAGIC_LINK_TTL`. The callback SHALL verify and atomically
consume the token, establish the session, and respond per the browser or JSON
client rules above. A consumed or expired token SHALL be rejected. A token
whose address now belongs to a disabled or soft-deleted user SHALL also be
rejected, without establishing a session.

Mail SHALL be sent over SMTP configured entirely from environment variables
(`SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM`,
`SMTP_TLS`). The implementation MAY use the standard library; a third-party
mail library MAY be introduced only if implicit-TLS, XOAUTH2, or MIME
requirements make the standard library insufficient.

`SMTP_TLS` SHALL be one of `starttls` (the default), `implicit`, or `none`.
With `starttls`, the connection SHALL be upgraded with STARTTLS before any
authentication or message data is sent; if the server does not advertise
STARTTLS, or the upgrade fails, the send SHALL fail with an error, be logged
at `Error` level, and no message data SHALL be transmitted. Mail SHALL be sent
over an unencrypted connection only when `SMTP_TLS=none` is configured
explicitly.

#### Scenario: STARTTLS not offered fails closed

- **WHEN** `SMTP_TLS` is `starttls` and the SMTP server's EHLO response does
  not advertise `STARTTLS`
- **THEN** the send fails, an `Error` log line is written, and no `MAIL FROM`,
  `RCPT TO`, or message data is sent

#### Scenario: Explicit plaintext mode still delivers

- **WHEN** `SMTP_TLS` is `none` and the server does not advertise `STARTTLS`
- **THEN** the message is delivered over the unencrypted connection

#### Scenario: Start never reveals account existence

- **WHEN** `POST /api/auth/email/start` is called for an address with no
  account and no invite while signup is disabled
- **THEN** the response is `200` and no email is sent

#### Scenario: Permitted address receives a working link

- **WHEN** `POST /api/auth/email/start` is called for a permitted address
- **THEN** an email is sent whose link, when followed, signs the person in

#### Scenario: Token is single-use

- **WHEN** a magic-link token is used a second time
- **THEN** the second attempt is rejected and no session is created

#### Scenario: Expired token is rejected

- **WHEN** a magic-link callback is invoked after `AUTH_MAGIC_LINK_TTL` has
  elapsed
- **THEN** it is rejected and no session is created

#### Scenario: Disabled or deleted account cannot sign in

- **WHEN** a magic-link callback is completed for a token whose address
  belongs to a disabled or soft-deleted user
- **THEN** the callback is rejected and no session is created

### Requirement: OIDC sign-in with a single configured provider

The backend SHALL support exactly one OIDC provider, configured by
`OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_SCOPES`
(default `openid email profile`), and `OIDC_LABEL` (default `Single sign-on`, a
human-facing button label), discovered via the issuer's
`.well-known/openid-configuration`. An OIDC client SHALL be constructed only when
both `OIDC_ISSUER` and `OIDC_CLIENT_ID` are set; with either unset, OIDC sign-in
SHALL be treated as not configured and `GET /api/auth/config` SHALL report
`oidc: null`.

`GET /api/auth/oidc/start` SHALL begin the authorization-code flow with a
random `state`, a random `nonce`, and PKCE (`S256`), persisting them server-side
with a short TTL, together with the id of the user authenticated on that
request (or none). It SHALL also bind the flow to the initiating browser by
setting a cookie named `ff_oidc_state` whose value is the issued `state`, with
`HttpOnly`, `SameSite=Lax`, `Path=/api/auth/oidc/`, a `Max-Age` equal to the
state TTL, and `Secure` following `AUTH_COOKIE_SECURE`.
`GET /api/auth/oidc/callback` SHALL clear the `ff_oidc_state` cookie on every
response, and SHALL reject the request without consuming the stored state when
the cookie is missing or does not equal the `state` query parameter (compared
in constant time). It SHALL reject a missing or unknown `state`, exchange the code using the stored PKCE verifier, and verify
the returned `id_token` (signature via the provider JWKS, `iss`, `aud`, `exp`,
and `nonce`) using `github.com/coreos/go-oidc/v3` with `golang.org/x/oauth2`.
On success, and only when the resolved account is neither disabled nor
soft-deleted, it SHALL establish the session per the browser or JSON client
rules.

On every successful OIDC sign-in, the backend SHALL read the ID token's `name`
claim and re-synchronise the resolved user's `display_name` from it: the claim
value SHALL be trimmed, characters outside `[\p{L} .'-]` SHALL be stripped, the
result SHALL be truncated to 150 characters, and — when that result is
non-empty — stored as the user's `display_name`, replacing any previous value
(including one the user set themselves via `PATCH /api/auth/me`). When the
`name` claim is absent or its sanitised result is empty, the user's existing
`display_name` SHALL be left unchanged.

Support for more than one provider is out of scope; the route path and
configuration MAY be shaped to allow adding providers later without breaking
changes.

#### Scenario: Successful provider sign-in

- **WHEN** a person completes the provider login and returns to the callback
  with a valid code and matching `state`
- **THEN** the `id_token` is verified, an identity of kind `oidc` is resolved
  or created, and a session is established

#### Scenario: State mismatch is rejected

- **WHEN** the callback is invoked with a `state` that was not issued or has
  expired
- **THEN** the request is rejected and no session is created

#### Scenario: Callback without the initiating browser's state cookie is rejected

- **WHEN** the callback is invoked with a valid, unexpired `state` and `code`,
  but the request carries no `ff_oidc_state` cookie or one whose value differs
  from `state`
- **THEN** the request is rejected, no identity is attached or created, no
  session is created, and the stored state is not consumed

#### Scenario: Start sets the state cookie

- **WHEN** `GET /api/auth/oidc/start` redirects to the provider
- **THEN** the response sets `ff_oidc_state` to the issued `state` with
  `HttpOnly`, `SameSite=Lax`, and `Path=/api/auth/oidc/`

#### Scenario: id_token failing verification is rejected

- **WHEN** the returned `id_token` fails signature, `iss`, `aud`, `exp`, or
  `nonce` verification
- **THEN** the callback fails and no session is created

#### Scenario: Issuer without a client id is treated as unconfigured

- **WHEN** the backend starts with `OIDC_ISSUER` set but `OIDC_CLIENT_ID` empty
- **THEN** no OIDC client is constructed, the `/api/auth/oidc/*` routes behave as
  not configured, and `GET /api/auth/config` returns `oidc: null`

#### Scenario: Disabled or deleted account cannot sign in via OIDC

- **WHEN** an OIDC callback resolves to an account that is disabled or
  soft-deleted
- **THEN** the callback is rejected and no session is created

#### Scenario: Provider name claim populates the display name

- **WHEN** an OIDC sign-in succeeds and the ID token carries `name` "Jane Doe"
- **THEN** the resolved user's `display_name` is set to "Jane Doe"

#### Scenario: Provider name claim is sanitised before storing

- **WHEN** an OIDC sign-in succeeds and the `name` claim is "Doe, Jane (Dr.)"
- **THEN** characters outside `[\p{L} .'-]` are stripped and the stored
  `display_name` is "Doe Jane Dr."

#### Scenario: Provider name claim overrides a self-set name

- **WHEN** a user with a linked `oidc` identity has set their `display_name`
  via `PATCH /api/auth/me`, then signs in again through the provider, whose
  `name` claim differs
- **THEN** the stored `display_name` is replaced by the sanitised claim value

#### Scenario: Missing name claim leaves the display name untouched

- **WHEN** an OIDC sign-in succeeds and the ID token has no `name` claim (or it
  sanitises to empty)
- **THEN** the user's existing `display_name` is unchanged
