## Why

Every entry in family-finances is typed in by hand or imported from a CSV/JSON
file through the client-side import wizard. Keeping accounts current therefore
means repeatedly exporting statements from each bank and re-importing them,
which is tedious and easy to forget. Banks in the EU (PSD2) expose account
information to licensed providers, and Enable Banking offers a free
"restricted mode" for private individuals reading their own accounts — so a
one-way, at-least-daily sync from a user's bank accounts into their
family-finances accounts is achievable without license costs.

## What Changes

- New backend capability: each user can store **their own** Enable Banking
  application credentials (application id + RSA private key). The private key
  is encrypted at rest with a server-wide key (`BANK_SYNC_KEY`); the whole
  feature is disabled when that key is not configured. Keys are never returned
  by the API.
- A user can **link** a bank account (via Enable Banking's bank-login/SCA
  redirect flow) to one family-finances account they hold `append`+
  permission on, choosing a `sync_from` date and a default category. Currencies
  must match. One link per family-finances account.
- A **daily background sync** (one run per link per day, jittered) fetches
  **booked** transactions from `max(sync_from, last_success − 7 days)` to today
  and creates entries for transactions not seen before. Pending transactions
  are never imported.
- **"Sync now"** in v1: a user-initiated sync that sends PSU headers (so it
  normally does not count toward PSD2's 4-per-day unattended limit), guarded by
  an internal per-link cooldown (`429` + `Retry-After`). A rate-limit answer
  from Enable Banking/the bank is surfaced as a link status with a meaningful
  message and the next automatic sync time.
- Each link carries a **status** (`ok`, `rate_limited`, `consent_expired`,
  `no_access`, `error`), last success time and next automatic sync time.
  Users get an email before a consent expires.
- **Deduplication** through a new `entry_bank_refs` table keyed by
  `(bank_link_id, external_id)`. A reference survives soft-delete, so a
  deleted synced entry is never re-imported.
- **Synced entries** (entries with at least one bank reference) lock
  `amount`, `booking_timestamp`, `account_id` and `counterparty`; `title`,
  `description`, `location`, `category_id`, `tag_ids` and the
  recurring-transaction link stay editable. Responses expose a `bank_synced`
  flag.
- **Self-transfer conversion** of a synced transaction is allowed and may
  absorb the counterpart synced transaction on the other account; both bank
  references move to the new self-transfer entry, which takes the
  **outgoing** side's booking timestamp.
- Web client: a bank-sync settings page (credentials, links, status,
  sync now, unlink), link setup flow, locked-field treatment and a "synced"
  badge on entries, counterpart selection when converting a synced entry.
- No new Go dependencies: the Enable Banking JWT (RS256) and AES-GCM are
  built from the standard library.

## Capabilities

### New Capabilities

- `bank-sync`: per-user Enable Banking credentials, bank-account links and
  their lifecycle (link, consent expiry, unlink), daily and manual syncs,
  rate limiting, status reporting, deduplication and the mapping from bank
  transactions to entries.
- `web-client-bank-sync`: the web client's pages and flows for managing
  bank-sync credentials and links, triggering a sync and showing link status.

### Modified Capabilities

- `account-entries`: synced entries lock their bank-owned fields; entry
  responses carry `bank_synced`; converting a synced transaction into a
  self-transfer may absorb its counterpart and carries the bank references
  over (builds on the in-progress `add-self-transfer-conversion` change).
- `web-client-entries`: the entry form shows bank-owned fields read-only for
  synced entries, the ledger badges synced entries, and the self-transfer
  conversion route offers a counterpart synced entry.

## Impact

- **Backend**: new `internal/banksync` domain package (four-file shape), new
  leaf package `internal/enablebanking` (HTTP client behind a
  `banksync.Provider` interface, like `internal/oidcauth`), changes in
  `internal/entry` (synced-entry locks, atomic create-with-reference,
  conversion absorbing a counterpart), `internal/mailer` (consent-expiry
  mail), `internal/config` (`BANK_SYNC_*` vars), `main.go` (wiring + a second
  background loop next to `runCleanup`).
- **Database**: new migrations for `bank_sync_credentials`, `bank_links`,
  `bank_link_auth_state`, `entry_bank_refs`.
- **API**: new `/api/bank-sync/...` endpoints, a public callback route,
  `bank_synced` on `Entry`, an optional `counterpart_entry_id` on
  `POST /api/entries/{id}/self-transfer`. `openapi/openapi.yaml` plus both
  generated copies are updated.
- **Frontend**: new settings route(s), entry form/ledger/conversion changes,
  i18n strings (en/de).
- **Ops**: `BANK_SYNC_KEY` must be backed up — losing it makes stored
  private keys unreadable (users must re-upload). Each user must register
  `AUTH_BASE_URL/api/bank-sync/callback` as a redirect URL in their Enable
  Banking application and link their accounts in the Enable Banking Control
  Panel (restricted mode).
- **Depends on** `add-self-transfer-conversion` being applied first.
