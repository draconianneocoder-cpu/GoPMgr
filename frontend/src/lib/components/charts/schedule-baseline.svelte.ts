// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { desktopApi } from '../../desktop-api';
import { definedEntries } from '../../desktop-dtos';

// createScheduleBaseline holds how a schedule differs from its newest
// baseline. The backend compares the chart as stored, so an editor calls load
// when it opens or a baseline changes, and compare after every new layout.
// Baseline data is auxiliary: an error clears it and never blocks the editor.
export function createScheduleBaseline(chartId: () => string | null) {
  let count = $state(0);
  let variances = $state.raw<Record<string, ScheduleVariance>>({});
  let latest = 0;

  // Only the newest answer applies. A late older one would set the baseline
  // against a schedule that is no longer shown.
  async function compare(): Promise<void> {
    const request = ++latest;
    const id = chartId();
    let compared: Record<string, ScheduleVariance> = {};
    if (id && count > 0) {
      try {
        compared = definedEntries(await desktopApi.CompareScheduleBaseline(id, ''));
      } catch {
        // Refused, for example, until a repaired chart is stored.
      }
    }
    if (request === latest) variances = compared;
  }

  async function load(): Promise<void> {
    const id = chartId();
    if (!id) return;
    try {
      count = (await desktopApi.ListScheduleBaselines(id))?.length ?? 0;
    } catch {
      count = 0;
    }
    await compare();
  }

  return {
    get count() { return count; },
    get variances() { return variances; },
    load,
    compare,
  };
}
