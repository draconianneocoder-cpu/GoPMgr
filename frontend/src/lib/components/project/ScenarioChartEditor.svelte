<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { definedEntries } from '../../desktop-dtos';
  import { desktopApi } from '../../desktop-api';
  import { onDestroy, onMount } from 'svelte';
  import { baselineLabel } from '../../baseline-label';
  import { autosave } from '../../autosave.svelte';
  import { explainTooLarge } from '../../chart-conflict.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { compactJSON, indentJSON } from '../../json-text';
  import { session, goto } from '../../session.svelte';
  import Button from '../Button.svelte';
  import StaleSaveNotice from '../StaleSaveNotice.svelte';
  import { StaleSave } from '../../stale-save.svelte';

  let chart = $state<ScenarioChart | null>(null);
  let scenario = $state<Scenario | null>(null);
  // Names for the raw kind and record IDs that the copy stores. A name that
  // cannot be read leaves the stored value on the page.
  let kindName = $state('');
  let sourceTitle = $state('');
  let baselineTitle = $state('');
  let title = $state('');
  let data = $state('');
  let config = $state('');
  let loading = $state(true);
  let saving = $state(false);
  let comparing = $state(false);
  let promoting = $state(false);
  let baselineName = $state('');
  let variances = $state<Record<string, ScheduleVariance>>({});
  let comparisonLoaded = $state(false);
  let status = $state('');
  let error = $state('');

  // show puts a stored copy into the boxes. Its baseline is only for the
  // backend, which keeps it whatever a save sends, so it is dropped here.
  function show(stored: ScenarioChart) {
    chart = { ...stored, baseline_data: '' };
    title = stored.title;
    data = indentJSON(stored.data || '{}');
    config = indentJSON(stored.config || '{}');
    savedSnapshot = snapshot();
  }

  // What a save would store, for the unsaved-changes guard. A blank title
  // keeps the stored one and surrounding spaces are trimmed, as save does,
  // so the guard sees an edit exactly when saving would change the chart.
  // Indentation is not an edit.
  function snapshot(): string {
    if (!chart) return '';
    return JSON.stringify([title.trim() || chart.title, compactJSON(data || '{}'), compactJSON(config || '{}')]);
  }

  // Registered once the chart loads: navigation, project close and window
  // close then ask before discarding edits. Not timed auto-save, which
  // would save half-typed JSON.
  let stopDirtyGuard: (() => void) | null = null;
  let destroyed = false;
  const stale = new StaleSave();

  // The snapshot of the stored chart. Compare and Promote read the stored
  // chart, so they wait while the editor shows anything else (owner
  // decision 2026-11-24, "Disable until saved").
  let savedSnapshot = $state('');
  let unsaved = $derived(chart !== null && snapshot() !== savedSnapshot);
  onDestroy(() => {
    destroyed = true;
    stopDirtyGuard?.();
  });

  function assertJSON(label: string, raw: string) {
    try {
      JSON.parse(raw || '{}');
    } catch (err: any) {
      throw new Error(`${label} is not valid JSON: ${err?.message ?? err}`);
    }
  }

  function varianceRows(): ScheduleVariance[] {
    return Object.values(variances).sort((a, b) => a.task_id.localeCompare(b.task_id));
  }

  function formatVariance(days: number): string {
    if (Math.abs(days) < 1e-9) return '0.0d';
    return `${days > 0 ? '+' : ''}${days.toFixed(1)}d`;
  }

  onMount(async () => {
    loading = true;
    error = '';
    try {
      if (!session.editingId) throw new Error('No scenario chart selected');
      await showStored(session.editingId);
      void loadScenario(chart!.scenario_id);
      void loadNames(chart!);
    } catch (err: any) {
      error = String(err?.message ?? err);
    } finally {
      loading = false;
    }
  });

  async function showStored(id = chart!.id) {
    show(await desktopApi.GetScenarioChart(id));
    clearComparison();
    stopDirtyGuard?.();
    if (destroyed) return; // closed while loading: nothing to protect
    stopDirtyGuard = autosave.register(
      snapshot,
      async () => {
        if (await persist()) return true;
        throw new Error(error || stale.reason || 'The scenario chart was not saved.');
      },
      false,
    );
  }

  async function rebase() {
    const stored = await desktopApi.GetScenarioChart(chart!.id);
    if (chart) chart.updated_at = stored.updated_at;
  }

  function clearComparison() {
    variances = {};
    comparisonLoaded = false;
  }

  // The parent scenario's name and description are context only, so the
  // editor still works when it cannot be read.
  async function loadScenario(id: string) {
    try {
      scenario = await desktopApi.GetScenario(id);
    } catch {
      scenario = null;
    }
  }

  // Context only, like the scenario's name: each lookup may fail alone.
  async function loadNames(copy: ScenarioChart) {
    const lookup = async (find: () => Promise<string | undefined>, show: (name: string) => void) => {
      try {
        const name = await find();
        if (name) show(name);
      } catch {
        // The stored value stays on the page.
      }
    };
    await Promise.all([
      lookup(
        async () => (await desktopApi.ListChartKinds())?.find((d) => d.kind === copy.kind)?.name,
        (name) => (kindName = name),
      ),
      lookup(
        async () => (await desktopApi.ListChartSummaries(copy.kind))?.find((c) => c.id === copy.source_chart_id)?.title,
        (name) => (sourceTitle = name),
      ),
      lookup(
        async () => {
          if (!copy.source_baseline_id) return undefined;
          const found = (await desktopApi.ListScheduleBaselineSummaries(copy.source_chart_id))?.find((b) => b.id === copy.source_baseline_id);
          return found && baselineLabel(found);
        },
        (name) => (baselineTitle = name),
      ),
    ]);
  }

  // Manual save runs through the guard, so it records what was saved.
  async function save(): Promise<boolean> {
    return autosave.saveRegistered(snapshot);
  }

  async function persist(): Promise<boolean> {
    if (!chart || saving) return false;
    saving = true;
    status = '';
    error = '';
    try {
      assertJSON('Scenario chart data', data);
      assertJSON('Scenario chart config', config);
      const saved = await desktopApi.SaveScenarioChart({
        ...chart,
        title: title.trim() || chart.title,
        data: compactJSON(data || '{}'),
        config: compactJSON(config || '{}'),
      });
      show(saved);
      clearComparison();
      stale.clear();
      status = 'Saved.';
      return true;
    } catch (err: any) {
      if (stale.note(err)) return false;
      const shown: any = explainTooLarge(err);
      error = String(shown?.message ?? shown);
      return false;
    } finally {
      saving = false;
    }
  }

  async function compareToBaseline() {
    if (!chart || comparing || unsaved) return;
    comparing = true;
    status = '';
    error = '';
    const compared = chart;
    try {
      const found = definedEntries(await desktopApi.CompareScenarioChart(compared.id));
      // The chart was saved meanwhile, so this describes the one before.
      if (chart !== compared) return;
      variances = found;
      comparisonLoaded = true;
      status = 'Comparison refreshed.';
    } catch (err: any) {
      error = String(err?.message ?? err);
    } finally {
      comparing = false;
    }
  }

  async function promoteToBaseline() {
    if (!chart || promoting || unsaved) return;
    promoting = true;
    status = '';
    error = '';
    try {
      const name = baselineName.trim();
      if (!name) throw new Error('Baseline name is required');
      const promoted = await desktopApi.PromoteScenarioChartToBaseline(chart.id, name);
      baselineName = '';
      status = `Promoted ${promoted.name}.`;
    } catch (err: any) {
      error = String(err?.message ?? err);
    } finally {
      promoting = false;
    }
  }
