<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Response plan for the 2026-12-04 pre-plugin readiness audit

**Date:** 2026-12-05.
**Audit:** [pre-plugin-readiness-audit-2026-12-04.md](pre-plugin-readiness-audit-2026-12-04.md),
a transcription of the PDF given to the maintainer (SHA-256
`aa4124ab941804294144e4a6aee1daeb8b75e8fbe22e39721f296726273ed9a6`). It
inspected `main` at `0f958f9` by reading; it built and ran nothing.
**Checked against:** `main` at `ff778d1` (PR 300), by reading the files named
below and the check runs on that commit.
**This plan** records which claims hold, the corrected path to plugin
infrastructure, and an order of work. It authorizes nothing by itself. The
four decisions it requested were made on 2026-12-05
([record](owner-decisions-2026-12-05.md)), each choosing the recommended
option; no implementation has started. Current status lives in
[STATUS.md](../STATUS.md).

## 1. Summary

The audit's central point is right and useful: the G1 worker foundation and
the extension platform are separate milestones with separate gates, and
several assurance checks exist only as opt-in commands. Of its nine "untracked
gaps", five hold, three hold with corrections and one is wrong. The opt-in
point is already proven: `main` fails two of the four opt-in checks today.

Its readiness table is less reliable. It reports escrow rotation as an open P0
(built on 2026-10-07), a Tabs keyboard gap (closed on 2026-08-25), a missing
binding drift gate (CI has one), and macOS 13 test runners (the minimum is
macOS 26). Most of these errors come from the repository's own stale text, which
this plan also corrects. The audit also skipped the lower-priority half of the
backlog, as its own scope note says.

## 2. Claims checked

Verdicts: **Holds**; **Partly**: true, with a correction; **Wrong**; **Stale**:
true of an older document, not of the code; **Unverified**: not checkable from
this session.

### 2.1 "Improvements not already being addressed"

| # | Claim | Verdict | What the repository shows |
| --- | --- | --- | --- |
| G-1 | ADR-013 checks are opt-in only | Holds, and confirmed | `shellcheck`, `shfmt-check`, `workflow-lint` and `workflow-security` are absent from `make verify` and `ci.yml`; ADR-013 makes adoption wait for maintainer acceptance (P9). Run on `ff778d1`, the workflow checks pass, but `make shellcheck` reports three SC2016 findings (literal `$` in single-quoted grep patterns, added 2026-11-19 in `7ea9a90`) and `make shfmt-check` reports one unformatted script (`release-update-ldflags_test.sh`, `0969bea`). Both P2 and P3 had recorded zero. The audit's risk has already happened. |
| G-2 | Gitleaks has no Make target or CI job | Partly | No target or job runs it. `.gitleaks.toml` is not unreferenced: `tools/config-check` validates it. `gitleaks/gitleaks-action` is not a GitHub-owned action, so the 2026-11-30 Actions allow-list rules it out; a pinned binary through mise fits. Whether GitHub secret scanning and push protection are on could not be read from this session. |
| G-3 | No Windows and thin macOS PR CI | Holds | Go tests run only on `ubuntu-26.04`. The `macos-26` job runs REUSE and the coverage ledger only. *Corrected 2026-12-15: the coverage-ledger check runs `go test -cover . ./internal/... ./tools/...`, so the non-GUI Go suite already runs on `macos-26` ([decisions](owner-decisions-2026-12-15.md)). No Windows CI remains true.* |
| G-4 | Security job fails open | Holds | `security` has `continue-on-error: true`. It passed on `ff778d1`, so it can be made blocking now. Branch-protection settings are not readable from this session, so "4 required checks" is unverified. |
| G-5 | No npm audit; narrow Dependabot | Partly | No Make or CI step runs `npm audit`; audits are run by hand ([DEPENDENCIES.md](../DEPENDENCIES.md)). Dependabot omits `/website`, whose `go.mod` pins Hextra, so adding it is cheap. Adding `/third_party/go-sqlcipher` would track nothing useful: its `go.mod` lists only test modules, and the C engine is outside Dependabot. `make engine-advisories` covers SQLite and SQLCipher, but not the vendored LibTomCrypt 1.18.2 (see N-1). |
| G-6 | `.golangci.yml` under-enforces AGENTS.md | Holds | Defaults plus `rowserrcheck`. gosec was run once and adjudicated ([gosec-adjudication.md](../engineering/gosec-adjudication.md)) but is not enforced. |
| G-7 | No Wails binding drift gate | **Wrong** | The Verify job runs `scripts/wails-v3-qualification.sh check`, which regenerates the bindings and fails on any `diff`, and checks the generated surface against `code-map/app-api.json`. |
| G-8 | No SLSA build provenance | Holds | `release.yml` makes checksums and SBOMs (signed when a key is published) but no attestation. `actions/attest-build-provenance` is GitHub-owned, so the allow-list permits it. This is ADR-013's P7 (final-artifact identity and provenance). |
| G-9 | No CODEOWNERS or PR template | Partly | Neither exists. CODEOWNERS adds no protection with one maintainer: GitHub does not let an author approve their own pull request, so requiring code-owner review would block every merge. A PR template that mirrors the AGENTS.md pre-PR checks is useful. Issues are enabled with none open; STATUS.md is the decided register (DEC-ROADMAP, 2026-11-11). |

