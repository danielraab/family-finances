## Context

Entries reach family-finances only by manual entry or the client-side CSV/JSON
import wizard. PSD2 lets licensed account-information providers read bank
data; a private individual cannot call bank PSD2 APIs directly (AISP licence
+ eIDAS QWAC required). Enable Banking offers a free *restricted mode* for
private individuals' personal use: an application created in its Control
Panel can read only accounts the application owner linked there. Its terms
(updated 2026-01) limit free production use to linked accounts and personal
use, so one shared application for a multi-user instance is a grey area —
hence **one Enable Banking application per user**.

PSD2 constraints that shape the design:

- Without the user present, a provider may refresh an account at most
  **4 times per day**. Requests carrying PSU context (user IP / user agent)
  are user-initiated and normally do not count.
- Consent lasts **90–180 days** depending on the bank; afterwards the user
  must redo the bank login (SCA).
- There are no push notifications; data is polled.

Codebase constraints (`backend/AGENTS.md`): package per noun, domain packages
never import each other or `storage`, no `os.Getenv` outside `config`, new
dependencies need a justification, background work so far is only
`runCleanup` in `main.go`, entry balance recompute is synchronous inside
each entry write.

## Goals / Non-Goals

**Goals:**

- Free, one-way, at-least-daily import of booked transactions from a user's
  own bank accounts into family-finances accounts.
- Manual "sync now" with clear feedback when limits are hit.
- No duplicates — across overlap windows, concurrent runs, deletes and
  self-transfer conversions.
- Bank-owned facts stay trustworthy (locked), user-owned annotations stay
  editable.

**Non-Goals:**

- Pending transactions, balances as entries, two-way sync, payment
  initiation.
- Providers other than Enable Banking (the `Provider` interface leaves room
  but nothing else is built).
- FinTS/HBCI, screen scraping, notification parsing.
- Automatic categorization rules (a link has one default category).
- Automatic pairing of self-transfers without user action.

## Decisions

### D1. Packages: `internal/banksync` + `internal/enablebanking`

`internal/banksync` is a new domain package in the four-file shape
(credentials, links, auth state, sync orchestration, handler for
`/api/bank-sync/`). It declares:

- `Provider` — `ListBanks`, `StartAuth`, `CreateSession`, `DeleteSession`,
  `Transactions(ctx, creds, accountUID, from, to, psu *PSU)`; implemented by
  `internal/enablebanking`, a leaf package like `internal/oidcauth`.
- `EntryWriter` — `CreateSynced(ctx, in entry.SyncedInput) (created bool, err)`
  shape, satisfied structurally by `entry.Service` (flat-value mirror types
  to avoid importing `entry`, same pattern as `entry.AccountLookup`).
- `AccountLookup`, `CategoryLookup`, `TimezoneLookup`, `Mailer` — narrow
  interfaces wired in `main.go`.

*Alternative:* put sync into `internal/entry`. Rejected: entry would learn
about providers, credentials and HTTP callbacks.

### D2. The bank reference lives with entries: `entry_bank_refs`

```
entry_bank_refs
  bank_link_id  uuid  NULL  (FK bank_links ON DELETE SET NULL)
  link_key      uuid  NOT NULL   -- the link id at import time, never nulled
  external_id   text  NOT NULL
  entry_id      uuid  NOT NULL  FK entries
  UNIQUE (link_key, external_id)
```

`internal/entry` owns the table: `CreateSynced` inserts the reference
**first** (`ON CONFLICT DO NOTHING`), and only if a row was inserted creates
the entry, recompute included, in the same transaction. Uniqueness therefore
holds under concurrent syncs and includes soft-deleted entries (rows are never
removed). `bank_synced` = `EXISTS` a ref for the entry. `link_key` keeps the
dedup key after unlinking (`bank_link_id` nulls), so synced entries stay
locked.

*Alternative:* `external_id` column on `entries`. Rejected: a converted
self-transfer must hold two references (D6).

### D3. External id

Preference: Enable Banking `entry_reference` → `transaction_id` → SHA-256 of
`booking_date|amount|currency|counterparty|remittance` (prefixed `h:`). The
hash fallback can merge two genuinely identical same-day transactions; to
reduce that, the hash also includes an occurrence index of identical tuples
within the fetched page set, ordered as returned. Accepted residual risk.

### D4. Credentials encryption

`BANK_SYNC_KEY` = base64 32 bytes; AES-256-GCM via `crypto/aes` +
`crypto/cipher`, random 12-byte nonce stored with the ciphertext, user id as
additional authenticated data (a ciphertext copied to another user's row
fails to decrypt). Decryption happens only in `banksync` right before a
provider call. Feature off when the key is unset (`404` on routes, loop not
started). Key rotation is out of scope; losing the key means users re-upload.

### D5. Enable Banking client without dependencies

JWT: header `{alg: RS256, kid: <application id>}`, claims
`iss: "enablebanking.com"`, `aud: "api.enablebanking.com"`, `iat`, `exp`
(≤ 1 h). Signed with `crypto/rsa.SignPKCS1v15` + SHA-256; base64url by hand.
Endpoints used: `GET /aspsps`, `POST /auth`, `POST /sessions`,
`DELETE /sessions/{id}`, `GET /accounts/{uid}/transactions`
(`transaction_status=BOOK`, `continuation_key` pagination). PSU headers
`Psu-Ip-Address`, `Psu-User-Agent` only on manual syncs. HTTP `429` (and
provider error codes signalling access-count exhaustion) map to
`ErrProviderRateLimited`; `401/403` on a session map to `ErrConsentExpired`.
Exact field and error names are verified against the Enable Banking API
reference during implementation (task 2.1).

