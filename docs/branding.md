<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# GoPMgr branding assets

Bobby Beaver is GoPMgr's project-controls mascot. The GoPMgr-owned Bobby
artwork in this repository is licensed under GPL-3.0-or-later, the same
license as the application source. Bobby's visual design is inspired by the
[Go gopher created by Renee French](https://go.dev/brand); that source is
credited under CC BY 4.0. This attribution does not imply endorsement by or
affiliation with the Go project.

## Asset roles

The supplied portrait compositions are **logo lockups**, not compact
wordmarks. They remain whole in the authentication screens, where the layout
has enough vertical room to make both Bobby and the GoPMgr name legible. The
application header uses the no-text square mark beside real text, avoiding an
illegibly narrow lockup at toolbar height.

| Purpose | Source of truth | Consumer |
| --- | --- | --- |
| Supplied masters | `assets/branding/source/` | Provenance and future raster work |
| Dark/light frontend lockups and marks | `frontend/public/branding/` | `Logo.svelte`, selected from `html[data-theme]` |
| 1024px native icon variants | `assets/branding/platform/` | Platform release assembly |
| macOS dark/light lockup and app-icon ICNS exports | `assets/branding/macos/` | macOS distribution/design export set |
| Shipped native icon | `build/appicon.png` | Wails, Linux package metadata, and generated macOS/Windows resources |

The dark native icon is the current package choice. It is a documented crop
of the supplied dark lockup: a 704 × 704 square at `(x=64, y=220)`, scaled to
1024 × 1024. The light icon crops the supplied no-text source to its centered
784 × 784 scene at `(x=0, y=192)`, then scales to 1024 × 1024. The source
masters are retained so those choices can be revised without reconstructing
the originals.

The light frontend lockup has a transparent background since 2026-12-29. The
master has a flat gray one (243, 243, 243), which showed as a box. The sign-in
page is always dark, so the app shows the light lockup only for a moment, while
an account with the light theme signs in. The gray was turned into transparency: the square picture with
Bobby stays opaque up to its rounded corners, and the shadow and the letters
keep the colors that, laid over that gray, give the master again (mean
difference 0.5 of 255). The result was then scaled to 343 × 512. The master is
unchanged.

macOS, Windows, and Linux each expose one installed application icon per
package. They cannot switch when GoPMgr's frontend theme changes. Wails v3.2
icon generation in `scripts/wails-build.sh` consumes `build/appicon.png` and
creates temporary ICNS/ICO files for the owned macOS/Windows bundle/resource
steps. The macOS bundle contains `Contents/Resources/iconfile.icns`. Linux
packaging installs the same source PNG. Windows NSIS packaging remains under
qualification; generated application resources do not prove installer behavior.
The dark/light ICNS exports remain maintained design assets, separate from the
build-generated bundle icon. Do not add a tracked `build/darwin/iconfile.icns`.

Historical note (2026-11-03): the preceding Wails v2.17 flow generated
`build/windows/icon.ico` and the macOS bundle icon. Current builds use the
reviewed v3 task wrapper; do not reuse v2 CLI packaging assumptions.

## Maintenance

Run `make brand-assets` after changing branding. It validates all required
raster dimensions, the transparent background of the two frontend lockups,
ICNS signatures, the native source copy, and the rule that
`make clean` must retain `build/appicon.png`. On macOS, additionally inspect a
fresh Wails bundle to validate the generated `iconfile.icns` at small sizes.

New Bobby artwork must retain the project identity, this attribution, and the
GPL-3.0-or-later REUSE annotation. Do not reuse the retired SVGs.

The compact mark includes a 128px rendition used through `srcset` at toolbar
size, avoiding a 512px download for a 32px control on common displays.
