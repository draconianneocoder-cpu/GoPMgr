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
  import { createChartWriter, refreshFailure } from './chart-document';
  import { unlessChartChanged } from '../../chart-conflict.svelte';
  import { onMount, onDestroy, untrack } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { session, goto } from '../../session.svelte';
  import { autosave } from '../../autosave.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import StatsChart from './StatsChart.svelte';
  import ResourceChoice from './ResourceChoice.svelte';
  import { DRAWN_WHOLE, histogramResources, onlyChosen, startingChoice, type ResourceChoice as Choice } from './histogram-resources';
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
  let layout = $state.raw<StatsLayout | null>(null);
  // The histogram generator uses this marker to find and refresh its saved bar chart.
  const isHistogram = $derived(chart?.kind === 'bar' && hasHistogramSource(chart.config));

  // A very large histogram draws only the resources that the user chooses
  // (KRN-05). The choice is not stored: the config is how the generator finds
  // the chart, and generating it again replaces the document.
  const resources = $derived(isHistogram && layout ? histogramResources(layout.series ?? []) : []);
  let choice = $state.raw<Choice | null>(null);
  const chosen = $derived.by(() => {
    if (resources.length <= DRAWN_WHOLE) return null;
    // Every chosen resource may have been renamed or removed since.
    if (choice && (choice.size === 0 || resources.some((r) => choice!.has(r.name)))) return choice;
    return startingChoice(resources);
  });
  const drawn = $derived(layout && chosen ? onlyChosen(layout, resources, chosen) : layout);
  const hasGap = $derived((drawn?.series ?? []).some((s) => (s.values ?? []).includes(null)));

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
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');
  let status = $state('');
  let failure = $state('');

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
  // Set when the editor closes, which can be before its chart is there.
  let closed = false;

  onMount(async () => {
    window.addEventListener('keydown', handleKeyDown);
    if (!session.editingId) return;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (closed) return;
      doc = storedObject(loaded.data, initialDocValue());
      chart = loaded;
    } catch (err: any) {
      if (closed) return;
      loadError = `Could not load this chart: ${err?.message ?? err}`;
      return;
    }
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

  const writer = createChartWriter();

  async function refreshLayout() {
    if (!chart) return;
    failure = '';
    const r = await writer.refresh({ chart: () => chart!, data: () => JSON.stringify(doc) });
    if (r.stored) {
      chart = r.stored.chart;
      if (r.stored.wrote) lastSavedAt = new Date();
    }
    if (r.layout) {
      layout = r.layout.body as StatsLayout;
      // Kept from here on, so that an edit does not change what is drawn.
      if (chosen) choice = chosen;
    }
    failure = refreshFailure(r);
  }


  async function save() {
    if (!chart) return false;
    saving = true;
    status = '';
    failure = '';
    try {
      const data = JSON.stringify(doc);
      const updated = await writer.saveChart(() => ({ ...chart!, data }));
      chart = updated;
      lastSavedAt = new Date();
      status = `Saved at ${new Date().toLocaleTimeString()}.`;
      if (writer.layoutOwed()) void refreshLayout();
      return true;
    } catch (err: any) {
      failure = unlessChartChanged(err, t('chart.saveFailed', { error: String(err) }));
      return false;
    } finally {
      saving = false;
    }
  }

  // Debounced refresh on any doc change. Most editors change the bound `doc`
  // in place, so we watch its serialised form: that reads every value, which
  // makes Svelte follow each one unless the editor keeps `doc` in `$state.raw`
  // and replaces it, as the bar editor does.
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let serialised = $derived(JSON.stringify(doc));
  $effect(() => {
    serialised;
    // Only the document counts here: a save puts a new chart in place.
    if (!untrack(() => chart)) return;
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => void refreshLayout(), 350);
  });

  // Concurrency hardening: cancel pending debounce on unmount.
  // (DEVELOPER_HANDBOOK.md §10.5 — every editor with a setTimeout MUST clean up.)
  onDestroy(() => {
    closed = true;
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
      <ChartHeading kind={headingLabel} name={chart?.title} />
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
    <ChartMessages {status} {failure} />

    <!-- Chart preview -->
    <section class="bg-slate-900 border border-slate-800 rounded-lg p-4">
      {#if drawn}
        {#if chosen}
          <ResourceChoice {resources} bind:chosen={() => chosen, (c) => (choice = c)} />
        {/if}
        {#if chosen?.size === 0}
          <p class="text-sm text-slate-400 text-center py-12">{t('histogram.noneChosen')}</p>
        {:else}
          <StatsChart layout={drawn} height={380} disableAnimation={isHistogram} />
        {/if}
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
