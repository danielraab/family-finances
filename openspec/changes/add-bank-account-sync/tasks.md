## 1. Prerequisites and spike

- [ ] 1.1 Confirm `add-self-transfer-conversion` is applied (this change extends its endpoint)
- [ ] 1.2 Spike: create an Enable Banking restricted-mode application, link one real account, fetch booked transactions with a hand-signed JWT; record `entry_reference`/`transaction_id` stability, history depth and rate-limit error shape in design.md Open Questions

## 2. Enable Banking client (`internal/enablebanking`)

- [ ] 2.1 Verify endpoint/field/error names against the Enable Banking API reference; write request/response types
- [ ] 2.2 RS256 JWT signing from the standard library (`kid` = application id, `exp` ≤ 1 h) with unit test against a known key
- [ ] 2.3 Implement `ListBanks`, `StartAuth`, `CreateSession`, `DeleteSession`, `Transactions` (BOOK only, `continuation_key` paging, optional PSU headers)
- [ ] 2.4 Map provider errors to `banksync.ErrProviderRateLimited` / `ErrConsentExpired` / generic; tests with `httptest.Server`

## 3. Config and encryption

- [ ] 3.1 `config`: `BANK_SYNC_KEY` (base64 32 bytes, fail fast if malformed), `BANK_SYNC_MANUAL_COOLDOWN` (15m), `BANK_SYNC_TICK` (10m), `BANK_SYNC_API_URL` (default Enable Banking production); document in `.env.example`
- [ ] 3.2 AES-256-GCM seal/open helper with user-id AAD in `internal/banksync`; tests for round trip and cross-user rejection

## 4. Persistence

- [ ] 4.1 Migration: `bank_sync_credentials`, `bank_links` (status fields, consent, offsets, lease, `expiry_warned_for`, unique target account), `bank_link_auth_state`, `entry_bank_refs` (`UNIQUE (link_key, external_id)`)
- [ ] 4.2 `banksync.Store` interface + sentinel errors; memory and postgres implementations; claim/lease query with `FOR UPDATE SKIP LOCKED`
- [ ] 4.3 Postgres integration tests for claim concurrency, cooldown and unique-target constraint

## 5. Entries

- [ ] 5.1 `entry`: `bank_synced` on `Entry` (EXISTS on `entry_bank_refs`) in every read path, both stores
- [ ] 5.2 `entry.Service.CreateSynced`: insert ref first (`ON CONFLICT DO NOTHING`), then entry + recompute in the same transaction; tests incl. soft-deleted dedup and concurrent duplicates
- [ ] 5.3 `Update`: `ErrSyncedFieldLocked` for changed locked fields, unchanged values allowed; map to `400 synced_field_locked` in `httpapi/respond.go`; tests
- [ ] 5.4 Self-transfer conversion: optional `counterpart_entry_id`, validations, soft-delete both, move refs, outgoing booking timestamp, recompute both accounts; tests for each scenario in the account-entries delta

## 6. Bank sync domain (`internal/banksync`)

- [ ] 6.1 Credentials service: put (PEM validation), get (no key, redirect URL), delete (cascade links)
- [ ] 6.2 Link start: permission/disabled/unique/category checks, auth state, provider `StartAuth`
- [ ] 6.3 Callback: state validation (single use, TTL, same user), `CreateSession`, store consent expiry, redirect with `link`/`error`
- [ ] 6.4 Bind bank account to link with currency check; assign random daily offset
- [ ] 6.5 Sync core: access re-check (`no_access`), window `max(sync_from, last_success − 7d)`, fetch, external-id derivation (D3), mapping (D10), `CreateSynced`, counts, status transitions
- [ ] 6.6 Manual sync: cooldown `429` + `Retry-After`, concurrent `409`, PSU headers from `clientip` + user agent, `bank_rate_limited` body
- [ ] 6.7 `RunDue` for automatic syncs, expired auth-state cleanup, consent-expiry warning (once per consent)
- [ ] 6.8 Re-authorize and unlink (best-effort `DeleteSession`)
- [ ] 6.9 `BankLinkLookup` for account responses (`bank_link` summary)
- [ ] 6.10 Handler for `/api/bank-sync/` routes incl. `status` and `banks`; handler tests with `openapicheck.AssertResponse`

## 7. Mail and wiring

- [ ] 7.1 `mailer.SendBankConsentExpiring` (en/de) with link to `/settings/bank-sync`
- [ ] 7.2 `main.go`: build provider + banksync service only when `BANK_SYNC_KEY` is set; wire `EntryWriter`, lookups, mailer; mount handler; start `runBankSync` loop on the shutdown context
- [ ] 7.3 `account`: optional `bank_link` in responses via `WithBankLinkLookup`

## 8. API contract

- [ ] 8.1 Add `/api/bank-sync/...` paths, `bank_synced` on `Entry`, `bank_link` on `Account`, `counterpart_entry_id` on conversion, `synced_field_locked` / `bank_rate_limited` errors to `openapi/openapi.yaml`
- [ ] 8.2 `cd backend && go generate ./...`; `cd frontend && pnpm generate:api`

## 9. Web client

- [ ] 9.1 `/settings/bank-sync` route, settings entry gated on `GET /api/bank-sync/status`
- [ ] 9.2 Credentials form with redirect-URL copy and Control Panel guidance; remove with destructive confirmation
- [ ] 9.3 Link wizard: country/bank, target account, `sync_from`, default category → redirect; post-callback bank-account choice; callback error display
- [ ] 9.4 Link list: status, masked IBAN, last/next sync, consent expiry, sync now (cooldown and bank-limit messages), re-authorize, unlink
- [ ] 9.5 Entry form read-only bank fields for synced entries; synced indicator in ledger and summary modal
- [ ] 9.6 Conversion route: counterpart candidates (−amount, ±7 days), preselect closest for synced originals, send `counterpart_entry_id`
- [ ] 9.7 Account detail "Synced from bank" indicator
- [ ] 9.8 i18n strings en/de; component tests

## 10. Verification and docs

- [ ] 10.1 `gofmt -l .`, `go vet ./...`, `go test ./...`; postgres integration tests; frontend lint/test
- [ ] 10.2 Update `backend/AGENTS.md` (banksync section, second background loop) and `frontend/AGENTS.md` as needed; README setup steps for Enable Banking
- [ ] 10.3 Manual end-to-end test with a real bank account: link, first sync, overlap sync, delete + resync, conversion with counterpart, cooldown, unlink
