<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // The MSPDI import limit (owner decision 2026-12-01): 100,000 tasks by
  // default, raised at the user's discretion behind a safety warning. Go
  // checks every rule again; this screen only explains and asks.
  import { onMount } from 'svelte';
  import type { ImportLimitsWire } from '../../../bindings/gopmgr/internal/desktop/models';
  import { desktopApi } from '../desktop-api';
  import { formatDate, formatNumber, t } from '../i18n/i18n.svelte';

  let limits = $state<ImportLimitsWire | null>(null);
  let editing = $state(false);
  let chosen = $state(0);
  let acknowledged = $state(false);
  let busy = $state(false);
  let status = $state('');
  let error = $state('');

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

  onMount(async () => {
    try {
      limits = await desktopApi.GetImportLimits();
    } catch (err: unknown) {
      error = t('importLimits.loadFailed', { error: String((err as Error)?.message ?? err) });
    }
  });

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
    busy = true;
    error = '';
    try {
      limits = await desktopApi.SetImportTaskLimit(chosen, 'manual', acknowledged);
      editing = false;
      status = t('importLimits.saved', { tasks: formatNumber(limits.task_limit) });
    } catch (err: unknown) {
      error = t('importLimits.saveFailed', { error: String((err as Error)?.message ?? err) });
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
      error = t('importLimits.saveFailed', { error: String((err as Error)?.message ?? err) });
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
    <p class="text-slate-500">
      {limits.source === 'manual' && limits.set_at
        ? t('importLimits.sourceManual', { date: formatDate(limits.set_at) })
        : t('importLimits.sourceDefault')}
      {t('importLimits.why')}
    </p>

    {#if editing}
      <div class="space-y-3 border-t border-slate-800 pt-3">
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
        <button
          type="button"
          onclick={startEditing}
          class="px-3 py-1 rounded bg-slate-800 hover:bg-slate-700"
        >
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
  {/if}

  <p class="text-cyan-400 empty:hidden" role="status" aria-live="polite">{status}</p>
  {#if error}
    <p class="text-red-400" role="alert">{error}</p>
  {/if}
</section>
