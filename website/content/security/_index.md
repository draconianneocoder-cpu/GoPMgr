+++
title = "Security and reporting"
description = "Understand the desktop boundary and report a vulnerability in private."
weight = 80
layout = "wide"
[params]
status = "development"
applies_to = "Development snapshot 6090c342c049; manual review 4f4ab0c7572a, d704af051d60, f54b26428f70"
last_reviewed = "2026-12-04"
claim_ids = ["page.security"]
[[params.sources]]
label = "docs/SECURITY.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/853b175cd82f7e58abefc15a6fb32d6be3291402/docs/SECURITY.md"
[[params.sources]]
label = "docs/user-guide.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md"
+++

<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

## Desktop security boundary

GoPMgr is local-first. Operating-system account security, backups and careful handling of recovery codes remain essential. Project encryption, local authentication and document signatures address different risks; none is an absolute guarantee against attacks or data loss.

[Read the canonical security model](https://github.com/draconianneocoder-cpu/GoPMgr/blob/853b175cd82f7e58abefc15a6fb32d6be3291402/docs/SECURITY.md) and [recovery-code guidance](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#recovery-codes-and-encryption).

## Report a vulnerability

Report a security vulnerability in private. Open the [GitHub vulnerability report](https://github.com/draconianneocoder-cpu/GoPMgr/security/advisories/new).

Include a summary, the details, a proof of concept, and the impact. Do not put vulnerability details or secrets in a public issue.

## Website privacy

This static companion site adds no analytics, telemetry, login, service worker or project uploads. Search runs locally in your browser using a locally served index. Outbound links open external services only when you follow them. The site is hosted on GitHub Pages, which applies its own [hosting privacy policy](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement).
