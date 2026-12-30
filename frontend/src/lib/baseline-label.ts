// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import type { BaselineSummary } from './desktop-api';

// baselineLabel names a baseline by its name and the time it was made. Names
// can be repeated or left out, so the name alone does not tell two apart.
export function baselineLabel(b: BaselineSummary): string {
  const when = new Date(b.created_at).toLocaleString();
  return b.name ? `${b.name} · ${when}` : when;
}
