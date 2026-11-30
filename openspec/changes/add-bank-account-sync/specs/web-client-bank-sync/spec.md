## ADDED Requirements

### Requirement: Bank sync settings are reachable only when the feature is enabled

The web client SHALL show a "Bank sync" section in settings, at
`/settings/bank-sync`, only when `GET /api/bank-sync/status` reports
`enabled: true`. The route SHALL require authentication. When the feature
is disabled, navigating to the route SHALL show a notice that the server
administrator has not enabled bank sync.

#### Scenario: Feature enabled

- **WHEN** an authenticated user opens settings and bank sync is enabled
- **THEN** a "Bank sync" entry links to `/settings/bank-sync`

#### Scenario: Feature disabled

- **WHEN** bank sync is disabled on the server
- **THEN** settings show no "Bank sync" entry, and the route shows a
  disabled notice

### Requirement: The user can set up Enable Banking credentials with guidance

The bank-sync page SHALL let the user enter an application id and upload or
paste a private key PEM, and SHALL display, as persistent guidance, the
redirect URL to register in their Enable Banking application (with a copy
action) and a reminder that accounts must also be linked in the Enable
Banking Control Panel for restricted mode. After saving, the page SHALL
show the application id and saved date but never a key. The user SHALL be
able to replace or remove credentials; removal SHALL require a destructive
confirmation stating that all links are removed while entries stay.

#### Scenario: Saving credentials

- **WHEN** a user saves a valid application id and private key
- **THEN** the page shows the application id and saved date, and the key
  field is cleared

#### Scenario: Removing credentials

- **WHEN** a user removes their credentials and confirms
- **THEN** credentials and links are gone and the page returns to the
  setup state

### Requirement: The user can link a bank account to a family-finances account

With credentials saved, the page SHALL offer "Link bank account": the user
picks a country and bank, a target account among their `append`+ accounts
that have no link yet, a `sync_from` date (default: today) and a default
category. The client SHALL then navigate to the returned bank
authorization URL. After the bank redirects back, the page SHALL show the
bank accounts returned and let the user choose the one to bind, showing a
clear error when currencies differ. Errors returned via the callback
redirect SHALL be shown on the page.

#### Scenario: Completing a link

- **WHEN** a user completes the bank's login and picks a bank account with
  matching currency
- **THEN** the link appears in the list with status `ok` or `pending`
  until its first sync

#### Scenario: Callback error

- **WHEN** the callback redirects back with an error indicator
- **THEN** the page shows a translated error and the link stays unbound

### Requirement: Links show status and offer sync now, re-authorize and unlink

Each link in the list SHALL show the bank, masked IBAN, target account,
status, last successful sync, next automatic sync and consent expiry.
"Sync now" SHALL call the manual sync endpoint and show the number of
created entries on success. A `429` caused by the internal cooldown SHALL
show when sync becomes available again (from `Retry-After`); a `429` with
`bank_rate_limited` SHALL explain that the bank's daily limit is reached and
show the next automatic sync time. A link in `consent_expired` status, or
whose consent expires within 7 days, SHALL offer "Re-authorize". "Unlink"
SHALL require a confirmation stating that existing entries stay.

#### Scenario: Cooldown message

- **WHEN** a user presses "Sync now" within the cooldown
- **THEN** the page shows when the next manual sync is possible

#### Scenario: Bank rate limit message

- **WHEN** a manual sync answers `429` with `bank_rate_limited`
- **THEN** the page explains the bank's limit was reached and shows the
  next automatic sync time

#### Scenario: Expired consent

- **WHEN** a link's status is `consent_expired`
- **THEN** the link shows a warning and a "Re-authorize" action

### Requirement: A linked account shows its sync state

The account detail page SHALL show, for a linked account, a "Synced from
bank" indicator with the last successful sync time and status, visible to
every member who can see the account. For the linking user it SHALL link
to `/settings/bank-sync`.

#### Scenario: Shared member sees sync state

- **WHEN** a member with `view` permission opens a linked account
- **THEN** the page shows the synced indicator and last sync time
