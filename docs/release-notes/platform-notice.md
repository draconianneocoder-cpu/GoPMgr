<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later

Put at the top of every release's notes by .github/workflows/release.yml
(owner decision DEC-WINDOWS, 2026-11-14, and the 2026-11-11 system.db
downgrade note). make release-scope fails if the Windows notice or the
downgrade sentence is removed or stops saying so.
-->
> **Windows: unverified preview.** The Windows installer (`GoPMgr-<version>-amd64-setup.exe`)
> is built automatically, but no one has built, installed or run this release on a real
> Windows computer. GoPMgr does not support Windows yet. Try it only with fictional
> projects, expect problems, and keep backups. The installer has no Authenticode
> signature, so Windows SmartScreen warns about it.

**Do not go back to v1.1.0-alpha.2.** That build, and any earlier one, does not check the account database reader level. It still opens the account data. It does not understand disabled accounts, administrator access, or the super administrator. After a later build has opened that data, going back is unsupported and untested. Releases after v1.1.0-alpha.2 refuse account data that a newer release has marked as needing it: once a release that makes new users choose their own password at first sign-in has opened the data, earlier releases refuse it.

**Files saved on Windows are private.** After v1.1.0-alpha.2, only your account and administrators can open the data folder and the files GoPMgr saves, as on macOS and Linux. To share a report with another account on the computer, change the file's permissions. If two Windows accounts use one data folder through `XDG_DATA_HOME`, the first to start a later release closes it to the other. Network folders and FAT or exFAT drives follow their own rules.

**Copy your data before you install.** The first start of a new release updates the account database and each project it opens, and the only way back is a copy taken before that. Quit GoPMgr, then copy the whole GoPMgr data folder: `~/Library/Application Support/GoPMgr` on macOS, `~/Documents/GoPMgr` on Linux and Windows, or `$XDG_DATA_HOME/GoPMgr` if that variable is set. It holds the account database (`system.db`) and a folder for each account with its projects. To go back, quit GoPMgr, put the copy in place of the folder, and reinstall the earlier release. Restoring a copy this way has not been tested.

---
