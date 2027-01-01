<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi, type ChartSummary } from '../../desktop-api';
  import { t } from '../../i18n/i18n.svelte';
  import { onMount } from 'svelte';
  // ChartPicker is a self-contained dropdown that lists the charts
  // in the currently-open project and lets the user pick one. Used
  // by DocumentFieldEditor for every FieldChartRef field.
  //
  // Props
  // -----
  //   value          — bound ID of the selected chart (or "")
  //   chartKinds     — optional filter; only charts of these kinds are
  //                    shown. An empty list means "all kinds".
  //
  // The component loads the project's chart list once on mount. We do not
  // subscribe to chart-list mutations because the parent editor is doing
  // one focused edit; refresh on next mount.

  let {
    value = $bindable<string>(''),
    chartKinds = [],
  }: {
    value?: string;
    chartKinds?: readonly string[];
  } = $props();

  let all = $state.raw<ChartSummary[]>([]);
  const charts = $derived(chartKinds.length === 0 ? all : all.filter((c) => chartKinds.includes(c.kind)));
  let loading = $state(true);
  let error = $state('');

  onMount(async () => {
    try {
      all = (await desktopApi.ListChartSummaries('')) ?? [];
    } catch (err: any) {
      error = String(err?.message ?? err);
    } finally {
      loading = false;
    }
  });

  let selectedLabel = $derived(
    value ? charts.find((c) => c.id === value)?.title ?? '(unknown)' : '',
  );
</script>

<div class="space-y-1">
  {#if loading}
    <p class="text-[10px] text-slate-500">Loading charts…</p>
  {:else if error}
    <p class="text-[10px] text-red-400">Error: {error}</p>
  {:else if charts.length === 0}
    <p class="text-[10px] text-slate-500">
      {t('chart.noneFits')}
    </p>
  {:else}
    <select
      bind:value
      class="w-full bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none text-sm"
    >
      <option value="">(none)</option>
      {#each charts as c (c.id)}
        <option value={c.id}>{c.title} · {c.kind}</option>
      {/each}
    </select>
    {#if value && selectedLabel}
      <p class="text-[10px] text-cyan-400">Linked: {selectedLabel}</p>
    {/if}
  {/if}
</div>
