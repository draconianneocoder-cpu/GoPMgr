<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { t } from '../../i18n/i18n.svelte';
  // LineEditor edits a Line chart: a list of x-axis labels (or
  // numbers) and one or more named series of y-values aligned to
  // that x-axis.
  import StatsEditorShell from './_stats_editor_shell.svelte';
  import { aligned } from './_stats_types';
  import Button from '../Button.svelte';
  import { insertAt, ItemKeys, once, RemovedCells, undoToasts } from './undo-restore';

  interface SeriesDef {
    name: string;
    y: (number | null)[];
    color?: string;
    dashed?: boolean;
  }
  interface LineDoc {
    title?: string;
    x_label?: string;
    y_label?: string;
    x_str?: string[]; // category labels
    series: SeriesDef[];
  }

  const offerUndo = undoToasts();
  const rowKeys = new ItemKeys();
  const seriesKeys = new ItemKeys();
  const removedCells = new RemovedCells<number | null>(null);
  let doc = $state<LineDoc>({
    title: '',
    x_label: '',
    y_label: '',
    x_str: [],
    series: [],
  });

  function addX() {
    const points = doc.x_str ?? [];
    for (const s of doc.series) s.y = [...aligned(s.y, points.length), null];
    doc.x_str = [...points, ''];
  }
  function removeX(i: number) {
    const points = [...(doc.x_str ?? [])];
    const key = rowKeys.remove(i, points.length);
    seriesKeys.now(doc.series.length).forEach((column, n) => removedCells.put(key, column, doc.series[n].y?.[i]));
    for (const s of doc.series) s.y = aligned(s.y, points.length).filter((_, idx) => idx !== i);
    doc.x_str = points.filter((_, idx) => idx !== i);
    offerUndo(t('chart.rowDeleted'), {
      type: 'info',
      undo: once(() => {
        const back = seriesKeys.now(doc.series.length).map((column) => removedCells.get(key, column));
        const now = doc.x_str ?? [];
        rowKeys.insert(key, i, now.length);
        doc.series.forEach((s, n) => (s.y = insertAt(aligned(s.y, now.length), back[n], i)));
        doc.x_str = insertAt(now, points[i], i);
      }),
    });
  }
  function addSeries() {
    const n = (doc.x_str ?? []).length;
    doc.series = [...doc.series, { name: 'Series ' + (doc.series.length + 1), y: new Array(n).fill(null) }];
  }
  function removeSeries(i: number) {
    const rows = rowKeys.now((doc.x_str ?? []).length);
    const key = seriesKeys.remove(i, doc.series.length);
    const removed = $state.snapshot(doc.series[i]);
    rows.forEach((row, n) => removedCells.put(row, key, removed.y?.[n]));
    const beyond = (removed.y ?? []).slice(rows.length); // values that have no row
    doc.series = doc.series.filter((_, idx) => idx !== i);
    offerUndo(t('chart.seriesDeleted'), {
      type: 'info',
      undo: once(() => {
        const y = [...rowKeys.now((doc.x_str ?? []).length).map((row) => removedCells.get(row, key)), ...beyond];
        seriesKeys.insert(key, i, doc.series.length);
        doc.series = insertAt(doc.series, { ...removed, y }, i);
      }),
    });
  }
</script>

<StatsEditorShell
  headingLabel="Line Chart"
  initialDoc={{ title: '', x_label: '', y_label: '', x_str: [], series: [] } as LineDoc}
  bind:doc
>
  {#snippet dataEditor()}
    <div class="grid grid-cols-1 md:grid-cols-3 gap-4 mb-4">
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">Title</span>
        <input bind:value={doc.title} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">X-axis label</span>
        <input bind:value={doc.x_label} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">Y-axis label</span>
        <input bind:value={doc.y_label} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
    </div>

    <div class="overflow-x-auto">
      <table class="text-sm border border-slate-800">
        <thead class="bg-slate-950">
          <tr>
            <th class="p-2 text-left text-[10px] text-slate-500 uppercase border-b border-slate-800">
              x \ series
            </th>
            {#each doc.series as _, i (i)}
              <th class="p-2 border-b border-l border-slate-800 min-w-[140px]">
                <div class="flex items-center gap-1">
                  <input bind:value={doc.series[i].name} aria-label={t('a11y.seriesName', { n: i + 1 })} class="flex-1 bg-transparent text-xs px-1 py-1 focus:bg-slate-800 rounded" />
                  <Button variant="remove" onclick={() => removeSeries(i)} aria-label="Remove series" title="Remove series">×</Button>
                </div>
                <label class="flex items-center gap-1 mt-1 text-[10px]">
                  <!-- One-way plus onchange: bind:checked would write `false`
                       into series that omit `dashed` as soon as the editor
                       opened, and the editor would save an untouched chart. -->
                  <input
                    type="checkbox"
                    checked={doc.series[i].dashed ?? false}
                    onchange={(e) => (doc.series[i].dashed = e.currentTarget.checked)}
                  />
                  dashed
                </label>
              </th>
            {/each}
            <th class="p-2 border-b border-l border-slate-800">
              <button onclick={addSeries} class="text-xs bg-slate-800 hover:bg-slate-700 px-2 py-1 rounded">+ Series</button>
            </th>
          </tr>
        </thead>
        <tbody>
          {#each (doc.x_str ?? []) as _, xi}
            <tr>
              <td class="p-1 border-b border-slate-800 bg-slate-950">
                <div class="flex items-center gap-1">
                  <input bind:value={doc.x_str![xi]} aria-label={t('a11y.xPointName', { n: xi + 1 })} class="flex-1 bg-transparent text-xs px-2 py-1 focus:bg-slate-900 rounded" />
                  <Button variant="remove" class="text-xs" onclick={() => removeX(xi)} aria-label="Remove row" title="Remove row">×</Button>
                </div>
              </td>
              {#each doc.series as _, si}
                <td class="p-1 border-b border-l border-slate-800">
                  <input
                    type="number"
                    bind:value={doc.series[si].y[xi]}
                    aria-label={t('a11y.seriesValue', { series: doc.series[si].name || t('a11y.seriesName', { n: si + 1 }), category: doc.x_str?.[xi] || t('a11y.xPointName', { n: xi + 1 }) })}
                    class="w-full bg-transparent text-xs px-2 py-1 focus:bg-slate-950 rounded text-right"
                  />
                </td>
              {/each}
              <td class="border-b border-l border-slate-800"></td>
            </tr>
          {/each}
          <tr>
            <td class="p-2 border-t border-slate-800 bg-slate-950">
              <button onclick={addX} class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded">+ x point</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  {/snippet}
</StatsEditorShell>
