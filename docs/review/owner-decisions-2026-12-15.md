<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-14 and 2026-12-15: alpha.3 blocks, platforms and the plugin path

**Status:** decided by the maintainer on 2026-12-14 and 2026-12-15. This
record changes no code, check, threshold or architecture decision.
**How:** the maintainer chose from rated options, except where a statement is
quoted.
**Repository state when decided:** the 2026-12-14 decisions (owner's local
date; 00:09–00:11 UTC on 2026-12-15) were made while `main` was `8599671f`
(PR 349, merged 2026-12-12), before PR 350 merged at 00:31 UTC. The
2026-12-15 decisions were made on `main` at `8881de5b` (PR 351).

## `v1.1.0-alpha.3` release decisions (2026-12-14)

These answer two open rows of the [release plan](../next-alpha-release-plan.md):
the target matrix and the residual-risk acceptance.

| Decision | Chosen option | Effect |
| --- | --- | --- |
| Target matrix | macOS 27 arm64 `.dmg` and `.pkg` only | Only these artifacts are advertised. Linux and Windows artifacts may be attached as unverified engineering builds. |
| Silent editor data loss ([backlog](../beta-release-backlog.md) P0) | Blocks the tag | No tag until the native save-failure and retry trial (ALPHA3-NATIVE-02) passes on the release candidate on the advertised macOS target. A pass does not close the P0 row: crash and power-loss behavior remain unverified and the release notes must say so. |
| macOS upgrade path ([backlog](../beta-release-backlog.md) P0 "Validate package lifecycles") | Blocks the tag | No tag until an upgrade from `v1.1.0-alpha.2` to `v1.1.0-alpha.3` preserves user data, tested on the hosted artifact as downloaded, not a local build. |

These choices leave three items open: the classification of the SEC-04 findings
held privately (see [STATUS](../STATUS.md)), the release operator, and the
dispositions not listed above. The record does not authorize a tag, push,
hosted release run or publication.

## Platforms and the plugin path (2026-12-15)

The maintainer chose option 1 of the plugin-path options: start the hosted
macOS test work (D2), then the Windows job (D3), with `nolintlint` in
parallel; G1-2 begins after both CI jobs are green on `main`. The maintainer
also stated:

> There will be no macOS 26 host. The current macOS 27 host will be the only
> host to test macOS locally on. MS Windows remains an unsupported preview.
> Linux, FreeBSD, and macOS 27 are currently the primary targeted operating
> systems. Any high quality safe reason for extensions will be considered.
> […] High quality plugins, preferably written in go, will be an important
> feature of GoPMgr.

and, when asked, that "FreeBSD will be a planned intended target".

Asked whether "no macOS 26 host" also excludes GitHub's hosted `macos-26`
runner, the maintainer chose the first of three rated options:

| Decision | Chosen option | Effect |
| --- | --- | --- |
| Hosted `macos-26` runner | Keep it as CI-only evidence; it counts as D2 | "No macOS 26 host" means no local machine. The existing Assurance job already runs `go test -cover . ./internal/... ./tools/...` on `macos-26` (`scripts/check-coverage-ledger-drift.sh`, run by `make coverage-ledger-drift`); it passed on run 49430658155, attempt 2. No duplicate job is added. The job is not a required check, and its runner has been unavailable more than once (CI-02). |
| Local macOS testing | The owner's macOS 27 Mac only | Native qualification runs there. There is no local macOS 26 machine. |
| Windows | Unsupported preview, unchanged (DEC-WINDOWS, 2026-11-14) | The D3 `windows-latest` job is evidence from a hosted image only, not a support claim and not a required check. |
| Target operating systems | Linux, FreeBSD and macOS 27 | Linux and macOS 27 keep their existing minimums and evidence. FreeBSD is a **planned intended target**: it is not supported, built, tested, qualified or release-ready, and no artifact is produced for it. |
| Extensions and plugins | Plugins, preferably written in Go, are an important intended feature. Any high-quality, safe reason for an extension will be considered | This is direction, not authorization. [ADR-015](../design/ADR-015-secure-extension-platform.md) stays proposed and its EX0–EX6 gates stay unauthorized. Go can target the WebAssembly runner ADR-015 proposes. |

## Analytics import limits and reviews (2026-12-15)

Decided in the session that took over PR #353 and opened PR #354
(see the [change review](alpha3-change-review.md), R-21, R-23 and H1).

| Item | Decision |
| --- | --- |
| R-21 cell limit | A tabular import may hold at most 1,000,000 cells (rows × columns); a larger file is refused, not truncated. |
| R-23 partition values | A `key=value` folder value is typed exactly as the same text in a file cell, booleans included. |
| H1 total size | Blocks `v1.1.0-alpha.3`: a limit on the text an import keeps comes before the release. Implemented as 64 MiB (`MaxImportBytes`); the value awaits owner confirmation. |
| Forged Parquet metadata | Residual cost accepted under H5, with the instruction to reduce it and remove it where possible. The decision was taken on a description later found wrong: such a file was accepted, not refused, at 2.7 GB of allocation, and honest layouts cost up to 26 GB (R-24). The follow-up refuses forged counts and bounds the layout cost; its 16 MiB footer, 128 MiB footer-parse, 12,000-element, 3,000-column, 10,000-chunk and 1 MiB stored-schema values await owner confirmation. |
| Review of PR #353 at `8ea77ea0` | The review by the session that took over the work is accepted as its independent review. |
| Review of PR #354 at `b29cf65c` | The separate-agent code review is accepted. Later commits need their own review. |
| `.agents/skills` copy of `cornucopia-risk-cards` | Replace it with a symlink to `.claude/skills/cornucopia-risk-cards`, in its own pull request. |

## Open questions FreeBSD raises

Recorded so they are not lost. None is decided here.

- **G1-3 peer check.** The [G1 plan](../design/adr-010-g1-implementation-plan.md)
  names `SO_PEERCRED` (Linux) and `LOCAL_PEERPID` (macOS). FreeBSD needs its
  own credential check, such as `LOCAL_PEERCRED` or `getpeereid`.
- **CI.** GitHub has no hosted FreeBSD runner. A virtual-machine action would
  be a new third-party dependency and needs owner approval
  ([2026-12-05 decisions](owner-decisions-2026-12-05.md): no third-party
  action outside the 2026-11-30 Actions allow-list). Until then the only evidence possible here is a
  `GOOS=freebsd` cross-compile.
- **Desktop and database.** Wails v3 on FreeBSD, and the CGO SQLCipher build
  there, are unverified. A feasibility check comes before any support claim.

## Superseded or corrected text

- [Pre-plugin audit response](pre-plugin-audit-response-plan-2026-12-05.md)
  G-3 and N-3 said the Go suite does not run on `macos-26`. It has run there
  in the Assurance job's coverage pass since that job moved to `macos-26`.
- [ADR-010](../design/ADR-010-plugin-architecture.md) and the
  [G1 transport design](../design/adr-010-g1-transport-design.md) still state
  that Windows 10 x64 is retained. DEC-CI-PLATFORMS (2026-12-05) superseded
  that; both now say so.
