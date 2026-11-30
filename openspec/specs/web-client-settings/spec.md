# web-client-settings Specification

## Purpose

The authenticated /settings page: the sidebar link to it, its auth gate,
its Profile tab (full name plus
language/timezone/default-currency/displayed-decimal-places/week-start
preferences), its My
Invitations tab (every authenticated visitor's own sent invitations, with
revoke), and its admin-only Users tab (list/invite/disable/enable/delete/revoke).
See `user-settings` and `user-administration` for the backend capabilities the
Users tab calls. Tag management lives on its own `/tags` page — see
`web-client-tags` — not as a Settings tab.
## Requirements
### Requirement: Settings link in the sidebar user menu

The authenticated sidebar user menu (`SidebarUser`) SHALL contain a
"Settings" item, positioned above "Log out", that navigates to `/settings`.

#### Scenario: Opening settings from the user menu

- **WHEN** an authenticated visitor opens the sidebar user menu and activates
  "Settings"
- **THEN** the client navigates to `/settings`

### Requirement: Settings route requires authentication

`/settings` (and its tabs) SHALL be accessible only to an authenticated
visitor. An anonymous visitor navigating to `/settings` SHALL be redirected
to `/login`. While `useAuth` is `loading`, the route SHALL render nothing
that would flash before the redirect-or-render decision is made.

#### Scenario: Anonymous visitor is redirected

- **WHEN** an anonymous visitor navigates to `/settings`
- **THEN** the client redirects them to `/login`

#### Scenario: Authenticated visitor sees the page

- **WHEN** an authenticated visitor navigates to `/settings`
- **THEN** the settings page renders with its tabs

### Requirement: Profile tab

The settings page SHALL default to a **Profile** tab, visible to every
authenticated visitor, containing six controls: the visitor's display name
(a free-text field), display language (English/German), timezone (populated
from the browser's supported IANA zones), default currency (a three-letter
code, validated client-side to that shape), displayed decimal places (an
integer from 0 to 4), and week start (Monday or Sunday). The tab's label
SHALL come from the `settings.tabs.profile` i18n key and its field strings
from the `settings.profile.*` namespace, in both the `en` and `de` locale
files; the route SHALL remain the `/settings` index.

The name control SHALL save on blur, calling `PATCH /api/auth/me` with
`{ "display_name": <value> }`, with no separate save action. On a successful
save the client SHALL update the shared `useAuth` user so the sidebar user
control reflects the new name without a page reload. On a failed save (for
example a `400` from a value the backend rejects) the field SHALL revert to the
last saved value and surface an error, matching the default-currency field's
revert-on-error behaviour. The other five controls SHALL each save on change,
calling `PUT /api/settings` with only that field, with no separate save action.
Changing the language control SHALL also switch the running app's language
immediately, without a reload.

Below the six controls, separated by a divider, the tab SHALL show the
running backend build's version as a small, muted, read-only line: the
release tag (e.g. `v0.4.2`) when the backend's `GET /api/version` reports
one, otherwise the first seven characters of its commit, with the full
commit available as the line's `title`. The client SHALL fetch this once,
on mount of the tab, and SHALL show nothing in its place — no placeholder,
no error state — while the request is pending, on failure, or when the
backend reports neither a version nor a commit.

#### Scenario: Changing the name updates the sidebar

- **WHEN** an authenticated visitor on the Profile tab edits the name field to
  "Jane Doe" and blurs it
- **THEN** `PATCH /api/auth/me` is called with `{ "display_name": "Jane Doe" }`
- **AND** on success the sidebar user control shows "Jane Doe" without a page
  reload

#### Scenario: A rejected name reverts

- **WHEN** the name field is edited to a value the backend rejects and the
  `PATCH /api/auth/me` call returns `400`
- **THEN** the field reverts to the last saved value and an error is shown, and
  the other Profile controls are unaffected

#### Scenario: Changing language applies immediately

- **WHEN** an authenticated visitor on the Profile tab selects German
- **THEN** `PUT /api/settings` is called with `{ "language": "de" }`
- **AND** the app's UI text switches to German without a page reload