### 2.2 Governance critique

| Point | Verdict | Note |
| --- | --- | --- |
| Moving AGENTS.md rules into tools reduces bookkeeping | Holds | Matches the plan below. The ledgers are deliberate (DEC-ROADMAP), and automation should check them, not replace them. |
| 68 of 77 screens still need the shared components | Stale figure, real debt | The 68-of-77 count is from August. Today 78 of 110 `.svelte` files contain a raw `<button>`. Not every one is wrong (some are icon or list controls), so the true remaining count needs an audit. |
| Tabs.svelte has a keyboard gap | **Wrong** | Closed on 2026-08-25 in both browser and native windows ([backlog](../beta-release-backlog.md), M1). |
| Windows deferral collides with G1 | Holds, understated | It is a direct contradiction: P04-D5 keeps Windows 10 x64 as a G1 target, DEC-WINDOWS (2026-11-14) made Windows an unsupported preview, and G1-4 builds the Windows named-pipe transport. |

### 2.3 "What is left before plugin infrastructure"

| Item | Audit says | Actual status |
| --- | --- | --- |
| Escrow rotation (ADR-004 decision 3) | Open P0 | **Wrong.** Built 2026-10-07 (ADR-005 part 3a), with parts 3b and 3c by 2026-10-09 ([release plan](../next-alpha-release-plan.md)). What remains is testing each database and crypto error return in `escrow_enroll.go`, `escrow_rotation.go` and `escrow_new_key.go`. The backlog's release row still says "remains open below", which misled the audit; corrected in this change. |
| Editor data loss, package lifecycle | In progress | Holds. Data-loss guard is darwin/arm64-scoped; install/upgrade/removal not started; the macOS 26 host is unavailable. |
| MR-0 and MR-1 | In progress | **Not started.** STATUS: admission and bounded queues are not implemented; the Monte Carlo MR-1 pilot is proposed. |
| OWN-11 dependencies | Conditional, to complete | **Partly stale.** Approved with conditions (P04-D2) on 2026-10-26; G1-1 is done (`internal/interop/deps_pin.go`, [DEPENDENCIES.md](../DEPENDENCIES.md)). The Java build dependencies for G1-2 are still unreviewed. |
| G1 transport and test environments | Blocked on environment | Holds, but "macOS 13 arm64" repeats a stale row in the [G1 plan](../design/adr-010-g1-implementation-plan.md); the minimum is macOS 26 since 2026-11. |
| G1-2 to G1-9 with MR-2 | Not started | Holds. DEC-INTEROP authorizes G1 only, inactive behind a flag. |
| ARC-04, DEC-FORMAT, DEC-AUDIT | Unresolved | Holds. DEC-FORMAT waits on the Amendment 2 walkthrough; DEC-AUDIT is implemented with it. "These block ADR-013 P7–P9" is wrong: P7–P9 are build-assurance steps with no storage dependency. |
| ADR-011 hardening | In progress | Holds. |
| Authorize ADR-014, ADR-015, MPXJ | Proposed | Holds. G2 and G3 (MPXJ import) were also deferred on 2026-11-30 until levelling-delay import is checked against a Microsoft Project file; on 2026-12-08 that check was met with published references instead ([decision](levelling-delay-owner-decisions-2026-12-08.md)). |

One structural correction: the audit makes MR-0 and MR-1 gates on G1. The
[resource contract](../design/resource-resilience.md) runs them in parallel:
"MR-1 can proceed under its own bounded authorization without waiting for G1;
MR-2 depends on G1, not the reverse."

## 3. Gaps the audit did not raise

| # | Gap | Evidence |
| --- | --- | --- |
| N-1 | The vendored LibTomCrypt (1.18.2-develop) supplies SQLCipher's AES, SHA, HMAC and PBKDF2 but is not in the release-gate advisory scan, which covers SQLite and SQLCipher only. | `third_party/go-sqlcipher/tomcrypt.h`; `tools/engine-advisories/reviewed.json` |
| N-2 | The G1 plan's platform table still lists macOS 13 arm64 as "GoPMgr's stated minimum" and Windows 10 x64 as retained. Both conflict with later decisions. | [G1 plan](../design/adr-010-g1-implementation-plan.md) §7 |
| N-3 | Hosted `macos-26` runners already run in CI, but the Go test suite does not run on them. That is the cheapest partial relief for the missing macOS 26 host: non-GUI tests, not native qualification. *Corrected 2026-12-15: the suite does run there, in the Assurance job's coverage pass; the owner accepted that as D2 ([decisions](owner-decisions-2026-12-15.md)).* | `ci.yml` assurance job |
| N-4 | CodeQL runs on every commit (Go, JavaScript, Python, Java, Actions). The audit did not count it, and it overlaps part of G-6. | Check runs on `ff778d1` |

