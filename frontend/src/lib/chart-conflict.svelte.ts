// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { autosave } from './autosave.svelte';
import { desktopApi } from './desktop-api';
import { t } from './i18n/i18n.svelte';

// A chart save based on an older version than the one stored is refused
// (REL-04). The open editor then offers to reload the stored chart or to
// overwrite it with the editor's content (owner decision 7A, 2026-11-30).
// ChartConflictDialog, rendered once by App, shows the choice; this module
// holds the state, and every chart save goes through saveVersionedChart.

// CHART_CHANGED_TEXT is part of the message App.SaveChart returns for a
// refused save (errChartChanged in internal/desktop/app_charts.go, pinned by
// TestSaveChartReportsAChangeMadeElsewhere). Levelling's "saved while it was
// being updated" refusal is a different message and is not a conflict here.
export const CHART_CHANGED_TEXT = 'changed in another window';

export function isChartChanged(err: unknown): boolean {
  const message = err instanceof Error ? err.message : String(err ?? '');
  return message.includes(CHART_CHANGED_TEXT);
}

// shownByPrompt reports whether the reload-or-overwrite prompt explains
// this save failure: the chart changed, or was deleted, since it was opened.
export function shownByPrompt(err: unknown): boolean {
  return isChartChanged(err) || isNotFound(err);
}

// unlessChartChanged returns an editor's save-failure status, or nothing
// when the prompt already says it.
export function unlessChartChanged(err: unknown, status: string): string {
  return shownByPrompt(err) ? '' : status;
}

export const chartConflict = $state<{
  // The chart whose save was refused, while the user has not chosen.
  chartId: string | null;
  busy: boolean;
  error: string;
  // Set when Overwrite found the chart deleted, so only leaving is left.
  deleted: boolean;
  // Counts reloads; App remounts the editor when it changes.
  reloads: number;
}>({ chartId: null, busy: false, error: '', deleted: false, reloads: 0 });

// epoch changes when the open editor is replaced (Reload, or navigation).
// A save queued by the editor that was replaced still runs after it is
// gone; it is dropped, so it can neither reach the backend nor reopen the
// prompt for the editor that replaced it.
let epoch = 0;
// allowed is the stored version Overwrite read for the conflicted chart.
// The next save is based on it, so it replaces the stored chart.
const allowed = new Map<string, number>();

export function currentEpoch(): number {
  return epoch;
}

// StaleEditorError is how a save from a replaced editor ends. Nothing shows
// it: that editor is gone.
export class StaleEditorError extends Error {
  constructor() {
    super('This editor was closed before its save ran.');
    this.name = 'StaleEditorError';
  }
}

// saveVersionedChart saves a chart for an editor opened at editorEpoch.
// While a refused save waits for the user's choice, saves of that chart are
// refused here without reaching the backend, so auto-save does not keep
// retrying and the editor keeps its content.
export async function saveVersionedChart(chart: ChartRecord, editorEpoch: number): Promise<ChartRecord> {
  if (editorEpoch !== epoch) throw new StaleEditorError();
  if (chartConflict.chartId === chart.id && !allowed.has(chart.id)) {
    throw new Error(t('chartConflict.blocked'));
  }
  const base = Math.max(chart.version ?? 0, allowed.get(chart.id) ?? 0);
  try {
    const saved = await desktopApi.SaveChart(base === chart.version ? chart : { ...chart, version: base });
    allowed.delete(chart.id);
    return saved;
  } catch (err) {
    if (editorEpoch === epoch && isChartChanged(err)) {
      allowed.delete(chart.id);
      chartConflict.chartId = chart.id;
    } else if (editorEpoch === epoch && chart.id && isNotFound(err)) {
      // Deleted elsewhere since the editor opened it: nothing can be saved,
      // so the prompt says so and holds further saves.
      allowed.delete(chart.id);
      chartConflict.chartId = chart.id;
      chartConflict.deleted = true;
    }
    throw err;
  }
}

// clearChartConflict closes the prompt without replacing the editor, for
// when the open view or chart changes. The router can keep an editor
// mounted across that change, so its saves stay current.
export function clearChartConflict(): void {
  allowed.clear();
  chartConflict.chartId = null;
  chartConflict.busy = false;
  chartConflict.error = '';
  chartConflict.deleted = false;
}

// leaveChartConflict is for an editor that is being destroyed (Reload, or
// the route unmounting). The epoch changes first, in the same synchronous
// step, so no save the old editor queued can run as current once the
// prompt is closed. Editors created afterwards take the new epoch.
export function leaveChartConflict(): void {
  epoch += 1;
  clearChartConflict();
}

// reload drops the editor's unsaved content and opens the stored chart
// again, as reopening it would.
export function reloadConflictedChart(): void {
  autosave.discardAll();
  leaveChartConflict();
  chartConflict.reloads += 1;
}

// overwrite saves the editor's content over the stored chart: it reads the
// version stored now and saves the editor based on it. If another save
// lands in between, that save is refused too and the prompt stays.
export async function overwriteConflictedChart(): Promise<void> {
  const id = chartConflict.chartId;
  if (!id || chartConflict.busy) return;
  chartConflict.busy = true;
  chartConflict.error = '';
  try {
    let stored: ChartRecord;
    try {
      stored = await desktopApi.GetChart(id);
    } catch (err) {
      if (chartConflict.chartId !== id) return;
      if (isNotFound(err)) {
        chartConflict.deleted = true;
      } else {
        chartConflict.error = errorText(err);
      }
      return;
    }
    if (chartConflict.chartId !== id) return;
    allowed.set(id, stored.version);
    await autosave.settle();
    const saved = await autosave.saveAll();
    if (chartConflict.chartId !== id) return;
    // A save that went through used the allowance; when nothing was left to
    // save, it is still unused. Either way the conflict is resolved.
    allowed.delete(id);
    if (saved) {
      chartConflict.chartId = null;
      return;
    }
    // A save refused again (another window saved in between) set the
    // conflict again; show why the overwrite did not happen.
    chartConflict.error = isChartChanged(autosave.lastError)
      ? t('chartConflict.again')
      : autosave.lastError || t('chartConflict.failed');
  } finally {
    chartConflict.busy = false;
  }
}

function isNotFound(err: unknown): boolean {
  return /chart not found/i.test(errorText(err));
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err ?? '');
}