</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('project_settings')}>
        &larr; Project Settings
      </Button>
      <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">Scenario chart editor</h1>
    </div>
    <div class="flex flex-wrap gap-2">
      <button
        onclick={compareToBaseline}
        disabled={!chart || comparing || unsaved}
        aria-describedby={unsaved ? 'scenario-unsaved-hint' : undefined}
        class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-2 rounded"
      >
        {comparing ? 'Comparing...' : 'Compare to baseline'}
      </button>
      <button
        onclick={save}
        disabled={!chart || saving}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
      >
        {saving ? 'Saving...' : 'Save scenario edits'}
      </button>
    </div>
  </header>

  <main class="p-6 max-w-6xl mx-auto space-y-5">
    {#if loading}
      <div class="border border-slate-800 rounded bg-slate-900/40 p-4 text-xs uppercase tracking-widest text-slate-500">
        Loading scenario chart
      </div>
    {:else if error && !chart}
      <div class="border border-red-900/70 rounded bg-red-950/30 p-4 text-sm text-red-200" role="alert">
        {error}
      </div>
    {:else if chart}
      <StaleSaveNotice {stale} load={showStored} {rebase} {save} />
      <section class="border border-slate-800 rounded bg-slate-900/40 p-4 space-y-3">
        <div class="grid grid-cols-1 md:grid-cols-4 gap-3 text-xs">
          <div>
            <p class="uppercase tracking-widest text-slate-500">Scenario</p>
            <p class="text-slate-200">{scenario?.name || 'Unavailable'}</p>
            {#if scenario?.description}
              <p class="text-slate-400 mt-0.5">{scenario.description}</p>
            {/if}
          </div>
          <div>
            <p class="uppercase tracking-widest text-slate-500">Kind</p>
            <p class="text-slate-200">{kindName || chart.kind}</p>
          </div>
          <div>
            <p class="uppercase tracking-widest text-slate-500">Source chart</p>
            <p class="text-slate-200 break-words" title={chart.source_chart_id}>{sourceTitle || chart.source_chart_id}</p>
          </div>
          <div>
            <p class="uppercase tracking-widest text-slate-500">Source baseline</p>
            <p class="text-slate-200 break-words" title={chart.source_baseline_id || undefined}>{baselineTitle || (chart.source_baseline_id ? t('scenario.baseline.notFound', { id: chart.source_baseline_id }) : t('scenario.baseline.none'))}</p>
          </div>
        </div>

        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Scenario chart title</span>
          <input
            bind:value={title}
            disabled={saving}
            class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
          />
        </label>
      </section>

      <section class="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Scenario chart data JSON</span>
          <textarea
            bind:value={data}
            disabled={saving}
            rows="22"
            spellcheck="false"
            class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded focus:border-cyan-500 outline-none disabled:opacity-50 font-mono text-[11px] leading-relaxed"
          ></textarea>
        </label>
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Scenario chart config JSON</span>
          <textarea
            bind:value={config}
            disabled={saving}
            rows="22"
            spellcheck="false"
            class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded focus:border-cyan-500 outline-none disabled:opacity-50 font-mono text-[11px] leading-relaxed"
          ></textarea>
        </label>
      </section>

      <section class="border border-slate-800 rounded bg-slate-900/40 p-4 space-y-3">
        <div class="grid grid-cols-1 md:grid-cols-[1fr_auto_auto] gap-2">
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Promoted baseline name</span>
            <input
              bind:value={baselineName}
              disabled={promoting}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
            />
          </label>
          <div class="flex items-end">
            <button
              onclick={promoteToBaseline}
              disabled={!chart || promoting || unsaved || baselineName.trim() === ''}
              aria-describedby={unsaved ? 'scenario-unsaved-hint' : undefined}
              class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded"
            >
              {promoting ? 'Promoting...' : 'Promote to baseline'}
            </button>
          </div>
          <div class="flex items-end">
            <button
              onclick={compareToBaseline}
              disabled={!chart || comparing || unsaved}
              aria-describedby={unsaved ? 'scenario-unsaved-hint' : undefined}
              class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded"
            >
              {comparing ? 'Comparing...' : 'Compare to baseline'}
            </button>
          </div>
        </div>

        {#if unsaved}
          <p id="scenario-unsaved-hint" class="text-xs text-amber-300">
            {t('scenarioChart.saveFirst')}
          </p>
        {/if}
        {#if comparisonLoaded}
          {#if varianceRows().length > 0}
            <div class="grid grid-cols-[1fr_auto_auto] gap-x-3 gap-y-1 text-[11px] text-slate-400">
              <span class="uppercase tracking-widest text-slate-500">Task</span>
              <span class="uppercase tracking-widest text-slate-500">Start</span>
              <span class="uppercase tracking-widest text-slate-500">Finish</span>
              {#each varianceRows() as variance (variance.task_id)}
                <span class="text-slate-300">{variance.task_title || variance.task_id}</span>
                <span class={variance.start_var_days > 0 ? 'text-amber-300' : variance.start_var_days < 0 ? 'text-cyan-300' : 'text-slate-400'}>
                  {formatVariance(variance.start_var_days)}
                </span>
                <span class={variance.finish_var_days > 0 ? 'text-amber-300' : variance.finish_var_days < 0 ? 'text-cyan-300' : 'text-slate-400'}>
                  {formatVariance(variance.finish_var_days)}
                </span>
              {/each}
            </div>
          {:else}
            <p class="text-xs text-slate-500">
              {chart?.source_baseline_id ? 'No baseline variance' : t('scenario.baseline.nothingToCompare')}
            </p>
          {/if}
        {/if}
      </section>

      <div class="flex flex-wrap items-center gap-3">
        <button
          onclick={save}
          disabled={saving}
          class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
        >
          {saving ? 'Saving...' : 'Save scenario edits'}
        </button>
        {#if status}
          <span class="text-xs text-cyan-400">{status}</span>
        {/if}
        {#if error}
          <span class="text-xs text-red-400" role="alert">{error}</span>
        {/if}
      </div>
    {/if}
  </main>
</div>
