<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Native qualification on macOS 27 and Ubuntu 26.04, 2026-12-25

The packaged app was installed on both platforms and used by hand and by
driver. No trial lost or damaged stored data. Twelve defects were found, and one
fault in a library that GoPMgr uses on Linux. Ten defects are fixed on the branch
that adds this record; the last build of that branch was installed on both
platforms and the affected checks were repeated ("Second pass" below).

This does not close the release gate. The gate asks for these checks on the
tagged release candidate and, for the upgrade from alpha.2, on the downloaded
release files. Both passes tested commits that have no tag. Their results show
what to expect and what to repeat.

States used here: **Verified** (done, result as expected), **Failed** (done,
result wrong), **Blocked** (cannot be done yet), **Not run**.

## First pass: what was tested

| | |
| --- | --- |
| Commit | `2b6c124650e151fd1e742b685cb6a89b84e31b02` (`v1.1.0-alpha.2-1623-g2b6c1246`), clean checkout on each host |
| Mac | Mac16,10, arm64, macOS 27.3.1 (26C91) |
| Ubuntu host | Ubuntu 26.04.1, x86_64: build, automated tests |
| Ubuntu virtual machine | Ubuntu 26.04 in LXD, no network: installed package, ordinary user, no graphics card |
| Data | throwaway accounts and projects; on the Mac through `scripts/launch-isolated-native.sh`, which blocks the real data folders |

| File | SHA-256 |
| --- | --- |
| macOS `.dmg` | `a3c1639a4bfa2a02658471ea9a965eb8dc936f4435760c44861dfdee4ea23396` |
| macOS `.pkg` | `3815dd66533d90019dfb86f4ef08b41eec5fd7a21cb9dc035f7dd7d2b1128f4f` |
| macOS executable, the same in both | `ef19de05862979498168af756146c9f5d6254db78dfd6626456467b13b9a1894` |
| Linux `.deb` | `ce8744acc949f6b1832e913abb5ff023e6ef5102cb33ebee748d06eccf4708e9` |
| Linux `.rpm` | `31ba986642c875c20ebb7099a29e9876745a38ea5260d825a54acc07b09c7951` |
| Linux executable, from `make build` | `f2fe56d5b0f93b37f3e4d9cbd332f4fa0509626bc7d62229d20fa338f0c448fb` |

`main` has moved since. Pull requests 452, 453 and 454 changed the project time
zone, a sign-in hint and Mac signing, so the packaging, sign-in and new-project
rows of the first pass do not cover the present `main`. The second pass was
built on top of it.

## How a failed save was made

A second program held the write lock of the project database, so the app's save
ran into its time limit and failed. All stored rows were read before and after
and compared, and `PRAGMA integrity_check` was run each time.

## First pass: macOS 27.3.1

