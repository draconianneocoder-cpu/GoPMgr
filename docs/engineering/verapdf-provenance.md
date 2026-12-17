<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# PDF/A validator version and failure handling

Implemented locally on 2026-11-05 against baseline `24e68c9`. The validator
was then veraPDF 1.30.2; since 2026-12-07 it is 1.30.4 (see
[Update to 1.30.4](#update-to-1304-2026-12-07)). No toolchain, PDF format,
workflow or hosted gate changes.

## Problem and design

The gate previously accepted any executable named `verapdf` on PATH. This host's
Homebrew path named 1.30.3 while its executable reported 1.30.0. The legacy
broken-jar refresh path could also delete a PATH-selected wrapper. Neither a
filename nor a successful compliance fragment establishes the selected version.

The bounded repair keeps the existing pin instead of upgrading the validator or
trusting installation paths. The selected CLI or complete Docker command must
successfully report exactly one `veraPDF 1.30.2` identity line before sample
generation. Other output, including Java warnings and build metadata, is allowed;
duplicate, conflicting, malformed, missing or failed identity reports are not.
Reported-version consistency is not binary authenticity. Installer SHA-256
verification remains separate; the Docker version tag is not a digest pin.

PATH executables are never removed or replaced. A new managed installation is
version-checked before promotion. An existing unusable cache, including a
symlink, is refused with explicit repair guidance rather than overwritten.
Installer and promotion failures propagate. A validator's per-document execution
must also succeed; positive-looking output cannot override a nonzero exit.

Strict mode fails unmet preconditions. The existing `GOPMGR_PDFA_STRICT=0` local
mode explicitly skips unmet preconditions; a skip never reports conformance
success. Actual document
validation failures still fail regardless of that local setting. Release entry
points continue to require strict PDF/A validation and mandatory REUSE checks.

## Plan and acceptance

1. Verify the existing official installer checksum and actual version output.
2. Add failing behavioral regressions for identity, preservation and installation.
3. Probe the selected command before sample mutation, preserve external tools,
   and check installed candidates before promotion.
4. Reject document execution errors, even with compliant-looking output.
5. Run shell checks, harness regressions, real pinned PDF/A validation and native
   Ubuntu negative-path contracts; review the complete diff and record limits.

| Risk | Required evidence | Result |
|---|---|---|
| Wrong/ambiguous or failed validator selected | CLI and Docker fixtures, strict/non-strict outcomes, sample sentinel | Pass |
| External executable mutated | Legacy-jar wrapper bytes and permissions unchanged | Pass |
| Bad installation promoted or old cache destroyed | Wrong candidate, existing directory/symlink and failed promotion fixtures | Pass |
| Validator execution error hidden by output | Zero-status identity followed by nonzero validation with positive XML | Pass |
| Correct validator blocked | Warning-bearing successful probe; all nine CLI/Docker fixture invocations | Pass |
| Real pinned engine incompatible | Official checksum-verified 1.30.2, all nine generated PDFs | Pass on current macOS |

## Verification and review

`bash scripts/validate-pdfa-lib_test.sh` passes. Three tests were observed failing
against defective behavior before their fixes: wrong identity reached generation,
wrong installed identity was promoted, and failed document validation was accepted.
These executed regressions demonstrate sensitivity; no injected defect remains.
Fixtures use disposable roots and controlled external-command boundaries. Their
compliant XML proves harness behavior, not real document conformance.

The official [1.30.2 installer](https://software.verapdf.org/rel/1.30/verapdf-greenfield-1.30.2-installer.zip)
matches the existing SHA-256
`6cc6341cb1af644044054b81f00a6590a7918abb18f762243de115258bcad838`.
Its task-local installation reports 1.30.2. With that executable first on PATH,
`GOPMGR_VERAPDF_FORCE_CLI=1 make check-pdfa` passes all nine samples: schedule,
charter, multilingual, Japanese, Korean, Chinese, combined report, Monte Carlo
risk report and signed document. The system-installed tool remains untouched.
Java emits upstream reflective-final-field warnings; these are not compliance
failures, but future Java compatibility is not established by this run.

Native Ubuntu executes the same identity/install negative-path portion from
hash-matched script inputs. It does not run the real validator or PDF generators.
The first Ubuntu run exposed a fixture-only wildcard `chmod` that followed tool
symlinks; it was corrected to name only fixture executables, then rerun green.

Local ShellCheck and shfmt checks pass for all 90 tracked scripts. Canonical
macOS `make verify` passes, including Go tests, 742 frontend tests, Svelte checks
and build/contracts. REUSE 3.3 passes for all 2073 files. Independent plan,
mid-work and final reviews approved the bounded repair with no blocking findings;
final test execution was assessed from receipts, not independently repeated.
All in-scope acceptance criteria pass. The actual system CLI mismatch is also
refused with existing sample bytes unchanged. No hosted, minimum-OS, real-Docker,
packaged-release or remote-signing qualification is claimed.

## Recovery and follow-up

For an identity failure, supply the exact pinned CLI (1.30.4 since 2026-12-07) on PATH or use the pinned
Docker image. Correct PATH explicitly to allow the repository-managed installer
when no CLI is present. An unusable managed cache needs deliberate repair; the
gate does not delete it or a system tool. Retained samples are not new validation
evidence after a failed probe.

Keep the earlier x/crypto report's 1.30.0 result as historical evidence. This
1.30.2 run supplies the previously missing pinned-validator evidence for this
local source tree, not general release approval.

Follow-up: [P6-E native compiler characterization](adr-013-compiler-policy.md)
now records the actual compiler, desktop link and deployment-target comparisons.
Its proposed Make correction awaits approval; minimum-OS compatibility and
compiler-selection changes are not inferred from the linker warnings.

## Update to 1.30.4, 2026-12-07

veraPDF 1.30.3 and 1.30.4 fix validator vulnerabilities: XML external
entities (GHSA-5gvp-6g43-g47v), resource exhaustion from nested embedded files,
CFF INDEX sizes and Type 4 functions, and local file disclosure through custom
XSLT policies (GHSA-73f4-hgcx-xc59). 1.30.3 also fixes the JAXB
reflective-final-field warnings noted above.

veraPDF publishes no checksum beside the installer. The official 1.30.4
installer downloaded from this host and from an Ubuntu 26.04 host gave the same
SHA-256, `04415ef3f149526a3048b9889723e81320ddf013bd891bcc7f0f297f3eadcc23`,
now pinned in `scripts/validate-pdfa.sh` with the version. The identity
fixtures in `scripts/validate-pdfa-lib_test.sh` and
`scripts/release-native-env_test.py` follow the pin, including the
prefix near-miss `1.30.40`.

With no other `verapdf` on PATH, `GOPMGR_VERAPDF_FORCE_CLI=1 make check-pdfa`
downloaded, verified and installed 1.30.4 and passed all nine samples on
macOS 27.2.1 with OpenJDK 27.0.1.1, without Java warnings. The Docker path was
not exercised: the host's Docker Hub login failed, so the `verapdf/cli:v1.30.4`
image remains unverified here.
