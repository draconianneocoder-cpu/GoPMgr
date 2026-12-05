+++
title = "Getting started"
description = "Prepare a safe place to try GoPMgr, create your account and keep your recovery codes."
weight = 30
[params]
status = "development"
applies_to = "Development snapshot 6090c342c049; manual review 4f4ab0c7572a, 49f0fe5d727f, f54b26428f70"
last_reviewed = "2026-12-04"
claim_ids = ["page.docs.getting-started"]
[[params.sources]]
label = "docs/INSTALL.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/49f0fe5d727fd4eff383d2c6e3c767ea7cfa0408/docs/INSTALL.md"
[[params.sources]]
label = "docs/user-guide.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/cc01e49321afee9d49b39c0d3055e998892e49d9/docs/user-guide.md"
+++

<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

GoPMgr is still in development. Try it with test data, not with projects you
depend on.

## Before you start

1. **Choose a version.** Either install the older
   [evaluation release](../../downloads/) or build the current source. Read the
   requirements and known gaps for the one you choose.
2. **Back up** any existing GoPMgr data.
3. **Use made-up data** while you evaluate it.

## Supported systems

The current source targets macOS 26 Tahoe or later on Apple Silicon and
Ubuntu 26.04 or later. Windows is an unsupported preview. The evaluation release
has its own, older requirements: see [downloads](../../downloads/).

## Create your account

On first launch, GoPMgr asks you to create a local account. It then shows
one-time **recovery codes**. Each code can reset your password once and unlock
your encrypted projects.

- Store the codes somewhere safe, away from your computer.
- Never put them in a project, screenshot, issue or shared log.
- If you make new codes, the old ones stop working only after you choose
  **Use the new codes**.

Read the [recovery guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/cc01e49321afee9d49b39c0d3055e998892e49d9/docs/user-guide.md#recovery-codes-and-encryption) before relying on
them.

## Removing GoPMgr

Uninstalling the application can leave your projects and account data on disk.
This guide never asks you to delete, migrate or reset existing data.

## Next

[Create your first project](first-project/).
