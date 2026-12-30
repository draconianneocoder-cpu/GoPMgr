<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-29: restart the macOS check when no Mac was free

**Status:** decided by the maintainer on 2026-12-29, from rated options.
**Scope:** the CI job "Assurance checks" on `main`. It changes no other check
and authorizes no release.

| Subject | Decision | Effect |
| --- | --- | --- |
| A check that GitHub canceled because it had no free Mac | It is restarted automatically, at most three times | `main` no longer stays red until someone restarts the check by hand |
| Every other result | It is left alone | A check that ran and failed, one that a person canceled, and a run with another failed job still need a person |
| Permission | One small scheduled workflow may restart jobs (`actions: write`) | The other workflows keep the permissions they have |

**Reason.** GitHub's shortages of macOS machines last for hours. On 2026-12-29
every attempt between 05:22 and 11:15 UTC was canceled without a machine, and
so were both attempts for the last merge of that day.

**How it works.** `.github/workflows/restart-mac-check.yml` runs every three
hours and calls `scripts/restart-mac-check.sh`. The script looks at the newest
push to `main` only, since that push contains the earlier ones. It restarts the
job only if no machine was assigned, no step ran, and GitHub's own note says
that no machine took the job.

**What it replaces.** The
[decision of 2026-12-22](macos-check-after-merge-owner-decision-2026-12-22.md)
listed "rerunning the job until a machine is free" as not chosen. This decision
replaces that point, with a limit. The rest of that decision stands: the check
runs after the merge, and `make coverage-ledger-drift` runs on a local Mac
before each pull request. No paid runner and no Intel runner is used.

**Limits.** A canceled check is no pass, however often it was restarted. After
three restarts a person must act. GitHub turns off scheduled workflows after 60
days without activity in the repository.
