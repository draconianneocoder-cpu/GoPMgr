// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { desktopApi } from '../../desktop-api';
import { definedEntries } from '../../desktop-dtos';

// createScheduleBaseline holds how a schedule differs from its newest
// baseline. The backend compares the chart as stored, so an editor calls load
// when it opens or a baseline changes, and compare after every new layout.
// Baseline data is auxiliary: an error clears it, is kept in problem for the
// list of baselines to show, and never blocks the editor.
export function createScheduleBaseline(chartId: () => string | null) {
  let count = $state(0);
  let variances = $state.raw<Record<string, ScheduleVariance>>({});
  let problem = $state('');
  let latest = 0;
  let latestLoad = 0;
  let loadedChart: string | null = null;

  // Only the newest answer applies. A late older one would set the baseline
  // against a schedule that is no longer shown.
  async function compare(): Promise<void> {
    const request = ++latest;
    const id = chartId();
    let compared: Record<string, ScheduleVariance> = {};
    let refused = '';
    if (id && id === loadedChart && count > 0) {
      try {
        compared = definedEntries(await desktopApi.CompareScheduleBaseline(id, ''));
      } catch (err) {
        // Refused, for example, until a repaired chart is stored.
        refused = err instanceof Error ? err.message : String(err);
      }
    }
    if (request !== latest || id !== chartId()) return;
    variances = compared;
    problem = refused;
  }

  async function load(): Promise<void> {
    const request = ++latestLoad;
    const id = chartId();
    if (id !== loadedChart) {
      ++latest;
      loadedChart = id;
      count = 0;
      variances = {};
      problem = '';
    }
    if (!id) return;
    let loaded = 0;
    try {
      loaded = await desktopApi.CountScheduleBaselines(id);
    } catch {
      // Baseline metadata is auxiliary.
    }
    if (request !== latestLoad || id !== chartId()) return;
    count = loaded;
    await compare();
  }

  async function refresh(): Promise<void> {
    if (chartId() !== loadedChart) {
      await load();
      return;
    }
    await compare();
  }

  return {
    get count() { return count; },
    get variances() { return variances; },
    get problem() { return problem; },
    load,
    compare,
    refresh,
  };
}