| Item | Check | State |
| --- | --- | --- |
| Package | `.dmg` and `.pkg` built; same app in both; signature valid (ad hoc); minimum system 27.0; `.pkg` has no scripts | Verified |
| Install | App copied from the `.dmg` to `/Applications` and started from there | Verified |
| Install | `.pkg` installed | Not run (owner's choice) |
| First opening | Gatekeeper prompt; opening from Finder | Not run: a Finder start would use the real data folder |
| First use | Account, recovery codes saved as text and PDF (readable by the owner only), project | Verified |
| Failed save | Stakeholder, new backlog item, project settings, CPM chart, Six Sigma charter: the draft stays, stored data is unchanged, the retry stores exactly the change | Verified |
| Failed save | Discard and Cancel; "Save and continue" while quitting does not quit | Verified |
| Failed save | The dialog says why the save failed | **Failed** (1) |
| Failed save | The CPM chart shows the edit and names the error correctly | **Failed** (5) |
| Forced stop | `kill -9` during a failed save, then reopen | Verified |
| Full disk | Data on a 16 MB disk image that was really full | Verified |
| Recovery | Password reset with a recovery code; backup; restore; "Check and repair" on a healthy project | Verified |
| Open panel | Accept, cancel, and quit while it is open | Verified |
| About | Text; closes by OK, Cancel, Escape and Return; quitting while it is open is refused | Verified |
| About | Asked for again while open | **Failed** (8) |
| Keyboard only | Every control reached; a stakeholder added; unsaved-changes prompt answered; focus returns and its ring shows | Verified |
| Keyboard only | Tab stays inside a dialog | **Failed** (7) |
| Mouse and typing | Click from one text box to the next and go on typing | **Failed** (9) |
| VoiceOver | Listening to the screens | Not run: needs a person |
| Upgrade | From the published alpha.2 | Done in the second pass |

## First pass: Ubuntu 26.04

| Item | Check | State |
| --- | --- | --- |
| Build | `make build`, `make package-linux-nfpm` | Verified |
| Automated tests | Frontend 111 files, 1,306 tests; `go test ./...` for the app packages; the same with the race detector (53 packages) | Verified |
| Native test drivers | Bridge test and the About tests for Return, Escape and close | Verified |
| Native test drivers | About tests for OK and Cancel; file open and save tests | **Failed** (4): the test driver, not the app |
| `.deb` | Installs with its dependencies, refuses without them; `dpkg --verify` clean; desktop entry valid | Verified |
| `.deb` | Installed over itself, removed, purged and installed again: user data unchanged each time, nothing left by the purge | Verified |
| `.rpm` | Contents and dependencies inspected; its files are the same as in the `.deb` | Verified |
| `.rpm` | Installed on an RPM system | Not run |
| First use (X11) | Ordinary user; WebKit sandbox on; data folder 0700, files 0600; account; recovery codes saved as text and PDF | Verified |
| Save dialog (X11) | Suggested name; attached to the window; closing the app is refused while it is open; cancel writes nothing | Verified |
| Failed save (X11) | Stakeholder: draft kept, stored data unchanged, retry adds one row; quit prompt stays; Discard | Verified |
| Failed save (X11) | Other screens | Not run |
| Forced stop (X11) | `kill -9` during a failed save, then reopen | Verified |
| About (X11) | OK, Cancel, Escape, Return, window close; closing the app is refused while it is open; cannot be opened twice | Verified |
| Wayland | GNOME Shell 50.1 without X11: sign in, failed save, retry adds one row, close | Verified |
| Real screen and graphics card | Any check | Not run |
| Orca | Listening to the screens | Not run: needs a person |
| Upgrade | From the published alpha.2 | Done in the second pass, with the data of the new build only (corrected 2026-12-26: the alpha.2 app did not run here) |

## Defects found

1. When a save fails in the Stakeholders, Sprints or reusable catalog dialog,
   the error is drawn on the page behind the dialog.
2. A backlog item that was never closed shows "closed at 0001-01-01".
3. In Cost Control, the Lens heading and its values are not aligned.
4. The Linux native test drivers click at fixed positions. GTK 4.22 draws the
   dialogs at other sizes.
5. When a save fails in the network, PERT or CPM editor, the new task is
   counted but not drawn, the message says "Layout error", and it stays after a
   later save works. Other editors show "Save failed" in the style of a success.
6. The Projects page names a project after its folder, so a renamed or restored
   project shows an old name there. Portfolio shows the right one.
7. On macOS, Tab from the last text box of a dialog leaves the dialog. Escape
   then does nothing.
8. On macOS, each request for About while it is open queues one more copy.
9. On macOS, after a lower-case word is typed in one box and another box is
   clicked, WebKit corrects the word and moves the cursor back, so the next
   words land in the first box. Leaving with Tab is not affected.
10. Form dialogs open without a text box ready for typing.
11. `make package-linux-nfpm` did not rebuild the program. Run after a commit
    without `make build`, it put the new version on an old program. One Linux
    package of this pass was made that way and its results were thrown away. The
    macOS packages and the tarballs rebuild first.
12. In a chart editor, "Saved" appears in the toolbar after the first save and
    pushes the buttons aside. "Delete node" then stands where Save was, so a
    double-click on Save could delete the selected task. The move was seen; the
    double-click was not tried. Undo brings a deleted task back.

Defects 1 to 10 are fixed on this branch. For 5, a change whose save failed is
kept and is drawn after the next good save. For 9, automatic correction and
capitals are turned off in every text box; the first attempt, which moved the
cursor on the mouse press, failed in the real window and was reverted. Defects
11 and 12 were fixed afterwards and are not in the packages below.

## Second pass: the fixed build

| | |
| --- | --- |
| Commit | `8de7496f` (`v1.1.0-alpha.2-1660-g8de7496f`), not tagged |
| macOS `.dmg` | `6fb2e2787e3e32c9d7c99780578dc9e1c91ea04554cb7f1c7f1f8f0221cdbb26` |
| macOS executable | `e46b5939ebeb1fbd1866f5aafafd170d947308455f7ede1ee6937af0f39ddf02` |
| Linux `.deb` | `bfceed8d4f518fd0fa6ee176ee027511bed6ae90bde9cf248a5f59153faa273f` |
| Linux `.rpm` | `6d58cd990add27a6e6f95463286c9e3ae050832a4affcf0a91a120354dde946b` |
| Linux executable | `f0e2f0d5ab849aa622ac345657d3cf91a9040a246ac6a09fa1c3377abd1f043e` |

Rows marked with an earlier commit were not repeated on `8de7496f`. Between
`b0015b98` and `8de7496f` only one test file changed; the Linux executables of
the two are identical.

| Check | macOS 27.3.1 | Ubuntu 26.04 |
| --- | --- | --- |
| Frontend tests (113 files, 1,346 tests) | Verified | Verified |
| Go tests | Verified | Verified on `b0015b98` |
| Race detector on `internal/desktop` and `internal/agile` | Verified on `b0015b98` | Verified on `b0015b98` |
| `make verify`, lint, coverage drift | Verified | Not run |
| Upgrade from the published alpha.2 | Verified: account signs in; project and stakeholder unchanged | Verified: package replaced, the data of the new build unchanged (corrected 2026-12-26: the alpha.2 app did not run here) |
| Form opens on its first box (10) | Verified | Verified (X11) |
| Failed stakeholder save: error in the dialog, Escape asks first, draft kept, retry adds one row (1) | Verified | Verified (X11, Wayland) |
| Failed CPM chart save: named as a save error, nothing stored, retry stores the change (5) | Verified | Verified (X11) |
| About asked for again while open (8) | Verified: one | Verified (X11): one |
| Click from box to box after a misspelt word (9) | Verified on the first-run screen with a build of the same app code | Not affected |
| Tab stays inside a dialog (7) | Verified on `4336341c` | Not affected |
| Lens column, closed date, project names (2, 3, 6) | 3 and 6 verified on `bcef7484`; 2 by automated test | 6 verified on `bcef7484`; 2 by automated test; 3 not looked at |
| Native test drivers (4) | Not run | On `b0015b98`: one failure in 8 cases; see below |

In the Ubuntu native tests, the About test for Escape ended once with an abort
inside GTK (`gdk_vulkan_context_surface_detach`) after the Vulkan graphics
device was lost. Six more runs of all About tests, 30 cases, passed. It is
recorded as an intermittent failure without a known cause.

On the Mac the upgrade used a copy of the data folder that alpha.2 had written.
The published Linux package of alpha.2 does not install on Ubuntu 26.04 because a
library it needs is missing, so it was forced on for the package test. The old
app was not started there, and the data compared was that of the new build.

## A fault in WebKitGTK

The Ubuntu pass also found a fault in WebKitGTK that happens without GoPMgr. It
is left out of this record until the WebKit project has been told.

## Limits

- The Mac window was driven by computer control; the Linux window through the
  accessibility interface and synthetic key presses.
- The entries of the Linux menus were missing from the accessibility tree that
  the driver reads. The cause is not known.
- A retry that adds one row was checked for each screen named above, not for
  every screen that saves.
- The Linux file dialog tests run with `GDK_DEBUG=no-portals`. They do not cover
  the dialog that the desktop portal draws.
- macOS still turns two hyphens into a long dash in ordinary text boxes. That is
  a separate system setting and was left alone.
