## ADDED Requirements

### Requirement: Bank sync is available only when the server has an encryption key

The bank-sync feature SHALL be enabled only when `BANK_SYNC_KEY` is
configured with a valid 32-byte key (base64-encoded). When it is not
configured, every `/api/bank-sync/...` endpoint SHALL respond `404`, the
background sync loop SHALL NOT run, and `GET /api/bank-sync/status` SHALL
report `{ "enabled": false }`. A malformed `BANK_SYNC_KEY` SHALL fail
server startup.

#### Scenario: Feature disabled without a key

- **WHEN** the server starts without `BANK_SYNC_KEY`
- **THEN** `GET /api/bank-sync/status` returns `{ "enabled": false }` and
  every other `/api/bank-sync/...` endpoint returns `404`

#### Scenario: Malformed key fails fast

- **WHEN** the server starts with a `BANK_SYNC_KEY` that is not a
  base64-encoded 32-byte value
- **THEN** startup fails with a configuration error

### Requirement: Each user stores their own Enable Banking credentials

An authenticated user SHALL be able to store exactly one set of Enable
Banking application credentials — an application id and an RSA private key
in PEM format — via `PUT /api/bank-sync/credentials`. The private key SHALL
be validated as a parseable RSA private key (`400` otherwise) and SHALL be
stored only encrypted with `BANK_SYNC_KEY` (AES-256-GCM). No endpoint SHALL
ever return the private key; `GET /api/bank-sync/credentials` SHALL return
only the application id, when it was stored, and the redirect URL the user
must register in their Enable Banking application
(`AUTH_BASE_URL` + `/api/bank-sync/callback`). Replacing credentials SHALL
keep existing links. `DELETE /api/bank-sync/credentials` SHALL remove the
credentials and every link of that user (their synced entries stay).

#### Scenario: Storing credentials

- **WHEN** an authenticated user calls `PUT /api/bank-sync/credentials`
  with an application id and a valid RSA private key PEM
- **THEN** the response is `200` with the application id and redirect URL,
  and the response contains no private key material

#### Scenario: Invalid private key rejected

- **WHEN** a user submits a private key that is not a parseable RSA
  private key
- **THEN** the request is rejected (`400`) and nothing is stored

#### Scenario: Private key never readable

- **WHEN** a user with stored credentials calls
  `GET /api/bank-sync/credentials`
- **THEN** the response contains the application id, `created_at` and the
  redirect URL, but no private key

#### Scenario: Another user's credentials are invisible

- **WHEN** a user calls any credentials or link endpoint
- **THEN** only their own credentials and links are read or changed

### Requirement: A bank account is linked through the bank's own authorization flow

With credentials stored, a user SHALL be able to list the supported banks of
a country (`GET /api/bank-sync/banks?country=AT`) and start a link with
`POST /api/bank-sync/links/start`, naming the bank, the target
family-finances account, a `sync_from` date and a default category. The
backend SHALL validate that the caller holds `append`+ permission on the
target account, that the account is not disabled, that the account has no
existing link (`409` otherwise), and that the default category is usable by
the caller. It SHALL then create a single-use, expiring authorization state
and return the bank authorization URL. The bank SHALL redirect to
`GET /api/bank-sync/callback`, which SHALL exchange the code for a session,
and the user SHALL then choose which returned bank account to bind
(`POST /api/bank-sync/links/{id}/account`). The chosen bank account's
currency SHALL equal the target account's currency (`400` otherwise).
The consent's expiry (`valid_until`) SHALL be stored on the link.

#### Scenario: Starting a link

- **WHEN** a user with credentials and `append`+ permission on a
  non-disabled, unlinked account calls `POST /api/bank-sync/links/start`
- **THEN** the response contains a bank authorization URL and a pending
  link exists for that account

#### Scenario: Starting a link without append permission

- **WHEN** a user with only `view` permission on an account tries to link it
- **THEN** the request is rejected (`403`) and no link is created

#### Scenario: One link per account

- **WHEN** a user tries to link a family-finances account that already has
  a link (by anyone)
- **THEN** the request is rejected (`409`)

#### Scenario: Callback with an unknown or expired state

- **WHEN** `GET /api/bank-sync/callback` is called with a state that does
  not exist, was already used, or has expired
- **THEN** no session is created and the user is redirected to the web
  client's bank-sync page with an error indicator

#### Scenario: Currency mismatch

- **WHEN** a user binds a bank account whose currency differs from the
  target account's currency
- **THEN** the request is rejected (`400`) and the link stays unbound

