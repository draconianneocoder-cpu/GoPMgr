<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Reliability repairs, 2026-11-28

Baseline: `0ccd47b`. Scope: chart editors' save and layout requests, and test
isolation. No database, wire-format, dependency or toolchain change. This is
bounded remediation, not a claim that the repository is flakiness-free.

The 2026-11-24 sweep (see the beta backlog) found no flaky failure under race,
shuffle, repeated runs and extreme time zones. This pass looked at a class it
did not cover: async responses that arrive out of order.

## Confirmed mechanisms and repairs

| ID | Impact | Mechanism | Repair and evidence |
| --- | --- | --- | --- |
| REL-03 | High: typed text lost | The layered editors (CPM, PERT, Network) replace their document with the one a layout returns. A layout requested before an edit and answered after it put the old text back on screen; auto-save then saw a change and could write the old document over the new one. | Layout requests are numbered and only the newest applies; a response for a document that changed since its save is dropped and the newer document laid out. `_layered_editor_shell.test.ts` holds a layout, types a label, releases it: the label reverted to "New activity" before the fix and is kept, then saved, after. |
| REL-04 | Medium: stale chart, possible lost write | Ten editors (the eight stats editors through their shell, and activity, cause-and-effect, fishbone, Gantt, RACI, SWOT, stakeholder, workflow, risk and generic matrix editors) saved and laid out on each edit with nothing ordering overlapping requests. A layout answered out of order drew data the user had already changed (reproduced). Two `SaveChart` calls could be in flight at once; the backend has no version check, so whichever lands last is stored, which can be the older document (strongly evidenced from the code, not reproduced end to end). | `createChartWriter` (`chart-document.ts`) runs an editor's writes one at a time in the order asked and numbers layout requests. Its `refresh` owns the whole step (save, layout, newest-request check, error gate): a queued refresh reads the document when its turn comes, so one with nothing new skips its write, and a superseded one skips its layout call. Each editor only applies the result. `_stats_editor_shell.test.ts`: the older answer drew "Older" over "Newest" before the fix; a manual save waits for the write in flight and saves the newest document. |
| REL-05 | Medium: order-dependent tests | `FishboneEditor.test.ts` turned on fake timers in its first test and never restored real ones. Later tests' `waitFor` polling never fired under fake timers; they passed only because their condition already held on the first synchronous check, and all six timed out after the REL-04 change added one microtask. | `afterEach` restores real timers. Every other test file that uses fake timers already restores them in `afterEach` or a `finally`. |
| REL-06 | Medium: a deleted chart could come back | `db.SaveChart` given the ID of a chart that no longer exists created it again. `App.SaveChart` checks the chart exists first, so the app reported "chart not found", but a delete between that check and the store's transaction, or a caller of the store alone, re-created the deleted chart. Found 2026-12-01 while building the REL-04 prompt. | The store refuses a save that names a stored version for a missing chart (`ChartChangedError`, stored version 0); creates carry no version and are unchanged. `TestSaveChartDoesNotRecreateADeletedChart` fails on the old code; `TestDeletedChartIsReportedAsNotFound` pins the app's "chart not found" path. |
| REL-07 | Medium: an edit lost, and a false conflict prompt | The CPM and Gantt editors reload the chart after levelling, which replaces any edit made while levelling ran. If that edit's save lands after levelling stored its result, it is refused and the reload-or-overwrite prompt opens, saying another window changed the chart. Found 2026-12-01 with a version-checked levelling stub in `ChartConflictDialog.test.ts`. | Levelling and the read of its result are one write in the editor's queue (`runLevelling` in `_layered_editor_shell.svelte`; `levelSplit` in `GanttEditor.svelte`), so a save asked for meanwhile runs after it, reads the levelled chart and stores nothing new. The editing controls are disabled and the canvas and inspector inert while levelling runs; an edit that still gets in is reported ("Changes made while levelling ran were not kept."). Gantt stores its edits before levelling, as CPM did, and records the levelled version with its writer, so a refresh answered late cannot base a save on an older one; its note that an edit was not kept is held apart from the status line that each save clears. Clearing a levelled start no longer reloads the chart. If the levelled chart cannot be read back, the editor says so and stays frozen, and its controls, Save and Ctrl+S send nothing; auto-save's own write is not gated, so a change made while frozen by another path, such as a toast's Undo, could still be sent. Before the fix, the CPM test sent an auto-save to the backend while levelling ran, and in the Gantt test the save queued behind levelling was sent from the old version and refused, opening the prompt. |
| REL-08 | Low: CI failure unrelated to the change | The website check compared all of `hugo mod graph`'s stdout with the one expected module edge (`website/tools/site.py`). In CI run 46701878456 Hugo printed "hugo: downloading modules …" on stdout first, so the check failed. Why Hugo printed it on that run was not reproduced locally. | `module_edges` drops Hugo's own `hugo:` status lines before the comparison; an extra module edge is still rejected. `ModuleGraphTests` in `test_site.py` fail without the filter. |
| REL-09 | Medium: edits silently undone | Every chart editor's delete (17 sites in 12 editors) offered an Undo toast that restored a snapshot of the whole chart taken at the delete. Anything changed while the toast showed (4.5 s, longer while hovered) was reverted with it: a rename, a cell, another row, or a CPM or Gantt levelling run, whose levelled starts were lost. A code comment accepted this as a trade-off. Undo also restored a task whose freed ID (`task-N`, `R-N`) a newer item had taken, overwriting it. | Owner decision 2026-12-01: Undo puts back only the deleted item. `undo-restore.ts` merges what each delete removed into the chart as it is now: the item at its old place, links only where both ends still exist, references only where still unset, matrix cells lined up by row or column name. Undo refuses with a message when an ID is in use again or the parent is gone, and runs once per toast. A test per site deletes, makes a later edit, presses Undo and checks both survive; each failed against the snapshot Undo. After an Undo that follows levelling, the restored task makes the backend report levelling stale (its digest covers added tasks and links, `TestLevellingInputsDigestTracksSchedulingInputsOnly`). Not fixed: Undo pressed after its editor has closed does nothing and says nothing, because the closed editor's save is dropped as stale; the delete stands. Amended 2027-01-01 (REL-113): the offer is taken back when its editor closes. Statistics charts, which had no Undo, have one too (REL-116). |
| REL-10 | Medium: delete did nothing | The risk matrix's Remove item called `structuredClone` on the Svelte state proxy holding the chart, which throws `DataCloneError`, so it stopped before removing the item. Seen under the tests' V8 engine (the same engine as WebView2); WKWebView and WebKitGTK were not run. | `$state.snapshot` of the one item replaces it (REL-09 change). The risk matrix's REL-09 test needs Remove item to work. |
| REL-11 | Low: CI failure unrelated to the change | `TestToMSPDIDeterministicOrder` compared eleven `ToMSPDI` exports. Without an anchored start, `ToMSPDI` dates every task from `time.Now()` to the second, so the exports differed whenever the calls crossed a second boundary. It failed in CI run 46808381577 (PR 288, whose change does not touch the exporter) on a loaded runner, and passed 1,000 local runs. | `ToMSPDI` now calls `toMSPDIAt` with the current time, and the test compares exports at one fixed time. It also checks that an export a second later differs, so the reason for the fixed time stays visible. 300 consecutive local runs pass. |
| REL-12 | Low: a security gate failed on main | PR 291 (merged 2026-12-02) added a Windows memory query in `internal/sysmem/sysmem_windows.go:36` that passed `unsafe.Pointer(&m)` to `GlobalMemoryStatusEx`. The memory-safety gate forbids `unsafe.Pointer` (`make memory-scan`: "unsafe.Pointer use is forbidden"), so main failed the Security scan from that merge until this fix. It was not caught because `make memory-scan` is not part of `make verify` and its CI job does not block a merge. | Owner decision 2026-12-02: drop the Windows query rather than allow an exception. `sysmem.Supported` is false on Windows; Settings disables Measure there and says why, and `MeasureImportCapacity` refuses plainly. `make memory-scan` passes. |

