<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# GoPMgr Roadmap

This roadmap describes intended product direction, not a release promise.
Current release-readiness work is tracked in
[beta-release-backlog.md](beta-release-backlog.md). The next limited alpha is
planned in [next-alpha-release-plan.md](next-alpha-release-plan.md). Decisions
that change architecture belong in [design/](design/). What is implemented,
open or unverified today is in [STATUS.md](STATUS.md).

## Current focus

GoPMgr already provides local project storage, scheduling, earned-value
analysis, charts, documents, export, SQLCipher support, and PDF signing. The
near-term priority is making those workflows dependable for wider testing.

1. Qualify the Wails v3 and GTK 4 runtime, merged on 2026-11-09, for release:
   native save/recovery, data and binding contracts on the macOS 27 and
   Ubuntu 26.04 minimums, and Windows installer checks (see below).
2. Prevent data loss in stateful editors and verify save, discard, and cancel
   behavior in native application workflows.
3. Complete real-target installation and upgrade evidence for every advertised
   package format.
4. Establish trustworthy distribution: code signing, notarization where
   applicable, and release-certificate PAdES evidence. The Ed25519 signed
   update-manifest mechanism itself (`internal/update`, `tools/update-manifest`)
   is already built and tested end-to-end; what remains is standing up a live
   channel — generating and provisioning the signing keypair as CI secrets so
   `ManifestURL`/`UpdateChannelPublicKey` are actually populated in release
   builds, which today ship with the update channel disabled by design.
5. Improve keyboard and assistive-technology coverage before broad release.

Alongside these, the [2026-12-04 audit response](review/pre-plugin-audit-response-plan-2026-12-05.md)
makes existing assurance checks block pull requests: the memory scan, the
ADR-013 shell and workflow checks, a secret scan and a production npm audit.
The owner approved this on 2026-12-05 ([decisions](review/owner-decisions-2026-12-05.md)),
with stricter Go linters, hosted macOS and Windows test jobs and release
provenance from alpha.3. The shell baselines are restored. The memory-scan
job fails when the scan fails, and it is not yet a required branch-protection
check. The verify job, which is already required, runs a pinned gitleaks scan
of the full history and fails when that scan fails. It also runs
`make frontend-audit` (`npm audit --omit=dev --audit-level=high`) and fails
when a production advisory is high or critical. Dependabot for the website
is not started.

Resource resilience is part of dependable save/recovery work, not a late optional
optimization. Apply the [required resource contract](design/resource-resilience.md)
and [acceptance matrix](testing/resource-resilience-assurance.md) before each affected
memory-intensive slice is called complete. It establishes planning obligations,
not implemented memory protection or approval of numeric budgets.

### Next prerelease: `v1.1.0-alpha.3` (owner decisions, 2026-11-11)

The next prerelease is `v1.1.0-alpha.3`, explicitly unsigned, with the in-app
update channel off. It is not ready to tag.

| Item | Status |
| --- | --- |
| Package versions come from version tags only, not `archive/…` tags | Done (merged 2026-11-11) |
| `system.db` reader-level gate, so a build refuses data marked by a newer one | Done (2026-11-11) |
| Release notes: going back to `v1.1.0-alpha.2` is unsupported and untested | Done: the sentence is required in [platform-notice.md](release-notes/platform-notice.md), and `make release-scope` fails if it is removed |
| Confirm the candidate ships with the update channel unconfigured | Partial: the release workflow's choice to embed the update manifest URL and public key is tested. An empty key leaves both unset. `linux/amd64` leaves both unset even when a key is present. On 2026-12-07 the repository had no Actions variables, so `GOPMGR_UPDATE_PUBLIC_KEY` is empty and both stay unset. No release binary has been built or inspected |
| Review of the changes since `v1.1.0-alpha.2` | Partial: [pre-candidate review](review/alpha3-change-review.md) of `main` at `d9209395` (730 commits without merges then; 997 at `8ee6b66f`), covering migrations, restore, the unsaved-change guard, the update channel and signing order. It found a data-loss defect in the Dashboard's Close project (DASH-01, fixed) and a missing migration recovery action, now in the platform notice. Most of the frontend, scheduling and account logic is not yet reviewed |
| macOS `.dmg`/`.pkg` install, upgrade and removal on the candidate (Linux `.deb`/`.rpm` may be attached only as unverified engineering builds, decided 2026-12-14) | Not started; the macOS 27 qualification host is available |
| Windows installer | Local NSIS template compilation passed on macOS 27.2.1 arm64 with `makensis` 3.13 on 2026-12-11, at source `0ca17b3e` (`make windows-installer-scaffold`). Windows-native build, install, upgrade, and removal remain unverified. |
| Target matrix, residual-risk acceptance, release operator | Target matrix decided 2026-12-14: macOS 27 arm64 `.dmg` and `.pkg` only. Silent editor data loss and the alpha.2 upgrade path block the tag ([decisions](review/owner-decisions-2026-12-15.md)). Other residual-risk dispositions, the SEC-04 private findings and the release operator are open |

