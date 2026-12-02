# AGENTS.md — frontend

Client-only web app for family-finances. **Vite + React 19 + TanStack Router**,
built to a static bundle the Go backend embeds and serves. No Node server, no
SSR, no `BACKEND_URL`.

## Package manager

**pnpm only** (`packageManager` pins the version). `pnpm install`, `pnpm dev`,
`pnpm build`, `pnpm lint`. Never `npm` / `yarn`; `package-lock.json` is
git-ignored. Build-script allow-listing lives in `pnpm-workspace.yaml`
(`onlyBuiltDependencies`), not `package.json`.

## Tooling

- **Vite 8** (`vite.config.ts`): `@vitejs/plugin-react`, `@tailwindcss/vite`,
  and `@tanstack/router-plugin` (file-based routing + code-splitting).
  `build.outDir` is `out/` (the Go embed path); `server.proxy` forwards
  `/api/*` to `http://localhost:8080` in dev.
- **TanStack Router**, file-based. Routes are files under `src/routes/`;
  `src/routeTree.gen.ts` is **generated** — never edit it (it's excluded from
  Biome and marked read-only in `.vscode`). `pnpm dev` / `pnpm build`
  regenerate it; `pnpm generate-routes` does it on demand.
- **Biome** for lint + format: `pnpm lint` (`biome check`), `pnpm format`
  (`biome format --write`). 2-space indent. Scoped to `src/`, `index.html`,
  `vite.config.ts`.
- **Tailwind 4**, CSS-first via `@import "tailwindcss"` in `src/styles.css`.
  No `tailwind.config.js`.
- **TypeScript**, strict — plus `noUncheckedIndexedAccess`,
  `exactOptionalPropertyTypes`, `noPropertyAccessFromIndexSignature`.
  `pnpm exec tsc` type-checks (no emit).
- **API types** — `pnpm generate:api` runs `scripts/generate-api.mjs`, which
  reads the repo-root `openapi/openapi.yaml` (the hand-written contract), drops
  `x-internal` browser-redirect operations, and writes
  `src/api/schema.d.ts` via `openapi-typescript`. That file is **generated and
  committed** — never edit it (excluded from Biome, like `routeTree.gen.ts`);
  CI regenerates it and fails on a diff. `src/api/client.ts` wraps it in an
  `openapi-fetch` client (`api.GET("/api/...")`, typed paths + responses).
  See root `AGENTS.md` and `openapi/README.md`.

## Routing & layout

- `src/routes/__root.tsx` is the app shell: `ThemeProvider` + `AuthProvider`
  wrap `<Sidebar />` beside a column of `<TopBar />` + `<main><Outlet /></main>`.
  `__root.tsx` owns both the sidebar's persistent `collapsed` state
  (`localStorage` under `ff:sidebar-collapsed`) and its mobile-only
  `mobileOpen` drawer state (not persisted); `TopBar`'s single button drives
  whichever applies for the current viewport (collapse toggle at `md` and up,
  open/close the off-canvas drawer below it). `Sidebar` is presentational.
  Router devtools render only in dev.
- `src/routes/index.tsx` → `/`. `src/routes/login.tsx` → `/login`.
  `src/routes/settings.tsx` (+ `settings.index.tsx`, `settings.passkeys.tsx`,
  `settings.invitations.tsx`, `settings.users.tsx`, `settings.tags.tsx`) →
  `/settings`, `/settings/passkeys`, `/settings/invitations`,
  `/settings/users`, and `/settings/tags`
  — see "Settings" below. `src/routes/categories.tsx` → `/categories` — a
  single self-contained route (no nested children — everything happens on
  one page via dialogs) doing its own auth gate rather than splitting into
  a layout + index pair — see "Categories" below.
- Navigate with `@tanstack/react-router`'s `<Link to="…">` / `useNavigate()`;
  read the path with `useLocation()`. `to` is type-checked against the route
  tree.
