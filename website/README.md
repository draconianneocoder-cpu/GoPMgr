<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->
# GoPMgr companion website

This Hugo module is independent of the desktop application. It does not mount,
copy into, or embed `frontend/dist`. The application Go module and release targets
have no dependency on the website targets. Generated output stays outside the
source tree in a fresh ignored `.tmp/website-build-*` directory.

## Local development

Use Python 3.11 or later, Go, and the exact Hugo executable recorded in
`quality/dependencies.json`. Set `HUGO` to that executable's absolute path. Binary provenance is recorded for macOS ARM64 and Linux AMD64. Other
platforms need reviewed archive and executable hashes before building.

The owner approved Hugo 0.170.0 for publication acceptance on 2026-11-15
and the 0.170.1 patch release on 2026-11-30. The pin moved to 0.171.2 on
2026-12-07, when the owner asked for every dependency to move to its newest
stable release; no separate publication-acceptance decision is recorded.
This release unifies the former standard/Extended editions and removes LibSass;
the pinned Hextra site uses CSS and needs no Sass tool. The retired
`hugoVersion.extended` setting is rejected rather than retained as an ineffective
constraint. The update fixes the `highlight` wrapper-class and vendored-module
path advisories published on 2026-11-13; archive and executable hashes remain
mandatory.

```
make website-build
make website-check WEBSITE_REPORT=/absolute/path/to/build-report.json
make website-prepare-publication WEBSITE_REPORT=/absolute/path/to/build-report.json
```

