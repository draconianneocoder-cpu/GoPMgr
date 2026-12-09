<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# macOS minimum target: macOS 27

**Date:** 2026-12-08
**Decider:** GoPMgr maintainer
**How:** the maintainer chose one option from rated options for each question.
**Replaces:** macOS 26 as the macOS minimum, adopted on 2026-11-05
([support policy](../engineering/macos26-support-policy.md)).
**Repository state when decided:** `main` at `850141e6` (PR 331) for the
minimum, and at `05f6c697` (PR 332) for the updater check.

## Why

The macOS release gate required execution on the minimum supported macOS.
No macOS 26 machine is available, and none will be: the project's macOS
test host, a Mac mini (Mac16,10, Apple silicon), runs macOS 27.2.1. The
macOS 26 gate could therefore never pass. The maintainer moved the minimum to
the version that host runs, so the gate can be verified on it.

## Decisions

| Question | Chosen option | What it means |
| --- | --- | --- |
| How to make the macOS gate verifiable | **Raise the minimum to macOS 27** | New builds require macOS 27 or later; macOS 26 Macs cannot run them. The Mac mini runs the minimum, so it is the qualification host. Hosted CI keeps GitHub's newest macOS image, `macos-26` (no macOS 27 image exists), and test binaries are still built for macOS 26 so they run there |
| A Mac offered an update it cannot open | **Add a minimum-OS check now** | The signed update manifest names the oldest macOS a build opens on, and the updater does not offer that build to an older Mac. Settings says which macOS it needs. The question assumed this protects macOS 26 users from this raise; it does not (see below), but it protects them from every later one |

## What changes

- **App floor, 27.0.** The production and development bundle templates set
  `LSMinimumSystemVersion` to 27.0.0. The Darwin Taskfile, `scripts/wails-build.sh`
  and the binding wrapper `scripts/wails-v3-qualification.sh` target 27.0.
  `scripts/wails-build_test.sh` requires these values; it failed against the
  old 26.0 files before they were changed.
- **Test floor, unchanged at 26.0.** `scripts/native-go-env.py` still builds
  Make's test, race and coverage binaries, the release race run and the memory
  scan for macOS 26. A binary built for macOS 27 does not launch on the hosted
  `macos-26` runner, so raising it would stop the CI coverage check. The
  consequence: code that calls an API added in macOS 27 builds in the app but
  not in the tests. Raise the test floor when GitHub offers a macOS 27 image.
- **Updater.** `Payload.minimum_os_version` is required in macOS manifests
  (`tools/update-manifest -minimum-os-version`) and refused in others. The
  release workflow reads it from `build/darwin/Info.plist`. `CheckLatest`
  withholds a build whose minimum is newer than the running macOS
  (`kern.osproductversion`), compares the versions as numbers, refuses a
  malformed minimum, and fails closed when the running version cannot be read.
  The check runs inside builds that already require macOS 27, so it cannot
  help a macOS 26 Mac with this raise; it guards the next one. A macOS 26 Mac
  can only run earlier builds, and none of them has an update channel: no
  update key is provisioned, and v1.1.0-alpha.2 published no `update-*.json`
  manifest (its assets are the `.dmg`, `.deb`, `.rpm` and `.exe` only). The
  remaining risk is a release built from a commit before this change once a
  key exists: such a release would offer itself to every Mac without a
  minimum. Publish none.
- **Documentation.** Current guidance names macOS 27. Dated records, release
  notes and past measurements keep their original wording.
- **Unchanged.** Ubuntu 26.04 stays the Linux minimum, Windows remains an
  unsupported preview, and the `macos-26` pins in CI and the release workflow
  stay, as `make config-check` requires.

## Verification on the qualification host

Host: Mac mini (Mac16,10), macOS 27.2.1 (build 26B131), Go 1.27.4, Apple
clang 21.0.0, macOS SDK 27.2, pinned Wails 3.1.0. Built from commit
`fbf29511` of this change.

- `make build` passed. The production bundle declares
  `LSMinimumSystemVersion` 27.0.0 (`plutil -p`), and its executable's
  `LC_BUILD_VERSION` gives `minos 27.0`, `sdk 27.2` (`vtool -show-build`).
  `codesign --verify --deep --strict` passed for the ad-hoc signed bundle.
- The bundle's executable, started directly with an isolated `HOME`, data and
  temporary folder, stayed running, logged its start-up banner with no error,
  and created its account database. The window server
  (`CGWindowListCopyWindowInfo`) listed an on-screen 1255×815 window owned by
  that process. The screen was locked, so the window's contents were not
  captured: this shows macOS 27.2.1 opens a build that requires 27.0, not that
  the interface was checked.
- The updater tests, which run on macOS, withhold a build requiring 27.0.0
  from macOS 26.4 and 26.9.9, offer it on 27.0 and 27.2.1, compare 10.15 above
  9.0, and fail closed on an unreadable or malformed running version. Four
  seeded faults (no comparison, failing open, comparing as text, accepting a
  malformed minimum) each made a test fail. A Mac already up to date is told
  so even when its version cannot be read. `osProductVersion` read this Mac's
  version through `kern.osproductversion`.
- The release workflow's step that reads the minimum from
  `build/darwin/Info.plist`, fed to `tools/update-manifest` with a throwaway
  key, produced a signed manifest with `minimum_os_version` 27.0.0.

This is not installer, upgrade, notarization or Developer ID evidence.

## Still open

- **The release artifact.** The release workflow builds the `.dmg` on
  `macos-26`, with the macOS 26 SDK and a 27.0 target, a combination no run has
  exercised. Before a macOS release is published, its downloaded artifact must
  show a 27.0 minimum in both its bundle and its Mach-O header, and must open on
  the qualification host.
- Installing from the `.dmg`, upgrading, notarization, and the native
  qualification of recovery, dialogs and accessibility on macOS 27 remain open,
  as STATUS records.
- Hosted CI runs macOS 26, which is no longer a supported macOS. Its results
  show that the code builds and its tests pass there, not that GoPMgr is
  qualified on macOS 27.
