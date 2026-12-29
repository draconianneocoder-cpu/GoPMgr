<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // The MSPDI import limit (owner decision 2026-12-01): 100,000 tasks by
  // default. Any choice above the default requires confirmation of the
  // safety warning. Go also enforces the limit when saving.
  import { onMount } from 'svelte';
  import type { CapacityReportWire, ImportLimitsWire } from '../../../bindings/gopmgr/internal/desktop/models';
  import { desktopApi } from '../desktop-api';
  import { heavyWork } from '../heavy-work.svelte';
  import { formatDate, formatNumber, t } from '../i18n/i18n.svelte';

  let limits = $state<ImportLimitsWire | null>(null);
  let editing = $state(false);
  let chosen = $state(0);
  let acknowledged = $state(false);
  let measuredChoice = $state(0);
  let measuredAcknowledged = $state(false);
  let measuring = $state(false);
  let busy = $state(false);
  let status = $state('');
  let error = $state('');

  const report = $derived<CapacityReportWire | null>(limits?.measurement ?? null);
  const steps = $derived.by(() => {
    if (!limits) return [];
    const out: number[] = [];
    for (let n = limits.min_task_limit; n <= limits.max_task_limit; n += limits.step) out.push(n);
    return out;
  });
  const raising = $derived(limits !== null && chosen > limits.default_task_limit);
  const canApply = $derived(
    limits !== null && !busy && chosen !== limits.task_limit && (!raising || acknowledged),
  );
  const measuredStep = $derived(report?.steps?.find((s) => s.tasks === measuredChoice) ?? null);
  const measuredAboveDefault = $derived(
    limits !== null && measuredStep !== null && measuredStep.tasks > limits.default_task_limit,
  );
  const canApplyMeasured = $derived(
    measuredStep !== null && !busy && !measuring && (!measuredAboveDefault || measuredAcknowledged),
  );

  function message(err: unknown): string {
    return String((err as Error)?.message ?? err);
  }

  // Decimal units, written by Intl so they follow the language.
  function bytes(n: number): string {
    const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'];
    let v = n;
    let u = 0;
    while (v >= 1000 && u < units.length - 1) {
      v /= 1000;
      u++;
    }
    return formatNumber(v, { style: 'unit', unit: units[u], unitDisplay: 'short', maximumFractionDigits: u === 0 ? 0 : 1 });
  }

  function duration(seconds: number): string {
    const unit = (value: number, name: string, digits: number) =>
      formatNumber(value, { style: 'unit', unit: name, unitDisplay: 'short', maximumFractionDigits: digits });
    if (seconds < 1) return unit(seconds * 1000, 'millisecond', 2);
    if (seconds < 120) return unit(seconds, 'second', 0);
    return unit(seconds / 60, 'minute', 0);
  }

  function sourceText(l: ImportLimitsWire): string {
    if (l.source === 'manual' && l.set_at) return t('importLimits.sourceManual', { date: formatDate(l.set_at) });
    if (l.source === 'measured' && l.set_at) return t('importLimits.sourceMeasured', { date: formatDate(l.set_at) });
    return t('importLimits.sourceDefault');
  }

  onMount(async () => {
    try {
      limits = await desktopApi.GetImportLimits();
    } catch (err: unknown) {
      error = t('importLimits.loadFailed', { error: message(err) });
    }
  });

  async function measure() {
    if (measuring || !limits || !limits.measurement_supported) return;
    measuring = true;
    error = '';
    status = '';
    try {
      const r = await desktopApi.MeasureImportCapacity();
      limits = { ...limits, measurement: r };
      measuredChoice = r.steps?.[0]?.tasks ?? 0;
      measuredAcknowledged = false;
      status = r.below_default || !r.steps?.length
        ? t('importLimits.measured')
        : t('importLimits.reportRecommended', { tasks: formatNumber(r.recommended_tasks) });
    } catch (err: unknown) {
      status = '';
      error = t('importLimits.measureFailed', { error: message(err) });
    } finally {
      measuring = false;
    }
  }

  function chooseMeasured(value: number) {
    measuredChoice = value;
    measuredAcknowledged = false;
  }

  async function applyMeasured() {
    if (!canApplyMeasured || !measuredStep) return;
    await save(measuredStep.tasks, 'measured', measuredAcknowledged);
  }

  function startEditing() {
    if (!limits) return;
    chosen = limits.task_limit;
    acknowledged = false;
    status = '';
    error = '';
    editing = true;
  }

  // A new choice needs the warning confirmed again.
  function choose(value: number) {
    chosen = value;
    acknowledged = false;
  }

  async function apply() {
    if (!canApply) return;
    await save(chosen, 'manual', acknowledged);
  }

  async function save(tasks: number, source: string, ack: boolean) {
    busy = true;
    error = '';
    try {
      limits = await desktopApi.SetImportTaskLimit(tasks, source, ack);
      editing = false;
      status = t('importLimits.saved', { tasks: formatNumber(limits.task_limit) });
    } catch (err: unknown) {
      error = t('importLimits.saveFailed', { error: message(err) });
    } finally {
      busy = false;
    }
  }

  async function reset() {
    busy = true;
    error = '';
    try {
      limits = await desktopApi.ResetImportLimits();
      editing = false;
      status = t('importLimits.resetDone', { tasks: formatNumber(limits.task_limit) });
    } catch (err: unknown) {
      error = t('importLimits.saveFailed', { error: message(err) });
    } finally {
      busy = false;
    }
  }
