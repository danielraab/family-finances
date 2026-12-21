# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.5.2] - 2026-12-21

### Changed

- Dependency updates: backend `kin-openapi`, and the frontend minor/patch
  group including `react-i18next` 18. Biome config migrated to the new schema.

## [0.5.1] - 2026-12-09

### Upgrade notes

- **Mail now requires STARTTLS under the default `SMTP_TLS=starttls`.** If
  the relay doesn't advertise STARTTLS, mail is no longer sent in cleartext:
  the send fails and an error is logged. Set `SMTP_TLS=none` explicitly if a
  plaintext relay is really intended (for example a local dev mail catcher).
- **A Content-Security-Policy is enforced by default.** Inline scripts in
  `ANALYTICS_SCRIPT` keep working (they are allowed by hash), but a snippet
  that loads a script from, or sends data to, another origin must list it in
  `CSP_SCRIPT_SRC_EXTRA` / `CSP_CONNECT_SRC_EXTRA` (also `CSP_IMG_SRC_EXTRA`,
  `CSP_STYLE_SRC_EXTRA`, `CSP_FRAME_SRC_EXTRA`). `CSP_MODE=report-only`
  reports violations without blocking; `CSP_MODE=off` disables the CSP.
- Database migration `0033_oidc_state_link_user` runs automatically at
  startup. OIDC sign-ins in progress during the upgrade fail once and need a
  retry.

### Security

- **Fixed an OIDC login-CSRF account takeover.** An attacker could link
  their own identity-provider account to a signed-in victim's account by
  getting the victim to open the attacker's OIDC callback URL, and then sign
  in as the victim. The callback now requires an `ff_oidc_state` cookie set
  by `/api/auth/oidc/start` in the same browser, and a provider identity is
  linked to a signed-in user only when that user also started the flow.
- **SMTP STARTTLS can no longer be downgraded.** With `SMTP_TLS=starttls`,
  a relay (or network attacker) that doesn't offer STARTTLS no longer causes
  magic-link and invite mails, which carry sign-in tokens, to be sent in
  cleartext.