#### Scenario: Changing timezone does not affect other fields

- **WHEN** an authenticated visitor changes only the timezone control
- **THEN** the request updates only `timezone`, leaving the name, language,
  default currency, displayed decimal places, and week start as they were

#### Scenario: Changing displayed decimal places

- **WHEN** an authenticated visitor on the Profile tab changes the
  displayed-decimal-places control to `0`
- **THEN** `PUT /api/settings` is called with
  `{ "displayed_decimal_places": 0 }`, and amounts shown elsewhere in the
  client (account balances, entry lists) subsequently round to whole
  numbers

#### Scenario: Changing week start

- **WHEN** an authenticated visitor on the Profile tab changes the week
  start control to "Sunday"
- **THEN** `PUT /api/settings` is called with `{ "week_start": "sunday" }`,
  and week-anchored date-range presets on `/entries` and `/reports`
  subsequently use Sunday as the start of the week

#### Scenario: Release build shows its tag

- **WHEN** the backend reports `{"version": "v0.4.2", "commit": "abc123…"}`
  from `GET /api/version`
- **THEN** the Profile tab shows a "Version" line reading `v0.4.2`
- **AND** hovering it shows the full commit hash

#### Scenario: Untagged build shows a short commit

- **WHEN** the backend reports `{"version": "", "commit": "abc1234567…"}`
- **THEN** the Profile tab's version line reads the first seven characters
  of the commit, e.g. `abc1234`

#### Scenario: Nothing to report shows nothing

- **WHEN** the backend reports `{"version": "", "commit": ""}`, or the
  request fails
- **THEN** the Profile tab shows no version line

### Requirement: Users tab is admin-only

The settings page SHALL offer a **Users** tab only when the authenticated
visitor's `is_admin` is `true`; for a non-admin, the tab SHALL NOT be
rendered in the tab list, and navigating directly to `/settings/users` SHALL
redirect to `/settings` rather than rendering the tab's content.

#### Scenario: Non-admin does not see the Users tab

- **WHEN** a non-admin authenticated visitor opens `/settings`
- **THEN** only the Profile tab is shown in the tab list

#### Scenario: Non-admin is redirected away from a direct link

- **WHEN** a non-admin authenticated visitor navigates directly to
  `/settings/users`
- **THEN** the client redirects them to `/settings`

#### Scenario: Admin sees the Users tab

- **WHEN** an admin authenticated visitor opens `/settings`
- **THEN** both the Profile and Users tabs are shown

### Requirement: Users tab lists users and invitations

The Users tab SHALL, on mount, fetch and display every user
(`GET /api/auth/users`) and every invitation (`GET /api/auth/invites`,
including who invited each address). It SHALL offer a form to invite a new
address (`POST /api/auth/invites`), and, per listed user, controls to
disable/enable (`POST /api/auth/users/{id}/disable` /
`POST /api/auth/users/{id}/enable`) and to (soft) delete
(`DELETE /api/auth/users/{id}`). Per listed invitation, it SHALL offer a
Revoke control (`POST /api/auth/invites/{id}/revoke`). When there are no
invitations to display, the tab SHALL show text stating that plainly instead
of an empty list.

#### Scenario: Inviting a new address

- **WHEN** an admin submits the invite form with a valid email address
- **THEN** `POST /api/auth/invites` is called and, on success, the new
  invitation appears in the invitations list

#### Scenario: Disabling a user from the tab

- **WHEN** an admin activates "Disable" for a listed user
- **THEN** `POST /api/auth/users/{id}/disable` is called and, on success, that
  user's row reflects the disabled state

#### Scenario: Revoking an invitation from the tab

- **WHEN** an admin activates "Revoke" for a listed invitation
- **THEN** `POST /api/auth/invites/{id}/revoke` is called and, on success,
  that invitation's row reflects the revoked status without disappearing
  from the list

#### Scenario: Empty invitations list shows explanatory text

- **WHEN** an admin opens the Users tab and there are no invitations to show
- **THEN** the invitations section displays text saying there are none,
  instead of rendering nothing

### Requirement: Destructive user actions require confirmation

