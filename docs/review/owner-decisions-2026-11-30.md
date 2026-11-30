<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-11-30

**Status:** decided by the maintainer, James L. Burns, on 2026-11-30.
**How:** in a working session, the maintainer chose one option for each
decision from a list of options with their trade-offs. The chosen option and
the text shown with it are recorded below; the options not chosen are not.
**Repository state when decided:** `main` at `787e3f4` (PR 271).
**Context:** the decisions listed as waiting in [STATUS.md](../STATUS.md).

Each decision authorizes only what it says. Implementation follows the
response plan's rules: one reviewable slice at a time, every new guard
fault-seeded, and nothing activates a schema or migrates a file unless its
own decision says so.

## Security

| Decision | Chosen option | What it means |
| --- | --- | --- |
| SEC-04 item 14 (held privately) | **Fix at first sign-in** | The account-level fix described in the private record. Details stay private until fixed. |
| SEC-04 item 15 (held privately) | **Cryptographic binding** | The stronger of the offered fixes. It needs the new format, so it follows the ratified format work below. Details stay private until fixed. |
| Private advisories | **Open private advisory drafts** | Items 14 and 15 are tracked in private GitHub security advisory drafts, visible only to maintainers, until they are fixed. |

## Architecture and data integrity

| Decision | Chosen option | What it means |
| --- | --- | --- |
| DEC-FORMAT | **Ratify after a walkthrough** | [ADR-011](../design/ADR-011-normalized-schedule-store.md) Amendment 2 is reviewed with the maintainer, then ratified or returned with specific changes. Until it is ratified, no file format changes. |
| DEC-AUDIT | **Implement with the format work** | The compact audit bridge is implemented as the first slice of the ratified format work, so changes in the new format are audited from the start. |
| REL-04, `SaveChart` ordering | **Version column** | Charts gain a version. `SaveChart` refuses a save made against an older version, and the editor offers to reload or overwrite. A small schema migration. |

## Repository and tooling

| Decision | Chosen option | What it means |
| --- | --- | --- |
| GitHub Actions | **Allow-list** | Only GitHub-owned actions and `golangci/golangci-lint-action` may run. Workflows keep pinning every action by commit hash. Applied 2026-11-30. |
| Website Hugo | **Update to 0.170.1** | The pinned Hugo moves from 0.170.0 to 0.170.1 for both platforms, with new checksums and the publication checks rerun. |
| Assurance job runner | **Diagnose; rerun meanwhile** | Cancelled macOS 26 assurance jobs that never got a runner are rerun by hand while the cause is found. The job stays required. |

## Performance and interoperability

| Decision | Chosen option | What it means |
| --- | --- | --- |
| PS-00 minimum profile | **4-CPU x86-64 Linux server** | The project's Linux development server is the minimum profile (DEC-HARDWARE's mid-range laptop); the Apple Silicon development Mac is the reference. |
| G2 and G3 | **Defer** | Stay unauthorized until PS-03's levelling-delay import has been checked against a file Microsoft Project saved. |
| Microsoft Project sample | **Find a reputable public sample** | Look for sample files from Microsoft or another reputable publisher to check that import. |
