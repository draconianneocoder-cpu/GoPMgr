<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later

Shared editor shell for every Stats-family chart. Handles:

  - Loading the ChartRecord from the backend on mount.
  - Saving (header button + debounced auto-save when the data changes).
  - Calling LayoutChart and feeding the result to StatsChart.
  - Status / error display.

Each kind-specific editor (LineEditor, BarEditor, ...) supplies:

  - `headingLabel`     -- the chart-type name shown in the header
  - `dataEditor`       -- a snippet that renders the kind-specific
                          form fields (series management, items, etc.)
  - parses/serialises its own `doc` shape via the bind:doc prop

The shell is generic over the doc shape because each kind's storage
JSON differs; the doc is treated as an opaque object that gets
JSON.stringified back to db.charts.data.
-->
<script lang="ts" generics="TDoc extends object">
  import { desktopApi } from '../../desktop-api';
  import { storedObject } from '../../stored-object';
  import { createChartWriter } from './chart-document';
  import { unlessChartChanged } from '../../chart-conflict.svelte';
  import { onMount, onDestroy } from 'svelte';
  import { session, goto } from '../../session.svelte';
  import { autosave } from '../../autosave.svelte';
  import Button from '../Button.svelte';
  import StatsChart from './StatsChart.svelte';
  import type { Snippet } from 'svelte';
  import type { StatsLayout } from './_stats_types';
  import { t } from '../../i18n/i18n.svelte';

  let {
    headingLabel,
    initialDoc,
    doc = $bindable<TDoc>(),
    dataEditor,
  }: {
    headingLabel: string;
    initialDoc: TDoc;
    doc?: TDoc;
    dataEditor: Snippet;
  } = $props();

  let chart = $state<ChartRecord | null>(null);
  let layout = $state<StatsLayout | null>(null);
  const hasGap = $derived((layout?.series ?? []).some((s) => (s.values ?? []).includes(null)));
  // The histogram generator uses this marker to find and refresh its saved bar chart.
  let disableAnimation = $derived(chart?.kind === 'bar' && hasHistogramSource(chart.config));

  function hasHistogramSource(rawConfig: string): boolean {
    if (!rawConfig) return false;
    try {
      const config: unknown = JSON.parse(rawConfig);
      return config !== null && typeof config === 'object' && 'source_chart_id' in config
        && typeof config.source_chart_id === 'string' && config.source_chart_id.trim().length > 0;
    } catch {
      return false;
    }
  }

  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  let cleanDocument = '';
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');
  let status = $state('');
  let layoutError = $state('');

  function initialDocValue() {
    return initialDoc;
  }

  // Initialise doc from the prop's current initial value. Editors pass
  // a structurally-complete blank document so the form fields all bind
  // to defined slots.
  if (doc === undefined) {
    doc = initialDocValue();
  }

  function handleKeyDown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault();
      void save();
    }
  }

  let stopAutosave: (() => void) | null = null;

  onMount(async () => {
    window.addEventListener('keydown', handleKeyDown);
    if (!session.editingId) return;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      doc = storedObject(loaded.data, initialDocValue());
      chart = loaded;
    } catch (err: any) {
      loadError = `Could not load this chart: ${err?.message ?? err}`;
      return;
    }
    cleanDocument = JSON.stringify(doc);
    await refreshLayout();
    // Register after load so the baseline snapshot is the saved doc.
    stopAutosave = autosave.register(
      () => JSON.stringify(doc),
      () => save(),
      true,
      () => cleanDocument,
    );
  });

  const writer = createChartWriter();

  async function refreshLayout() {
    if (!chart) return;
    layoutError = '';
    const r = await writer.refresh({ chart: () => chart!, data: () => JSON.stringify(doc), clean: () => cleanDocument });
    if (r.stored) {
      chart = r.stored.chart;
      cleanDocument = r.stored.clean;
      if (r.stored.wrote) lastSavedAt = new Date();
    }
    if (r.layout) layout = r.layout.body as StatsLayout;
    if (r.error) layoutError = r.error instanceof Error ? r.error.message : String(r.error);
  }


  async function save() {
    if (!chart) return false;
    saving = true;
    status = '';
    try {
      const data = JSON.stringify(doc);
      const updated = await writer.saveChart(() => ({ ...chart!, data }));
      chart = updated;
      cleanDocument = data;
      lastSavedAt = new Date();
      status = `Saved at ${new Date().toLocaleTimeString()}.`;
      return true;
    } catch (err: any) {
      status = unlessChartChanged(err, `Save failed: ${err}`);
      return false;
    } finally {
      saving = false;
    }
  }

  // Debounced refresh on any doc change. Editors mutate the bound `doc`
  // object directly; we watch its serialised form ($derived below) so
  // additions and removals at arbitrary depths trigger reactivity,
  // since Svelte 5's $effect wouldn't otherwise see a deep mutation.
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let serialised = $derived(JSON.stringify(doc));
  $effect(() => {
    serialised;
    if (!chart) return;
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => void refreshLayout(), 350);
  });

  // Concurrency hardening: cancel pending debounce on unmount.
  // (DEVELOPER_HANDBOOK.md §10.5 — every editor with a setTimeout MUST clean up.)
  onDestroy(() => {
    window.removeEventListener('keydown', handleKeyDown);
    stopAutosave?.();
    if (debounceTimer) {
      clearTimeout(debounceTimer);
      debounceTimer = null;
    }
  });
</script>

{#if loadError}
  <div class="min-h-screen bg-slate-950 text-slate-200 flex items-center justify-center">
    <div class="text-center space-y-4 px-6">
      <p class="text-sm text-red-400 break-words" role="alert">{loadError}</p>
      <Button variant="primary" size="md" onclick={() => goto('dashboard')}>
        Back to dashboard
      </Button>
    </div>
  </div>
{:else}
<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">{headingLabel}</h1>
    </div>
    <div class="flex items-center gap-3">
      {#if lastSavedAt}
        <span class="text-[10px] text-slate-500 tabular-nums" title="Charts save automatically as you edit">
          Saved {lastSavedAt.toLocaleTimeString()}
        </span>
      {/if}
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
    {#if status}
      <p class="text-xs text-cyan-400" role="status" aria-live="polite">{status}</p>
    {/if}
    {#if layoutError}
      <p class="text-xs text-red-400" role="alert">Layout error: {layoutError}</p>
    {/if}

    <!-- Chart preview -->
    <section class="bg-slate-900 border border-slate-800 rounded-lg p-4">
      {#if layout}
        <StatsChart {layout} height={380} {disableAnimation} />
        <p class="text-xs text-amber-300 mt-2" role="status">{#if hasGap}{t('chart.gap')}{/if}</p>
      {:else}
        <p class="text-sm text-slate-500 text-center py-12" role="status" aria-live="polite">Loading chart...</p>
      {/if}
    </section>

    <!-- Kind-specific data editor -->
    <section class="bg-slate-900 border border-slate-800 rounded-lg p-4">
      {@render dataEditor()}
    </section>
  </main>
</div>
{/if}