Disabling, enabling, and (soft) deleting a user, and revoking an invitation,
from the Users tab SHALL each require an explicit confirmation step before
the request is sent. When the target of disable or delete is the acting
admin's own account, the confirmation copy SHALL say so explicitly (including
that they will be signed out immediately).

#### Scenario: Confirmation blocks an accidental click

- **WHEN** an admin activates "Delete" for a listed user
- **THEN** a confirmation step appears and `DELETE /api/auth/users/{id}` is
  not called until it is confirmed

#### Scenario: Self-targeting is called out

- **WHEN** an admin activates "Disable" or "Delete" on their own account
- **THEN** the confirmation step's copy states that they are acting on their
  own account and will be signed out immediately

#### Scenario: Revoking an invitation is confirmed before sending

- **WHEN** an admin activates "Revoke" for a listed invitation
- **THEN** a confirmation step appears and
  `POST /api/auth/invites/{id}/revoke` is not called until it is confirmed

### Requirement: Self-disable or self-delete signs the admin out locally

When an admin's disable or delete action targets their own account and
succeeds, the client SHALL immediately transition `useAuth` to `anonymous`
(the same local transition `logout()` performs) and navigate away from the
admin-only view, without waiting for a subsequent request to discover the
`401`.

#### Scenario: Self-disable signs out immediately

- **WHEN** an admin successfully disables their own account from the Users
  tab
- **THEN** the client's auth state becomes `anonymous` and the visitor is
  navigated away from `/settings/users` without needing to reload

### Requirement: My Invitations tab

The settings page SHALL offer a **My Invitations** tab to every authenticated
visitor (no `is_admin` requirement), positioned between Profile and the
admin-only Users tab. On mount it SHALL fetch and display the visitor's own
invitations (`GET /api/auth/invites/mine`) — those they personally created —
with each row's status (pending, accepted, revoked) and, per row, a Revoke
control (`POST /api/auth/invites/{id}/revoke`) behind the same confirmation
pattern used on the Users tab. When there are no invitations to display, the
tab SHALL show text stating that plainly instead of an empty list.

#### Scenario: Every authenticated visitor sees the tab

- **WHEN** any authenticated visitor, admin or not, opens `/settings`
- **THEN** the tab list includes "My Invitations" alongside Profile

#### Scenario: Tab lists only the visitor's own invitations

- **WHEN** an authenticated visitor opens the My Invitations tab
- **THEN** `GET /api/auth/invites/mine` is called and only invitations they
  personally created are shown

#### Scenario: Revoking from the My Invitations tab

- **WHEN** a visitor confirms "Revoke" for one of their own listed
  invitations
- **THEN** `POST /api/auth/invites/{id}/revoke` is called and, on success,
  that invitation's row reflects the revoked status without disappearing
  from the list

#### Scenario: Empty state

- **WHEN** a visitor opens the My Invitations tab and has created no
  invitations, or all of theirs have been soft-deleted
- **THEN** the tab displays text saying there are none, instead of rendering
  an empty list

### Requirement: Passkeys tab

The settings page SHALL offer every authenticated visitor a **Passkeys** tab at
`/settings/passkeys`, between Profile and My Invitations. On mount it SHALL
load `GET /api/auth/passkeys` and list each passkey's name, date added and last
use ("never" when null), marking the passkey of the current session. With no
passkeys it SHALL say so plainly. Labels SHALL come from `settings.passkeys.*`
in `en` and `de`.

#### Scenario: Tab is visible to everyone

- **WHEN** any authenticated visitor opens `/settings`
- **THEN** the tab list includes "Passkeys" between Profile and My Invitations

#### Scenario: Passkeys are listed

- **WHEN** a visitor with two passkeys opens the Passkeys tab
- **THEN** both are listed with name, date added and last use, and the one
  that created the current session is marked as "this session"

#### Scenario: Empty state

- **WHEN** a visitor without passkeys opens the tab
- **THEN** the tab states that no passkeys are registered yet

### Requirement: Adding a passkey requires a fresh sign-in

