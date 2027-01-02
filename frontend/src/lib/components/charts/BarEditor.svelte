<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { t } from '../../i18n/i18n.svelte';
  // BarEditor mirrors LineEditor closely — same categories × series
  // grid — but the chart renders as vertical bars. Same data model
  // (categories + named series of values).
  import StatsEditorShell from './_stats_editor_shell.svelte';
  import { aligned } from './_stats_types';
  import Button from '../Button.svelte';
  import { insertAt, ItemKeys, once, RemovedCells, undoToasts } from './undo-restore';
  import TablePager from './TablePager.svelte';

  interface SeriesDef {
    readonly name: string;
    readonly values: readonly (number | null)[];
    readonly color?: string;
  }
  interface BarDoc {
    readonly title?: string;
    readonly x_label?: string;
    readonly y_label?: string;
    readonly categories: readonly string[];
    readonly series: readonly SeriesDef[];
  }

  // Every edit puts a new document here; nothing notices a change inside this
  // one. `$state` would follow each value of a resource histogram by itself
  // (KRN-05). The types refuse such a change in script, but not a plain
  // `bind:value={doc.title}`.
  const offerUndo = undoToasts();
  const categoryKeys = new ItemKeys();
  const seriesKeys = new ItemKeys();
  const removedCells = new RemovedCells<number | null>(null);
  let doc = $state.raw<BarDoc>({
    title: '',
    x_label: '',
    y_label: '',
    categories: [],
    series: [],
  });

  // The table shows part of a large chart at a time. A resource histogram has
  // a value for each resource and day, and a box for every one of them took
  // more memory than the rest of the editor together (KRN-05).
  const CATEGORIES_SHOWN = 50;
  const SERIES_SHOWN = 20;
  let categoryPage = $state(0);
  let seriesPage = $state(0);
  // The page can lie past the end after a removal; then the last one is shown.
  const lastPage = (count: number, size: number) => Math.max(Math.ceil(count / size) - 1, 0);
  const shownCategoryPage = $derived(Math.min(categoryPage, lastPage(doc.categories.length, CATEGORIES_SHOWN)));
  const shownSeriesPage = $derived(Math.min(seriesPage, lastPage(doc.series.length, SERIES_SHOWN)));
  const indexes = (page: number, size: number, count: number) =>
    Array.from({ length: Math.min(size, count - page * size) }, (_, i) => page * size + i);
  const shownCategories = $derived(indexes(shownCategoryPage, CATEGORIES_SHOWN, doc.categories.length));
  const shownSeries = $derived(indexes(shownSeriesPage, SERIES_SHOWN, doc.series.length));

  function withItem<T>(list: readonly T[], index: number, item: T): T[] {
    const next = [...list];
    next[index] = item;
    return next;
  }
  function without<T>(list: readonly T[], index: number): T[] {
    return list.filter((_, i) => i !== index);
  }

  function change(fields: Partial<BarDoc>) {
    doc = { ...doc, ...fields };
  }
  function changeSeries(index: number, fields: Partial<SeriesDef>) {
    change({ series: withItem(doc.series, index, { ...doc.series[index], ...fields }) });
  }

  function addCategory() {
    change({
      categories: [...doc.categories, ''],
      series: doc.series.map((s) => ({ ...s, values: [...aligned(s.values, doc.categories.length), null] })),
    });
    categoryPage = lastPage(doc.categories.length, CATEGORIES_SHOWN);
  }
  function removeCategory(i: number) {
    const { categories, series } = doc;
    const key = categoryKeys.remove(i, categories.length);
    seriesKeys.now(series.length).forEach((column, n) => removedCells.put(key, column, series[n].values?.[i]));
    change({
      categories: without(doc.categories, i),
      series: doc.series.map((s) => ({ ...s, values: without(aligned(s.values, doc.categories.length), i) })),
    });
    offerUndo(t('chart.categoryDeleted'), {
      type: 'info',
      undo: once(() => {
        const back = seriesKeys.now(doc.series.length).map((column) => removedCells.get(key, column));
        categoryKeys.insert(key, i, doc.categories.length);
        change({
          categories: insertAt(doc.categories, categories[i], i),
          series: doc.series.map((s, n) => ({ ...s, values: insertAt(aligned(s.values, doc.categories.length), back[n], i) })),
        });
      }),
    });
  }
  function addSeries() {
    const values = new Array(doc.categories.length).fill(null);
    change({ series: [...doc.series, { name: 'Series ' + (doc.series.length + 1), values }] });
    seriesPage = lastPage(doc.series.length, SERIES_SHOWN);
  }
  function removeSeries(i: number) {
    const removed = doc.series[i];
    const rows = categoryKeys.now(doc.categories.length);
    const key = seriesKeys.remove(i, doc.series.length);
    rows.forEach((row, n) => removedCells.put(row, key, removed.values?.[n]));
    const beyond = (removed.values ?? []).slice(rows.length); // values that have no category
    change({ series: without(doc.series, i) });
    offerUndo(t('chart.seriesDeleted'), {
      type: 'info',
      undo: once(() => {
        const values = [...categoryKeys.now(doc.categories.length).map((row) => removedCells.get(row, key)), ...beyond];
        seriesKeys.insert(key, i, doc.series.length);
        change({ series: insertAt(doc.series, { ...removed, values }, i) });
      }),
    });
  }