## 4. Order of work

Each step is one small pull request with its own verification. Steps in Stage A
change only documentation or add checks that pass today. Every other step needs
the owner decision named.

### Stage A: reconcile records (no decision needed)

| Step | Work | Done when |
| --- | --- | --- |
| A1 | File the audit and this plan; add the path to plugin infrastructure to [ROADMAP.md](../ROADMAP.md) and the website roadmap. | This change. |
| A2 | Correct the backlog's escrow sentence, and mark the G1 plan's platform table as dated in STATUS.md. | This change. |
| A3 | Add LibTomCrypt to `make engine-advisories` with a disposition for each listed CVE, limited to the files actually compiled (N-1). | `make engine-advisories` passes with the new component and fails for an unreviewed CVE. |
| A4 | Add a PR template mirroring the AGENTS.md pre-PR checks (coverage-ledger commands, docs ledger, `git diff --check`, no owner name). | Template present; `scripts/check-pr-text.sh` still passes on it. |
| A5 | Test each error return in the three escrow files. | One table-driven test per file, each case failing if its error is swallowed. Done 2026-12-07 for every database error return and the two crypto returns stored data reaches, and 2026-12-08 for the other reachable crypto, entropy (through the replacement `recovery_test.go` already uses) and `rows.Scan` returns; the unreached rest is listed in the [coverage ledger](../TEST_COVERAGE_LEDGER.md). |
| A6 | Restore the ADR-013 baselines: record the three SC2016 findings as statement-scoped literal exceptions under the [ShellCheck adjudication](../engineering/adr-013-shellcheck.md) rules, and format the one script as its own reviewed change. | `make shellcheck` and `make shfmt-check` report zero again. Needed before B2. |

### Stage B: make existing checks blocking (DEC-CI-GATES, decided 2026-12-05)

The checks below already exist and pass. Making them block changes what a pull
request must pass, so it is the maintainer's call.

| Step | Work | Note |
| --- | --- | --- |
| B1 | Remove `continue-on-error` from the `security` job. | Passed on `ff778d1`. |
| B2 | One CI job running `make tools-bootstrap tools-install` and the four ADR-013 checks. | After A6. The workflow checks pass today; the shell checks fail on `main` (G-1), which is the case for running them. |
| B3 | `make secret-scan`: gitleaks, pinned and hash-checked through mise, over full history, in `make verify`'s CI job. | No third-party action (allow-list). |
| B4 | `make frontend-audit` (`npm audit --omit=dev --audit-level=high`) in CI. | Dev-only findings stay a manual review, as now. |
| B5 | Add `/website` to Dependabot. | PRs will fail the website source-pin check until reviewed, as intended. |
| B6 | Mark the Assurance, Security and Vulnerability jobs as required in branch protection. | A repository setting; the maintainer changes it. |

### Stage C: stronger Go lint (DEC-LINT-SET, decided 2026-12-05)

Enable one linter per PR. Run it, fix or adjudicate each finding in writing,
and suppress nothing broadly. Proposed order: `errorlint`, `bodyclose`,
`sqlclosecheck`, `nolintlint`, `forbidigo` (no `math/rand` under
`internal/crypto`, `internal/auth`, `internal/users`), then `gosec` from its
existing adjudication. `tagliatelle` applies only to Wails-bound structs in
`internal/desktop`; repo-wide it would flag external formats GoPMgr does not
own, such as the NVD fields read by `tools/engine-advisories`. Narrow the `_test.go` errcheck exclusion last.

**`errorlint`, done 2026-12-07.** It reported 69 findings; none was a live
defect, because every compared error reached its check unwrapped.

- 43 of the 47 comparisons with `==` or `!=` now use `errors.Is`. That includes all 20 in production.
- 2 type assertions in tests now use `errors.As`.
- 9 errors formatted with `%v` are now wrapped with `%w`:
  - the key-unwrap cause behind `ErrPasswordWrapCorrupt` (3);
  - the NVD cause behind `errNoVerdict` (4);
  - the account-folder message;
  - one test helper.
- 15 findings keep a `//nolint:errorlint` directive, and each directive gives its reason:
  - 11 in production keep a secondary failure out of the error chain. These are a failed close, remove, rollback, swap or audit record reported next to the wrapped error. Wrapping such a failure would let a caller match it instead: `App.AdminPurgeUser`, for example, matches account errors in an ordered switch.
  - 4 in tests assert that the error is the same value.
