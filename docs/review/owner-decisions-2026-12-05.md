<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-05: assurance, platforms and provenance

**Status:** decided by the maintainer on 2026-12-05.
**How:** in a working session, the maintainer chose one option for each
decision from a list of options with their trade-offs. The chosen option is
recorded below; the options not chosen are not.
**Repository state when decided:** `main` at `29c4e28` (PR 302).
**Context:** the four decisions requested by the
[response plan](pre-plugin-audit-response-plan-2026-12-05.md) to the
[2026-12-04 pre-plugin readiness audit](pre-plugin-readiness-audit-2026-12-04.md).

Each decision authorizes only what it says. The maintainer asked for the
decisions to be recorded only: **no implementation has started**, and each
step below is a separate small pull request when work begins.

## Decisions

| Decision | Chosen option | What it authorizes |
| --- | --- | --- |
| DEC-CI-GATES | **All checks, staged** | First restore the shell baselines (plan step A6: three ShellCheck findings and one unformatted script). Then one pull request per check, in this order: remove `continue-on-error` from the memory scan; a CI job for `shellcheck`, `shfmt-check`, `workflow-lint` and `workflow-security`; a `make secret-scan` target running a pinned, hash-checked gitleaks binary over full history; a `make frontend-audit` target (`npm audit --omit=dev --audit-level=high`); Dependabot for `/website`. This completes ADR-013 P9 acceptance for those four tools. The maintainer changes branch protection; the work ends with the exact list of checks to mark as required. |
| DEC-LINT-SET | **Full set** | One linter per pull request, each run, with every finding fixed or adjudicated in writing and no broad suppression: `errorlint`, `bodyclose`, `sqlclosecheck`, `nolintlint`, `forbidigo` (no `math/rand` under `internal/crypto`, `internal/auth`, `internal/users`), `gosec` from its [existing adjudication](../engineering/gosec-adjudication.md), and `tagliatelle` limited to Wails-bound structs in `internal/desktop`. Then narrow the `_test.go` errcheck exclusion. |
| DEC-CI-PLATFORMS | **Drop Windows 10; add CI** | Windows 10 x64 leaves G1's target platforms while Windows is an unsupported preview (DEC-WINDOWS, 2026-11-14). This supersedes P04-D5. Add Go tests of non-GUI packages on hosted `macos-26`, and a `windows-latest` job that compiles everything and tests G1's packages, before the G1-4 named-pipe slice. The G1 plan's minimum is macOS 26, not macOS 13. |
| DEC-PROVENANCE | **Yes, from alpha.3** | Attest the final release packages with GitHub's `actions/attest-build-provenance` after the last signing or packaging step, and add `gh attestation verify` to the release checklist. This is ADR-013 P7's pilot. It does not replace code signing or notarization, and it needs no key. |

## Also decided

- The merged branch `fix/app-settings-pending-write` is deleted. GitHub
  removed it when PR 302 merged.

## What this does not authorize

- No change to branch protection by an agent; the maintainer applies it.
- No hosted job beyond those named, and no third-party action outside the
  2026-11-30 Actions allow-list.
- No G1 slice beyond those already authorized by P04 and DEC-INTEROP.
- Windows stays an unsupported preview. These jobs are build and test
  evidence, not a support claim.
