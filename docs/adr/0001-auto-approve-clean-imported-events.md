# Auto-approve clean imported events

Imported events that pass every clean check (dates parsed without guessing, city-level location confidence, valid official website, no suspected duplicate, at least one deadline) are published as `approved` with an "imported" marker; anything else is created as `pending` with a review reason. This bends the project rule that submissions are never auto-approved: that rule protects against untrusted public input, whereas imports come from a configured Source, and the goal of the importer is to remove the manual-review bottleneck.

## Considered Options

- **Everything pending.** Safest, but hundreds of imported events would recreate the review bottleneck the importer exists to remove.

## Consequences

- Public **Submissions** still always start `pending`; the exception applies only to **Imported events**.
- A bad Source or a loose clean check publishes bad data directly, so the clean checks and per-Source audit users are what keep it accountable.