The WBS editor already ordered its writes and coalesced edits (its own tests),
and the layered shell's writes already pass through the auto-save coordinator,
which waits for a save in flight; REL-03 there was about applying responses.

## Review

A four-angle review (reuse, simplification, efficiency, altitude) of the first
version found the save-and-layout step copied into eleven editors with
drifting details (when the document was read, whether errors were gated) and
the layered shell keeping its own request counter. Both now go through
`createChartWriter`. Not taken: replacing the queue with the auto-save
coordinator (the editors' timed saves already call the queued `save`), and a
backend version check on `SaveChart`, the root fix for lost writes, which
needs a schema and conflict handling and is recorded under Remaining.

## Checked and left

- The Go `time.Sleep` calls in `internal/desktop/clipboard_guard_test.go` run
  inside `testing/synctest` bubbles, so they advance fake time.
- `CPMEditor.test.ts` waits 400 ms of real time to show that no save follows
  the 300 ms debounce. Timers fire in due order and the mocked save chain is
  microtasks only, so the assertion is deterministic; fake timers would be
  cleaner.
- `go test -race -shuffle=on -count=2 . ./internal/...` stopped
  `internal/desktop` and `internal/users` at the default 10-minute package
  timeout. The goroutine dumps show the running tests 1–2 s in, with no
  blocked worker: the race-instrumented password hashing in two passes on a
  4-CPU container exceeds the budget. See the timing below. All other
  packages passed (44 `ok`), with no data race reported.

## Reproduction and verification

```sh
npm --prefix frontend test -- src/lib/components/charts/_stats_editor_shell.test.ts src/lib/components/charts/_layered_editor_shell.test.ts src/lib/components/charts/FishboneEditor.test.ts
for seed in 11 2026 90210 4242 777; do
  npm --prefix frontend test -- src/lib/components/charts src/lib/components/project src/lib/components/sigma --sequence.shuffle --sequence.seed=$seed
done
go test -race -shuffle=on -count=2 . ./internal/...
```

Results in this session (Linux container, 4 CPUs):

- Each new test failed with its fault seeded (write queue removed, request
  check removed from the stats shell, request and document checks removed
  from the layered shell) and passed restored.
- Full vitest: 842/842. Five shuffled seeds over the chart, project and Sigma
  suites: 371/371 each.
- Race timing: one race pass (`go test -race -shuffle=on -count=1 -timeout 40m`)
  passed both packages with no race reported: `internal/desktop` in 704.1 s,
  `internal/users` in 565.1 s (11 min 47 s wall). The two-pass timeouts above
  were budget, not a hang.

Zero failures in these runs is evidence, not proof: the shuffled runs share
one machine and are not independent trials.

## SIG-01: repeated Six Sigma row IDs

The planned audit of document and Sigma save paths for out-of-order responses
found a deterministic defect first. The Control Plan, Solutions, SIPOC and
VoC services gave a new row the ID `<prefix>-<project>-<index>`. After a saved
row above was deleted, a new row took the surviving row's ID (reproduced for
all four lists by `internal/sigma/service/ids_test.go`); the SIPOC and VoC
screens key their lists by ID. `assignRowIDs` keeps a row's ID unless an
earlier row has it and gives the others the lowest free number, on save and
on read, so lists already stored with a repeated ID read back unique and are
repaired on the next save. Nothing refers to these IDs (checked: domain
types, tollgate, status, report export), so renumbering a repeat changes no
meaning. An adversarial review before and after the change found no defect
in the fix; its points (repair on read, first row keeps the ID, wider tests,
a STATUS entry, one assertion that could not fail) were applied.