- **Security headers on every response:** `Content-Security-Policy`,
  `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, and
  `Referrer-Policy: same-origin`.

### Build

- Frontend dependencies updated, including i18next 27 and react-i18next
  17.1; backend dependencies updated, including `go-oidc`, `pgx` and
  `cbor`.

## [0.5.0] - 2026-10-12

### Upgrade notes

- **Behind a reverse proxy, set `AUTH_TRUSTED_PROXIES`** to the proxy's
  address or CIDR. Per-IP rate limiting of the sign-in endpoints is on by
  default, and without this setting every visitor appears to come from the
  proxy and shares one budget. `RATE_LIMIT_IP_ENABLED=false` switches it
  off.
- **Passkeys need the browser origin to equal `AUTH_BASE_URL`**: its host
  is the WebAuthn relying-party ID and its origin the only accepted one.
  Changing the host later makes existing passkeys stop working.
- Database migration `0032_passkeys` runs automatically at startup.
- Every new setting is optional; unset keeps the documented default (see
  `backend/.env.example`). An invalid value makes the backend refuse to
  start.

### Added

- **Passkey sign-in.** Signed-in users can add one or more passkeys under
  Settings → Passkeys and then use "Sign in with a passkey" on the login
  page, with no email address needed (discoverable credentials, user
  verification required). Adding a passkey requires a sign-in from the last
  `AUTH_PASSKEY_REAUTH_WINDOW` (default 5 minutes) on a browser session, so
  a stolen session cookie can't register an attacker's passkey; the tab
  explains the rule and offers "Sign in again". Removing a passkey is
  always allowed and signs out every session that passkey created (and
  only those).
- Passkeys show which provider made them — Apple Passwords, Google
  Password Manager, Windows Hello, 1Password and others — with a logo
  matched to the light or dark theme, from an embedded copy of the
  community AAGUID list (no requests to third parties). A passkey added
  without a name is named after its provider.
- **Rate limiting of sign-in.** The unauthenticated sign-in endpoints
  (magic link, OIDC, invite acceptance, passkey sign-in) share a per-IP
  limit (default 20 requests per minute; `RATE_LIMIT_IP_*`); over it, the
  response is `429` with `Retry-After` and the login page says "Too many
  attempts". Magic-link mails are limited per recipient (default 5 per
  15 minutes; `RATE_LIMIT_EMAIL_*`) — extra requests still answer `200` but
  send nothing, so the limit can't be used to discover accounts. Both
  refusals are logged, the per-IP one with the client's IP and the
  per-recipient one with a hash of the address.
- `AUTH_TRUSTED_PROXIES`: `X-Forwarded-For` is believed only from these
  proxies, walked right to left so a client can't forge its address.
- A cleanup job, at startup and every `AUTH_CLEANUP_INTERVAL` (default
  15 minutes), deletes expired sessions, used or expired magic-link
  tokens, stale OIDC sign-in state and expired passkey challenges.
  Invites, users and passkeys are never touched.
- `LOG_LEVEL` (`debug`/`info`/`warn`/`error`) and `LOG_REQUESTS`
  (`all`/`errors`/`off`) control log volume; `errors` keeps only request
  lines for responses with status 400 or above. The log line format is
  unchanged.
- The `/entries` ledger can be filtered by amount. The range matches the
  amount's magnitude, so "50 to 100" finds both income and expenses of that
  size, and it sits in one compact control with a short summary, per-bound
  and combined clear actions, and no trailing zeroes.

### Changed

- Sessions now record the real client IP (the forwarded one behind a
  trusted proxy) instead of the proxy's address.
- `GET /api/auth/me` also returns the current `session`: its creation time,
  client type, and until when it may register a passkey.

### Build

- CI builds the production container image on pull requests and runs the
  PR validation jobs after changes merge to `master`; the contract check
  now also runs when frontend tooling changes.
- New backend dependency `github.com/go-webauthn/webauthn` for passkey
  verification. TypeScript is pinned to a version compatible with
  `openapi-typescript`, and other frontend dependencies were updated.

## [0.4.6] - 2026-09-22

### Added

- A rebuilt date-range picker, shared by `/entries`, `/reports` and the
  dashboard's card forms. Custom mode is now a single calendar instead of
  two independent date inputs: the first click starts a range, the second
  completes it — picking an earlier second date starts a new range rather
  than an invalid pair, so an inverted range can no longer be created —
  and presets stay one click away. Open-ended ranges stay explicit
  choices via "Use start only", "Use end only" and "All time". Edits are
  staged inside the picker and reach the URL or card form only when Apply
  is activated; closing the panel discards the draft, so a half-selected
  range is never observed by the page. On a wide screen the picker is an
  anchored popover showing two months, on a narrow one a full-width
  bottom sheet showing one — both with previous/next-month buttons,
  localized range summaries, keyboard navigation and focus restoration.
- `/recurring` and `/reports` now restore the last-applied filters when
  you arrive at them with a bare URL (a sidebar click), the way `/entries`
  has since 0.4.1. On `/reports` only the draft filter controls are
  restored — generating a report still requires an explicit click.

### Changed

- The `/entries` ledger's separate Account, Category and Tags columns
  are now one Details column between Date and Title, stacking the entry's
  account, category and tag pills vertically (tags wrap within their
  group, and a missing category or tags are simply left out). Icons,
  shared-owner indicators and tag tooltips are unchanged; the three
  columns' worth of width goes back to the entry title.

### Fixed

- `/recurring` now includes self-transfer templates by default. The
  "Show self-transfers" checkbox was an opt-in, so a standing move
  between two of the household's own accounts was hidden from the list
  until you happened to tick it; it is now an opt-out, and unchecking it
  hides them exactly as before.
- A bare `/entries` or `/recurring` arrival no longer issues a request
  built from the page's default filters before persisted filters restore.
  The fetch now waits for the restoration, so the first query for such an
  arrival is the restored one — the results you're about to see — instead
  of one wasted default-filter query first.

## [0.4.5] - 2026-09-21

### Added

- Entry summaries now show the account's running balance immediately after
  the entry. The value is returned directly with each entry, including the
  account-facing balance for either side of a self-transfer, so displaying it
  does not require another request.

### Changed

- Reports can now be sorted by date or amount from their column headings.
  Changing the sort order updates an already generated report immediately,
  without requiring the report to be generated again.
- Report totals now break out income and outcome per currency alongside the
  existing net sum.

## [0.4.4] - 2026-09-20

### Changed

- The running build's version (added in 0.4.3) moved off the sidebar
  footer, where it was always on screen, to a "Version" field at the
  bottom of the Settings page's Profile tab — still there to check, but
  no longer permanent chrome. Same source (`GET /api/version`) and the
  same rule for what shows: the release tag when there is one, the
  short commit otherwise, nothing when the backend reports neither.

## [0.4.3] - 2026-09-20

### Added

- The running build's version in the sidebar footer. The published image
  is tagged with the git tag that built it, but nothing in the app said
  which one is actually running, so after a pull and restart there was no
  way short of `docker image inspect` on the host to tell a fresh release
  from one deployed weeks ago. The footer now shows the release tag, or
  the short commit when the build was not made from a tag, in both the
  expanded and collapsed sidebar, and shows nothing when the backend
  reports neither. Served by a new unauthenticated `GET /api/version`,
  stamped into the binary at build time by the container build (CI's
  publish job passes the pushed tag and commit) and falling back to the
  Go toolchain's own VCS information for a plain local build. A
  `docker build` that passes no build args derives both from the build
  context's `.git` when there is one, so an image built straight from a
  checkout is stamped too; a context without `.git` builds unstamped
  rather than failing.
- Row selection on the import dry-run step. The step could previously
  only fix one failed row at a time and only start an all-or-nothing
  import, so a bank export carrying the merchant in a different column
  for half its rows had to be remapped row by row, and importing part of
  a file was not possible at all. Rows now carry checkboxes; a non-empty
  selection reveals a bulk remap panel that writes the same per-row
  overrides across every selected row at once, and "Start import"
  becomes "Import all" and "Import selected", each labelled with what it
  would create. The results view reports on whichever scope was chosen,
  so a row nobody asked to import is no longer listed as a failure.

### Fixed

- Two column headings in the import results table rendered as raw
  translation keys, because they pointed at keys under the mapping step's
  namespace that only exist under the dry-run step's.

## [0.4.2] - 2026-09-20

### Added

- Recurring self-transfers. A standing move between two of the
  household's own accounts can now be templated: the recurring form has a
  kind selector, and picking Self-transfer reveals a "To account" picker
  offering only the accounts that could actually receive the money
  (appendable, not disabled, same currency, not the source), hides
  counterparty and location, and stops requiring a category. Backed by a
  `kind` and `to_account_id` on the recurring transaction and a
  `recurring_transaction_legs` table mirroring `entry_legs`, so a
  transfer lists and sums once per account of its two that is in scope,
  and a template can never describe a movement that could not be booked.
  `/recurring` gains "Show self-transfers" and, once that is checked,
  "Show both sides (income and outcome)"; both live in the URL and are
  sent with the per-currency total below the table, so it always totals
  the rows above it. Kind and receiving account are read-only when
  editing, since the backend rejects changing either.
- Account, Category and Tag filters on `/recurring`, beside the
  self-transfer checkboxes, all in the URL and all sent on the summary
  request so the totals stay the totals of the rows shown.
  `GET /api/recurring-transactions` and its `/summary` sibling now take
  the same `category_id`, `category_mode` and `tag_id` the preview
  endpoint has always taken, resolved by one shared filter. A category or
  tag the caller holds a share on never widens the account scope here,
  and filtering by a category the caller cannot see returns none of their
  templates rather than all of them.
- An "All time" preset in the date-range filter. The unbounded range
  already existed behind Custom with both dates cleared, but it took more
  than one click and, on `/entries`, an empty Custom range wrote no URL
  parameter, which the ledger read as "use the Last 2 weeks default" — so
  an explicit choice was indistinguishable from an absent one.

### Changed

- `/entries` and `/recurring` now render one shared `FilterPanel` rather
  than two copies of it: the phone collapse, the applied-filter count and
  "Clear all filters" moved into the shared component, and its strings
  into a top-level `filters` namespace.
- An account's currency is locked once a self-transfer template names
  either of its sides, not only once the account has entries. A template
  pairs two accounts before either necessarily has one, and without this
  a later currency change would quietly invalidate every future booking.

### Fixed

- Selecting Custom while the date range was "All time" cleared every
  date-range parameter and bounced `/entries` back to its default range,
  because there were no bounds to carry in. A bare `range=custom` now
  marks that mode, and any date-range parameter suppresses the page
  default; the marker is dropped the moment a bound is set, so a preset
  key and explicit bounds still never coexist.

## [0.4.1] - 2026-09-19

### Added

- Convert an existing transaction into a self-transfer, from the entry
  edit page: you pick the counterparty account and which side the entry's
  own account is on (sender or receiver), rather than it being inferred
  from the amount's sign. Backed by a new
  `POST /api/entries/{id}/self-transfer` that soft-deletes the original
  entry and creates its replacement in one database transaction,
  recomputing the balance-adjustment chain on both accounts. Title,
  description, date, tags and category carry over; counterparty and
  location are dropped, as on any self-transfer.
- Read-only summary modals for entries and recurring transactions.
  Reading an entry no longer means opening its edit form: an entry's
  title opens a summary on the `/entries` ledger, an account's detail
  page, `/reports` and the dashboard's entry-list card, and a recurring
  transaction's title does the same on `/recurring` and from the Upcoming
  block. Edit is one click away inside, under the same permission rule
  the edit page applies, and the recurring summary also offers "Create
  transaction" — carrying the occurrence's own date along when it was
  opened from an Upcoming row.
- A per-month amount on `/recurring`, beside the per-year one on every
  row and in the per-currency footer totals — the figure a household
  actually budgets against.

### Changed

- The `/entries` ledger's controls now work on a phone: "New entry" is a
  plus glyph below `sm`, the search field has a clear button, and the
  seven filters moved into a panel whose header carries "Clear all
  filters" and, on narrow viewports, a collapse toggle with a count of
  the active filters, so a collapsed panel never hides that the ledger is
  filtered. The ledger also remembers its filter, search and sort state,
  which is what a save or a conversion returns you to.
- `/recurring` got the same treatment: a plus-glyph create action, and a
  row's "Create transaction" is now an inline-flex control that no longer
  renders broken when it wraps.
- The Upcoming block's rows are now two lines — title against amount,
  then date and account against the create action — so nothing overflows
  or truncates to a few characters in a narrow dashboard card, where the
  block also no longer draws its own box inside the card's.
- All 23 dialogs now share one `Modal` shell, which owns the backdrop,
  panel and title and bounds the panel's height — previously nothing did,
  and the new summaries are the tallest content in the app.

### Fixed

- The i18n-coverage CI job now actually posts its pull request comment.
  Both the comment and stale-comment-removal steps were implicitly gated
  on the coverage step succeeding, so they were skipped in exactly the
  case they exist for: a locale short of 100%.
- The entry edit page's action buttons wrap onto their own lines on a
  narrow viewport instead of being squeezed into one row with their text
  broken mid-word.
- A self-transfer's badge opens the entry's summary, like the row's title
  next to it, instead of jumping to the edit page.
- Negative amounts on `/recurring` no longer wrap after their minus sign.
- German translations for the self-transfer conversion, which had left
  German at 99.1% i18n coverage.

## [0.4.0] - 2026-09-18

### Added

- New `self_transfer` entry kind for moving money between two of your own
  (or shared) accounts as a single entry instead of two unrelated ones: the
  entry form gains a "Self-transfer" option alongside Transaction and
  Balance adjustment, revealing a "To account" picker restricted to
  append+, same-currency, non-disabled accounts. A self-transfer's amount
  is included in summary/flow-summary totals (unlike a balance adjustment)
  and renders once per side of the transfer that's within the caller's
  account scope, with a badge on each leg linking to the other.

### Changed

- **BREAKING**: an account's `currency` can no longer be changed once the
  account has any entry — `PATCH /api/accounts/{id}` with a changed
  `currency` on such an account is rejected, closing the gap that could let
  a same-currency transfer pair drift into a mismatch after the fact. The
  account edit form disables the currency field accordingly.
- The i18n-coverage CI job now only comments on a pull request when some
  locale is short of 100% coverage, and removes a stale comment once a
  previously-short PR reaches full coverage.

### Fixed

- The entry-kind radio buttons on `/entries/new` no longer stretch apart
  vertically when they wrap onto multiple lines on narrow/mobile
  viewports.
- German translations for the self-transfer feature, which had left German
  at 99.1% i18n coverage.

## [0.3.2] - 2026-09-17

### Added

- Shortcut to create a recurring transaction directly from an entry: an
  icon-only action on transaction entries opens the recurring transaction
  form prefilled from the entry, and the new recurring transaction is
  auto-linked back to the entry it was created from.
- `/recurring/{id}/edit` gains a "Linked transactions" section listing the
  entries linked to that template, newest-first and cursor-paginated via
  "Load more", each linking to that entry's own edit page.
- `recurring_transaction_id` filter on `GET /api/entries`, scoped to the
  caller's visible accounts, backing the linked-transactions list above.

## [0.3.1] - 2026-09-16

### Added

- Bulk actions on the `/entries` ledger: select entries via row/header
  checkboxes and act on all of them at once — set category, add/remove/set
  tags, link to a recurring transaction (disabled across a multi-account
  selection), or delete. Each action confirms in a dialog and reports
  progress and any failures in a shared result modal.

## [0.3.0] - 2026-09-16

### Added

- Recurring transactions: a new `/recurring` page for defining recurring
  costs and income (rent, subscriptions, salary, insurance) as templates
  with an interval, start date, and optional end date. Each shows its
  per-year amount and a total grouped by currency. "Create transaction"
  always requires a manual click — nothing is created automatically — and
  opens the entry form prefilled from the template. Entries linked to a
  recurring transaction show a badge on the `/entries` ledger and `/reports`
  results.
- A bounded, opt-in preview of upcoming recurring occurrences on
  `/entries`, `/reports`, and the dashboard's entry-list and bar-chart
  cards, with a new "recurring preview horizon" profile setting (1/2/3
  months from now, end of this/next month, or end of this year).
- A "Show recurring assumptions" toggle on the account balance chart and
  on the dashboard's new `line_chart` card, overlaying a projected balance
  line built from upcoming recurring occurrences.
- New `line_chart` dashboard card type: a running-balance chart, scoped to
  one account or summed across every account, with a month pager.
- Shared date-range presets (Today, Last 7/14/30 days, This week, Last
  week, Last 2 weeks, This month, Last month, This year) on `/entries` and
  `/reports`, plus a per-user week-start setting (Monday or Sunday).
- Category and tag filtering on the flow-summary data behind dashboard bar
  charts.

### Changed

- The landing page now redirects an already-authenticated visitor
  straight to `/home` instead of showing the marketing page.
- `LineChart` now uses the same floating, click-to-pin tooltip `BarChart`
  already had, in place of its fixed value box below the chart.
- Improved `BarChart` tooltip positioning so it stays anchored correctly
  on scroll and resize.

## [0.2.0] - 2026-09-13

### Added

- CSV/JSON transaction import wizard at `/entries/import`: pick an
  account, select a file, map its columns/fields to entry fields
  (title, amount, booking date, description, counterparty, location),
  with support for split debit/credit amount columns and configurable
  decimal/thousands separators. A fully offline dry run lists every
  row with its status (ready, suspicious, failed) and lets a failed
  row be remapped individually before importing, then creates entries
  with a live progress indicator and a final results summary. Reachable
  from the entries ledger and account detail page via a new "Import"
  action next to "New Entry".

### Fixed

- CSV file selection on Android, and structured JSON amount values
  that previously failed to parse.
- The import wizard now respects the browser's back button and shows
  row-specific examples when remapping a failed row's fields.
- A row rejected during import now surfaces the backend's own error
  message instead of a generic one.

## [0.1.2] - 2026-09-12

### Added

- Counterparty and location fields on transaction entries: a
  counterparty text input with autocomplete suggestions (backed by a
  new `GET /api/entries/counterparties` endpoint), and a location
  input with "Use GPS" and "Pick on map" pickers backed by
  Leaflet/OpenStreetMap. The ledger shows a globe icon and
  counterparty line on entries that carry them, with a read-only map
  preview on click.

## [0.1.1] - 2026-09-11

### Added

- More account-type suggestions (prepaid card, mortgage, brokerage,
  retirement, business, insurance) and a misc/"Other" catch-all.

### Changed

- Account creation and profile settings now share the same currency
  select component; the default-currency field in profile settings no
  longer takes free-text input, and new accounts preselect the
  visitor's saved default currency.
- Account-type suggestions are now translated and match the visitor's
  language instead of being hardcoded in English.

## [0.1.0] - 2026-09-11

### Added

- Account sharing with permission tiers, including the frontend UI for
  managing shared accounts.
- Category sharing with view/append permissions, with shared status and
  owner name surfaced in category dropdowns and category-aware entry
  visibility.
- Tag sharing functionality.
- `entry_count` on category responses, shown in the frontend.
- Category and tags columns in the entries list.
- Independent category/tag selection when generating reports.
- User display names.
- Dependabot configuration for automated dependency updates.

### Changed

- Account types are now free-text input; the separate account types
  management UI was removed.
- Category actions consolidated into a single edit dialog.

### Fixed

- CI: the `publish` job being skipped on every tag push, so tagged
  releases actually build and publish an image.
- Sidebar mobile responsiveness.
- `AccountLabel` layout and responsiveness for shared accounts.
- Invitation-row behavior and the revoke button's enabled condition.
- Magic link and invite acceptance now always resolve to the correct
  account.
- The category sharing page now opens correctly from the Share button.
- Sharing/invite form layout and accessibility.
- Frontend build and runtime compatibility with Node 26.

### Build

- Bumped Go, Node, and various GitHub Actions and frontend/backend
  dependencies.

## [0.0.0] - 2026-09-09

Initial tagged snapshot of the project.

[Unreleased]: https://github.com/danielraab/family-finances/compare/v0.5.2...HEAD
[0.5.2]: https://github.com/danielraab/family-finances/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/danielraab/family-finances/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/danielraab/family-finances/compare/v0.4.6...v0.5.0
[0.4.6]: https://github.com/danielraab/family-finances/compare/v0.4.5...v0.4.6
[0.4.5]: https://github.com/danielraab/family-finances/compare/v0.4.4...v0.4.5
[0.4.4]: https://github.com/danielraab/family-finances/compare/v0.4.3...v0.4.4
[0.4.3]: https://github.com/danielraab/family-finances/compare/v0.4.2...v0.4.3
[0.4.2]: https://github.com/danielraab/family-finances/compare/v0.4.1...v0.4.2
[0.4.1]: https://github.com/danielraab/family-finances/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/danielraab/family-finances/compare/v0.3.2...v0.4.0
[0.3.2]: https://github.com/danielraab/family-finances/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/danielraab/family-finances/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/danielraab/family-finances/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/danielraab/family-finances/compare/v0.1.2...v0.2.0
[0.1.2]: https://github.com/danielraab/family-finances/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/danielraab/family-finances/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/danielraab/family-finances/compare/v0.0.0...v0.1.0
[0.0.0]: https://github.com/danielraab/family-finances/releases/tag/v0.0.0
