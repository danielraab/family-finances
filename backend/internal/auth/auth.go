// Package auth is the first domain package: it owns user accounts and every
// way to sign in to them — email magic links, a single OIDC provider, opaque
// bearer/cookie sessions, invites, and the zero-users bootstrap admin.
//
// It follows the repo's four-file shape: auth.go (types, normalization, the
// linking-decision helper), store.go (the Store interface it declares and the
// sentinel errors), service.go (use-case logic plus the Mailer/OIDCClient
// side-effect interfaces), handler.go (the http.Handler mounted at
// /api/auth/). It imports no internal/httpapi, no internal/storage, and no
// database driver.
package auth

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// IdentityKind is how a person proves who they are: an email address they
// control, or a subject asserted by the OIDC provider.
type IdentityKind string

const (
	IdentityEmail IdentityKind = "email"
	IdentityOIDC  IdentityKind = "oidc"
)

// SessionClient records how a session's token is carried.
type SessionClient string

const (
	// ClientWeb sessions are carried by the ff_session cookie.
	ClientWeb SessionClient = "web"
	// ClientAPI sessions are carried by an Authorization: Bearer header.
	ClientAPI SessionClient = "api"
)

// User is one account. A person has exactly one User no matter how many ways
// they can sign in to it. Disabled and DeletedAt are excluded from JSON — a
// disabled or deleted user can never authenticate to view their own record
// (see Service.Authenticate), and the admin-facing view uses AdminUser
// instead.
type User struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name,omitempty"`
	IsAdmin     bool       `json:"is_admin"`
	CreatedAt   time.Time  `json:"created_at"`
	Disabled    bool       `json:"-"`
	DeletedAt   *time.Time `json:"-"`
}

// AdminUser is a user as shown to an admin (GET /api/auth/users, and the
// disable/enable responses) — everything User has, plus the lifecycle state
// an admin needs to see.
type AdminUser struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name,omitempty"`
	IsAdmin     bool      `json:"is_admin"`
	Disabled    bool      `json:"disabled"`
	CreatedAt   time.Time `json:"created_at"`
}

func toAdminUser(u User) AdminUser {
	return AdminUser{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		IsAdmin:     u.IsAdmin,
		Disabled:    u.Disabled,
		CreatedAt:   u.CreatedAt,
	}
}

// Identity is one way to sign in to a User. An email identity carries the
// verified address; an oidc identity carries the provider issuer and subject.
type Identity struct {
	ID            string
	UserID        string
	Kind          IdentityKind
	Email         string
	EmailVerified bool
	Provider      string
	Subject       string
	CreatedAt     time.Time
}

// Session is a signed-in session. The token itself is never stored here — only
// its SHA-256 hash, in the store.
type Session struct {
	ID         string
	UserID     string
	Client     SessionClient
	UserAgent  string
	IP         string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	// PasskeyCredentialID is the passkey (Passkey.ID) that created this
	// session, or "" for a magic-link, OIDC or invite session. Deleting that
	// passkey revokes the session.
	PasskeyCredentialID string
}

// Passkey is a registered WebAuthn credential. It only ever signs in to the
// user it was registered on — it takes no part in identity linking.
type Passkey struct {
	ID             string
	UserID         string
	CredentialID   []byte
	PublicKey      []byte
	SignCount      uint32
	Transports     []string
	AAGUID         []byte
	BackupEligible bool
	BackupState    bool
	Name           string
	CreatedAt      time.Time
	LastUsedAt     *time.Time
}

// PasskeyInfo is a passkey as returned over HTTP: no key material. Current
// is true exactly when the requesting session was created by this passkey.
type PasskeyInfo struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	BackedUp   bool       `json:"backed_up"`
	Current    bool       `json:"current"`
	// Provider is who made the passkey (from its AAGUID), or nil when the
	// authenticator didn't say or isn't known. Display only, never trusted.
	Provider *PasskeyProvider `json:"provider"`
}