Still open from the planned audit: the out-of-order question itself. The
four Sigma tools save on an explicit button and do not apply the response to
the screen, so REL-03's mechanism does not apply to them; document editors
were not re-audited in this pass.

## Amendment, 2026-11-30: out-of-order saves, audit closed

Every editor that registers with the auto-save coordinator was checked for
the REL-03 risk, text typed while a save is in flight being replaced by the
save's response:

| Editor | Protection | Evidence |
| --- | --- | --- |
| Chart editors (layered and stats shells and ten others) | `createChartWriter` (REL-03, REL-04) | Above |
| WBS | Ordered, coalesced writes | Its own tests |
| `CharterEditor`, the only document editor (every kind) | One save at a time; `rebaseEditableChanges` keeps edits made during a save, which stay unsaved | `CharterEditor.test.ts`: "preserves … while saving", "does not overlap a guarded save…" |
| `ProjectSettings` | Inputs stay editable; `rebaseEditableChanges` keeps edits made during a save | "stays dirty … if the user edits again while a slow save is in flight", "retains newer edits … when an in-flight write fails" |
| `WorkItemEditor` | Inputs stay editable; `rebaseEditableChanges` | "keeps a late edit open and dirty after guarded save rebases a newly-created item"; added: "keeps a title typed while a save is in flight and saves it next" (manual save of an existing item) |
| `StakeholderManager` | Inputs are disabled while a save is in flight; `rebaseEditableChanges` behind it | "ignores a close request made while a save is still in flight" checks every control is disabled |
| `SprintList` | Inputs are disabled while a save is in flight; `rebaseEditableChanges` behind it | "preserves programmatic edits made during a save…"; added: "locks the draft while a save is in flight" |
| `ScenarioChartEditor` | Inputs are disabled while a save is in flight; no rebase | Was untested; added: "locks the inputs while a save is in flight" |
| Six Sigma tools | Explicit save button; the response is not applied to the screen | Above |
| `Dashboard` | Does not register | — |