See the [release plan](next-alpha-release-plan.md) for the gates.

## Wails v3 and GTK 4 migration (2026-11-03)

The maintainer approved [Wails v3.1.0 and GTK 4 migration](design/wails-v3-migration-design.md)
with no v2/GTK 3 fallback. The isolated shell's core close/save/recovery and
resource-lifecycle gate passed on available macOS and Ubuntu hosts; see the
[evidence and limits](testing/wails-v3-migration-evidence.md).
The migration was merged into `main` on 2026-11-09. It uses Wails v3.1.0, generated bindings that kept
all 209 App methods unchanged (one unused method was removed on 2026-11-09),
and the typed frontend runtime adapter. Local
production bridge/dialog tests pass on macOS and Ubuntu. Local package builds
and macOS/Linux bundled GUI checks pass; Linux packaged GUI under additional outer
containment, installed-package lifecycle and final release checks remain open.
Final integration review uses the owner-authorized self-review fallback after
delegated reviewers reached their usage limit. macOS 27 and Ubuntu 26.04 remain
support targets; their execution checks are mandatory before release, as
approved by the maintainer. On 2026-11-09 the maintainer raised the Linux
minimum from Ubuntu 24.04 to 26.04
([decision](review/LINUX-MINIMUM-UBUNTU-26.04-OWNER-DECISION.md)). On 2026-12-08 the
maintainer raised the macOS minimum from 26 to 27, because no macOS 26 machine
is available to qualify on
([decision](review/macos-27-minimum-owner-decision-2026-12-08.md)). No full v3 release readiness is claimed.

## Engineering build assurance (ADR-013, 2026-11-04)

