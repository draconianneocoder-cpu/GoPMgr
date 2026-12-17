<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Incremental codebase quality audit

Started 2026-12-16 at `a9ca75b231242e4bb4eaa8e334f3b238e9e20685`, a clean
`main` checkout. Initial host is macOS 27.3 arm64, Go 1.27.5, with Wails
v3.1.0 and Svelte 5. Use local macOS and the local Ubuntu host for checks.
Keep release qualification separate and follow [project status](../STATUS.md)
and the applicable architecture decisions.

## Order of work

| Pass | Surface and risks | Evidence to collect |
| --- | --- | --- |
| 1 | Project storage, exports and recovery. Wrong-file writes, partial publication, false success and legacy compatibility. Start with headless export publication. | Trace CLI and desktop callers to the real store and filesystem. Use temporary fixtures, failure injection where needed, and compare persisted bytes and user-visible outcomes. |
| 2 | Account and project lifecycles, app bridge, imports and parsers. Stale session results, cancellation, privilege boundaries and resource exhaustion. | Review ownership and admission paths. Exercise valid, malformed and interrupted operations, plus explicit concurrency schedules. Apply the existing resource-resilience contracts to heavy paths. |
| 3 | Scheduling, reporting, money and analytics. Incorrect values, redundant work, growth with input size and UI stalls. | Check independently calculated fixtures, exact output parity, scaling benchmarks and profiles on representative input. Revisit the open KRN-05 evidence alongside the approved resource constraints. |
| 4 | Wails and Svelte workflows. Lost drafts, stale responses, failures with unclear recovery, focus and keyboard access. | Trace open, edit, save, close and resume with deterministic pending operations, frontend runtime smoke and rendered native states on the supported platforms. Record which webviews and assistive technologies were exercised. |
| 5 | Dead code and unnecessary complexity across production, test and tooling entry points. | Use analyzer output and repository search as leads. Confirm callers across build tags, Wails bindings, reflection, migrations, scripts, workflows and supported legacy data before deletion. Prove preservation of side effects, ordering and error contracts before simplifying. |
| 6 | Flaky tests and build checks. Clocks, ordering, globals, temporary resources and shared host state. | Reproduce with recorded shuffle seeds, repeats, race checks, timezone or environment variations as relevant. Distinguish scheduling dependence from runtime budget and infrastructure failures. Use deterministic synchronization or clocks where the cause warrants it. |

For each pass:

1. Inventory the actual entry points, platform variants, existing tests and prior findings. Review the current diff against the relevant baseline and protect unrelated work.
2. Record each candidate by invariant, consequence, location, evidence, confidence and disposition. Treat suspicious patterns, unreachable-looking code and benchmark guesses as leads until checked. Inspect generated and vendored paths through their sources of truth.
3. Select one or two packages or one workflow. Capture a focused baseline and independently challenge the proposed change. Confirm the failure on the baseline with disposable data and the strongest practical boundary.
4. Make the smallest coherent repair. Require a defect-sensitive regression for a newly exposed critical contract where practical. Apply measured evidence to performance claims and caller evidence to deletions. Preserve audited values, compatibility, licenses and public contracts.
5. Review correctness, security, reliability, performance, readability and local conventions. Run focused and repository checks, then record exact commands, source revision, platform, outcome and remaining evidence. Use an isolated local commit for each completed repair. Mark each investigated candidate fixed, disproved, or blocked with a concrete reason.

## Workflow research

