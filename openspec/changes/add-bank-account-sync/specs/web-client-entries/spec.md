## ADDED Requirements

### Requirement: The entry form shows bank-owned fields read-only for a synced entry

When editing an entry whose `bank_synced` is `true`, the entry form SHALL
render `amount`, booking date/time, account and `counterparty` as
read-only, with a short note that these values come from the bank. All
other fields SHALL stay editable. The form SHALL NOT offer to change a
synced entry's account.

#### Scenario: Editing a synced entry

- **WHEN** a user opens the edit page of a synced entry
- **THEN** amount, booking timestamp, account and counterparty are shown
  read-only with a "from bank" note, and title, description, location,
  category, tags and recurring link are editable

#### Scenario: Editing a manual entry is unchanged

- **WHEN** a user edits an entry with `bank_synced: false`
- **THEN** the form behaves as before

### Requirement: The ledger and entry summary mark synced entries

The entry ledger and the entry summary modal SHALL show a small "synced"
indicator (icon with an accessible label) on every entry whose
`bank_synced` is `true`.

#### Scenario: Synced badge in the ledger

- **WHEN** the ledger lists a synced entry
- **THEN** the row shows the synced indicator

### Requirement: Converting a synced transaction offers its counterpart

The self-transfer conversion route SHALL, after the user picks the
counterparty account, offer an optional choice of
counterpart entry: non-deleted `transaction` entries on that account whose
amount is the exact negation of the original's, booked within 7 days of
the original. When the original entry is synced and such candidates
exist, the closest-dated candidate SHALL be preselected, and the user
SHALL be able to clear the selection. The chosen entry is sent as
`counterpart_entry_id`.

#### Scenario: Counterpart preselected

- **WHEN** a user converts a synced −100.00 entry and picks an account
  holding a synced +100.00 entry booked one day later
- **THEN** that entry is preselected as the counterpart and the summary
  states that both entries will be merged into one self-transfer

#### Scenario: No candidates

- **WHEN** no matching entry exists on the chosen account
- **THEN** the conversion proceeds without a counterpart, as before