*Alternative:* a JWT library. Rejected — one signing path, standard library
suffices, and AGENTS.md discourages dependencies.

### D6. Self-transfer conversion with counterpart

Extends `add-self-transfer-conversion`'s endpoint with optional
`counterpart_entry_id`. In one transaction: validate counterpart (same
chosen account, `transaction`, not deleted, amount = −original, caller may
delete it), soft-delete both, insert the `self_transfer`, `UPDATE
entry_bank_refs SET entry_id = new` for both old ids, recompute both
accounts. Booking timestamp = the negative-amount side (outgoing), as decided
with the user; the receiving account's running balance is off by the booking
gap (usually ≤ 1 day). Without a counterpart, only the original's refs move.

Known gap: if the receiving side is imported *after* the conversion, it
arrives as a new transaction. The user deletes it (its ref then prevents
re-import). Automatic absorption is a non-goal for v1.

### D7. Locked fields enforced in `entry.Service.Update`

`Update` loads the current entry with `bank_synced`; for synced entries any
*changed* `amount`, `booking_timestamp`, `account_id`, `to_account_id`,
`counterparty` → `ErrSyncedFieldLocked` (`400`, mapped in
`httpapi/respond.go`). Unchanged values are allowed so the full-form PATCH
the web client sends keeps working.

### D8. Scheduling

A second loop in `main.go` (`runBankSync`, same shape as `runCleanup`) ticks
every `BANK_SYNC_TICK` (default 10 min) and calls `banksync.Service.RunDue`.
`RunDue` selects due links with `SELECT … FOR UPDATE SKIP LOCKED` and claims
each by setting `last_attempt_at` + a `sync_running_until` lease (15 min) in a
short transaction; the provider call happens outside the transaction. The
same claim is used by manual sync, giving the `409` for concurrent runs and
the cooldown check (`last_attempt_at + BANK_SYNC_MANUAL_COOLDOWN`). After any
automatic attempt `next_auto_sync_at = now + 24h`; the per-link random offset
(0–6 h after 03:00 local server time, set at bind) spreads load. On
`rate_limited` the next automatic attempt stays the next day. The same tick
sends consent-expiry warnings (tracked by `expiry_warned_for =
consent_valid_until` so each consent warns once).

*Alternative:* a job-queue dependency. Rejected; volume is tiny.

### D9. Link flow and callback

`POST /links/start` validates and stores `bank_link_auth_state` (random
state, 256 bits, stored as SHA-256, 15 min TTL, single use) and a link row in
`pending`. `/api/bank-sync/callback` is a browser redirect target: it is
mounted unauthenticated for routing but requires the session cookie of the
user who started the flow (state row records `user_id`; mismatch → error).
It redirects to `/settings/bank-sync?link=<id>` or `?error=<code>`. Expired
states are removed by `banksync`'s cleanup, called from the same tick.
The callback shares the auth per-IP throttle budget (`clientip` +
`ratelimit`).

### D10. Mapping details

Booking date → 00:00 in the linking user's timezone (`settings.Timezone`
lookup, default UTC), so the entry falls on the bank's day in the user's
views. Amount string parsed exactly to 4 decimal places (no float). Title
truncated to the existing title limit. Each sync records `created`,
`skipped_duplicate`, `skipped_currency` counts in the response/log.

### D11. Account visibility and access changes

`account` responses get an optional `bank_link` summary via a narrow
`BankLinkLookup` interface (`banksync.Service` satisfies it), wired like
`account.WithUserLookup`. On each sync the linking user's `append`+ access
and the account's disabled/deleted state are re-checked → `no_access`.

## Risks / Trade-offs

- [Enable Banking changes or ends the free restricted mode] → provider is
  behind `banksync.Provider`; CSV import stays as fallback.
- [Bank-specific quirks: unstable `transaction_id`, missing
  `entry_reference`] → reference preference order + hash fallback + 7-day
  overlap; first-sync spike recommended per bank before relying on it.
- [Hash fallback merges identical same-day transactions] → occurrence index;
  residual risk documented.
- [`BANK_SYNC_KEY` lost] → users must re-upload keys; documented in
  `.env.example` and README.
- [Server compromise exposes decrypted keys at use time] → keys are
  read-only AIS credentials (no payments); AAD binds ciphertext to user.
- [Outgoing date chosen for self-transfers shifts the receiver's balance by
  ~1 day] → accepted by user.
- [Consent renewal fatigue every 90–180 days] → email 7 days ahead and a
  one-click re-authorize keeping history.
- [Manual syncs still counted by some banks] → bank `429` surfaces as
  `rate_limited` with next automatic sync time.

## Migration Plan

1. Migrations add the four tables; nothing existing is altered except
   reading `entry_bank_refs` for `bank_synced`.
2. Deploy with `BANK_SYNC_KEY` unset → feature invisible, behavior unchanged.
3. Set `BANK_SYNC_KEY` to enable. Rollback: unset the key (links stop,
   entries stay); tables are forward-only like every migration.

## Open Questions

- Exact Enable Banking error code(s) for exhausted PSD2 access counts —
  confirm in task 2.1.
- Whether `sync_from` older than ~90 days works for most Austrian banks on
  first sync (many only allow longer history right after SCA) — confirm in the
  spike.
