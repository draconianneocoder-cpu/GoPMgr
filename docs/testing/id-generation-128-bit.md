<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Identifier generation: bounded Slice C repair

**Review date:** 2026-11-14. **Baseline:** `main` at
`44d9f6de883af21c6fef6e981cef0010c33a1d1c`.
This repair addresses generation width, not the whole Slice C contract.
Collision-safe creation followed on 2026-11-18. Since 2026-12-24 new IDs are
version 7 UUIDs; the last section describes them and governs where the older
text differs.

## Contract and compatibility

The [maintainer directive](../review/architecture-directive-2026-10-27.md)
and ADR-011 O-2 require cryptographically generated 128-bit identifiers for
new authoritative records, retaining existing IDs and references.

`internal/db/ids.go` and `internal/agile/agile.go` previously read only four
random bytes. They now read 16 bytes with `io.ReadFull(crypto/rand.Reader, ...)`
and retain the existing `prefix_` followed by lowercase hexadecimal encoding.
The new body has 32 characters representing 128 random bits. This is the
permitted equivalent scheme, not UUIDv4 syntax. Catalog and deletion-log
generators already use this encoding and width.

No existing ID is rewritten, and no schema, migration, writer level, prefix,
public Go signature or wire field type changes. IDs remain opaque strings in
TEXT columns and JSON fields. The helpers still return entropy errors without
fallback. Existing storage/update, audit-reference, backup and legacy-read
tests remain applicable; installed older applications are not qualified here.

## Focused regression evidence

Each generator has one primary public-creation contract test:

| Test | Failure detected | Independent expectation |
| --- | --- | --- |
| `db.TestProjectIDRequiresFull128BitEntropy` | Short IDs; incomplete entropy accepted; partial project/audit persistence | Literal `prj_30313233343536373839616263646566` from the 16 ASCII input bytes `0123456789abcdef`; 15 bytes must return `io.ErrUnexpectedEOF` with no project or audit event |
| `agile.TestWorkItemIDRequiresFull128BitEntropy` | Short IDs; incomplete entropy accepted; partial work-item persistence | Literal `wi_30313233343536373839616263646566` from the same 16 input bytes; 15 bytes must return `io.ErrUnexpectedEOF` with no work item |

Both tests failed against the four-byte implementation: it returned
`prj_30313233` / `wi_30313233` and accepted the incomplete input. Both pass
after the width repair. Existing zero-byte entropy-failure tests are retained.
Reader replacement is test-only, restored with `t.Cleanup`, and not parallel.
These deterministic fixtures establish full input consumption and encoding;
they are not a statistical proof of randomness or collision impossibility.

The first repository verification exposed an existing encrypted-corruption
fixture's layout assumption: with longer IDs, byte `120*4096+1` no longer
made the stakeholder query fail. The severe-corruption fixture now locates
`idx_stakeholders_project`'s root page and the page size through SQLite
metadata before closing the file. Corrupting that page reproduces the same
observable contract: project open succeeds, the stakeholder query fails, and
repair fails at `SNAPSHOT_CREATION_FAILED` without reporting success. All
those assertions and the separate light-corruption offsets are retained.
No production repair behavior changed.

Reproduce the focused checks with the repository's native environment helper:

```sh
python3 scripts/native-go-env.py go -- go test -count=1 ./internal/db ./internal/agile
python3 scripts/native-go-env.py go -- go test -race -count=1 ./internal/db ./internal/agile
make verify
make license-check
git diff --check
```

## Collision-safe creation (2026-11-18)

The width repair left one gap, recorded here until 2026-11-18. Ten saves
generated an ID for an empty input and then wrote with
`ON CONFLICT(id) DO UPDATE`, so a generated ID equal to a stored one would
have updated that record instead of creating a new one.

**Policy.** A create whose generated ID is already taken is refused with
`ErrGeneratedIDCollision` (`internal/db`, `internal/agile`) and writes
nothing. It is not retried: with 128 random bits a repeat points to a broken
entropy source, which a retry would hide. Explicit-ID saves keep their
upsert behaviour.

**Where.**

- `UpsertProject`, `SaveChart`, `SaveDocument` and `SaveScenario` already read
  the record inside their write transaction. A generated ID that finds one is
  refused there, before any other in-transaction check, write or audit event. The two whose
  rollback depends on `err` set it first.
- `SaveStakeholder` and `SaveResourceCalendar` check the ID inside their write
  transaction (`refuseTakenIDTx`) before writing.
- The agile `SaveColumn`, `SaveWorkItem`, `SaveSprint` and `SaveDeployment`
  add `AND ?`, bound to "the ID was not generated", to their upsert's
  `DO UPDATE ... WHERE` guard. A generated ID therefore never updates, and
  the zero-row result is reported as the collision. Each is one statement.
- Every other generator caller already fails on the primary key:
  - plain `INSERT`s for sigma projects, attachments, baselines, scenario
    charts, cost entries, cost baselines, audit events and agile boards;
  - upserts keyed on another column (`cost_types`, `cost_reserves`);
  - the catalog's insert and version-checked update, the deletion log, and
    escrow key IDs.

**Concurrency.** These are deferred transactions in WAL mode. If another
writer commits after the read, the write fails with `SQLITE_BUSY_SNAPSHOT`,
which is an error, never a silent overwrite.

**Tests.**