The tab SHALL always explain that adding a passkey needs a sign-in from the
last few minutes. While `session.passkey_registration_until` from
`GET /api/auth/me` is in the future, an enabled "Add passkey" control SHALL ask
for an optional name and run registration. Otherwise the control SHALL be
disabled and a "Sign in again" control SHALL be offered. The state SHALL switch
to stale when the deadline passes while the tab is open.

#### Scenario: Fresh session adds a passkey

- **WHEN** a visitor who signed in a minute ago activates "Add passkey", enters
  "Laptop" and completes the browser prompt
- **THEN** register start and finish are called and the new "Laptop" passkey
  appears in the list

#### Scenario: Stale session sees the requirement

- **WHEN** a visitor whose session is older than the window opens the tab
- **THEN** "Add passkey" is disabled, the fresh-sign-in notice is shown, and a
  "Sign in again" control is offered

#### Scenario: Window elapses on screen

- **WHEN** the tab is open and `passkey_registration_until` passes
- **THEN** the tab switches to the stale state without a reload

#### Scenario: Server reports re-authentication required

- **WHEN** register start or finish responds `403`
- **THEN** the tab switches to the stale state and shows the fresh-sign-in
  notice

#### Scenario: Visitor cancels the browser prompt

- **WHEN** the visitor dismisses the browser's passkey prompt during
  registration
- **THEN** nothing is added and no error message is shown

#### Scenario: API-session visitor

- **WHEN** `session.passkey_registration_until` is `null`
- **THEN** "Add passkey" is disabled with the fresh-sign-in notice

### Requirement: Signing in again from the Passkeys tab

"Sign in again" SHALL offer a passkey sign-in in place when the visitor already
has at least one passkey. On success the tab SHALL refresh the auth state and
become fresh without leaving `/settings/passkeys`. Otherwise, or as an
alternative, it SHALL sign the visitor out and navigate to `/login`.

#### Scenario: Re-authenticate with an existing passkey

- **WHEN** a visitor with a passkey and a stale session activates "Sign in
  again" and completes the passkey prompt
- **THEN** the session is replaced, the tab becomes fresh, and "Add passkey" is
  enabled

#### Scenario: Re-authenticate without a passkey

- **WHEN** a visitor without passkeys activates "Sign in again"
- **THEN** the client signs out and navigates to `/login`

### Requirement: Removing a passkey

Each listed passkey SHALL have a Remove control behind the same confirmation
pattern used elsewhere in Settings, available regardless of session age. The
confirmation SHALL warn that sessions signed in with that passkey will be
signed out, and more strongly when it is the current session's passkey. After
removing the current session's passkey, the client SHALL clear its auth state
and navigate to `/login`.

#### Scenario: Removing another passkey

- **WHEN** a visitor confirms removal of a passkey that is not the current one
- **THEN** `DELETE /api/auth/passkeys/{id}` is called and the row disappears
  while the visitor stays signed in

#### Scenario: Removing the current passkey

- **WHEN** a visitor signed in with passkey A confirms removal of A
- **THEN** the confirmation warned about signing out, the passkey is deleted,
  and the client navigates to `/login`

#### Scenario: Removal on a stale session

- **WHEN** a visitor whose session is hours old removes a passkey
- **THEN** removal proceeds without a re-authentication step

### Requirement: Passkey rows show the provider

Each row on the Passkeys tab SHALL show the passkey's provider icon (the
light-theme or dark-theme variant to match the active theme, either one if
only one exists) in place of the generic key glyph, and the provider name in
the row's secondary line when it differs from the passkey's own name. A
passkey whose `provider` is `null` SHALL render exactly as before.

#### Scenario: Provider with icons

- **WHEN** a listed passkey has a provider named "1Password" with both icons
- **THEN** the row shows the light icon in light theme and the dark icon in
  dark theme, and "1Password" in the secondary line

#### Scenario: Name equals provider

- **WHEN** a passkey named "Apple Passwords" has provider "Apple Passwords"
- **THEN** the provider name is not repeated in the secondary line

#### Scenario: No provider

- **WHEN** a listed passkey's `provider` is `null`
- **THEN** the row shows the generic key glyph and no provider name