No defect was found. The gaps were in evidence. `ScenarioChartEditor`
replaces its fields with the stored chart and marks itself clean after a save,
so only its input lock prevents a silent loss, and nothing tested the lock;
`SprintList`'s lock and `WorkItemEditor`'s manual-save path were untested
too. Each new test fails when its protection is removed.

The backend half of REL-04, two `SaveChart` calls landing out of order, was
decided on 2026-11-30 (a version column) and is fixed: charts carry a
`version`, and a save based on an older version than the one stored is refused
with `db.ErrChartChanged` and writes nothing. The check is in the write itself
(`WHERE charts.version = ?`), and a save that another connection overtook
between its read and its write is retried and then refused, not reported as a
locked database. (Since 2026-12-22 a save waits for another
connection's write instead, so the retry is gone: REL-13 in the
[2026-12-22 report](reliability-2026-12-22.md).) The chart writer bases a queued save on the version its
previous save stored, so an editor's own saves never refuse each other.

The editor half is fixed too (2026-12-01). A refused save opens one prompt,
"This chart was changed elsewhere", with two choices: **Reload** drops the
edits in this window and opens the stored chart again; **Overwrite** reads
the version stored now and saves this window's content over it. Until the
user chooses, that chart's saves stop at the frontend, so auto-save no longer
retries into the same refusal, and the edits made meanwhile are kept for
Overwrite. If another save lands during Overwrite, the prompt stays and says
so. A save of a chart deleted elsewhere (`db.ErrNoChart`'s exact text) opens
the prompt's deleted form, with only a way back to the dashboard; a layout
failure with no save involved stays the editor's own message. The
unsaved-changes prompt (also used when the window closes) takes precedence,
and leaving the editor, by a change of view or by Reload, drops the prompt
along with any write the editor still had queued (`frontend/src/lib/chart-conflict.svelte.ts`,
`ChartConflictDialog.svelte`, `ChartConflictRoute.svelte`; tests in
`chart-conflict.test.ts` and `ChartConflictDialog.test.ts`).

REL-06, in the table above, was found while building the prompt.

REL-07, in the table above, was the one limit left: an edit made while the CPM
or Gantt editor's levelling ran. It is fixed. The freeze relies on the
browser enforcing `inert`; the tests check that the editor sets it, and that
an edit which gets past it is neither saved over the levelling nor lost
without a note.

## Faster desktop tests (owner choice, 2026-11-28)

To keep the race gate inside its deadline on smaller hosts, the owner chose
faster password-hashing tests over a longer timeout. `internal/desktop`
follows the 2026-11-09 `internal/users` precedent: no test-only Argon2 cost
override and no production change. Tests that replace a package hook call
`requireSerial` (`serial_test.go`), whose `t.Setenv` panics in a parallel
test; the other 371 of 409 top-level tests call `t.Parallel()`. The 38
serial tests took 19 s of the old 122 s of test time.

| Run (4-CPU Linux container) | Before | After |
| --- | --- | --- |
| `go test -count=1 ./internal/desktop/` | 150 s | 99 s |
| `go test -race -shuffle=on -count=1 ./internal/desktop/` | 704 s | 511 s, no race reported |

Argon2 is limited by memory bandwidth, so parallel tests gain less than the
core count suggests.

Running in parallel exposed one test-isolation risk: two bug-report tests
capture a diagnostic and expect to find it in `debug`'s process-wide ring
buffer of five reports, which parallel tests could fill in between. They stay
serial. The same change cost the bug report's "none captured" branch its
incidental coverage (desktop heading 76.7% to 76.6% on CI's macOS runner).

The race run now fits the gate's ten-minute package deadline on this host,
with about 89 s to spare. The margin is thin; the next step, if a slower host
needs more, is the second half of the precedent: build the shared signed-in
setups once in `TestMain` and copy them per test.

## Amendment, 2026-11-30: recovery-code templates

The next step named above was measured before it was built. Under the race
detector, signing in to a copied account cost as much as creating one
(341 ms against 344 ms on an arm64 Mac), so templating plain accounts would
save nothing. Issuing recovery codes cost 2.7 s, because each code is hashed
with the full Argon2id cost. `internal/desktop`'s `TestMain` now builds a
store with alice and working codes once per test binary, and the tests that
only need codes as setup sign in to a copy (`account_template_test.go`,
with the same safeguards as `internal/users`). Six long tests also run their
independent subtests in parallel, and the one remaining serial test with no
reason to be serial joined the parallel group.

| `go test -race -shuffle=on -count=1 ./internal/desktop/`, 4-CPU x86-64 Linux host | Package time |
| --- | --- |
| Before (two runs) | 176.3 s, 175.3 s |
| After (two runs) | 157.7 s, 158.6 s, no race reported |

This host is faster than the container that measured 511 s, so these are
not comparable with that figure. On x86-64 Argon2 uses SSE assembly, which
the race detector does not slow; it was still 47% of the run's CPU. A normal
run on a 10-CPU Mac went from 33.6 s to 29.5 s.

## Remaining

- **Release race gate on small hosts.** `make race`,
  `scripts/check-release.sh` and the release-gate scope check run
  `go test -race -p=1 -count=1` with Go's default ten-minute package deadline,
  and the scope check pins that recipe. On this 4-CPU container
  `internal/desktop` needed 704 s under race, so the gate would have failed on
  time alone; the 10-CPU macOS host recorded in
  [account race assurance](account-race-assurance.md) finished the account
  package in 475 s. The deadline and the Argon2 parameters were left alone.
  Resolved the same day by the owner's choice of faster tests (above): 511 s,
  with a thin margin.

- Other forms that save while the user keeps typing (documents, Sigma views)
  were not audited for out-of-order responses in this pass.
- REL-04's database-ordering half depended on Wails running concurrent calls
  in parallel; the version check added on 2026-12-01 closes it at the source.
