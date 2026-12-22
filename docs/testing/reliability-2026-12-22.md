<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Reliability repairs, 2026-12-22

Baseline: `d13e5d0d`. Scope: the whole repository. `internal/interop/supervisor`
was being changed in other work, so it was tested here but not reviewed. No file
format, dependency or toolchain change. This is bounded work, not a claim that the
repository is free of flaky behaviour.

## Findings and repairs

| ID | Severity, confidence | Failure and cause | Repair and evidence |
| --- | --- | --- | --- |
| REL-13 | High, confirmed | Two overlapping saves in one project lost one with "database is locked". A save reads before it writes. When another connection is writing, SQLite refuses to turn a reading transaction into a writing one, at once and without using its busy timeout. Auto-save starts the save of every changed editor together, so one window is enough. A signed combined report could also lose its audit entry, because that failure is only logged. | Every project transaction takes the write lock when it begins (`_txlock=immediate` in `internal/db/sqlite.go`), so a save waits up to five seconds for its turn. `SaveChart`'s retry covered one form of the refusal and could no longer run; it and its test hook are removed. |
| REL-14 | Medium, confirmed | Issuing recovery codes and resetting a password with one had the same fault in `system.db`. | Both write under the lock from the start. A reset checks the code and hashes the password first, because that takes seconds, then uses the code only if it is still unused. |
| REL-15 | Medium, confirmed | No CI, website or release job had a time limit, so a stuck one could run for GitHub's six hours. Installing the Linux packages normally takes under 30 s but took 5 to 32 minutes in 6 of the last 60 successful runs. The logs show a slow mirror: the longest waits are for the largest packages. | Limits of 60 minutes (CI), 30 (website) and 120 (release), above the slowest successful run seen. The mirror itself is outside the repository. |
| REL-16 | Low, confirmed | A tool download that stalled waited without limit, so the second host was never tried. | Four scripts give up after 30 s with no data. Against a server that accepts and never answers, the old code generator was still waiting after 40 s; the new one, with the limit set to 2 s, moved to the second host after 15 s. |
| REL-17 | Low, confirmed | Two requests that both found no default Agile board each created one. | The insert is conditional and the board is read back. |
| REL-18 | Low, confirmed | `scripts/fetch-icc.sh` wrote straight over the committed colour profile, so a download cut off part-way left 400 of its 736 bytes. | It downloads to a temporary file and replaces the profile only when complete. |

## Measurements

| Check | Before | After |
| --- | --- | --- |
| REL-13, 300 overlapping pairs for each of 6 kinds of save (`internal/db`) | 50% to 72% of pairs lost a save | 0 of 1,800 |
| REL-13, `App.SaveDocument` with `App.SaveChart` | 55 of 200 pairs failed | 0 of 200; slowest 10 ms |
| REL-17, overlapping first requests | 18 of 40 made two boards | 0 of 40 |

No failure in 1,800 independent trials puts the 95% upper bound near 0.17% for
these pairs on this machine. It is not a rate for real use.

## Regression tests

Each failed on the old code for the stated reason and passes now.

- `TestSaveWaitsForAnotherConnectionsWrite` (plain and encrypted),
  `TestSaveChartRefusesAChangeMadeDuringTheSave` and
  `TestImportedScheduleRechecksAfterAnotherConnectionWrites` (REL-13).
- `TestRecoveryChangesFollowAnotherAccountChange`: the two resets (REL-14).
  Without the "still unused" condition, the used code works a second time and
  the test fails.
  Its third case, first codes issued meanwhile, passed before too and guards
  the refusal.
- `TestEnsureDefaultBoardKeepsOneBoardAcrossRequests` (REL-17).

The tests hold a second connection's write open and then commit it, so they do
not depend on winning a race. REL-15, REL-16 and REL-18 were checked with local
servers and have no automated test.

## Alternatives not taken

- Retrying each save: every caller would need it, and it repeats work that
  waiting avoids.
- One connection for each project: reads would queue behind every write.
- Holding the lock while a reset hashes: other account changes would wait for
  seconds.

One review point changed the plan. A first version of the reset checked for an
existing key separately from the write; the existing
`TestRecoveryResetLegacyCodeNeverErasesAKeyThatAppears` failed, so the
condition is part of the write.

## Compatibility

The financial report's snapshot and the work breakdown read now wait for a
write in progress, up to five seconds, and a save waits for them. In an
encrypted project they held the lock for at most 186 ms with 50,000 cost entries
and 6 ms with 10,000 work items (worst of five runs). The report is calculated
and drawn after the lock is released. A write that takes longer than that
still ends in "database is locked". The read-only handle is unchanged. No code
path writes to a project outside a transaction it holds open; that would now
wait for itself.

## Outcomes

- Repaired and verified: REL-13, REL-14, REL-16, REL-17, REL-18.
- Implemented, not exercised: the job limits of REL-15, as no job has reached
  one. A slow package install can still use most of an hour.
- Unresolved and external: the slow package mirror, and CI-02.
- Disproven: the folder leak below.
- Left for a decision: what to do when a signed report's audit entry cannot be
  written.

## Already fixed, external or left

- The other failures in 400 CI runs that their change did not cause were the
  Windows pipe refusal, the worker session reason and Maven's HTTP 429, all
  fixed before this work, and CI-02, which is outside the repository.
- Fixed waits in the chart editor tests and in `repair_and_swap_test.go`,
  `sign_in_delay_test.go` and `backup_cert_unix_test.go` are followed by a check
  that nothing happened, or that a state already reached still holds. A slow
  machine cannot fail them, though it could hide a late event.
- A combined report's audit entry can still be lost if the write itself fails,
  for example on a full disk; the failure is only logged.
- Leftover worker and test folders in the temporary directory were suspected to
  be a leak. All dated from one evening on which test processes were killed; a
  full run of the pipe and supervisor tests left none.
- `StatsChart.test.ts` replaces `console.error` in its last test and does not
  restore it. Each test file runs on its own, so nothing else sees it.

## Verification

Baseline, `d13e5d0d` on macOS: every Go package passed in random order, once
without and once with the race detector. (The root package and `tools/code-map`
first failed to build under the race detector because the frontend bundle was
missing; both were run again with it.) The 973 frontend tests passed in random
order with three seeds.

After the repairs:

| Check | Where | Result |
| --- | --- | --- |
| Every Go package | macOS | Passed once, before the recovery-code repair |
| `make verify`, with all Go and frontend tests | macOS | Passed |
| Lint, memory, licence, secret, shell and workflow checks | macOS | Passed |
| Document and coverage ledgers | macOS | Passed |
| New and changed `db` and `agile` tests, race detector, 20 times | Ubuntu 26.04 amd64 | Passed in each of two runs |
| Recovery tests, race detector, 5 times | Ubuntu 26.04 amd64 | Passed in each of two runs |
| `db`, `agile`, `users`, `sqlitedriver`, `desktop`, `templates` and `admin`, race detector, random order | Ubuntu 26.04 amd64 | Passed in each of two runs |

Not run: the repaired code on Windows outside the hosted checks, two copies of
the application against one project, and the whole suite under the race detector
on macOS after the repairs.