- Multiple `%w` verbs stay allowed.

**`bodyclose`, done 2026-12-07.** It reported one finding: a test left a
response body open, and only when its network guard failed, which also fails
the test. The test now closes it. The production HTTP callers already close
their bodies: the update check and download, the RFC 3161 timestamp client and
the NVD tool. Removing the close from two of them makes the check fail.

**`sqlclosecheck`, done 2026-12-07.** It reported 39 findings across 23 files
(24 in 12 production files, 15 in 11 test files), all `Close should use defer`
and none an unclosed resource. None of the production sites was a live leak:
every one already closed on every non-panicking return path, mostly explicitly
before a later query, write, commit or loop iteration. All 39 now close via
`defer` with zero `//nolint:sqlclosecheck` directives: production callers use
scoped closures (or a file-local helper in `internal/db/schema_allowlist.go`)
that join `Close` errors into the returned error (also hardening
`internal/users/dek.go` and `internal/users/recovery.go`, which previously
discarded `rows.Close()` errors), and test callers now close via `defer` too
(including 9 sites where `t.Fatal`/`t.Fatalf` previously skipped `rows.Close()`).
Removing `rows.Close()` in `internal/db/cost_control.go` and `stmt.Close()` in
`internal/db/timestamps.go` makes `make lint-go` fail.

### Stage D: platforms ahead of G1 (DEC-CI-PLATFORMS, decided 2026-12-05)

1. Windows 10 is no longer a G1 target (decided 2026-12-05); the G1 plan's
   blocked-items table now shows macOS 26 as the minimum.
2. Run `go test` for non-GUI packages on hosted `macos-26` (N-3). *Met 2026-12-15 by the existing Assurance job ([decisions](owner-decisions-2026-12-15.md)).*
3. Add a `windows-latest` job before G1-4: compile everything, then test the
   packages G1 touches. This is G1-8's "every reachable platform" requirement,
   brought forward so the named-pipe work is not written blind.

### Stage E: release provenance (DEC-PROVENANCE, decided 2026-12-05; ADR-013 P7)

Attest the final release artifacts with `actions/attest-build-provenance`
after the last signing or packaging step, and verify with
`gh attestation verify` in the release checklist. It does not replace code
signing or notarization.

### Stage F: the corrected path to plugin infrastructure

| Layer | Contents | Status | Clears when |
| --- | --- | --- | --- |
| 1. Stable host | Editor data-loss guard on all platforms; install/upgrade/removal evidence; alpha.3 gates | In progress | [Release plan](../next-alpha-release-plan.md) gates pass |
| 1a. Host protection (parallel, not a G1 gate) | MR-0 inventory and budgets (DEC-HARDWARE measurement); MR-1 Monte Carlo pilot | Not started | Per [resource contract](../design/resource-resilience.md) |
| 2. G1 foundation | G1-2 to G1-9 in order, after Stage D; Java build dependencies reviewed under OWN-11 | G1-1 done; rest not started | G1 gate tests pass on every supported platform |
| 2a. Worker isolation | MR-2 on the G1 supervisor | Not started | MEM-06 and MEM-08 evidence |
| 3. Storage gates | DEC-FORMAT walkthrough and ratification; DEC-AUDIT; ARC-02 to ARC-04; MR-3 | Waiting on the owner | Ratified Amendment 2 and approved slices |
| 4. Interop and extensions | G2/G3 MPXJ (after the Microsoft Project levelling check); ADR-014; ADR-015 EX0–EX6 | Not authorized | Separate owner decisions |

Layer 2 does not wait for layer 3. Extensions that write project data wait for
layer 3.

### Not taken up

- **CODEOWNERS.** No effect with a single maintainer (G-9). Revisit with a
  second reviewer.
- **Dependabot for `third_party/go-sqlcipher`.** Tracks nothing that ships
  (G-5); N-1 covers the real gap.
- **Shared-component migration as a G1 gate.** Real UI debt, but the G1 slices
  add no screens. Gate it on the first job or plugin UI (MEM-11) instead, after
  an accurate count.

## 5. Decisions

Decided 2026-12-05 ([record](owner-decisions-2026-12-05.md)). Implementation
has not started.

| Decision | Question | Decided |
| --- | --- | --- |
| DEC-CI-GATES | Make B1–B6 blocking? | All, staged: A6 first, then one PR per check. |
| DEC-LINT-SET | Adopt Stage C linters one at a time? | The full set, in the order given. |
| DEC-CI-PLATFORMS | Keep Windows 10 as a G1 target? Add hosted macOS and Windows test jobs? | Windows 10 dropped from G1's targets; both jobs added. |
| DEC-PROVENANCE | Attest release artifacts (ADR-013 P7 pilot)? | Yes, from alpha.3. |