- The Go backend serves `index.html` for any unmatched extensionless path, so
  every client route works on a hard load / refresh (see
  `../backend/AGENTS.md` §"Serving the frontend").

## Theming

Class-based (`.dark` on `<html>`), not media-query. `src/styles.css` declares
`@custom-variant dark (&:where(.dark, .dark *))`. `src/lib/theme.tsx` owns the
class: three states (system / light / dark), persisted to `localStorage` under
`ff:theme`, with an inline pre-paint script in `index.html` to avoid a flash.
The control is `src/components/ThemeSwitch.tsx`, rendered in `Sidebar`'s
footer above `SidebarUser` — a device preference, not an account setting, so
it's visible to anonymous and authenticated visitors alike, unlike
`SidebarUser`'s own dropdown. Expanded it's a single-row segmented pill
(System/Light/Dark); collapsed to icon-only sidebar width it falls back to
one button that cycles the three. Fonts (Geist / Geist Mono) are self-hosted
via `@fontsource-variable/*`, imported in `src/main.tsx`.

## i18n

`i18next` + `react-i18next`, initialized in `src/i18n/index.ts` (imported
once, at the top of `src/main.tsx`). Two languages ship today: **English**
(default/fallback) and **German**; resources live in
`src/i18n/locales/{en,de}.json` as one flat `translation` namespace. The
active language is resolved from the browser
(`i18next-browser-languagedetector`, `order: ["navigator"]`, `caches: []`) —
every load re-detects fresh from `navigator.language`, no `localStorage`; a
`de*` browser language renders German, everything else falls back to
English. `src/routes/__root.tsx` keeps `<html lang>` (statically `"en"` in
`index.html`) in sync with the resolved language at runtime.

