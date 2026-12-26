// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { currentEpoch, saveVersionedChart, shownByPrompt, StaleEditorError } from '../../chart-conflict.svelte';
import { desktopApi } from '../../desktop-api';
import { t } from '../../i18n/i18n.svelte';

// LevelledChartUnreadable reports that levelling stored its result but the
// editor could not read it back. The editor still holds the chart from before
// levelling, so it stays frozen until the chart is opened again (REL-07).
export class LevelledChartUnreadable extends Error {}

// ChartWriter orders one editor's chart writes and layout requests (REL-04).
// Editors save the chart and then ask for its layout on every edit, and two
// such refreshes can overlap. Without it, two writes in flight at once could
// reach the database in either order, leaving the older document stored, and
// a layout answered out of order drew data the user had already changed.
//
// It also holds the text of the stored document, for the editor and for
// auto-save. An editor that kept its own copy learned what a refresh had
// stored only after the layout: an edit taken back before then matched the
// old copy, so it was not stored and leaving did not ask.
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
  // opened notes the chart the editor now holds and the text of its document
  // as stored: on opening, and in a `write` job that stored it other than
  // through this writer, such as levelling. The text is '' when the editor
  // repaired the document, so the next refresh stores it.
  opened(chart: ChartRecord, text: string): void;
  // storedText is the text of the stored document. It is '', which equals no
  // document, while a save is running: until that ends, nobody knows.
  storedText(): string;
  // store saves the document if it differs from the stored one, in write
  // order, and reports whether it did. The getters are read when the write's
  // turn comes, so a queued one saves the newest document and one with
  // nothing new skips its write.
  store(read: StoreInputs): Promise<StoredChart>;
  // begin numbers a layout request. The returned function reports whether it
  // is still the newest one; only the newest result may be applied.
  begin(): () => boolean;
  // refresh stores the document as `store` does, then lays the chart out.
  refresh(read: StoreInputs): Promise<RefreshResult>;
  // layoutOwed reports whether the last refresh failed, so the drawing may be
  // older than the document. A save made outside refresh then asks for one.
  layoutOwed(): boolean;
}

export interface StoreInputs {
  chart: () => ChartRecord;
  data: () => string;
  // force writes even when the document is unchanged (an explicit save).
  force?: boolean;
}

export interface StoredChart {
  // The stored chart when this request's turn ended. A later save may have
  // stored a newer one since; the writer bases every save on the newest.
  chart: ChartRecord;
  wrote: boolean;
}

export interface RefreshResult {
  // Set when this request's save step succeeded. Apply it even when a newer
  // request has started.
  stored?: StoredChart;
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
  // The newest chart this writer knows to be stored, and its document's text.
  let stored: { chart: ChartRecord; text: string } | null = null;
  let saving = false;
  // The editor that owns this writer was opened in this epoch; its saves are
  // dropped once it is replaced (chart-conflict.svelte.ts).
  const epoch = currentEpoch();
  // An editor can stay mounted while another chart is opened.
  const known = (id: string) => (stored?.chart.id === id ? stored : null);
  // Runs inside `write` only, so at most one save is running.
  const send = async (chart: ChartRecord): Promise<ChartRecord> => {
    const newest = known(chart.id)?.chart.version ?? 0;
    saving = true;
    try {
      const saved = await saveVersionedChart(newest > chart.version ? { ...chart, version: newest } : chart, epoch);
      stored = { chart: saved, text: chart.data };
      return saved;
    } finally {
      // SaveChart reports an error only when it stored nothing.
      saving = false;
    }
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
  const store = (read: StoreInputs): Promise<StoredChart> =>
    write(async () => {
      const chart = read.chart();
      const data = read.data();
      const last = known(chart.id);
      if (!read.force && data === last?.text) return { chart: last.chart, wrote: false };
      return { chart: await send({ ...chart, data }), wrote: true };
    });
  return {
    write,
    begin,
    layoutOwed: () => owed,
    saveChart: (next) => write(() => send(next())),
    opened(chart, text) {
      stored = { chart, text };
    },
    storedText: () => (saving || !stored ? '' : stored.text),
    store,
    async refresh(read) {
      const current = begin();
      let saved: RefreshResult['stored'];
      try {
        saved = await store(read);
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
