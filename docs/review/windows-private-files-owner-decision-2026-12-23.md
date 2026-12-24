<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-23: private files on Windows

**Status:** decided by the maintainer on 2026-12-23, from three rated options.
**Scope:** the files that GoPMgr saves on Windows. Windows stays an
unsupported preview.

## Why it came up

On macOS and Linux, GoPMgr gives its files the modes `0600` and `0700`, so only
their owner can open them. Windows ignores those modes, and a new file takes
the access list of its folder. A check on Windows Server on 2026-12-23 showed
who that lets in, besides administrators and Windows itself:

| Folder | Others with access to a new file |
| --- | --- |
| `Documents\GoPMgr` (the default data folder) and the temporary folder | nobody |
| A new folder on `C:` | every signed-in user, who can also change it |
| Public Documents | everyone signed in at the computer, who can also change it |
| Another drive (`D:`) | every user, read only |

## Decision

| Option | Rating | Outcome |
| --- | --- | --- |
| Restrict every file that GoPMgr saves, as on macOS and Linux | 9/10 | **Chosen** |
| Restrict only recovery codes, backups and signing keys | 7/10 | Not chosen: Windows would behave unlike the other systems |
| Document the difference | 6/10 | Not chosen: others could still read saved recovery codes |

To share a saved report with another user of the same computer, its owner has
to give that user access.

## How it is done

`internal/privatefs` creates such a file or folder with an access list for the
user, SYSTEM and Administrators. That is the list that Windows gives a user's
own profile. The folder's list cannot add to it, and it is there from the
moment the file exists. The data folder gets the list when GoPMgr starts, if it
lets in anyone else, because SQLite and other libraries create files there
themselves.

Windows Server ran the tests on 2026-12-23. With the protection switched off, a
report, a backup, the data folder and a temporary file each let every user in.
With it, none did, and reports were still saved on an exFAT drive. It has not
run on a desktop edition.

## Limits

- **Network folders** keep the access that their server gives. The server may
  know the user by another identity, and then the list would lock them out of
  their own file.
- **FAT and exFAT drives** store no access lists, so anyone who can use the
  drive can open the files.
- **A data folder shared by two Windows accounts** stops being shared. The
  first account to start this version closes it to the other, as macOS and Linux
  already do. Accounts share a folder only if `XDG_DATA_HOME` points both to it.
- A file saved by an earlier release outside the data folder keeps its access.
- Someone who may change the folder can still delete or rename the file.
- If Windows refuses the change to the data folder, GoPMgr starts and writes
  that to its log.
