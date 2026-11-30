## ADDED Requirements

### Requirement: A transaction can be converted to a self-transfer from a dedicated route

`/entries/{id}/edit` SHALL offer a "Transfer to self-transfer" action
whenever the entry is a `kind: transaction` and the visitor otherwise
qualifies to edit it (the same permission rule the edit form's own fields
already require). Activating it SHALL navigate to a new, dedicated route
(distinct from the edit form itself — not a mode-switch within it) that
offers: a counterparty-account picker (offering only non-deleted,
non-disabled accounts the visitor holds at least `append` permission on,
sharing the entry's account's `currency`, excluding the entry's own
account), and an explicit choice of which role the entry's own account
plays in the resulting transfer — sender or receiver — with no default
inferred from the entry's current amount sign. Submitting calls `POST
/api/entries/{id}/self-transfer`. On success, the visitor SHALL be
navigated to `/entries` (see "Returning to the entry ledger
restores the last-applied filters"). The action SHALL NOT be offered for
an entry whose `kind` is already `balance_adjustment` or `self_transfer`.

#### Scenario: The conversion action appears on an editable transaction

- **WHEN** a visitor with sufficient permission opens `/entries/{id}/edit`
  for a `kind: transaction` entry
- **THEN** a "Transfer to self-transfer" action is shown

#### Scenario: The conversion action is absent for other kinds

- **WHEN** a visitor opens `/entries/{id}/edit` for a `kind:
  balance_adjustment` or `kind: self_transfer` entry
- **THEN** no "Transfer to self-transfer" action is shown

#### Scenario: The conversion action is absent on a read-only entry

- **WHEN** a visitor without sufficient permission to edit a `kind:
  transaction` entry opens `/entries/{id}/edit`
- **THEN** no "Transfer to self-transfer" action is shown

#### Scenario: The conversion route requires an explicit sender/receiver choice

- **WHEN** a visitor opens the conversion route for a `kind: transaction`
  entry
- **THEN** neither "sender" nor "receiver" is preselected, and submitting
  without choosing one shows a validation error rather than defaulting

#### Scenario: A successful conversion returns to the entries list with prior filters restored

- **WHEN** a visitor completes a conversion from `/entries` filtered to a
  specific category
- **THEN** they are navigated to `/entries`, and the category filter that
  was active before is applied again (see "Returning to the entry ledger
  restores the last-applied filters")
