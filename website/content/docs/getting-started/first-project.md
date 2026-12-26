+++
title = "Create your first project"
description = "Create a small test project with the Launchpad and check its calendar and time zone."
weight = 40
[params]
status = "development"
applies_to = "Development snapshot 6090c342c049; manual review 4f4ab0c7572a, 49f0fe5d727f, f54b26428f70"
last_reviewed = "2026-12-25"
claim_ids = ["page.docs.getting-started.first-project"]
[[params.sources]]
label = "docs/user-guide.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/23ee1aede2ce334dc388c3307094e6277f7f589b/docs/user-guide.md"
[[params.sources]]
label = "docs/INSTALL.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/62c798ddd7277a5ebf0b0a442beebd9f165bf96d/docs/INSTALL.md"
+++

<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

This walkthrough follows the user guide for the current source. It has not been checked against every installer; if you use the older evaluation release, follow its own notes.

## Before you begin

Create your local account and save your recovery codes first (see [getting started](../)). Use made-up project data, not a real project.

## Create the workspace

1. Sign in to your local account. The Portfolio dashboard lists your projects.
2. Choose **New Project** to open the Launchpad.
3. Select an industry and sub-category appropriate to the test. Choose **Continue** to retain each selection and advance.
4. Select a methodology, then provide the project's details. Use a name such as **Bridge planning exercise** with fictional dates and costs.
5. Review the proposed starter artifacts. Deselect any you do not need.
6. On the final step, review the blueprint, business-calendar policy and IANA time zone before creating the project. Calendar policy controls working days and holidays; the time zone controls schedule boundaries.
7. Return to the Portfolio and open the project card to enter its Dashboard.

## Expected outcome

The new test project appears in the Portfolio and opens into a workspace for its charts and documents. Check the chosen calendar and time zone in Project Settings before entering a schedule.

## Prefer a blank project?

**Start with a blank project** on the first Launchpad step skips the wizard and asks for a name and description. The canonical guide says this creates an empty project with the calendar and time zone named on that screen, which start with your computer's time zone when GoPMgr offers it; review and change them in Project Settings when needed.

## If something looks different

Stop before adding important data, and check that you are using the version these steps describe. To report a problem, follow [community](../../../community/). Leave out databases, recovery codes, private file paths and certificates. Do not delete account data or overwrite a project to make the steps match.
