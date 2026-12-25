// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { currentEpoch, saveVersionedChart, shownByPrompt, StaleEditorError } from '../../chart-conflict.svelte';
import { desktopApi } from '../../desktop-api';
import { t } from '../../i18n/i18n.svelte';

// LevelledChartUnreadable reports that levelling stored its result but the
// editor could not read it back. The editor still holds the chart from before
// levelling, so it stays frozen until the chart is opened again (REL-07).
export class LevelledChartUnreadable extends Error {}

// saveChartWhenDocumentChanges writes a chart only when `data` differs from
// the document string the editor already accepted. Opening a chart accepts
// the loaded document, so a layout refresh does not write it.
export async function saveChartWhenDocumentChanges<T extends { data: string }>(
  chart: T,
  data: string,
  clean: string,
  save: (next: T) => Promise<T>,
  force = false,
): Promise<{ chart: T; clean: string; wrote: boolean }> {
  if (!force && data === clean) {
    return { chart, clean, wrote: false };
  }
  const updated = await save({ ...chart, data });
  return { chart: updated, clean: data, wrote: true };
}

// ChartWriter orders one editor's chart writes and layout requests (REL-04).
// Editors save the chart and then ask for its layout on every edit, and two
// such refreshes can overlap. Without it, two writes in flight at once could
// reach the database in either order, leaving the older document stored, and
// a layout answered out of order drew data the user had already changed.
export interface ChartWriter {
  // write runs `save` after every write asked for earlier has settled, so
  // writes reach the backend in the order they were asked for. A failed
  // write does not block later ones.
  write<T>(save: () => Promise<T>): Promise<T>;
  // saveChart saves the chart `next` returns when its turn comes. A write
  // queued behind another can be read from editor state the earlier one has
  // not updated yet, so it is sent based on the newest version this writer
  // has stored for that chart, and a save from another window is still
  // refused (REL-04).
  saveChart(next: () => ChartRecord): Promise<ChartRecord>;
  // sendChart is saveChart's versioned save without queueing, for a
  // function `write` is already running.
  sendChart(chart: ChartRecord): Promise<ChartRecord>;
  // recordStored notes a version of a chart that a `write` job stored or read
  // other than through this writer's save, such as levelling, so later saves
  // are based on it even if the editor's own copy of the chart is older.
  recordStored(chart: ChartRecord): void;
  // begin numbers a layout request. The returned function reports whether it
  // is still the newest one; only the newest result may be applied.
  begin(): () => boolean;
  // refresh saves the document if it changed, in write order, then lays the
  // chart out. The getters are read when the write's turn comes, so a queued
  // refresh saves the newest document and one with nothing new skips its write.
  refresh(read: RefreshInputs): Promise<RefreshResult>;
  // layoutOwed reports whether the last refresh failed, so the drawing may be
  // older than the document. A save made outside refresh then asks for one.
  layoutOwed(): boolean;
}

export interface RefreshInputs {
  chart: () => ChartRecord;
  data: () => string;
  clean: () => string;
  // force writes even when the document is unchanged (an explicit save).
  force?: boolean;
}

export interface RefreshResult {
  // Set when this request's save step succeeded. Apply it even when a newer
  // request has started: writes settle in order, so it is the newest stored
  // chart so far.
  stored?: { chart: ChartRecord; clean: string; wrote: boolean };
  // Set only for the newest request: its layout, or why it failed. A
  // superseded request skips the layout call; the newer one lays out.
  layout?: Awaited<ReturnType<typeof desktopApi.LayoutChart>>;
  error?: unknown;
  // Which step failed; set with error.
  failed?: 'save' | 'layout';
}

// refreshFailure says what went wrong in a refresh, or '' if nothing did.
export function refreshFailure(r: RefreshResult): string {
  if (!r.failed) return '';
  return t(r.failed === 'save' ? 'chart.saveFailed' : 'chart.layoutFailed', { error: String(r.error) });
}

export function createChartWriter(): ChartWriter {
  let tail: Promise<unknown> = Promise.resolve();
  let latest = 0;
  let owed = false;
  // stored is the version of each chart this writer last saved.
  const stored = new Map<string, number>();
  // The editor that owns this writer was opened in this epoch; its saves are
  // dropped once it is replaced (chart-conflict.svelte.ts).
  const epoch = currentEpoch();
  const send = async (chart: ChartRecord): Promise<ChartRecord> => {
    const carried = stored.get(chart.id) ?? 0;
    const saved = await saveVersionedChart(carried > chart.version ? { ...chart, version: carried } : chart, epoch);
    stored.set(saved.id, saved.version);
    return saved;
  };
  const write = <T>(save: () => Promise<T>): Promise<T> => {
    const run = tail.then(save, save);
    tail = run.catch(() => undefined);
    return run;
  };
  const begin = () => {
    const request = ++latest;
    return () => request === latest;
  };
  return {
    write,
    begin,
    layoutOwed: () => owed,
    saveChart: (next) => write(() => send(next())),
    sendChart: send,
    recordStored(chart) {
      if (chart.version > (stored.get(chart.id) ?? 0)) stored.set(chart.id, chart.version);
    },
    async refresh(read) {
      const current = begin();
      let saved: RefreshResult['stored'];
      try {
        saved = await write(() =>
          saveChartWhenDocumentChanges(read.chart(), read.data(), read.clean(), send, read.force),
        );
        if (!current()) return { stored: saved };
        const layout = await desktopApi.LayoutChart(saved.chart.id);
        if (!current()) return { stored: saved };
        owed = false;
        return { stored: saved, layout };
      } catch (error) {
        if (current()) owed = true;
        // A refused save is shown by the reload-or-overwrite prompt, and a
        // replaced editor's save has no one to show it to.
        if (error instanceof StaleEditorError || shownByPrompt(error, read.chart().id)) return { stored: saved };
        return current() ? { stored: saved, error, failed: saved ? 'layout' : 'save' } : { stored: saved };
      }
    },
  };
}