The owner approved Make-centered build assurance and bounded mise provisioning.
The [repository ADR](design/ADR-013-engineering-build-assurance.md) reconciles the
[submitted v0.3 plan](design/adr-013/v0.3-as-submitted/approved-phased-plan.md)
with Wails 3.1.0 and the local-CI policy. The
[P0 baseline](engineering/adr-013-baseline.md) is complete for the recorded
macOS/Ubuntu hosts: exact-source clean/dirty checkout controls, cold/warm command
measurements and independent evidence review passed. The failed spaced-TMPDIR
fixture attempt and advisory scanner findings remain explicit follow-ups.
P1 opt-in auxiliary provisioning is implemented with pinned mise, a genuine
platform lock, isolated installs and Make-only recovery. See the
[P1 setup and qualification record](engineering/adr-013-provisioning.md), including
the safe-mode URL limitation and its enforced wrapper mitigation. Maintainer
acceptance precedes mandatory lint adoption. P2's
[ShellCheck inventory and adjudication](engineering/adr-013-shellcheck.md) covered
90 tracked scripts with zero findings and approved, statement-scoped literal
exceptions. P3's [shfmt style and read-only check](engineering/adr-013-shfmt.md)
is implemented; 48 scripts were normalized separately, with all 90 then clean
(97 tracked scripts, all clean, on `main` at `8ee6b66f` on 2026-12-23, CI run 51230719784).
P4's [local actionlint inventory and adjudication](engineering/adr-013-actionlint.md)
is implemented for all tracked workflows (five since `restart-mac-check.yml` was
added on 2026-12-29). Eight stale-label findings are resolved
by an exact verified label entry; the owner-approved retired G0 macOS 14 row is
removed. P5's [local zizmor policy and mitigations](engineering/adr-013-zizmor.md) are
implemented: all tracked workflows, five on 2026-12-29, have zero reported
regular-persona findings.
P6's separately approved [checkout guard](engineering/adr-013-checkout-guard-plan.md)
closes the explicit-true detection gap through the existing configuration gate.
P6-B's [licensing check repair](engineering/adr-013-license-check.md) separates
read-only validation from explicit Finder cleanup. P6-D
[mandatory release licensing](engineering/adr-013-release-license-plan.md) requires
successful validation at every entry point and removes implicit cleanup.
P6-C [freezes govulncheck installation](engineering/adr-013-govulncheck.md) at a
verified stable release (v1.9.0, then v1.10.0 since 2026-12-07) and tests text-mode failure propagation. Other
P6 repairs and P7–P9 remain. The separately owner-approved
[x/crypto dependency repair](engineering/xcrypto-advisory-plan.md) removes the
module-only OpenPGP advisory while preserving existing crypto implementations.
[Decompression dependency repair](engineering/decompression-advisory-repair.md)
addresses the subsequently reported called Brotli/compress advisories through
two bounded upstream pin changes. Scanner environment, helper failure handling
remain separate follow-up work.
[Gosec adjudication](engineering/gosec-adjudication.md) traces all fourteen
baseline findings and repairs restore publication/scratch races with the
owner-approved native no-replace contract. Extraction rechecks SHA-256 before
publication. The [escrow length repair](engineering/escrow-field-length.md)
checks the existing uint32 context-prefix limit and preserves frozen v1
ciphertexts without a format migration. The GnuPG output-symlink mechanism is
repaired with the owner-approved
[private staging helper](engineering/gnupg-private-staging-plan.md). Both export
handlers validate output and finish staging cleanup before sidecar publication.
The [scanner-integrity repair](engineering/memory-scan-integrity-plan.md)
propagates required check failures, scopes the checked-in reader and applies
the native environment guard; its grep-based stages fail on operational
errors (2026-11-09). Optional scanner policy remains unchanged; standalone
coverage alignment remains separate.
No finding is suppressed.
[PDF/A validator qualification](engineering/verapdf-provenance.md) now checks
the selected pinned engine (1.30.2, then 1.30.4 since 2026-12-07) before sample generation, preserves external tools
and propagates validator execution errors. P6-E [native compiler characterization](engineering/adr-013-compiler-policy.md)
confirms a macOS test/app deployment-setting mismatch. Make
[test/race/coverage alignment](engineering/adr-013-native-make-environment.md)
is implemented for five canonical Make paths.
[Standalone release/validator alignment](engineering/adr-013-release-native-environment.md)
extends the guard to release race execution, encrypted-database tests and
PDF/A/PAdES generators. Direct analysis helpers and standalone coverage remain
outside these slices. The owner adopted the
[macOS 27 minimum](engineering/macos26-support-policy.md) for current
builds and package metadata, and test builds target it too since 2026-12-22;
compiler selection is unchanged. On 2026-12-05 the
verify job gained a pinned gitleaks scan of full history; a finding fails that
job. The shell checks stayed opt-in until the same day, and before that they
were behind: three
ShellCheck findings and one unformatted script, across 91 scripts, all added
on 2026-11-19. Those baselines are restored. The three SC2016 findings are
statement-scoped literal exceptions, and `scripts/release-update-ldflags_test.sh`
is formatted. `make shellcheck` and `make shfmt-check` report zero again. CI
runs those checks with `workflow-lint` and `workflow-security` in the
`shell-workflow` job, and the job fails when a check fails. Requiring that
job on `main` has not started. Branch protection remains a repository
setting ([audit response](review/pre-plugin-audit-response-plan-2026-12-05.md)).

## DuckDB retirement (2026-11-02)

DuckDB is retired. On 2026-11-02 the maintainer directed its immediate
replacement (macOS first, Linux second, Windows not a priority) and chose a
Go-native engine for both analytics operations; see the
[owner decision](review/ADR-012-DUCKDB-RETIREMENT-OWNER-DECISION.md).