An authenticated visitor's account-level language preference — set on the
Common tab of `/settings`, per `user-settings` — takes priority over browser
detection: `AuthProvider` calls `i18n.changeLanguage(user.language)` once
`GET /api/auth/me` resolves with a non-null `language` (the *raw* preference,
distinct from `GET /api/settings`'s resolved value — see
`backend/internal/settings`'s design note on why). No preference set means
browser detection still applies, same as for an anonymous visitor. Because
this depends on an async request, a visitor whose browser and account
language disagree can see a brief flash of the browser-detected language
before the account preference applies — accepted, not solved the way the
colour theme's pre-paint script avoids its flash (that value lives in
`localStorage`, this one doesn't).

Every hardcoded user-facing string (labels, titles, `aria-label`/`title`
text, etc.) MUST go through `useTranslation()` / `t()` (or `<Trans>` for
strings with embedded markup) instead of a literal — the "Family Finances"
brand name is the one exception. `src/i18n/locales/en.json` is the source of
truth: a key MUST exist there before or at the same time it's added to any
other locale file. Other locale files are allowed to temporarily lag
`en.json` — CI's `i18n-coverage` job (`scripts/i18n-coverage.mjs`) reports
each locale's coverage against it as a job summary always, and as a PR
comment only when some locale is short of 100% (full coverage succeeds
silently, and a stale comment is removed once a shortfall is resolved);
that check is informational only and never blocks merging.

## Data & auth

- The app ships **no backend URL**. Call the Go backend through the typed
  client `api` from `src/api/client.ts` (`openapi-fetch`, `baseUrl: "/"`,
  `credentials: "same-origin"` so the `ff_session` cookie is sent). In dev the
  Vite proxy forwards `/api` to `:8080`; in production the Go binary serves both
  same-origin. Types come from the committed, generated `src/api/schema.d.ts`
  (see Tooling).
- `src/components/AuthProvider.tsx` resolves the session once on mount via
  `api.GET("/api/auth/me")` and exposes `useAuth() → { status, user, logout }`
  (`status ∈ loading | anonymous | authenticated`; `user` is the generated
  `components["schemas"]["User"]`, which carries the current `session` and
  its `passkey_registration_until`). No polling, no focus-refetch. `logout()`
  calls `api.POST("/api/auth/logout")` and flips to `anonymous` in place;
  `refresh()` re-resolves `/me` (after an in-place passkey sign-in, which sets
  the cookie via `fetch` rather than a page load); `signOutLocally()` flips to
  `anonymous` without a request (the session is already gone server-side).
- Passkeys: `src/lib/webauthn.ts` wraps `navigator.credentials` — native
  `parse*OptionsFromJSON`/`toJSON` with a base64url fallback for older
  browsers, and a dismissed prompt (`NotAllowedError`/`AbortError`) reported
  as `cancelled`, never an error. `src/lib/passkeys.ts` runs the
  start → prompt → finish ceremonies against `/api/auth/passkeys/*`. Passkeys
  only work when the browser origin equals `AUTH_BASE_URL` — not on the Vite
  dev port; test them against the embedded build.
- `src/components/SidebarUser.tsx` renders the footer user control (initials
  monogram + a `@headlessui/react` menu: "Settings" → `/settings`, then
  "Log out").
- `src/routes/login.tsx` is the magic-link form. On mount it calls
  `api.GET("/api/auth/config")`; when the response's `oidc` is non-null it
  renders a provider button (a plain `<a href={oidc.start_path}>` — a full-page
  navigation, not `fetch`) above the email field with an "or" divider. A null
  `oidc` or a failed request just shows the email form. When the browser has
  WebAuthn, a "Sign in with a passkey" button sits above everything (no email
  field — discoverable credentials); success calls `refresh()` and the
  existing authenticated-visitor redirect takes over.
- Data fetching is plain `fetch`/`api` calls in effects — no query library yet.
- **Never** open a database connection from the frontend.

## Settings

`/settings` is the first route that requires authentication: `settings.tsx`
(the layout route) redirects an anonymous `useAuth` to `/login`, renders
nothing while `loading`, and otherwise renders the tab nav (Common, My
Invitations, and Tags for everyone; Users only when `user.is_admin`) plus
`<Outlet/>`.

- `settings.index.tsx` (`/settings`, Common tab) — language/timezone/default
  currency. Each field calls `PUT /api/settings` with only itself on change
  (no separate Save button, mirroring `ThemeSwitch`'s immediate-apply
  interaction); a successful language change also calls
  `i18n.changeLanguage()` so the running app switches immediately. A failed
  update reverts the field and shows an inline error.
- `settings.passkeys.tsx` (`/settings/passkeys`, every authenticated
  visitor) — lists the visitor's passkeys (`GET /api/auth/passkeys`, the
  current session's one marked "This session"), adds one (optional name, in a
  `Modal`) only while `user.session.passkey_registration_until` is in the
  future — a timer flips the tab to stale on screen, as does a `403` from the
  server — and otherwise offers "Sign in again": an in-place passkey sign-in
  when the visitor has one, else sign out → `/login`. Removal is always
  available behind a confirmation that warns more strongly for the current
  session's passkey; removing that one calls `signOutLocally()` and navigates
  to `/login`.
  Each row shows the passkey's `provider` (from its AAGUID, see
  `backend/internal/aaguid`): the logo as an `<img>` of the SVG data URI —
  `icon_light` with `dark:hidden`, `icon_dark` with `hidden dark:block` — and
  the provider name in the secondary line when it differs from the passkey's
  own name; `provider: null` keeps the key glyph.
- `settings.invitations.tsx` (`/settings/invitations`, "My Invitations" tab,
  every authenticated user) — lists the invitations the visitor personally
  created (`GET /api/auth/invites/mine`), with a Revoke action per row
  (`POST /api/auth/invites/{id}/revoke`, confirmed via a `Dialog`) and
  empty-state text when the list is empty. The non-admin counterpart of the
  Users tab's invitations section: only the inviter or an admin may revoke
  an invitation, so this tab is where a non-admin does that themselves.
