<!--
SPDX-FileCopyrightText: 2026 GoPMgr audit prepared for maintainer review.
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# GoPMgr Audit & Pre-Plugin Readiness

> **Filing note.** A text transcription of the PDF review given to the
> maintainer on 2026-12-04 (`GoPMgr_Audit__Pre-Plugin_Readiness_Dec_4_2026.pdf`,
> SHA-256 `aa4124ab941804294144e4a6aee1daeb8b75e8fbe22e39721f296726273ed9a6`).
> Wording and tables are unchanged; links point where the original did. It
> is an external assessment, not an accepted decision. Each claim was checked
> against the repository in the
> [response plan](pre-plugin-audit-response-plan-2026-12-05.md),
> which records several as wrong or out of date.

Live audit of [draconianneocoder-cpu/GoPMgr](https://github.com/draconianneocoder-cpu/GoPMgr)
at commit 0f958f9 (PR #299, December 4, 2026), separating improvements not yet
tracked in the repository backlog from the exact gates remaining before plugin
infrastructure begins.

## Executive Verdict

You have already closed key mid-November gaps: frontend-build-budget is now
included in make verify, the Linux Wails build is blocking in CI, ADR-013 P0–P6
is complete, and recent KRN-03, KRN-04, and MSPDI PRs are laying real
memory-capacity groundwork.

Before starting plugin infrastructure, separate two milestones:

- **G1 (worker supervisor & IPC, slices G1-1 to G1-9)** in
  [adr-010-g1-implementation-plan.md](../design/adr-010-g1-implementation-plan.md)
  is conditionally approved under P04 (D1–D8) but gated by P0 stability items,
  MR-0/MR-1 host admission, and OWN-11 dependency checks.
- **The full extension platform (ADR-015 / EXT EX0–EX6)** in
  [ADR-015-secure-extension-platform.md](../design/ADR-015-secure-extension-platform.md)
  remains blocked behind ARC-04, DEC-FORMAT, DEC-AUDIT, ADR-011 engine
  hardening, and new owner authorization.

### Four-Stage Gate Sequence

1. **Stabilize Host (Active now):** Escrow rotation (ADR-004 decision 3), editor
   data-loss fix, package lifecycles, and MR-0/MR-1 host admission plus
   interactive reserve.
2. **Build G1 / P04 (Conditionally authorized):** OWN-11 dependency checks,
   ordered G1-1 to G1-9 PRs, close S0-F1/F2 mutual auth, Windows/macOS CI, and
   MR-2 process-tree isolation.
3. **Resolve Architectural Gates (Unresolved):** ARC-04, DEC-FORMAT, DEC-AUDIT,
   ADR-011 engine hardening, and MR-3 durable journal.
4. **Extension Platform (Not authorized):** ADR-014 (RILD), ADR-015 (EXT
   EX0–EX6), MPXJ import, and project DB writes.

## 1. Improvements Not Already Being Addressed

Your backlog already tracks code signing, notarization, signed update-channel
keys, PAdES certificates, GTK 4 / macOS 26 qualification, accessibility, and
shared Svelte components. The nine gaps below are not currently tracked or
enforced in CI, Makefile, or ROADMAP.md.

| Unaddressed Gap | Current State on main | Why It Matters Now | Concrete Action |
| --- | --- | --- | --- |
| ADR-013 checks are opt-in only | Makefile defines shellcheck, shfmt-check, workflow-lint (actionlint), and workflow-security (zizmor), none of which run in make verify or .github/workflows/ci.yml. | PRs can still regress shell scripts or workflows without failing CI. | Add a fast CI job running all four on PRs touching scripts/ or .github/. |
| Gitleaks has no Make target or CI job | .gitleaks.toml sits at repo root with zero references in Makefile or ci.yml. | Update-channel keys, signing material, or test DEKs can land on main. | Add a secret-scan Make target and a blocking ci.yml job with fetch-depth: 0. |
| Zero Windows & thin macOS PR CI | verify and build run on ubuntu-26.04 only; macos-26 runs assurance (REUSE + coverage ledger) only, not Go tests. | G1 requires Windows named-pipe MaxNumberOfInstances=1 and mutual auth (P04-D3). | Add a windows-latest Go test job and run go test on macos-26. |
| security job still fails open | security (make memory-scan) in ci.yml uses continue-on-error: true; only 4 checks are required on main branch protection. | Memory-scan regressions and assurance failures can merge green. | Promote memory-scan to blocking once clean and require assurance in branch protection. |
| No npm audit & narrow Dependabot | Neither Makefile nor ci.yml runs npm audit (PR #295 patched cross-spawn manually); .github/dependabot.yml skips website/ and third_party/. | Frontend and vendored go-sqlcipher / Hugo module CVEs slip past automated PR checks. | Add npm audit --audit-level=high to CI and add gomod entries for /website and /third_party/go-sqlcipher. |
| .golangci.yml under-enforces AGENTS.md | .golangci.yml enables only v2 defaults (errcheck, staticcheck, unused) + rowserrcheck, with a blanket errcheck exclusion on _test.go. | Error wrapping, crypto randomness, JSON tags, and resource close checks in AGENTS.md rely on manual review. | Enable errorlint, gosec, tagliatelle, forbidigo (banning math/rand in crypto/auth), sqlclosecheck, bodyclose, and nolintlint; narrow _test.go exclusions. |
| No Wails binding drift gate | make verify checks code-map-current, docs-ledger-check, and coverage-ledger-current, but not Wails binding freshness. | Stale generated TypeScript bindings can drift from Go methods as G1 and UI surfaces expand. | Regenerate Wails bindings in CI and assert clean git diff --exit-code. |
| No SLSA build provenance | .github/workflows/release.yml emits SHA256SUMS and SBOMs, but omits GitHub OIDC provenance attestations. | Unlike Apple/Windows signing certs, SLSA provenance is free and immediately verifiable with gh attestation verify. | Add id-token: write and actions/attest-build-provenance on draft release artifacts. |
| Missing CODEOWNERS & PR template | No .github/PULL_REQUEST_TEMPLATE.md or CODEOWNERS exists; GitHub Issues has 0 open / 0 closed across 1,474 commits. | Security-critical paths lack automatic review guards as G1 work ramps up. | Add CODEOWNERS (protecting internal/crypto/, internal/interop/, third_party/, .github/workflows/) and a PR template mirroring AGENTS.md pre-PR checks. |

## 2. Structural Critique of Current Governance

Across 1,474 commits and 295 merged PRs, GoPMgr demonstrates strong
architectural discipline: retiring DuckDB and zen-go cleanly, keeping SQLCipher
with trusted_schema off and defensive mode, gating public claims with
coverage-ledger-drift and no-unverified-claims-tests, and proving transport
feasibility in spikes/adr010-g0-transport before writing production plugin
code.

Key areas where friction is building:

- **Governance overhead vs. automation:** Keeping 25+ ledger, status, and
  roadmap files in sync with zero GitHub Issues creates real coordination
  drag. Moving more AGENTS.md invariants into .golangci.yml, Wails binding
  checks, and CI-run ADR-013 checks reduces bookkeeping while raising
  assurance.
- **UI debt ahead of plugin surfaces:** Per
  [docs/beta-release-backlog.md](../beta-release-backlog.md), 68 of 77 Svelte
  screens still need migration to the shared component library (Button, Card,
  Input, Textarea, Select), and Tabs.svelte has a keyboard-coverage gap.
  Building MEM-11 job/plugin UIs before finishing that consolidation will
  multiply UI rework.
- **Deferred Windows validation collides with G1:** Keeping Windows as an
  unsupported preview worked while core code stayed Linux-first, but P04-D3 and
  P04-D5 bake Windows named-pipe admission and mutual auth directly into G1's
  core security contract.

## 3. What Is Left to Do Before Beginning Plugin Infrastructure

Because GoPMgr separates the G1 supervisor foundation (ADR-010 P04,
conditionally approved) from the secure extension platform (ADR-015 / EXT
EX0–EX6, proposed), the remaining work breaks into two ordered layers.

| Remaining Item | Gate Layer | Status | What Must Happen to Clear It |
| --- | --- | --- | --- |
| Escrow rotation (ADR-004 decision 3) | Pre-Tag / Pre-G1 | Open P0 | Ship before cutting the next release tag (v1.1.0-alpha.3) per owner decision (2026-10-05). |
| Editor data-loss & package lifecycle P0s | Pre-Tag / Pre-G1 | In progress | Finish stateful editor save/discard/cancel sweeps and real-target install/upgrade/removal evidence on Ubuntu 26.04 and macOS 26 (requires macOS 26 host). |
| Resource-Resilience MR-0 & MR-1 | Pre-G1 Host | In progress | Complete [docs/design/resource-resilience.md](../design/resource-resilience.md) MEM-01–05, MEM-07 (host), and MEM-10–12: capacity model, aggregate subsystem budgets, atomic pre-load admission, bounded queue, interactive save/quit reserve, and session/project binding. |
| OWN-11 dependency approval & audit | G1 Entry Gate | Conditional | Complete security, license, reproducible-build, and patched x/net and x/text checks for google.golang.org/protobuf and google.golang.org/grpc (plus Java build deps for G1-2), recorded in docs/DEPENDENCIES.md. |
| G1 transport design & test-env readiness | G1 Entry Gate | Blocked on env | Confirm adr-010-g1-transport-design.md locks S0-F1/F2 mutual auth (TPT-018), Windows MaxNumberOfInstances=1, and replay tests (TPT-023/024); provision Windows 10/11 x64 + macOS 13 arm64 test runners and OWN-10 hardware profiles (P04-D6). |
| Execute ordered G1 slices & MR-2 | G1 Foundation | Not started | Implement ordered small PRs G1-1 through G1-9 (worker contract, registry, supervisor, reap timing S0-F3) paired with MR-2 process-tree isolation (MEM-06, MEM-08). |
| Resolve ARC-04, DEC-FORMAT, DEC-AUDIT | Pre-EXT / MR-3 | Unresolved | Decide durable queue/journal/receipt schemas; these currently block ADR-013 P7–P9, MR-3, RILD-2b/3/5, and extension project-write authority. |
| Complete ADR-011 engine hardening | Pre-EXT | In progress | Clear remaining [docs/ROADMAP.md](../ROADMAP.md) ADR-011 analytical-engine hardening gates required before connected domain expansion and provider integrations. |
| Authorize ADR-014, ADR-015 & MPXJ | Pre-EXT | Proposed | Record explicit owner authorization before implementing ADR-014 (RILD), [ADR-015](../design/ADR-015-secure-extension-platform.md) (EXT EX0–EX6 / 31 EXT IDs), MPXJ import, or project DB migrations. |

Scope note: Lines 198–597 of docs/beta-release-backlog.md (lower-priority P2
items) were not read in full during this inspection; all P0/P1 release blockers
and G1/EXT prerequisites above are verified directly from
[docs/STATUS.md](../STATUS.md), [docs/ROADMAP.md](../ROADMAP.md),
[adr-010-g1-implementation-plan.md](../design/adr-010-g1-implementation-plan.md),
and [resource-resilience.md](../design/resource-resilience.md)