- `PortfolioRollup` sums exact minor units in Go with checked 128-bit
  accumulation and refuses a total that does not fit.
- `ImportTabular` reads CSV, TSV, TXT, JSON and NDJSON with the Go standard
  library, and Parquet with Apache Arrow for Go. It keeps the 10,000-row cap
  and now reports a larger file as truncated instead of omitting rows silently.
- Every difference from DuckDB's output is recorded with its reason in the
  [parity record](testing/duckdb-retirement-parity.md), against goldens
  captured from DuckDB before removal.
- The DuckDB module, build tag, native libraries, notices, TPC-exclusion
  checks and packaging steps are gone. `scripts/verify-module-notices.sh`
  now fails any binary that links a DuckDB module.

For the DF0 branch, the maintainer chose on 2026-11-02 to push it, open its
PR and merge it when checks pass, instead of holding all replacement work for
one final PR as the 2026-11-01 instruction said.

**DataFusion concluded (2026-11-09).** The maintainer closed the DataFusion
spike without adoption: the Go engine covers current analytics, and the
remaining security, performance and licensing gates were large. The
[DF0-G report](testing/adr-012-df0-g-report.md) records what DF0 established
and why. The spike's code is archived at the tag
`archive/adr012-datafusion-spike`; its [evidence record](testing/adr-012-df0-evidence.md)
and raw records stay in `docs/testing/`. Reopening a columnar engine needs a
new owner decision tied to a defined PS-09 need.

Follow-ups:

1. **Linux.** On 2026-11-03 the Go engine was verified on Ubuntu 26.04 with
   the then-current GTK 3 build. Linux packaging now targets GTK 4 and
   WebKitGTK 6.0, and Ubuntu 26.04 is the Linux minimum (see the Wails v3
   section). A real import through the native file dialog has not been
   exercised on either platform.
2. **Done:** the read-only regression tests from the retired Slice B branch
   were ported to `main` in #186 and the branch was deleted.

## Strategic direction: professional scheduling