- `settings.users.tsx` (`/settings/users`, admin-only) — redirects to
  `/settings` if `user.is_admin` is false (defense in depth beyond the tab
  simply not being listed). Lists users (`GET /api/auth/users`) and every
  invitation (`GET /api/auth/invites`), can invite
  (`POST /api/auth/invites` — open to any authenticated user per the
  backend, this tab is just its current UI surface), and can
  disable/enable/(soft) delete a user or revoke an invitation, each behind a
  `@headlessui/react` `Dialog` confirmation whose copy calls out
  self-targeting. A successful self-disable/self-delete flips `useAuth` to
  `anonymous` locally (the same transition `logout()` performs) and
  navigates away, rather than waiting for a subsequent request to discover
  the `401`. The invitation row rendering (status, inviter line, Revoke
  action) is shared with `settings.invitations.tsx` via
  `src/components/InviteList.tsx`.
  There is no Account Types settings tab: an account's type is a free-text
  label on the account itself (`AccountForm.tsx`'s type field is a text
  input with a `<datalist>` combining a fixed `DEFAULT_ACCOUNT_TYPE_KEYS`
  list — translated via the `accounts.form.types.*` i18n keys, so the
  submitted suggestion text is in the visitor's own language — and the
  visitor's own in-use values from `GET /api/account-types`, which returns
  a `string[]`). See `backend/AGENTS.md`'s "Account types" section.
- `settings.tags.tsx` (`/settings/tags`, open to every authenticated
  visitor — not admin-gated). Lists the caller's own tags
  (`GET /api/tags`, name/entry-count/Active-or-Disabled status), and can
  create (`POST`), rename (`PATCH`), disable/enable
  (`POST .../disable` / `.../enable`), and delete (`DELETE`) one.
  Disable/enable fire directly on click with no confirmation dialog —
  cheaply reversible, mirroring `/categories`'s pattern rather than the
  Users tab's uniform-confirmation one; only delete is confirmed via the
  same `@headlessui/react` `Dialog` pattern, since it detaches the tag
  from every entry that currently carries it.
  `DELETE /api/tags/{id}` always succeeds (`204`) — unlike categories,
  there is no in-use block to surface as an inline error. The entry
  form's tag autocomplete (`TagInput.tsx`, called from `entries.new.tsx`
  and `entries.$entryId.edit.tsx`) is passed `tags.filter((t) =>
  !t.disabled)` as `existingTags`, so a disabled tag is never offered as
  a suggestion for a new attachment — but an entry already carrying a
  since-disabled tag still resolves and resubmits it normally, since
  `resolveTagIds()` keeps matching names against the full, unfiltered
  `tags` state, not the filtered suggestion list.

## Categories

`/categories` — the only page a category can be created or renamed from —
lists the caller's own tree (`GET /api/categories`, now the union of the
caller's own tree plus every category shared with them — see "Categories
and sharing" below, and `backend/AGENTS.md`'s "Categories and sharing"
section) via `buildCategoryTree` in `src/lib/categoryTree.ts` (nests by
`parent_id`, orders each level by `sort_order`), fed only the caller's own
(`permission === "owner"`) categories — a separate helper from that file's
older `flattenCategoryTree`, which the entry form's category `<select>`
still uses. Editing is entirely button-driven, deliberately no
drag-and-drop, so it works the same on a phone as on a desktop. The inline
node row carries only ▲/▼ reorder, **Edit**, and **Share**; every other
per-category action lives in the edit dialog:

- Create (name + parent picker, defaulting to root) goes through
  `POST /api/categories`, the same inline-form shape as the Tags settings
  tab.
- ▲/▼ buttons call `POST /api/categories/{id}/move-up` / `/move-down`,
  disabled at either end of a sibling group; the page re-fetches the whole
  tree after a move rather than patching sort orders locally, kept simple.