</script>

<StatsEditorShell
  headingLabel="Bar Chart"
  initialDoc={{ title: '', x_label: '', y_label: '', categories: [], series: [] } as BarDoc}
  bind:doc
>
  {#snippet dataEditor()}
    <div class="grid grid-cols-1 md:grid-cols-3 gap-4 mb-4">
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">Title</span>
        <input bind:value={() => doc.title, (title) => change({ title })} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">X-axis label</span>
        <input bind:value={() => doc.x_label, (x_label) => change({ x_label })} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">Y-axis label</span>
        <input bind:value={() => doc.y_label, (y_label) => change({ y_label })} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
    </div>

    <div class="flex flex-wrap gap-x-6 gap-y-2 mb-2">
      <TablePager
        bind:page={() => shownCategoryPage, (p) => (categoryPage = p)}
        size={CATEGORIES_SHOWN}
        names={doc.categories}
        shown={t('table.categories.shown')}
        previous={t('table.categories.previous')}
        next={t('table.categories.next')}
      />
      <TablePager
        bind:page={() => shownSeriesPage, (p) => (seriesPage = p)}
        size={SERIES_SHOWN}
        names={doc.series.map((s) => s.name)}
        shown={t('table.series.shown')}
        previous={t('table.series.previous')}
        next={t('table.series.next')}
      />
    </div>
    <div class="overflow-x-auto">
      <table class="text-sm border border-slate-800">
        <thead class="bg-slate-950">
          <tr>
            <th class="p-2 text-left text-[10px] text-slate-500 uppercase border-b border-slate-800">
              Category \ series
            </th>
            {#each shownSeries as i (i)}
              <th class="p-2 border-b border-l border-slate-800 min-w-[140px]">
                <div class="flex items-center gap-1">
                  <input bind:value={() => doc.series[i].name, (name) => changeSeries(i, { name })} aria-label={t('a11y.seriesName', { n: i + 1 })} class="flex-1 bg-transparent text-xs px-1 py-1 focus:bg-slate-800 rounded" />
                  <Button variant="remove" onclick={() => removeSeries(i)} aria-label="Remove series" title="Remove series">×</Button>
                </div>
              </th>
            {/each}
            <th class="p-2 border-b border-l border-slate-800">
              <button onclick={addSeries} class="text-xs bg-slate-800 hover:bg-slate-700 px-2 py-1 rounded">+ Series</button>
            </th>
          </tr>
        </thead>
        <tbody>
          {#each shownCategories as ci (ci)}
            <tr>
              <td class="p-1 border-b border-slate-800 bg-slate-950">
                <div class="flex items-center gap-1">
                  <input bind:value={() => doc.categories[ci], (name) => change({ categories: withItem(doc.categories, ci, name) })} aria-label={t('a11y.categoryName', { n: ci + 1 })} class="flex-1 bg-transparent text-xs px-2 py-1 focus:bg-slate-900 rounded" />
                  <Button variant="remove" class="text-xs" onclick={() => removeCategory(ci)} aria-label="Remove category" title="Remove category">×</Button>
                </div>
              </td>
              {#each shownSeries as si (si)}
                <td class="p-1 border-b border-l border-slate-800">
                  <input
                    type="number"
                    bind:value={
                      () => doc.series[si].values[ci],
                      (value) => changeSeries(si, { values: withItem(doc.series[si].values, ci, value) })
                    }
                    aria-label={t('a11y.seriesValue', { series: doc.series[si].name || t('a11y.seriesName', { n: si + 1 }), category: doc.categories[ci] || t('a11y.categoryName', { n: ci + 1 }) })}
                    class="w-full bg-transparent text-xs px-2 py-1 focus:bg-slate-950 rounded text-right"
                  />
                </td>
              {/each}
              <td class="border-b border-l border-slate-800"></td>
            </tr>
          {/each}
          <tr>
            <td class="p-2 border-t border-slate-800 bg-slate-950">
              <button onclick={addCategory} class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded">+ category</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  {/snippet}
</StatsEditorShell>
