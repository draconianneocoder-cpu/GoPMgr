<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { unlessChartChanged } from '../../chart-conflict.svelte';
  import { desktopApi } from '../../desktop-api';
  import { storedObject } from '../../stored-object';
  import { createChartWriter } from './chart-document';
  // MatrixEditor renders the generic m × n grid chart used for
  // requirements traceability, prioritization matrices, decision
  // matrices, etc.
  //
  // Storage shape:
  //   {
  //     "title": "",
  //     "rows_label": "Requirement",   // axis caption above row headers
  //     "cols_label": "Test Case",     // axis caption above col headers
  //     "rows": ["REQ-001", "REQ-002"],
  //     "cols": ["TC-A", "TC-B"],
  //     "cells": [["x", ""], ["", "x"]]  // [rowIdx][colIdx]
  //   }

  import { onMount, onDestroy } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { insertAt, ItemKeys, once, RemovedCells, undoToasts } from './undo-restore';
  import { autosave } from '../../autosave.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';

  interface MatrixDoc {
    title?: string;
    rows_label?: string;
    cols_label?: string;
    rows: string[];
    cols: string[];
    cells: string[][];
  }

  const offerUndo = undoToasts();
  const rowKeys = new ItemKeys();
  const colKeys = new ItemKeys();
  const removedCells = new RemovedCells('');
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<MatrixDoc>({
    title: '',
    rows_label: '',
    cols_label: '',
    rows: [],
    cols: [],
    cells: [],
  });
  let failure = $state('');
  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');

  // Form inputs for add-row / add-col quick-add.
  let newRow = $state('');
  let newCol = $state('');

  let stopAutosave: (() => void) | null = null;
  // Set when the editor closes, which can be before its chart is there.
  let closed = false;

  onMount(async () => {
    if (!session.editingId) return;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (closed) return;
      doc = storedObject<MatrixDoc>(loaded.data, { title: '', rows_label: '', cols_label: '', rows: [], cols: [], cells: [] });
      chart = loaded;
    } catch (err: any) {
      if (closed) return;
      loadError = `Could not load this chart: ${err?.message ?? err}`;
      return;
    }
    normalize();
    writer.opened(chart, JSON.stringify(doc));
    // Before the first layout: an edit made while that is under way counts.
    stopAutosave = autosave.register(
      () => JSON.stringify(doc),
      () => save(),
      true,
      writer.storedText,
    );
    await refreshLayout();
  });

  onDestroy(() => {
    closed = true;
    stopAutosave?.();
  });

  // Ensure cells is a strict rows × cols rectangle.
  function normalize() {
    const grid: string[][] = [];
    for (let r = 0; r < doc.rows.length; r++) {
      const row: string[] = [];
      for (let c = 0; c < doc.cols.length; c++) {
        row.push(doc.cells[r]?.[c] ?? '');
      }
      grid.push(row);
    }
    doc.cells = grid;
  }

  const writer = createChartWriter();

  async function refreshLayout() {
    if (!chart) return;
    normalize();
    try {
      const stored = await writer.store({ chart: () => chart!, data: () => JSON.stringify(doc) });
      chart = stored.chart;
      if (stored.wrote) lastSavedAt = new Date();
      failure = '';
      // Layout response is just the normalised shape; we already
      // hold an equivalent, so no need to re-bind.
    } catch (err: any) {
      failure = unlessChartChanged(err, t('chart.saveFailed', { error: String(err) }));
    }
  }

  function addRow() {
    const r = newRow.trim();
    if (!r) return;
    doc.rows.push(r);
    doc.cells.push(new Array(doc.cols.length).fill(''));
    doc.rows = [...doc.rows];
    doc.cells = [...doc.cells];
    newRow = '';
    void refreshLayout();
  }
  function removeRow(idx: number) {
    const label = doc.rows[idx];
    const key = rowKeys.remove(idx, doc.rows.length);
    colKeys.now(doc.cols.length).forEach((col, c) => removedCells.put(key, col, doc.cells[idx]?.[c]));
    doc.rows = doc.rows.filter((_, i) => i !== idx);
    doc.cells = doc.cells.filter((_, i) => i !== idx);
    void refreshLayout();
    offerUndo('Row deleted', {
      type: 'info',
      // Put back only this row, its cells lined up with the columns the
      // matrix has now (REL-09).
      undo: once(() => {
        const row = colKeys.now(doc.cols.length).map((col) => removedCells.get(key, col));
        rowKeys.insert(key, idx, doc.rows.length);
        doc.rows = insertAt(doc.rows, label, idx);
        doc.cells = insertAt(doc.cells, row, idx);
        void refreshLayout();
      }),
    });
  }
  function addCol() {
    const c = newCol.trim();
    if (!c) return;
    doc.cols.push(c);
    for (const row of doc.cells) row.push('');
    doc.cols = [...doc.cols];
    doc.cells = [...doc.cells];
    newCol = '';
    void refreshLayout();
  }
  function removeCol(idx: number) {
    const label = doc.cols[idx];
    const key = colKeys.remove(idx, doc.cols.length);
    rowKeys.now(doc.rows.length).forEach((row, r) => removedCells.put(row, key, doc.cells[r]?.[idx]));
    doc.cols = doc.cols.filter((_, i) => i !== idx);
    for (let i = 0; i < doc.cells.length; i++) {
      doc.cells[i] = doc.cells[i].filter((_, c) => c !== idx);
    }
    doc.cells = [...doc.cells];
    void refreshLayout();
    offerUndo('Column deleted', {
      type: 'info',
      // Put back only this column, its cells lined up with the rows the
      // matrix has now (REL-09).
      undo: once(() => {
        const column = rowKeys.now(doc.rows.length).map((row) => removedCells.get(row, key));
        colKeys.insert(key, idx, doc.cols.length);
        doc.cols = insertAt(doc.cols, label, idx);
        doc.cells = doc.cells.map((row, i) => insertAt(row, column[i], idx));
        void refreshLayout();
      }),
    });
  }

  function updateCell(r: number, c: number, value: string) {
    doc.cells[r][c] = value;
  }
  function renameRow(idx: number, value: string) { doc.rows[idx] = value; }
  function renameCol(idx: number, value: string) { doc.cols[idx] = value; }

  async function save() {
    if (!chart) return false;
    saving = true;
    failure = '';
    try {
      normalize();
      const data = JSON.stringify(doc);
      const updated = await writer.saveChart(() => ({ ...chart!, data }));
      chart = updated;
      lastSavedAt = new Date();
      return true;
    } catch (err: any) {
      failure = unlessChartChanged(err, t('chart.saveFailed', { error: String(err) }));
      return false;
    } finally {
      saving = false;
    }
  }