- The **edit dialog** holds name, the `IconColorPicker`, and a parent
  picker (options from `flattenCategoryTree`, filtered to exclude the
  category's own subtree via `subtreeIds` in `categories.tsx`). **Save**
  sends one `PATCH /api/categories/{id}` with `name`, `icon`, `color`, and
  `parent_id` together and then re-fetches the tree (a reparent shifts
  sibling order under the new parent); the backend cycle check
  (`ErrCycle`, `422`) is the real guard, surfaced as the same inline error
  as any other save failure.
- The edit dialog also has a Disable/Enable button — calls
  `POST /api/categories/{id}/disable` / `/enable` **immediately, no
  confirmation** (cheaply reversible), updating both the list and the open
  dialog in place — and a Delete button, greyed with a hint whenever the
  category has a child in the already-fetched tree. Delete is confirmed via
  a nested `@headlessui/react` `Dialog`; on success the edit dialog closes
  and the node leaves the tree, and a `409` (`DELETE /api/categories/{id}`
  still in use by an entry — not knowable client-side) surfaces as an
  inline error in the edit dialog instead of removing the row.
- Each node shows its `entry_count` (from the `Category` response — direct
  entry references only, not rolled up from descendants; see
  `backend/AGENTS.md`'s "Categories" section, mirroring the Tags tab's
  per-tag count) as a non-interactive neutral chip beside the
  active/disabled status pill, labelled via the pluralised
  `categories.entryCount` i18n key.
- The entry form's category picker (`entries.new.tsx` /
  `entries.$entryId.edit.tsx`) excludes disabled categories, and now also
  `view`-tier shared categories, from new selections; on the edit page, a
  category disabled (or since unshared/downgraded below `append`) since
  the entry was categorized still renders as the current,
  selected-but-non-selectable option; it does **not** block saving an
  otherwise-untouched category, matching the backend's "only a category
  explicitly supplied is validated" rule.

## Categories and sharing

Every `Category` response carries the caller's own `permission` (`view`,
`append`, or `owner`) and, only when the caller isn't the real owner,
`shared: true` plus `owner_name` — see `backend/AGENTS.md`'s "Categories
and sharing" section for the tier semantics (two shareable tiers, no
shareable owner tier — only the real owner ever edits a category's own
metadata, lifecycle, or shares).

- `categories.tsx` splits the fetched `Category[]` into `ownCategories`
  (`permission === "owner"`, fed to `buildCategoryTree`/
  `flattenCategoryTree` exactly as before sharing existed) and
  `sharedCategories` (`shared === true`). The latter render in a separate
  "Shared with me" section below the owned tree — one flat row per
  category via a dedicated `renderSharedNode`, which deliberately never
  consults `parent_id` (so two independently-shared categories that
  happen to have a real parent/child relationship to each other can never
  get nested together here — see the next bullet for why that matters).
  Each row shows `CategoryLabel`, a permission indicator, and a
  self-leave action (`Dialog`-confirmed); no edit/reorder/disable/delete
  controls. The section is omitted when empty. Each of the caller's own
  category rows additionally gets a Share `Link` to
  `/categories/{id}/sharing`.
- **A shared category's `parent_id` is not reliably absent from the
  caller's own category list.** It usually is (a share doesn't cascade,
  so the real parent is usually invisible to the recipient) — but if the
  recipient is *also*, independently, shared the parent itself, both ids
  now appear together in the same `GET /api/categories` response, and
  naively running them both through `flattenCategoryTree` would nest the
  child under the parent. This is real, not hypothetical — verified live
  by sharing a category and its own child with the same recipient as two
  separate shares. It doesn't leak any permission (nesting is
  presentational only), but it breaks the "a shared category always
  renders flat" guarantee. The categories page's own "Shared with me"
  section sidesteps this entirely (previous bullet); the entry form's
  category picker (`entries.new.tsx`/`entries.$entryId.edit.tsx`), which
  *does* merge owned and shared categories through one `flattenCategoryTree`
  call, fixes it by stripping `parent_id` off every shared category
  first, so a shared category is flat deterministically rather than by
  coincidence.