No local website command pushes, changes Pages settings or modifies the source
checkout's Git index or refs. The final command prepares the superseded branch
publication and fails closed without an acceptance record. The website CI job runs
the checker tests and `make website-ci` on every PR and main push. It provisions
the pinned Linux Hugo, builds production output, and checks the exact returned
artifact. It has no deployment permissions. Publication is a separate workflow;
see [Publication](#publication).

These commands need the full Git history: each page is checked against the
commit its sources were reviewed at, which a shallow clone does not have.

Each build verifies canonical-source hashes, complete reviewed website inputs,
the exact Hugo executable, isolated module graph and module integrity. It records
tracked repository bytes plus website inputs, dirty status, output inventory and
aggregate digests. HEAD alone is not the source identity. Reports live beside the
artifact, outside the public output. Changing an implementation input invalidates
the reviewed-input register; changing a canonical dependency requires reviewing
its affected pages and updating their source commit and hash deliberately.

A dependency marked `"snapshot": true` is the exception. Its page summarises the
source as it stood at the reviewed commit, says so with a date, and links to the
current file: the status page and `docs/STATUS.md`, which changes with most merged
work. The checker still requires the file to exist and verifies the reviewed bytes
at that commit, but later edits do not fail the build. Refresh the page and its
pin when the summary falls behind.

`quality/reviewed-inputs.json` excludes itself to avoid a circular hash; the full
source snapshot includes it. Reviewers must inspect changes before updating the
register. Tests use disposable directories and never authorize publication.

## Local search behavior

The local `assets/js/search-dialog.js` shadows the matching MIT-licensed
Hextra asset. It shows and announces an unavailable index separately from a
valid query with no matches. A later query can retry the index load. Editing or
clearing a query removes the previous options immediately. Dismissing the
dialog discards replies still in flight and reissues the unfinished query when
search reopens. When updating Hextra, compare the override with the new
upstream asset before changing the pin.

To check stale-result navigation on a local production preview, search for
`calendar`, then use browser developer tools to hold the search engine's
reply for `release` while leaving the dialog code intact. Replace the query
with `release` and press Enter before releasing the reply. The URL should stay
the same, the field should retain focus, and no old options should be exposed
to the keyboard or pointer. Release the reply and use Enter to open a current
match. Repeat with Escape and reopen while the reply is still held, then
complete the new request and verify that the canceled reply has no effect.

## Publication

The owner authorized publication on 2026-12-04
([decisions](../docs/review/owner-decisions-2026-12-04.md)).
`.github/workflows/pages.yml` runs on every push to `main` and on demand:

1. A build job with read-only repository access runs `make website-tests` and
   `make website-ci`, the same checks as CI's website job.
2. It uploads exactly the `public` directory that the build reported and the
   checker passed, with `actions/upload-pages-artifact`.
3. A deploy job, the only one allowed to write to Pages, publishes that
   artifact with `actions/deploy-pages`. It runs no repository code.

Every action is pinned by commit hash. The `pages` concurrency group runs one
deployment at a time and never cancels one part-way. A failed check stops the
deploy, and the previous deployment stays live. To roll back, revert the change
on `main`; the next run publishes the earlier bytes.

One repository setting is needed, once: Settings → Pages → Source: **GitHub
Actions**. Until it is set, the deploy job fails and nothing is published.

### Waived for this publication

The acceptance gates A01–A15 and R1–R11 named by `website-prepare-publication`
were never defined, and the manual accessibility checks were not run: a screen
reader, browser zoom at 200% and 400%, and the 767/768/769-pixel documentation
layout check. The owner waived both for this publication. They are not passed.
Automated HTML, accessibility-relevant output and content checks still gate
every deploy. Automated checks are not a screen-reader test or a native
application qualification.

When the layout check is run: Hextra 0.13's mobile drawer rule overlaps its
desktop utilities at exactly 48rem, and the local CSS restores the desktop
sidebar there. Check the three documentation routes at 767, 768 and 769 CSS
pixels in both themes, with screenshots and point hit-testing inside `main`, plus
mobile open/close, focus and scrolling. Zero axe violations or no horizontal
overflow alone do not establish this.

GitHub private vulnerability reporting is enabled. The public security page
links <https://github.com/draconianneocoder-cpu/GoPMgr/security/advisories/new>.

### Superseded branch publisher

`tools/publisher.py` and `make website-prepare-publication` implement an earlier
design that pushed verified bytes to an output-only `gh-pages` branch under a
private, artifact-bound owner grant. The Actions deploy replaced that design.
Both stay in the tree with their tests; no Make, CI or deploy step calls the
publisher, and it never configures Pages.

## What a visitor's browser may load

Every page carries a content security policy in a `<meta>` tag, set in
`layouts/_partials/custom/head-end.html`. It allows scripts, styles, images,
fonts and data from this site only, and no inline script. The same text is the
`CSP` constant in `tools/site.py`; the build fails if any page lacks it, has a
second policy, runs inline script, sets `<base>` or names the Hugo version.
Change both places together and check search and the theme switch in a browser.

The output checker also rejects automatic meta refresh and duplicate attributes.
Refresh can navigate away despite the content policy; duplicate attributes can
make a browser and a simple attribute dictionary interpret the same tag differently.

GitHub Pages cannot send response headers, so two protections are missing: the
site can be shown inside a frame on another site, and there is no HSTS header
of its own (GitHub serves `github.io` over HTTPS only). The site has no forms,
accounts or actions, so framing has nothing to hijack.

The theme import explicitly mounts assets, layouts, translations and icon data.
Its unused stock static branding and web manifest are excluded; the public
site uses the repository's Bobby assets and a local PNG favicon.

## Linux production verification

`make website-ci` downloads the official Hugo Extended Linux AMD64 archive into
ignored task-local storage, verifies its pinned SHA-256 before parsing it, then
verifies the executable before installing or running it. The cache is checked
on every reuse; corruption and symlinks fail rather than trigger a silent repair.
Downloads and archive expansion are bounded. It does not install system tools.
For an already downloaded archive, use
`python3 website/tools/provision_hugo.py --archive /absolute/archive.tar.gz`;
the same checks apply. The source pin is in `quality/dependencies.json`.

CI uses full Git history and the repository's pinned Go with `GOWORK=off`,
without a shared writable cache. The JSON build result supplies the exact report
path to the checker and the artifact path to the Pages upload; no newest-directory
lookup is used. The website check is not required for merging. Linux build
evidence does not close the waived manual accessibility checks.