### Requirement: Links are synced automatically once per day

The server SHALL run a background loop that, for every bound link whose
`next_auto_sync_at` has passed and whose consent is still valid, performs
one sync and then sets `next_auto_sync_at` to roughly 24 hours later. Each
link's time of day SHALL be spread by a per-link random offset assigned at
binding time so links do not all sync at once. An automatic sync SHALL NOT
send PSU headers. The loop SHALL stop with the server's shutdown context.

#### Scenario: Due link is synced

- **WHEN** a bound link with a valid consent has `next_auto_sync_at` in the
  past
- **THEN** the loop syncs it and moves `next_auto_sync_at` about 24 hours
  forward

#### Scenario: Not-yet-due link is skipped

- **WHEN** a bound link has `next_auto_sync_at` in the future
- **THEN** the loop does not contact the bank for it

### Requirement: A user can trigger a sync manually, subject to a cooldown

`POST /api/bank-sync/links/{id}/sync` SHALL perform a sync immediately for
the caller's own bound link, sending the caller's client IP (as resolved by
`internal/clientip`) and user agent as PSU headers. A manual sync SHALL be
rejected with `429` and a `Retry-After` header when the link's previous sync
attempt (manual or automatic) began less than `BANK_SYNC_MANUAL_COOLDOWN`
ago (default 15 minutes). A sync already running for the same link SHALL
cause a concurrent request to be rejected (`409`) rather than run twice.
A successful manual sync SHALL return the number of entries created and the
updated link.

#### Scenario: Manual sync succeeds

- **WHEN** a user calls `POST /api/bank-sync/links/{id}/sync` on their own
  bound link outside the cooldown
- **THEN** the response is `200` with `created` (count) and the link's
  updated status and `last_success_at`

#### Scenario: Manual sync inside the cooldown

- **WHEN** a user calls sync again within `BANK_SYNC_MANUAL_COOLDOWN` of
  the previous attempt
- **THEN** the response is `429` with a `Retry-After` header and the bank
  is not contacted

#### Scenario: Concurrent sync of the same link

- **WHEN** a sync of a link is already running and another sync of the
  same link is requested
- **THEN** the second request is rejected (`409`) and no duplicate entries
  are created

### Requirement: Provider rate limits and failures are reported as link status

Each link SHALL carry a `status` of `pending`, `ok`, `rate_limited`,
`consent_expired`, `no_access` or `error`, plus `last_attempt_at`,
`last_success_at`, `next_auto_sync_at`, `consent_valid_until` and, for a
failed sync, a short `last_error` message. When Enable Banking or the bank
answers a sync with a rate-limit response, the link's status SHALL become
`rate_limited`, no entries SHALL be created by that attempt, and a manual
sync SHALL respond `429` with a body naming the reason (`bank_rate_limited`)
and the link's `next_auto_sync_at`. When the consent has expired or is
rejected as invalid, the status SHALL become `consent_expired` and automatic
syncs SHALL stop until the user re-authorizes the link. When the linking
user no longer holds `append`+ permission on the target account, or the
account is disabled or deleted, the status SHALL become `no_access` and no
sync SHALL create entries. A successful sync SHALL set the status to `ok`.

#### Scenario: Bank rate limit on manual sync

- **WHEN** a manual sync receives a rate-limit response from the provider
- **THEN** the response is `429` with `{ "error": "bank_rate_limited",
  "next_auto_sync_at": … }`, the link's status is `rate_limited`, and no
  entries are created

#### Scenario: Consent expired

- **WHEN** a sync finds the link's consent expired or rejected
- **THEN** the link's status becomes `consent_expired` and the daily loop
  skips it until the user re-authorizes

#### Scenario: Linking user lost access

- **WHEN** the user who created a link no longer holds `append`+ permission
  on its target account
- **THEN** a sync sets the status to `no_access` and creates no entries

#### Scenario: Recovery after a failure

- **WHEN** a link in `rate_limited` or `error` status later syncs
  successfully
- **THEN** its status becomes `ok`

### Requirement: An expiring consent can be renewed and is announced by email

The server SHALL send the linking user one email when a link's consent will
expire within 7 days, naming the bank and account and linking to the web
client's bank-sync page. `POST /api/bank-sync/links/{id}/reauthorize` SHALL
start the bank's authorization flow again for an existing link, keeping its
target account, `sync_from`, default category, history and references; on
success the link's consent expiry is updated and its status becomes `ok`.

#### Scenario: Expiry warning

- **WHEN** a link's `consent_valid_until` is less than 7 days away and no
  warning was sent for this consent yet