Scope is GoPMgr desktop users managing project schedules and records, including
CLI operators, from 2026-09-17 to 2026-12-16. GitHub issue search returned no
matches. Public GitHub discussions and indexed searches covering Reddit,
Hacker News, Stack Overflow, X and YouTube supplied no corroborated user
reports for the workflows above. Frequency and severity across users are
unknown. No support or customer research record was available in the sources
consulted. [GitHub issues](https://github.com/draconianneocoder-cpu/GoPMgr/issues)
and [GitHub discussions](https://github.com/draconianneocoder-cpu/GoPMgr/discussions).

The [maintainer change review](../review/alpha3-change-review.md) and
[reliability record](../testing/reliability-2026-11-28.md) supply engineering
evidence for export collisions, save ordering and project close. Prioritize
preventing loss during export first, trace save and recovery across the real
bridge in the UI pass, and use direct observation to establish onboarding or
help friction before prescribing changes.

## Pass 1 checkpoint

| ID | Requirement | Failure and impact | Existing evidence and gap | Priority |
| --- | --- | --- | --- | --- |
| QA-01 | Headless schedule export preserves an occupied destination and reports failure. | Direct write truncates a prior artifact and reports success. | Existing headless tests cover new-file output, formats and storage aliases. Add a collision assertion through the headless dispatcher. | High |
| QA-02 | Headless audit CSV preserves an occupied destination and publishes only after a complete CSV is available. | Truncating open destroys a prior artifact. A row error can also leave an incomplete CSV at the final path. | Existing DB tests cover order, empty output, formatting, formula neutralization and permissions. Test preservation and a deterministic row conversion failure. | High |
| QA-03 | Staging and publication use the same filesystem traversal. | A valid Unix destination can be rejected because the staging parent is cleaned prematurely. | The existing publisher tests cover ordinary paths. Add a filesystem fixture with a symlink followed by a parent component. | Medium |

Both paths use the existing project-storage check and the shared export
publisher. The headless paths publish to the validated destination, preserving
legacy read-only behavior, CSV format and encryption.

### Repairs and regression evidence

- **QA-01 and QA-02**. Both headless flags now refuse an occupied path with
  exit status 1. The existing artifact keeps its original bytes. CLI help
  describes a new destination. Audit CSV streams into a private temporary file
  and checks row iteration and CSV flush errors before publication. Full-suite
  verification identified the existing contract for links to free destinations.
  The headless paths now publish to the validated, resolved path, so those links
  still work and occupied link targets report a collision. Ambiguous Windows
  dangling targets relative to a drive or volume root return an error. The
  resolver does not pin parent directories against concurrent renames.
- **QA-03**. The shared publisher previously cleaned the parent path before
  creating its temporary file, while publication used filesystem traversal.
  This could fail for a valid Unix path containing a symlink followed by
  `..`. The publisher now creates the temporary file using the parent spelling
  supplied for publication.

Three regression tests cover four baseline failures. The headless dispatcher
returned 0 and replaced both files. The audit writer left an output entry
after a scan failure. The publisher tried to stage in the wrong directory.
The same tests pass after the repair. The focused green command also exercises
existing headless, legacy, private-file and destination tests.

```sh
go test -count=1 ./internal/desktop ./internal/db ./internal/exportfs -run 'Test(RunHeadlessExportsPreserveExistingDestination|ExportAuditCSVDoesNotPublishOnScanFailure|WriteNewPrivateUsesResolvedDestinationParent)$'
go test -count=1 ./internal/desktop ./internal/db ./internal/exportfs ./internal/cli -run 'Test(RunHeadless|.*ReadOnly.*|.*Legacy.*|HeadlessExportsCannotOverwriteProjectFiles|ExportAuditCSV|WriteNewPrivate|CopyToNewFile|.*Export.*Destination|ParseFlags)'
```

Shared publication retains the existing exclusive-create fallback for file
systems without hard links. A reader on that fallback can see an in-progress
copy. A temporary-file unlink failure after successful publication can still
report a cleanup error with the artifact present. Changing that reporting
requires a way for callers to distinguish a published artifact from cleanup
status. The regressions ran on local macOS. Ubuntu, Windows, installed packages,
removable-volume behavior and power-loss durability remain unverified here.

Additional verification on the corrected source:

- `go vet ./internal/cli ./internal/db ./internal/desktop ./internal/exportfs`
  passed.
- `go test -race -count=1 ./internal/desktop ./internal/db ./internal/exportfs
  -run 'Test(RunHeadlessExportsPreserveExistingDestination|HeadlessExportsCannotOverwriteProjectFiles|ExportAuditCSVDoesNotPublishOnScanFailure|WriteNewPrivateUsesResolvedDestinationParent|CopyToNewFileNeverReplacesAnEntry)$'`
  passed. This exercised the listed paths and their fixtures.
- A Go overlay omitting only the deferred cursor close made the scan-failure
  test report one checked-out connection after export, where it expected zero.
  The tracked source was untouched.
- `GOOS=windows GOARCH=amd64 go test -c ./internal/exportfs -o <temporary-exe>`
  compiled the publisher and tests for Windows. Native traversal remains
  unverified there.
- `make docs-ledger-history` passed. The first `make verify` stopped at
  the frontend notices check because local `fflate` was 0.8.3 while the
  lockfile and notices both recorded 0.8.4. `npm --prefix frontend ci` restored
  the locked dependency tree. The next run inherited
  `GOPMGR_BINDINGS_PRODUCTION=1` from binding generation and failed the
  development build fixture. The fixture passes with that variable unset.
- Production Wails binding check and generation passed with
  `GOPMGR_BINDINGS_PRODUCTION=1 bash scripts/wails-v3-qualification.sh check`
  and the corresponding `generate` command. The frontend build
  (`npm --prefix frontend run build`), SSR render (`make frontend-smoke`)
  and `make license-check` passed.
- Final `env -u GOPMGR_BINDINGS_PRODUCTION make verify` passed after the
  resolver correction. Independent plan, implementation and final reviews
  covered the export contracts, cursor lifetime and platform path handling.
