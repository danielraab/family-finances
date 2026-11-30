## ADDED Requirements

### Requirement: A synced entry locks its bank-owned fields

An entry with at least one bank reference (see `bank-sync`) SHALL be
treated as a synced entry. Every entry response SHALL carry `bank_synced: true|false`.
`PATCH /api/entries/{id}` on a synced entry SHALL reject (`400`,
`synced_field_locked`) any change to `amount`, `booking_timestamp`,
`account_id`, `to_account_id` or `counterparty`; sending a locked field with
its current value SHALL NOT be an error. `title`, `description`,
`location`, `category_id`, `tag_ids` and `recurring_transaction_id` SHALL
stay editable under the existing permission rules. A synced entry SHALL
stay synced after its link is deleted. Soft-deleting a synced entry SHALL
follow the existing permission rules.

#### Scenario: Editing an editable field of a synced entry

- **WHEN** a caller with edit permission changes the `title`,
  `category_id` or `tag_ids` of a synced entry
- **THEN** the update succeeds

#### Scenario: Changing a locked field is rejected

- **WHEN** a caller changes the `amount` or `booking_timestamp` of a
  synced entry
- **THEN** the request is rejected (`400`, `synced_field_locked`) and the
  entry is unchanged

#### Scenario: Resubmitting the unchanged value is allowed

- **WHEN** a client sends the full entry, including unchanged locked
  fields, together with a new `title`
- **THEN** the update succeeds

#### Scenario: Manual entries are unaffected

- **WHEN** an entry has no bank reference
- **THEN** `bank_synced` is `false` and every field stays editable as
  before

### Requirement: Converting a synced transaction into a self-transfer can absorb its counterpart

`POST /api/entries/{id}/self-transfer` SHALL accept an optional
`counterpart_entry_id`: a non-deleted `kind: transaction` entry on the
chosen counterparty account whose `amount` is the exact negation of the
original entry's `amount`. When given, the conversion SHALL, in the same
database transaction, also soft-delete the counterpart entry and recompute
its account's balance-adjustment chain. Every bank reference of the
original entry and of the counterpart SHALL be moved to the new
`self_transfer` entry, which is therefore synced. The new entry's
`booking_timestamp` SHALL be the outgoing side's (the entry with the
negative `amount`) booking timestamp. A counterpart that is not on the
chosen counterparty account, is not a `transaction`, is deleted, or whose
amount does not negate the original SHALL be rejected (`400`) with no
change. Converting a synced entry without a counterpart SHALL also be
allowed; its references move to the new entry. The caller SHALL need the
same edit permission on the counterpart entry that deleting it requires.

#### Scenario: Converting two synced legs into one self-transfer

- **WHEN** a caller converts a synced −100.00 entry on account A, naming
  account B and the synced +100.00 entry on B as `counterpart_entry_id`
- **THEN** both original entries are soft-deleted, one `self_transfer`
  entry is created carrying both bank references and the −100.00 entry's
  booking timestamp, and both accounts' balances are unchanged in total

#### Scenario: Later syncs do not re-import converted legs

- **WHEN** a later sync of either account returns the transactions that
  formed the self-transfer
- **THEN** no new entries are created

#### Scenario: Mismatched counterpart amount

- **WHEN** the counterpart's amount is not the exact negation of the
  original's amount
- **THEN** the request is rejected (`400`) and nothing changes

#### Scenario: Counterpart the caller may not delete

- **WHEN** a caller with `append` permission names a counterpart entry
  created by another user
- **THEN** the request is rejected (`403`) and nothing changes
