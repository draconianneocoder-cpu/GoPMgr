<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-04: publishing the website

**Status:** decided by the maintainer on 2026-12-04.
**How:** in a working session, the maintainer asked for the companion website
to be finished and made live, then chose one option for each decision below
from a list of options with their trade-offs.
**Repository state when decided:** `main` at `92990c8` (PR 297).
**Context:** [STATUS.md](../STATUS.md) listed website publication as blocked
on an acceptance record and separate owner authorization
([website/README.md](../../website/README.md), acceptance stages).

## Decisions

| Decision | Chosen option | What it means |
| --- | --- | --- |
| Publication | **Publish now** | The website at <https://draconianneocoder-cpu.github.io/GoPMgr/> is authorized to go live. |
| Deployment method | **GitHub Actions deploy** | `.github/workflows/pages.yml` builds and checks the site with the pinned Hugo on every push to `main`, then deploys that exact artifact with `actions/deploy-pages`. The maintainer sets Settings → Pages → Source to "GitHub Actions" once. This replaces the output-only `gh-pages` branch design; `website/tools/publisher.py` stays in the tree but is not used. |
| Acceptance | **Publish with a recorded waiver** | The acceptance gates A01–A15 and R1–R11 were never defined, and the manual accessibility checks (a screen reader, browser zoom at 200% and 400%) are not run. The maintainer waives both for this publication. Every automated check still runs and must pass before a deploy. Nothing is recorded as PASS that was not checked. |
| Project status page | **Add a status page** | A new `/status/` page summarises `docs/STATUS.md`. |
| Status pin | **Dated snapshot with a live link** | The page summarises the status file as it stood at a named commit, says so with its date, and links to the current file on GitHub. Its dependency is marked `snapshot`: the checker still verifies the reviewed bytes at that commit, but later edits to the status file do not fail the build. |

## What this does not authorize

- It does not change the application, its release gates or any release.
- It does not make the website check a required check for merging.
- The waived checks stay open. Run them before claiming the site is
  accessible to screen-reader or magnifier users.