</script>

<svelte:window onkeydown={onSaveKey(save)} />

{#if loadError}
  <div class="min-h-screen bg-slate-950 text-slate-200 flex items-center justify-center">
    <div class="text-center space-y-4 px-6">
      <p class="text-sm text-red-400 break-words" role="alert">{loadError}</p>
      <Button variant="primary" size="md" onclick={() => goto('dashboard')}>
        Back to dashboard
      </Button>
    </div>
  </div>
{:else if !chart}
<ChartLoading kind={t('chart.kind.matrix')} />
{:else}
<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={t('chart.kind.matrix')} name={chart?.title} />
    </div>
    <div class="flex items-center gap-3">
      <SavedAt at={lastSavedAt} />
      <button
        onclick={save}
        disabled={saving}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        {saving ? 'Saving...' : 'Save'}
      </button>
    </div>
  </header>

  <main class="p-6 space-y-6">
    <ChartMessages {failure} />

    <!-- Meta fields -->
    <section class="grid grid-cols-1 md:grid-cols-3 gap-4">
      <label class="block">
        <span class="text-xs font-semibold text-slate-500 uppercase">Title</span>
        <input
          bind:value={doc.title}
          onblur={refreshLayout}
          class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
      <label class="block">
        <span class="text-xs font-semibold text-slate-500 uppercase">Rows axis label</span>
        <input
          bind:value={doc.rows_label}
          onblur={refreshLayout}
          placeholder="e.g. Requirement"
          class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
      <label class="block">
        <span class="text-xs font-semibold text-slate-500 uppercase">Columns axis label</span>
        <input
          bind:value={doc.cols_label}
          onblur={refreshLayout}
          placeholder="e.g. Test Case"
          class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
    </section>

    <!-- Add row / col -->
    <section class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <form onsubmit={(e) => { e.preventDefault(); addRow(); }} class="flex gap-2 items-end">
        <label class="flex-1">
          <span class="text-xs text-slate-500 uppercase">New row</span>
          <input
            bind:value={newRow}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          />
        </label>
        <button class="bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs rounded">+ Row</button>
      </form>
      <form onsubmit={(e) => { e.preventDefault(); addCol(); }} class="flex gap-2 items-end">
        <label class="flex-1">
          <span class="text-xs text-slate-500 uppercase">New column</span>
          <input
            bind:value={newCol}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          />
        </label>
        <button class="bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs rounded">+ Column</button>
      </form>
    </section>

    {#if doc.rows.length === 0 || doc.cols.length === 0}
      <p class="text-sm text-slate-500 text-center py-8">
        Add at least one row and one column to start the matrix.
      </p>
    {:else}
      <div class="overflow-x-auto">
        <table class="border border-slate-800 text-sm">
          <thead class="bg-slate-900">
            <tr>
              <th class="p-2 border-b border-slate-800 text-[10px] text-slate-500 uppercase">
                {doc.rows_label || ''} \ {doc.cols_label || ''}
              </th>
              {#each doc.cols as col, ci (ci)}
                <th class="p-2 border-b border-l border-slate-800 min-w-[120px]">
                  <div class="flex items-center gap-1">
                    <input
                      value={col}
                      oninput={(e) => renameCol(ci, (e.target as HTMLInputElement).value)}
                      onblur={refreshLayout}
                      aria-label="Column name"
                      class="flex-1 bg-transparent text-xs px-2 py-1 rounded focus:bg-slate-800 focus:outline focus:outline-cyan-500"
                    />
                    <Button
                      variant="remove"
                      onclick={() => removeCol(ci)}
                      class="text-xs"
                      aria-label="Remove column" title="Remove column"
                    >
                      ×
                    </Button>
                  </div>
                </th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each doc.rows as row, ri (ri)}
              <tr>
                <td class="p-2 border-b border-slate-800 bg-slate-900 min-w-[160px]">
                  <div class="flex items-center gap-1">
                    <input
                      value={row}
                      oninput={(e) => renameRow(ri, (e.target as HTMLInputElement).value)}
                      onblur={refreshLayout}
                      aria-label="Row name"
                      class="flex-1 bg-transparent text-xs px-2 py-1 rounded focus:bg-slate-800 focus:outline focus:outline-cyan-500"
                    />
                    <Button
                      variant="remove"
                      onclick={() => removeRow(ri)}
                      class="text-xs"
                      aria-label="Remove row" title="Remove row"
                    >
                      ×
                    </Button>
                  </div>
                </td>
                {#each doc.cols as _, ci (ci)}
                  <td class="p-1 border-b border-l border-slate-800">
                    <input
                      value={doc.cells[ri]?.[ci] ?? ''}
                      oninput={(e) => updateCell(ri, ci, (e.target as HTMLInputElement).value)}
                      onblur={refreshLayout}
                      aria-label={`${doc.rows[ri] || 'Row ' + (ri + 1)} by ${doc.cols[ci] || 'Column ' + (ci + 1)}`}
                      class="w-full bg-transparent text-xs px-2 py-1 rounded focus:bg-slate-900 focus:outline focus:outline-cyan-500"
                    />
                  </td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </main>
</div>
{/if}
