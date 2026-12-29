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

// shownByPrompt reports whether the open prompt already explains this
// failure: it is open (for chartId, when given), and the failure is the
// refusal or deletion that opened it, or a save it held. Any other failure,
// such as a layout error on a chart deleted with no save involved, is still
// the editor's to show.
export function shownByPrompt(err: unknown, chartId?: string): boolean {
  if (chartConflict.chartId === null) return false;
  if (chartId !== undefined && chartConflict.chartId !== chartId) return false;
  return err instanceof HeldSaveError || isChartChanged(err) || isNotFound(err);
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

// epoch changes when the open editor is replaced (Reload, or a change of
// view). It is global: every chart writer and the WBS editor's save belong
// to an editor that only App's route loaders mount, inside
// ChartConflictRoute, so no writer outlives the epoch it was created in.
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

// NOT_FOUND_TEXT is db.ErrNoChart's text, which App.SaveChart and
// App.GetChart return for a chart deleted since it was opened (pinned by
// TestDeletedChartIsReportedAsNotFound). It is matched exactly: other errors
// contain the words, such as "db: scenario chart not found".
export const NOT_FOUND_TEXT = 'db: chart not found';

// Editors can forward recovery guidance without matching translated text.
export class ChartTooLargeError extends Error {
  constructor(cause: unknown) {
    super(t('chartConflict.tooLarge'), { cause });
  }
}

// explainTooLarge gives a save that Wails refused for its size, sent whole or
// in parts, a message that says what to do. Any other error is returned as is.
export function explainTooLarge(err: unknown): unknown {
  const message = errorText(err).trim();
  return message === 'Invalid runtime call: assembled body too large' ||
    message === 'runtime request body exceeds 64 MiB'
    ? new ChartTooLargeError(err)
    : err;
}

// HeldSaveError is how a save of the conflicted chart ends while the prompt
// waits for the user's choice.
export class HeldSaveError extends Error {
  constructor(deleted: boolean) {
    super(deleted ? t('chartConflict.heldDeleted') : t('chartConflict.held'));
    this.name = 'HeldSaveError';
  }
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
    throw new HeldSaveError(chartConflict.deleted);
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
    throw explainTooLarge(err);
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
    // Every registered editor saves, changed or not: the editor's content
    // replaces the stored chart even when the user undid their edits first.
    const saved = await autosave.saveAllNow();
    if (chartConflict.chartId !== id) return;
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
  return errorText(err).trim() === NOT_FOUND_TEXT;
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err ?? '');
}