// PasskeyProvider names a passkey's provider, e.g. "Google Password
// Manager", with optional SVG data-URI icons for light and dark themes.
type PasskeyProvider struct {
	Name      string `json:"name"`
	IconLight string `json:"icon_light,omitempty"`
	IconDark  string `json:"icon_dark,omitempty"`
}

// ChallengeKind distinguishes the two WebAuthn ceremonies.
type ChallengeKind string

const (
	ChallengeRegistration ChallengeKind = "registration"
	ChallengeLogin        ChallengeKind = "login"
)

// WebAuthnChallenge is the short-lived, single-use state of one passkey
// ceremony. Data is the WebAuthn adapter's opaque ceremony state; SessionID
// binds a registration ceremony to the session that started it ("" for a
// login ceremony).
type WebAuthnChallenge struct {
	ID        string
	Kind      ChallengeKind
	SessionID string
	Data      []byte
	ExpiresAt time.Time
}

// Invite is a pending invitation created by an authenticated user.
type Invite struct {
	ID             string     `json:"id"`
	Email          string     `json:"email"`
	InvitedBy      string     `json:"invited_by"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	AcceptedAt     *time.Time `json:"accepted_at,omitempty"`
	AcceptedUserID string     `json:"accepted_user_id,omitempty"`
	// RevokedAt is set once, by the invite's own inviter or an admin, and
	// never cleared. It blocks acceptance but does not remove the invite
	// from any listing — see the user-administration capability.
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

// InviteInviter is the minimal public identity of who created an invite.
type InviteInviter struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name,omitempty"`
}

// InviteInfo is an invite as returned over HTTP — from creating one, from
// the admin-only listing, from a user's own listing, and from
// revoking one — carrying the inviter's identity rather than just their id.
type InviteInfo struct {
	ID         string        `json:"id"`
	Email      string        `json:"email"`
	InvitedBy  InviteInviter `json:"invited_by"`
	CreatedAt  time.Time     `json:"created_at"`
	ExpiresAt  time.Time     `json:"expires_at"`
	AcceptedAt *time.Time    `json:"accepted_at"`
	RevokedAt  *time.Time    `json:"revoked_at"`
}

// OIDCState is the short-lived per-attempt state for an OIDC authorization-code
// flow: the CSRF state, the replay nonce, and the PKCE verifier.
type OIDCState struct {
	State        string
	Nonce        string
	PKCEVerifier string
	Provider     string
	ReturnTo     string
	// LinkUserID is the user authenticated when the flow was started, or ""
	// for an anonymous start. Only this user may have the new identity
	// attached to their account at callback time — a session that appears
	// only on the callback request never authorizes a link (login CSRF).
	LinkUserID string
	ExpiresAt  time.Time
}

// SessionContext carries request metadata recorded on a new session.
type SessionContext struct {
	Client    SessionClient
	UserAgent string
	IP        string
}

// NormalizeEmail trims surrounding whitespace and lower-cases an address so it
// compares and stores canonically. citext columns are case-insensitive too;
// this keeps Go-side comparisons agreeing with the database.
func NormalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// EmailDomain returns the lower-cased domain part of a normalized address, or
// "" if there is no "@".
func EmailDomain(email string) string {
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return ""
	}
	return strings.ToLower(email[at+1:])
}