- `entries.new.tsx`/`entries.$entryId.edit.tsx`'s category picker offers
  the caller's own categories plus every `append`-tier shared one
  (flattened per the previous bullet); a `view`-tier shared category is
  excluded, same treatment as a disabled one. `entries.index.tsx`/
  `reports.tsx`'s category filter needed no changes at all — both already
  pass the full `GET /api/categories` result through `flattenCategoryTree`
  with no permission filtering, and that response already includes every
  `view`+ shared category from the backend.
- `src/components/CategoryLabel.tsx` renders the shared badge + `owner_name`
  whenever `category.shared` is true, mirroring `AccountLabel.tsx` exactly
  — used everywhere a category is shown by name outside a native
  `<select>` (the `/categories` tree/shared section, the entry ledger).
- `src/routes/categories.$categoryId.sharing.tsx` is the one page a
  category share is managed from — structurally identical to
  `accounts.$accountId.sharing.tsx`, with a two-option permission
  `<select>` (`view`/`append`) instead of four: real owner always first,
  unremovable row; the real owner additionally sees the invite form
  (with the "not registered" nudge) and per-row permission `<select>`/
  Revoke; everyone else is read-only except a Leave action on their own
  row.

## Accounts and sharing

Every `Account` response carries the caller's own `permission` (`view`,
`append`, `entry_admin`, or `owner`) and, only when the caller isn't the
account's real owner, `shared: true` plus `owner_name` — see
`backend/AGENTS.md`'s "Accounts and sharing" section for the tier semantics.
The frontend never re-derives access from anything else; every gate below
reads `account.permission`/`account.shared` straight off that response.

- `src/routes/accounts.$accountId.index.tsx` shows the Edit link,
  disable/enable, and delete actions only when `permission === "owner"`; a
  Share link to `/accounts/{id}/sharing` is always shown, at every tier.
- `src/routes/accounts.$accountId.edit.tsx` redirects to the detail page for
  any non-owner tier. Every field, `type` included, is editable by any
  `owner`-tier visitor (real owner or shared) — `type` is plain text on
  the account now, with no shared-owner carve-out.
- `src/routes/accounts.$accountId.sharing.tsx` is the one page a share is
  managed from: it always lists the real owner as a fixed first row, then
  every share. At `owner` tier it also renders the invite-by-email form
  (surfacing a "not registered" nudge with an inline invite link/form when
  `POST .../shares` responds `matched: false`), a permission `<select>` per
  non-owner row, and a Revoke action per row; at every other tier it's
  read-only except a Leave action on the visitor's own row, if present.
- `src/components/AccountLabel.tsx` renders the shared badge + `owner_name`
  whenever `account.shared` is true (never for the real owner viewing their
  own account) — used everywhere an account is named outside a native
  `<select>`, per "Entity icons & colours" below.
- Entry-side gating: `entries.$entryId.edit.tsx` renders the form read-only
  unless the visitor's permission on the entry's account is `entry_admin`/
  `owner`, or is `append` and they are the entry's `created_by`;
  `entries.new.tsx`'s account picker only offers `append`+ accounts; the
  ledger and account-detail recent-entries list annotate every entry with
  `created_by_name` whenever `created_by !== currentUser.id`, not only on
  shared accounts.

## Entity icons & colours

An account or category may carry an optional `icon` and an optional `color`
(two independent fields; either, both, or neither). Both are short opaque
strings the backend never interprets — the meaning lives entirely here:

- `src/lib/entityIcons.ts` — the curated icon set as ordered groups
  (`ENTITY_ICON_GROUPS`), each group an i18n heading key plus
  `{ token, Component }` entries. Every `Component` is a **static named
  import** from `lucide-react` (like `FeatureOverview.tsx`), so the bundle
  carries only these ~45 icons — never a wildcard or runtime-dynamic
  import. This map is also the allow-list: `entityIconComponent(token)`
  returns `undefined` for anything not in it.
- `src/lib/entityColors.ts` — the eight-token palette (`ENTITY_COLORS`,
  the validated `dataviz` categorical hues). The hex lives in
  `src/styles.css` as `--entity-<token>` custom properties that switch on
  `.dark`, so a colour adapts to the theme with no re-render;
  `entityColorVar(token)` returns `var(--entity-…)` or `undefined` for an
  unknown token. Keep the two files in sync.
- `src/components/EntityIcon.tsx` — the badge: a coloured square (or
  neutral square when only an icon is set, or bare colour chip when only a
  colour is set) holding the glyph; renders `null` when neither is set, and
  degrades to "no glyph" / "no colour" for tokens this build doesn't know.
- `src/components/AccountLabel.tsx` / `CategoryLabel.tsx` — `<EntityIcon>`
  then the name. **Used everywhere an account or category is shown by name
  except native `<select>`/`<option>`** (an option can't hold an icon), so
  the entry-form account/category pickers and the ledger/reports filter
  dropdowns stay text-only, deliberately. Current call sites: the accounts
  overview, account detail header, `AccountCard.tsx` (home), the
  `/categories` tree, and the account column of the entry ledger and the
  reports results table.
- `src/components/IconColorPicker.tsx` — controlled `{ icon, color }` where
  `""` means unset. A field-styled trigger (shows the current badge or a
  placeholder) opens a `@headlessui/react` `Popover` panel with the colour
  swatch row above the grouped, scrollable icon grid, each independently
  set/cleared. It's a `Popover` (portaled `PopoverPanel anchor="bottom
  start"`) rather than inline or a nested `Dialog` so it composes inside the
  `/categories` edit dialog. Wired into `AccountForm.tsx` and both the
  create form and the edit dialog on `categories.tsx`. The forms always
  send `icon`/`color` in the request body (an empty string clears the
  field on edit; on create it just stays unset).
- i18n keys live under `entityIcons.*` (group headings, "Icon"/"Colour"
  labels, "None").

## Modals

Every dialog in the app renders through **`src/components/Modal.tsx`** —
never a hand-rolled `Dialog`/`DialogPanel`. The shell owns the
`relative z-50` root, the `fixed inset-0 bg-black/40` backdrop, the
centering wrapper, the panel, and the `DialogTitle`; call sites supply
only `open`, `onClose`, `title`, their content, and optionally `size`
(`sm` default, `md` — width only; gap and padding are identical across
sizes by design) and `dismissable` (`false` keeps a modal open while work
is in flight, as `BulkActionRunModal` does mid-run).

There is deliberately **no panel `className` passthrough**: a dialog that
needs an appearance the shell doesn't offer is a reason to add a named
variant here, not to restyle locally — 23 hand-rolled panels had already
drifted into three shapes before this was extracted. Every modal sits at
the same z-index; one opened while another is open renders above it
because Headless UI portals stack in mount order (`/categories`' delete
confirmation relies on this).

## Entry and recurring summaries

`src/components/summary/` holds the read-only summary modals an entry or a
recurring transaction opens into, plus `useSummaryModals` — the hook that
holds *which* summary is open as one piece of state, so following the
cross-link between them replaces the modal's content instead of stacking a
second modal. A host page wires it in three lines: pass the lists it
already holds (`accounts`, `categories`, `tags`, `userId`,
`displayedDecimalPlaces`), call `openEntry(entry)` / `openRecurring(id)`
from a row, and render `summaryModals`.

- **`EntrySummaryModal`** renders entirely from the entry object the
  listing already holds — no request of its own, so it shows exactly what
  the row behind it shows. Its Edit action is gated by `canEditEntry` from
  `src/lib/entryPermissions.ts`, the same predicate
  `entries.$entryId.edit.tsx` uses, so the summary and the edit page can
  never disagree about who may edit. (That matters most for a
  self-transfer, whose rule is stricter: `append`+ on *both* accounts, no
  `created_by` exemption.)
- **`RecurringSummaryModal`** is the one that fetches: it opens from an
  entry's badge, which carries only a `recurring_transaction_id`, and no
  page holds the recurring transactions themselves.
- An entry's title is the summary trigger on all four surfaces that list
  one — the ledger, an account's recent entries, the `/reports` results
  table, and the dashboard's `entry_list` card. The first two used to
  navigate to the edit page; the latter two were inert text.
  `RecurringTransactionBadge` is a button opening the recurring summary,
  not a link.
- An id missing from a lookup map is not an error — it means the visitor
  can't see that entity, and the summary renders the same "not shared"
  treatment the ledger already uses.

## Charts

No charting library is a dependency, deliberately — charts are hand-rolled
SVG/Tailwind components under `src/components/charts/`, presentational only:
data and series definitions come in as props, nothing is fetched inside
them, so a chart is reusable across pages instead of being a one-off tied
to whichever page first needed it. Two exist today — `BarChart.tsx`
(grouped bars, non-negative baseline) and `LineChart.tsx` (a stepped line
with a signed, data-framed y-axis and a zero rule line) — and both build on
`internal.ts`, which holds the shared scaffolding: `useContainerWidth`
(responsive `ResizeObserver` width), `niceMax` / `niceExtent` (axis-tick
rounding), `usePinnableSelection` (the hover-preview / click-to-pin /
Escape-to-release tooltip state), and `useOverlayTooltipPosition` (anchors
a floating tooltip to the active bar group's/point's actual rendered
position, container-relative and horizontally clamped, tracking
scroll/resize). Extend a chart by lifting anything genuinely shared into
`internal.ts` rather than duplicating it.

Before building a new one, consult the `dataviz` skill for
form/color/mark/interaction guidance rather than improvising — series
colors in particular should come from the skill's validated categorical
palette (`references/palette.md`), applied as Tailwind arbitrary-value
`fill-` / `stroke-` classes (e.g. `fill-[#008300] dark:fill-[#008300]`,
`stroke-[#2a78d6] dark:stroke-[#3987e5]`) rather than the app's own
`amountColorClass` red/green tokens, which are sized for text, not chart
marks. `LineChart` takes the dot fill as its own literal `dotClassName`
string (not derived from `strokeClassName` at runtime) so Tailwind's
scanner still emits it. Run the skill's `scripts/validate_palette.js` on
any new color pairing before shipping it.

## Build output

`pnpm build` → `frontend/out/` (`index.html` + hashed `assets/`), a fully
static bundle. Preview with `pnpm preview`. In production the Go backend
embeds `out/` at compile time (root `Dockerfile`); a plain local `go build`
serves an empty site until a real bundle is copied in.

## Content-Security-Policy

The backend serves the bundle under a strict CSP (`backend/internal/httpapi/
security.go`, see `backend/AGENTS.md` → "Security headers"): scripts only
from `'self'` plus hashes of `index.html`'s inline scripts (hashed
automatically at startup, so editing the pre-paint theme script needs no CSP
change), images from `'self'`, `data:` and `https://*.tile.openstreetmap.org`,
`fetch` only to `'self'`, no iframes, no `eval`. Anything that loads from or
talks to a **new external origin** (another tile server, a CDN font, a
third-party API) is blocked until it is added to `buildCSP` in the same
change — check the browser console for CSP violations.

## Before you're done

```bash
pnpm lint          # biome check — must pass
pnpm exec tsc      # type-check
pnpm build         # must write out/index.html
```