| Test | What it covers |
| --- | --- |
| `db.TestGeneratedIDCollisionIsRefused` | Six saves |
| `agile.TestGeneratedIDCollisionIsRefused` | Four saves |
| `agile.TestSaveDeployment_ExplicitIDUpdatesInPlace` | The one explicit-ID update no test covered |

How the collision tests work:

- **Seeding.** Prerequisites use real entropy. Record A is stored under the
  literal ID `<prefix>_30313233343536373839616263646566`.
- **The collision.** `rand.Reader` then yields `0123456789abcdef` before real
  entropy, so the next create generates A's ID.
- **What they check.**
  - The error is `ErrGeneratedIDCollision`.
  - Record A and the audit history are unchanged.
  - The table has no new row.
  - No connection is left in use.
  - A later create succeeds.
- **Fault seeding.** Removing any one guard fails its own case. So does
  returning the db error without setting `err`, which leaves the transaction
  open; inverting the deployment guard fails the explicit-update test.

Other existing tests cover the rest of the explicit-ID behaviour: updates,
including created-at preservation, and cross-project isolation.

Still open in Slice C: imported-source identity, replay, backup and restore,
and revision history. This repair does not complete Slice C.

## Version 7 UUIDs and repeated chart items (2026-12-24)

By [owner decision](../review/uuid-v7-owner-decision-2026-12-24.md), a new ID
is its prefix, an underscore and a version 7 UUID as 32 lowercase hexadecimal
digits: 48 bits of Unix milliseconds, 74 random bits and the 6 fixed bits of
the version and variant. Existing IDs are not rewritten. The collision policy
above is unchanged.

**Generators.** There are two, checked against the same known answers:

- `internal/recordid` replaces the separate generators of `internal/db`,
  `internal/agile`, `internal/catalog` and `internal/deletionlog`. It does not
  use Go's `uuid.NewV7`, which ends the program when the system has no random
  bytes; here the caller gets the error and saves nothing.
- `frontend/src/lib/item-id.ts` makes the IDs of items added in the chart
  editors. Those had 4 to 7 characters from `Math.random`. The Gantt editor
  counted (`task-3`) and gave a new task the ID of a deleted one, so the new
  task was compared with the deleted task's baseline.

**Repeated IDs.** Layouts, links and task maps find an item by its ID. A
repeated one was reported as a dependency cycle, or one of the two items was
drawn wrongly or left out of earned value and reports.

- A layered chart, WBS, cause-and-effect diagram, workflow, activity diagram,
  RACI matrix or stakeholder map that repeats an ID is refused, with both items
  named. So are the JSON of a scenario copy and an MSPDI file that repeats a
  task UID. The Risk Matrix already reported it.
- A stored chart that repeats an ID opens with every item. The last item keeps
  the ID, each earlier one gets its own, the chart is stored, and a message
  names the changed items. The last one keeps it because a baseline is stored
  by ID and kept the last task, checked on the code before this change: the
  baseline then still belongs to its task. Links cannot be told apart, so they
  stay with the last item and the user is asked to check them. In a RACI
  matrix both tasks keep the assignments they shared.
- If the repair cannot be stored, the editor says so and keeps later edits as
  unsaved. The chart then has no layout until a save succeeds.
- Until it is opened, a combined report shows a placeholder for the chart and
  leaves out its earned value, and the administrator view says that its data
  could not be read. The Timeline, the project's earned value and a scenario
  copy of it stop with a message that names the chart and says to open it.
- A baseline taken from such a chart, or copied into a scenario, lacks the
  tasks that got an ID of their own, so a comparison leaves them out. A new
  baseline has them all. If the baseline was taken before the second task got
  the ID, it holds the earlier task, and the last one is compared with its
  dates, as before this change. Nothing stored tells the two cases apart.

**Tests.**

| Test | Failure detected |
| --- | --- |
| `recordid.TestNewIsPrefixedUUIDv7`, `item-id.test.ts` | A wrong version, variant, clock or encoding, against literals worked out from RFC 9562 |
| `recordid.TestNewReturnsNoIDWithoutFullEntropy` | An ID made from incomplete entropy |
| `db.TestProjectIDIsUUIDv7AndRequiresFullEntropy`, `agile.TestWorkItemIDIsUUIDv7AndRequiresFullEntropy` | A generator that is not wired in; partial persistence. They replace the two width tests above |
| `TestGeneratedIDCollisionIsRefused` in `db` and `agile` | As above, with the clock held still by `testing/synctest` |
| `item-ids.test.ts` | An editor that does not use the generator, that loses, hides or does not store a repaired item, that renames the item a baseline holds, or that takes an edit made during the repair for a stored one |
| `charts.TestLayout_RefusesARepeatedItemID` and one test each for the task map, the import, the scenario copy (saving and branching) and the Timeline | A path that accepts a repeated ID |

73 faults were seeded one at a time. One survived: giving two RACI tasks the
same assignments object. It changes nothing, because Svelte keeps separate
state for each of the two places.

**Native window (2026-12-25, macOS 27.3).** On test data that the version before
this change had written, a CPM and a Gantt chart with a repeated ID opened with
every task, named the changed one once and were stored, and items added in a
Gantt and a cause-and-effect chart got version 7 UUIDs. The baselines were
unchanged. The earlier version read and saved the same charts afterwards, in a
test that calls its App methods, not in an installed copy. This check also found
what the component tests had missed: the CPM editor asked for the baseline
comparison before the repair was stored, was refused, and showed no baseline
until the chart was opened again. It now asks again after each layout (KRN-13).