// ValidateEmail reports whether s is a syntactically valid single email
// address (already normalized by the caller).
func ValidateEmail(s string) error {
	if s == "" {
		return ErrInvalidEmail
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || EmailDomain(s) == "" {
		return ErrInvalidEmail
	}
	return nil
}

// displayNameRE bounds an acceptable display name: at most 150 characters,
// each a Unicode letter, a space, '.', '\”, or '-'. Anchored, so
// ValidateDisplayName rejects a string with any other character. The empty
// string matches — it means "no name".
var displayNameRE = regexp.MustCompile(`^[\p{L} .'-]{0,150}$`)

// NormalizeDisplayName trims surrounding whitespace from a display name so it
// stores and compares canonically, mirroring NormalizeEmail.
func NormalizeDisplayName(s string) string {
	return strings.TrimSpace(s)
}

// ValidateDisplayName reports whether s (already normalized by the caller) is
// an acceptable self-service display name. The empty string is valid and
// clears the name; any character outside [\p{L} .'-], or more than 150
// characters, is ErrInvalidDisplayName.
func ValidateDisplayName(s string) error {
	if !displayNameRE.MatchString(s) {
		return ErrInvalidDisplayName
	}
	return nil
}

// SanitizeDisplayName coerces a provider-supplied name into the shape
// ValidateDisplayName accepts: it trims, drops every rune outside
// [\p{L} .'-], collapses the runs of whitespace that dropping leaves behind
// to single spaces, and truncates to 150 runes. Used only for OIDC `name`
// claims, which routinely carry commas, parentheses, and digits the
// self-service field forbids.
func SanitizeDisplayName(s string) string {
	var b strings.Builder
	lastSpace := false
	for _, r := range strings.TrimSpace(s) {
		switch {
		case unicode.IsLetter(r), r == '.', r == '\'', r == '-':
			b.WriteRune(r)
			lastSpace = false
		case unicode.IsSpace(r):
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	out := strings.TrimSpace(b.String())
	if rs := []rune(out); len(rs) > 150 {
		out = strings.TrimSpace(string(rs[:150]))
	}
	return out
}

// DomainAllowed reports whether email's domain passes an allow-list. An empty
// list allows any domain.
func DomainAllowed(email string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	d := EmailDomain(email)
	for _, a := range allowed {
		if strings.EqualFold(strings.TrimSpace(a), d) {
			return true
		}
	}
	return false
}

// LinkAction is the outcome of ResolveLink.
type LinkAction int

const (
	// ActionSignIn: a matching identity already exists; sign in as its owner
	// (UserID). No new identity is created.
	ActionSignIn LinkAction = iota
	// ActionAttach: attach a new identity of the incoming kind to UserID.
	ActionAttach
	// ActionCreate: no existing identity and nothing to link to; create a new
	// user together with the incoming identity.
	ActionCreate
)

// LinkInput is the state ResolveLink decides from.
type LinkInput struct {
	Kind IdentityKind
	// EmailVerified is whether the incoming sign-in proves control of the
	// address. Magic-link and invite flows set this true unconditionally; OIDC
	// passes the provider's email_verified claim.
	EmailVerified bool
	// ExistingIdentityUserID owns an identity that already matches the
	// incoming one ((kind,email) for email, (provider,subject) for oidc), or
	// "" if none.
	ExistingIdentityUserID string
	// EmailMatchUserID owns the account whose email equals the incoming
	// address, or "" if none.
	EmailMatchUserID string
	// CurrentUserID is the already-authenticated user completing the flow, or
	// "" for an anonymous sign-in.
	CurrentUserID string
}

// ResolveLink implements the design's identity-linking table (§D1): a matching
// identity signs in as its owner; an authenticated user attaches the new
// identity to their own account; a magic link (always) or a verified OIDC
// email attaches to the account that already owns that address; otherwise a
// new account is created.
func ResolveLink(in LinkInput) (LinkAction, string) {
	if in.ExistingIdentityUserID != "" {
		return ActionSignIn, in.ExistingIdentityUserID
	}
	if in.CurrentUserID != "" {
		return ActionAttach, in.CurrentUserID
	}
	if in.EmailMatchUserID != "" {
		switch in.Kind {
		case IdentityEmail:
			return ActionAttach, in.EmailMatchUserID
		case IdentityOIDC:
			if in.EmailVerified {
				return ActionAttach, in.EmailMatchUserID
			}
		}
	}
	return ActionCreate, ""
}

// asSentinel unwraps to the closest known sentinel, used by tests and the
// httpapi error mapping.
func asSentinel(err error) error {
	for _, s := range Sentinels {
		if errors.Is(err, s) {
			return s
		}
	}
	return err
}