- **THEN** the linking user receives one warning email

#### Scenario: Re-authorizing keeps history

- **WHEN** a user re-authorizes a `consent_expired` link
- **THEN** the same link continues syncing and previously imported
  transactions are not imported again

### Requirement: Only booked transactions in the sync window are imported

A sync SHALL request only booked transactions, from
`max(sync_from, last_success_at − 7 days)` (date) to today, following the
provider's pagination until exhausted. Pending transactions SHALL NOT be
imported. No transaction booked before the link's `sync_from` SHALL be
imported.

#### Scenario: First sync starts at sync_from

- **WHEN** a newly bound link syncs for the first time
- **THEN** only transactions booked on or after its `sync_from` date are
  imported

#### Scenario: Later syncs overlap by 7 days

- **WHEN** a link that last succeeded on day D syncs again
- **THEN** it requests transactions from D − 7 days (but not before
  `sync_from`) to today

#### Scenario: Pending transactions are ignored

- **WHEN** the bank reports a pending transaction
- **THEN** no entry is created for it

### Requirement: Imported transactions are deduplicated by bank reference, including deleted entries

Each imported transaction SHALL be identified by an `external_id` — the
provider's entry reference when present, otherwise its transaction id,
otherwise a SHA-256 over booking date, amount, currency, counterparty name
and remittance text. The pair `(bank_link_id, external_id)` SHALL be unique
and SHALL be recorded in `entry_bank_refs` in the same database transaction
that creates the entry. A transaction whose reference already exists SHALL
be skipped, even when the referenced entry is soft-deleted.

#### Scenario: Overlap does not duplicate

- **WHEN** a sync returns a transaction that an earlier sync already
  imported
- **THEN** no new entry is created

#### Scenario: Deleted synced entry is not re-imported

- **WHEN** a user soft-deletes a synced entry and a later sync returns the
  same transaction
- **THEN** no new entry is created and the entry stays deleted

#### Scenario: Concurrent creation cannot duplicate

- **WHEN** two attempts try to record the same `(bank_link_id,
  external_id)`
- **THEN** at most one entry is created

### Requirement: A bank transaction maps to a transaction entry

An imported transaction SHALL create a `kind: transaction` entry on the
link's target account with: `amount` = the transaction amount at 4 decimal
places, negative for debits and positive for credits; `booking_timestamp` =
the booking date at 00:00 in the linking user's timezone; `counterparty` =
the creditor's name for a debit or the debtor's name for a credit (empty if
absent); `description` = the joined remittance information; `title` = the
first remittance line, else the counterparty, else a fixed fallback
("Bank transaction"); `category_id` = the link's default category;
`created_by` = the linking user. A transaction whose currency differs from
the account's currency SHALL be skipped and counted as skipped in the sync
result.

#### Scenario: Debit mapping

- **WHEN** the bank reports a booked debit of 12.50 EUR to creditor
  "Spar" with remittance "Einkauf 4711" on 2026-11-28
- **THEN** an entry is created with `amount` -125000, `counterparty`
  "Spar", `title` "Einkauf 4711", the link's default category and a
  booking timestamp of 2026-11-28 00:00 in the user's timezone

#### Scenario: Foreign-currency transaction skipped

- **WHEN** a transaction's currency differs from the account's currency
- **THEN** no entry is created and the sync result reports it as skipped

### Requirement: Unlinking stops syncing and keeps entries

`DELETE /api/bank-sync/links/{id}` SHALL remove the caller's own link,
revoke its provider session on a best-effort basis, and stop all syncing.
Entries created by the link SHALL remain, still marked as synced, and their
bank references SHALL remain so they keep their locked fields.

#### Scenario: Unlinking

- **WHEN** a user deletes their link
- **THEN** no further syncs run for it and every entry it created still
  exists

### Requirement: Links are listable by their owner and visible on the account

`GET /api/bank-sync/links` SHALL list the caller's own links with bank
name, masked IBAN (last 4 characters), target account, status fields and
consent expiry. `GET /api/accounts/{id}` SHALL include, for every caller
with any permission on the account, a `bank_link` summary (`status`,
`last_success_at`, linking user's name) when the account is linked, so
other members know the account is synced.

#### Scenario: Listing own links

- **WHEN** a user calls `GET /api/bank-sync/links`
- **THEN** only their own links are returned, with masked IBANs

#### Scenario: Shared member sees the account is synced

- **WHEN** a user with `view` permission fetches a linked account
- **THEN** the account response contains a `bank_link` summary without
  credentials or full IBAN