On 2026-10-26 the maintainer approved a strategic direction: GoPMgr is to
exceed ProjectLibre Desktop in scheduling correctness, project controls,
interoperability, usability, security, documentation and analysis
([decision record](review/PS-professional-scheduling-ACCEPTED-OWNER-DECISION.md)).
The [modernization plan](design/professional-scheduling-modernization-plan.md)
is the canonical plan. It keeps the accepted architecture (ADR-010, ADR-011's
reserved decisions, ADR-012's gates) and changes none of it.

Approved priority order, with status summarized from the 2026-10-26
[capability matrix](review/PS-capability-matrix.md) and later work;
[STATUS.md](STATUS.md) has the current detail:

| Work package | Priority | Status |
| --- | --- | --- |
| PS-00 Verified baseline | Immediate | Partial: Layer A baselines and provisional ceiling comparison recorded on both hosts. One warm 500-task Mac Gantt calibration recorded the first correct retained frame 248.9 ms after mouse-up, with visible Design focus afterward. Native population qualification and resource limits remain open. [Evidence](testing/ps04-own10-qualification-plan.md#reference-mac-first-view-calibration-2026-12-18) |
| PS-01 Normalized connected model (ADR-011, ADR-010 S1–S4) | Critical, foundational | Design ratified. Storage and activation need separate implementation approvals |
| PS-02 Schedule-quality audit | High, early parallel | Slice 1 authorized 2026-11-11 and implemented: rules, read-only `App.AuditSchedule`, the findings panel and the combined-report section: [specification](testing/PS-02-schedule-quality-audit-spec.md) |
| PS-03 File inspection and interoperability (ADR-010 G1–G4) | Critical | Partial |
| PS-04 Large-schedule storage, audit and Gantt | Critical | Blocked by architecture (S0 F1, F2); F3 fixed by RES-A-1 |
| PS-05 Connected scheduling workspace | High | Proposed |
| PS-06 Task and Resource Usage | High | Proposed |
| PS-07 Resource and financial planning | High, after PS-01 and PS-06 | Partial |
| PS-08 Advanced scheduling | Medium | Partial |
| PS-09 Analysis, comparison and reporting (ADR-012) | High, parallel | Partial; DataFusion not adopted (2026-11-09) |
| PS-10 Advanced local-first capabilities | Later, separate approval | Proposed |

Nothing in this table is a release promise. Schema activation, migrations,
financial authority, mandatory dependencies, scheduling-semantic changes and
release or signing policy each need separate approval. Within the scheduling
stream, the current slice is PS-02 slice 1, a read-only audit authorized on
2026-11-11. Its rules package, read-only App method, findings panel and report section
are in place. KRN-01 was fixed on 2026-11-18: all constraint types are scheduled, and an unapplied date is shown in the editor. KRN-02 was fixed in PR #213
(`22b7df1`). Further scheduling changes require separate authorization. The order
of that and the security work ahead of it
is in the [response plan](review/evaluation-2026-11-10-response-plan.md) to
the 2026-11-10 independent evaluation.

## Resource resilience and memory pressure

Owner direction integrated 2026-11-14. Application-wide RAM/pressure-based admission
and supervised heavy-work recovery are **not implemented**. Since 2026-12-28 large tasks run
one at a time, and since 2026-12-29 each is [held to a share of memory](testing/resource-resilience-assurance.md#the-memory-share-for-every-large-task-mr-1),
within the [limits that the owner set](review/heavy-work-memory-owner-decision-2026-12-28.md). Existing
input caps, the first two parts of the Monte Carlo pilot (2026-12-25 and 26) and the accepted
ADR-010 worker architecture are partial foundations.

On 2026-12-27 the owner selected a [bounded chart transfer](design/chart-save-transfer.md)
for MI-4 design review. The subsequent A3 selection adds durable restart
recovery, subject to MR-0 budget and MR-3 storage gates.
A3.1 [phase measurements](testing/resource-resilience-assurance.md#a31-phase-measurements-2026-12-28) identified audit append as the next MR-0 memory target.
Its largest part, hashing the event, [no longer copies it](testing/resource-resilience-assurance.md#audit-event-hashing-mr-0) since 2026-12-28.
The same day a save became [lighter still](testing/resource-resilience-assurance.md#a-lighter-chart-save-mr-0).
Production implementation and packaged CPM recovery checks remain open.

| Required stage | When it must happen |
| --- | --- |
| MR-0 / PS-00 / DEC-HARDWARE | Profile host, UI, database/native memory and job pipelines; assign component/global budgets, system/save headroom and independent acceptance oracles before affected implementation planning. Numeric values require evidence and owner approval. |
| MR-1 host protection | Establish estimation before load/decode, atomic admission, bounded waiting, early cancellation and critical-work reserves for existing in-process paths. First proposed remediation pilot: Monte Carlo; do not wait for G1 or Wasm. |
| MR-2 isolation | Use the existing approved G1 sequence and supervisor for heavy jobs, with process-tree limits, verified cleanup and safe bounded retries before claiming worker-OOM containment. No competing supervisor or runtime adoption. |
| MR-3 durability | Define volatile versus durable queue acceptance and draft/write guarantees. New journal/receipt/issue schemas require applicable format/audit/retention decisions; existing approved persistence improvements need not wait for new storage. |
| MR-4 / RILD, PS, ARC adoption | Apply the contract from the first affected import, analytics, report/export or large-data/UI slice. Bounded host-native reporting stays independent of Wasm; preserve source fidelity and exact results. |
| MR-5 per-delivery qualification | Execute applicable MEM-T01–12 alongside each stage and before the corresponding platform/profile/capacity claim, not only at final release. Failed or unrun mandatory evidence blocks that claim. |

Follow the [contract and slice handoff](design/resource-resilience.md). Existing
memory-intensive paths enter its MR-0 inventory too; they do not become qualified
because they predate the gate. Temporary contention queues eligible requests;
permanently oversized work is visibly blocked, not left waiting forever. No blind
replay of writes/issued artifacts or promise that unpersisted keystrokes survive
OS termination. Existing urgent security/save repairs retain their priority.

## Reporting integrity and secure extensions

The integrated [RILD-01 design](design/ADR-014-reporting-integrity-and-lifecycle.md)
expands PS-09 across the full reporting and controlled-document catalog. The
[secure extension proposal](design/ADR-015-secure-extension-platform.md) supplements
ADR-010. Both detailed ADRs remain proposed; workstream direction, implementation
authorization and qualification are separate. The integration request authorizes
documentation, not all future slices.

Follow the [shared dependency sequence](design/reporting-extension/implementation-plan.md),
[requirement register](design/reporting-extension/requirements.json),
[EXT crosswalk](design/reporting-extension/extension-requirements.json) and
[verification strategy](testing/reporting-extension-assurance.md). Retain all
120 explicit reporting IDs, eight expanded catalog families and 31 EXT identifiers.

| Path | Sequence and boundary |
| --- | --- |
| PS-09 / RILD-0–1 | Establish definitions, independent fixtures, source lineage and truthful findings; retain the KRN-01 regressions (fixed 2026-11-18) and the KRN-02 calendar-date regressions fixed in PR #213. Existing PS-02 rules, App method, findings panel and report section are implemented (findings panel 2026-11-18). |
| RILD-2a / RILD-4 | Consistent read-only snapshots and typed report IR, then core reports on qualified existing domains; no Wasm or marketplace prerequisite. |
| RILD-2b / RILD-3 / dependent RILD-5 | Immutable issue/approval/recovery and connected domain expansion require applicable format/audit/retention/financial/authority decisions and ADR-011 gates. No silent data-model or imported-fact change. |
| RILD-6–7 | Catalog, user workflows and accessibility accompany each family; per-format/platform/workload qualification precedes corresponding release claims. |
| EXT EX0–EX6 | Separate threat/contract design, existing ordered G1 foundation, separately authorized runtime/confinement feasibility, then mutation/package/SDK/product gates. A proposed gate grants no implementation authority. |

### Path to plugin infrastructure

The G1 worker foundation and the extension platform are separate milestones.
G1 is authorized (DEC-INTEROP: G1 only, inactive behind a flag); extensions are
not. The order below corrects the [2026-12-04 audit](review/pre-plugin-readiness-audit-2026-12-04.md)
as checked in its [response plan](review/pre-plugin-audit-response-plan-2026-12-05.md).

| Layer | Contents | Status |
| --- | --- | --- |
| 1. Stable host | Editor data-loss guard beyond darwin/arm64; install, upgrade and removal evidence; the alpha.3 gates | In progress |
| 1a. Host protection, in parallel | MR-0 inventory and DEC-HARDWARE measurements; MR-1 Monte Carlo pilot. Not a G1 gate | In progress. Since 2026-12-25 a simulation keeps a bounded block of samples, runs alone and can be stopped. Since 2026-12-26 it is held to a share of the computer's memory. Since 2026-12-28 large tasks take turns, and the owner's five limits are set. Since 2026-12-29 every large task is held to the memory share, and none makes a chart too large to save. Open: a transfer for larger charts, and MR-0's owners and reviewers |
| 2. G1 foundation | Hosted macOS and Windows test jobs first (DEC-CI-PLATFORMS, 2026-12-05: Windows 10 is no longer a G1 target), then G1-2 to G1-9 in order, with the Java build dependencies reviewed under OWN-11 | In progress. Both hosted test jobs passed on `main`, which opened G1-2: macOS in the Assurance job (on macOS 27 since 2026-12-22, after each merge) and the Windows preview job. G1-1 is done, and code for G1-2 to G1-8 is on `main`, not all of it complete. [STATUS](STATUS.md) lists what is still open. No worker is bundled yet |
| 2a. Worker isolation | MR-2 on the G1 supervisor | Not started |
| 3. Storage gates | DEC-FORMAT ratified. DEC-AUDIT, ARC-02 to ARC-04 and MR-3 still have separate gates | DEC-AUDIT disposable encrypted proof verified. [Later format gates](design/professional-scheduling-modernization-plan.md#11-first-format-implementation-slice) require separate approval |
| 4. Interop and extensions | MPXJ G2 and G3, ADR-014, ADR-015 EX0–EX6 | G2 inspection scope endorsed for review after G1. Implementation needs separate approval |

Layer 2 does not wait for layer 3; extensions that write project data do.

Target operating systems are Linux, FreeBSD (planned, not yet supported) and
macOS 27; Windows stays an unsupported preview. High-quality plugins,
preferably written in Go, are an intended feature; extensions remain
unauthorized until a specific safe proposal is approved
([2026-12-15 decisions](review/owner-decisions-2026-12-15.md)).

Use the qualified name **RILD evidence E0–E4** for report evidence and **EXT profile
E0–E3** for execution trust. Preserve one host authority, offline core operation,
source facts, exact financial semantics and 50k editable/100k stress objectives.
No DataFusion revival, runtime/SDK adoption, network service or support downgrade
is approved by these plans. Current release and security priorities remain ahead
of unapproved product implementation.

## Planned product work

### Authentication and account security — tiered hardware security keys

- **Tier 1: user-optional FIDO2 USB security keys.** Make an optional, offline-capable, device-bound FIDO2/passkey security-key sign-in capability available to all local users. Enabling key-first passwordless access requires a primary and a separately enrolled backup physical key, independent hardware-mediated unwrap of the user's existing SQLCipher DEK, verified user presence and verification, and preservation of password, recovery codes and administrator escrow. FIDO2 authentication-only devices may support a separately labelled password-plus-key MFA mode, not passwordless project unlock.
- **Tier 2: administrator-enforced FIPS 140-3.** An authorized administrator may turn on a higher security-key requirement. Installation-wide policy is owned by the existing super administrator (ADR-005); subordinate administrators may only apply an already approved policy to authorized standard accounts under explicit delegation. Two independently verified qualifying keys are provisioned before enforcement. Each token must match an **issued NIST CMVP FIPS 140-3** module certificate, hardware/firmware variant, initialization/approved mode, cryptographic service and actual FIDO2+DEK-unlock profile. A password remains available for approved restricted recovery, **not to bypass enforced routine login**.
- **Reliability and recoverability.** Keep the original per-user DEK, encrypted project files, password-derived wrap, recovery codes, authenticated account incarnation, audit and administrator escrow/succession. Require transactional enrollment, no-bypass policy evaluation for GUI/CLI/restore, crash-safe key rotation, independently tested backup key and accessible offline recovery/reenrollment. Disallow synced software passkeys in the initial physical-key profiles. No FIPS/AAL3 full-product claim from a hardware certificate.
- **Roadmap placement.** Define and review architecture, cryptographic profiles, policy scopes, real device/OS proof and risk assessment first (A-00–A-03). Follow with account version gates, Tier-1 enrollment/login (A-04–A-06), then mandatory FIPS policy, privileged recovery and production certification/packaging gates (A-07–A-09). Design/POCs may proceed without disrupting current beta P0 work. Security-key authentication is a trusted host capability, not an ADR-010 plugin, and does not block Jira, MPXJ, scheduling or analytics.

**Companion decisions:** proposed `ADR-TBD-TIERED-SECURITY-KEY-POLICY-v4.md` and the A-00–A-09 roadmap; accepted ADR-001, ADR-004 and ADR-005 retain their current authority. Design-in-principle approval is **not** source code implementation approval.

Approved in principle on 2026-10-28. Tests have not been run. Recorded proposal:

- [ADR-TBD-TIERED-SECURITY-KEY-POLICY-v4.md](design/ADR-TBD-TIERED-SECURITY-KEY-POLICY-v4.md)
- [POLICY-AND-ENROLLMENT-STATE-MACHINE.md](design/security-keys-v4-design.md#policy-authority-state-machine-and-recovery-reference-v4)
- [CRYPTO-AND-STORAGE-CONTRACT.md](design/security-keys-v4-design.md#cryptographic-storage-os-and-compatibility-contract-proposed)
- [ROADMAP-TIERED-SECURITY-KEYS.md](design/security-keys-v4-design.md#gopmgr-a-series-roadmap-v4--user-optional-fido2-first-administrator-enforced-fips-140-3-second)
- [TEST-TIERED-SECURITY-KEYS.md](design/security-keys-v4-design.md#tiered-fido2--fips-140-3-acceptance-and-adversarial-verification-matrix)
- [CRITICAL-REVIEW-AND-DECISION-DELTA.md](review/security-keys-v4-critical-review.md)

### Provider-neutral integrations

The provider-neutral integration framework was approved in principle on
2026-10-28. The supplemental ADR, contract, staged roadmap, and test plan
are proposed. No implementation work is authorized. The tests have not been
run. C-00 stays design review. C-01 and later packages in the linked roadmap
stay unauthorized.

Current focus and beta P0 release work stay on their current list, ahead of
any Jira connector. A larger-schedule or cloud change to the product vision
needs its own maintainer decision.

SQLCipher remains the authoritative project store. The Go calculation kernel
remains the calculation authority. ADR-011 gates remain in force. DuckDB was
retired on 2026-11-02. Accepted ADR-001, ADR-004, and
ADR-005 remain the authority for current storage, escrow, and succession.

Recorded proposal:

- [ADR-TBD-provider-neutral-integration-framework.md](design/ADR-TBD-provider-neutral-integration-framework.md)
- [CONTRACT-AND-RECOVERY-REFERENCE.md](design/CONTRACT-AND-RECOVERY-REFERENCE.md)
- [ROADMAP-provider-integrations.md](design/provider-integrations-v2-plan.md#proposed-gopmgr-roadmap-insertion--provider-neutral-integrations)
- [TEST-provider-integrations.md](design/provider-integrations-v2-plan.md#provider-integration-assurance-adversarial-validation-and-acceptance)
- [CRITICAL-REVIEW-and-DECISIONS.md](review/provider-integrations-v2-critical-review.md)

### Scheduling and controls

- Deeper cost forecasting and formal rebaselining workflows.
- Additional contract, procurement, and stakeholder controls.
- Continued validation of resource leveling and schedule-risk behavior against
  real project data.

### Usability and scale

- Accessible, keyboard-complete workflows.
- Large-project Gantt performance and rendering improvements.
- Localization ([ADR-008](design/ADR-008-localization.md), accepted). Phase 1
  is in progress: the catalog, its checks, the account screens and the
  work-item editors (Gantt, CPM, RACI and agile work items) are done. The
  work-item editor names its estimate field "Story points" in Scrum and
  Scrumban projects; schedule editors say "task" for every methodology.

### Interoperability

- Broader project-data import and export compatibility.
- Optional local collaboration only when file-locking and conflict behavior are
  explicit and testable.
- Community extensions only after a narrow, permissioned application boundary
  has proven safe in production use.

## Guardrails

- Local use must not require a cloud account or mandatory network connection.
- New dependencies need a documented maintenance, license, security, and
  packaging review.
- Project data and export compatibility take precedence over feature breadth.
- Release claims require current, reproducible evidence.

## Implemented architecture decisions

| ADR | Decision | Status |
| --- | --- | --- |
| [ADR-001](design/ADR-001-database-encryption-at-rest.md) | Per-user database encryption at rest | Implemented |
| [ADR-002](design/ADR-002-duckdb-vs-sqlcipher-evaluation.md) | DuckDB analytics and SQLCipher project storage | SQLCipher implemented; DuckDB retired 2026-11-02 |
| [ADR-003](design/ADR-003-gofpdf-to-go-pdf-fpdf-migration.md) | PDF library migration | Implemented |
| [ADR-004](design/ADR-004-administrator-access-to-user-data.md) | Administrator access to user data | Implemented (phases 1–3) |
| [ADR-005](design/ADR-005-super-administrator-and-succession.md) | Super-administrator and succession | Implemented (parts 1–3c on `main`) |
| [ADR-006](design/ADR-006-pdfa-2u-archival-format.md) | PDF/A-2u archival format | Implemented |
| [ADR-007](design/ADR-007-ibm-plex-script-coverage.md) | IBM Plex script coverage | Implemented |
| [ADR-009](design/ADR-009-yen-reporting-currency.md) | Yen reporting currency | Implemented |

## Not planned

GoPMgr will not require hosted accounts, mandatory telemetry, or online access
for core project management and export workflows. Real-time collaborative
editing remains out of scope until the project adopts a conflict model that
protects local project data.