</script>

<section class="p-4 bg-slate-900 border border-slate-800 rounded-lg space-y-3 text-xs" aria-labelledby="import-limits-heading">
  <h2 id="import-limits-heading" class="text-xs font-bold uppercase tracking-widest text-cyan-400">
    {t('importLimits.heading')}
  </h2>

  {#if limits}
    <p class="text-slate-300">
      {t('importLimits.summary', {
        tasks: formatNumber(limits.task_limit),
        assignments: formatNumber(limits.assignment_limit),
        resources: formatNumber(limits.resource_limit),
        links: formatNumber(limits.link_limit),
      })}
    </p>
    <p class="text-slate-500">{sourceText(limits)} {t('importLimits.why')}</p>

    <div class="space-y-2 border-t border-slate-800 pt-3">
      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onclick={measure}
          disabled={measuring || busy || !limits.measurement_supported}
          aria-busy={measuring}
          class="px-3 py-1 rounded bg-slate-800 hover:bg-slate-700 disabled:opacity-50"
        >
          {t('importLimits.measure')}
        </button>
      </div>
      {#if limits.measurement_supported}
        <p class="text-slate-500">{t('importLimits.scope')}</p>
      {:else}
        <p class="text-slate-400">{t('importLimits.measureUnavailable')}</p>
      {/if}

      {#if report}
        <p class="text-slate-400">
          {t('importLimits.reportMemory', { total: bytes(report.total_memory_bytes) })}
          {report.available_known
            ? t('importLimits.reportAvailable', { available: bytes(report.available_memory_bytes) })
            : t('importLimits.reportAvailableUnknown')}
          {t('importLimits.reportCpus', { cpus: formatNumber(report.cpus) })}
        </p>
        <p class="text-slate-400">
          {t('importLimits.reportPerTask', { bytes: bytes(report.bytes_per_task), time: duration(report.seconds_per_task) })}
        </p>
        {#if report.stopped_early === 'memory'}
          <p class="text-amber-300">{t('importLimits.reportStoppedMemory')}</p>
        {:else if report.stopped_early === 'time'}
          <p class="text-amber-300">{t('importLimits.reportStoppedTime')}</p>
        {/if}
        {#if report.superlinear}
          <p class="text-amber-300">{t('importLimits.reportSuperlinear')}</p>
        {/if}
        {#if report.below_default || !report.steps?.length}
          <p class="text-slate-300">{t('importLimits.reportBelowDefault', { tasks: formatNumber(limits.default_task_limit) })}</p>
        {:else}
          <label class="block">
            <span class="font-semibold text-slate-500 uppercase">{t('importLimits.measuredChoice')}</span>
            <select
              value={measuredChoice}
              onchange={(e) => chooseMeasured(Number(e.currentTarget.value))}
              disabled={busy || measuring}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
            >
              {#each report.steps ?? [] as s (s.tasks)}
                <option value={s.tasks}>
                  {t('importLimits.stepRecommended', {
                    tasks: formatNumber(s.tasks),
                    time: duration(s.estimated_seconds),
                  })}{s.slow ? t('importLimits.stepSlow') : ''}
                </option>
              {/each}
            </select>
          </label>
          {#if measuredAboveDefault}
            <div class="rounded border border-amber-700/60 bg-amber-950/30 p-3 space-y-2" role="note" aria-labelledby="import-limits-measured-warning">
              <p id="import-limits-measured-warning" class="font-bold text-amber-300">{t('importLimits.warningTitle')}</p>
              <p class="text-amber-100/90">{t('importLimits.warning')}</p>
              <label class="flex items-start gap-2 text-amber-100">
                <input type="checkbox" bind:checked={measuredAcknowledged} disabled={busy} class="mt-0.5" />
                <span>{t('importLimits.acknowledge')}</span>
              </label>
            </div>
          {/if}
          <button
            type="button"
            onclick={applyMeasured}
            disabled={!canApplyMeasured}
            class="px-3 py-1 rounded bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase disabled:opacity-50"
          >
            {t('importLimits.applyMeasured')}
          </button>
        {/if}
      {/if}
    </div>

    <div class="space-y-2 border-t border-slate-800 pt-3">
      <h3 class="font-semibold text-slate-400">{t('importLimits.manualHeading')}</h3>
      {#if editing}
        <div class="space-y-3">
          <label class="block">
            <span class="font-semibold text-slate-500 uppercase">{t('importLimits.taskLimit')}</span>
            <select
              value={chosen}
              onchange={(e) => choose(Number(e.currentTarget.value))}
              disabled={busy}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
            >
              {#each steps as n (n)}
                <option value={n}>
                  {n === limits.default_task_limit ? t('importLimits.optionDefault', { tasks: formatNumber(n) }) : formatNumber(n)}
                </option>
              {/each}
            </select>
          </label>

          {#if raising}
            <div class="rounded border border-amber-700/60 bg-amber-950/30 p-3 space-y-2" role="note" aria-labelledby="import-limits-warning">
              <p id="import-limits-warning" class="font-bold text-amber-300">{t('importLimits.warningTitle')}</p>
              <p class="text-amber-100/90">{t('importLimits.warning')}</p>
              <label class="flex items-start gap-2 text-amber-100">
                <input type="checkbox" bind:checked={acknowledged} disabled={busy} class="mt-0.5" />
                <span>{t('importLimits.acknowledge')}</span>
              </label>
            </div>
          {/if}

          <div class="flex gap-2">
            <button
              type="button"
              onclick={apply}
              disabled={!canApply}
              class="px-3 py-1 rounded bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase disabled:opacity-50"
            >
              {t('importLimits.apply')}
            </button>
            <button
              type="button"
              onclick={() => (editing = false)}
              disabled={busy}
              class="px-3 py-1 rounded bg-slate-800 hover:bg-slate-700 disabled:opacity-50"
            >
              {t('importLimits.cancel')}
            </button>
          </div>
        </div>
      {:else}
        <div class="flex gap-2">
          <button type="button" onclick={startEditing} class="px-3 py-1 rounded bg-slate-800 hover:bg-slate-700">
            {t('importLimits.change')}
          </button>
          {#if limits.task_limit !== limits.default_task_limit}
            <button
              type="button"
              onclick={reset}
              disabled={busy}
              class="px-3 py-1 rounded bg-slate-800 hover:bg-slate-700 disabled:opacity-50"
            >
              {t('importLimits.reset', { tasks: formatNumber(limits.default_task_limit) })}
            </button>
          {/if}
        </div>
      {/if}
    </div>
  {/if}

  <p class="text-cyan-400" role="status" aria-live="polite">
    {#if measuring}
      {heavyWork.waits('import_measurement') ? t('heavy.waits') : t('importLimits.measuring')}
    {:else}{status}{/if}
  </p>
  {#if error}
    <p class="text-red-400" role="alert">{error}</p>
  {/if}
</section>
