<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // MonteCarloPanel simulates the schedule being edited and exports the
  // risk report. Both read the stored chart, so the panel first saves edits
  // auto-save has not recorded yet; if that fails it does not simulate,
  // because the result would describe an older revision. Either can be
  // stopped, and closing the panel stops it.
  import { onDestroy, tick } from 'svelte';
  import { desktopApi } from '../../desktop-api';
  import { normaliseSimulation } from '../../desktop-dtos';
  import { heavyWork } from '../../heavy-work.svelte';
  import { formatNumber, t } from '../../i18n/i18n.svelte';
  import Button from '../Button.svelte';

  let {
    currentChartId,
    saveIfDirty,
  }: {
    /** The chart the editor holds and saves, which the simulation reads. */
    currentChartId: () => string | null;
    /** Saves unrecorded edits; false when the save failed. */
    saveIfDirty: () => Promise<boolean>;
  } = $props();

  let iterations = $state(1000);
  let activity = $state<'run' | 'export' | null>(null);
  // Which of the two the error or notice is about; each is shown by its button.
  let about = $state<'run' | 'export'>('run');
  let result = $state<SimResult | null>(null);
  let error = $state('');
  let notice = $state('');
  let waits = $derived(
    (activity === 'run' && heavyWork.waits('simulation')) || (activity === 'export' && heavyWork.waits('risk_report')),
  );
  let stopRequested = false;

  function message(err: any): string {
    return String(err?.message ?? err);
  }

  // simulate saves the chart and passes it to work, which asks the backend
  // for one simulation. It returns why there is no result: '' when there is
  // one, 'stopped', or the error to show.
  async function simulate(kind: 'run' | 'export', work: (chartId: string, runs: number) => Promise<void>): Promise<string> {
    activity = about = kind;
    stopRequested = false;
    error = '';
    notice = '';
    iterations = Math.max(100, Math.min(10000, Math.floor(Number(iterations) || 1000)));
    try {
      const chartId = currentChartId();
      if (!chartId || !(await saveIfDirty())) return t('cpm.risk.saveFailed');
      if (stopRequested) return 'stopped';
      await work(chartId, iterations);
      return '';
    } catch (err) {
      return message(err).includes('simulation stopped') ? 'stopped' : message(err);
    } finally {
      // The Stop button goes away; keep keyboard focus in the panel.
      const focusStart = document.activeElement?.id === 'monte-carlo-stop';
      activity = null;
      notice = '';
      if (focusStart) {
        await tick();
        document.getElementById(`monte-carlo-${kind}`)?.focus();
      }
    }
  }

  async function run() {
    if (activity) return;
    result = null;
    const problem = await simulate('run', async (chartId, runs) => {
      result = normaliseSimulation(await desktopApi.RunChartMonteCarlo(chartId, runs, 0));
    });
    if (problem === 'stopped') notice = t('cpm.risk.stopped');
    else error = problem;
  }

  async function exportReport() {
    if (activity) return;
    let path = '';
    const problem = await simulate('export', async (chartId, runs) => {
      path = await desktopApi.ExportChartMonteCarloRiskReport(chartId, runs, 0);
    });
    if (path) notice = t('cpm.exportedTo', { path });
    else if (problem === 'stopped') notice = t('cpm.risk.exportStopped');
    else if (problem && !problem.includes('export cancelled')) error = t('cpm.exportFailed', { error: problem });
  }

  // stop can reach the backend before the simulation it is meant for, so
  // the button stays enabled until the simulation has answered.
  function stop() {
    stopRequested = true;
    notice = t('cpm.risk.stopping');
    desktopApi.StopSimulations().catch((err: unknown) => {
      if (activity) error = t('cpm.risk.stopFailed', { error: message(err) });
    });
  }

  // Levelling of this chart may wait for the simulation. Its wait ends first:
  // the backend can handle two calls at once, and levelling would start if
  // the simulation were stopped before it.
  onDestroy(() => {
    if (!activity) return;
    stopRequested = true;
    void desktopApi.StopWaitingWork('levelling').catch(() => {}).then(() => { if (activity) stop(); });
  });

  function oneDecimal(n: number): string {
    return formatNumber(n, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  }

  function days(n: number): string {
    return t('cpm.days', { days: oneDecimal(n) });
  }

  function pct(n: number): string {
    return formatNumber(n, { style: 'percent', maximumFractionDigits: 0 });
  }

  function cdfDomain(result: SimResult): [number, number] {
    const days = [
      ...(result.finish_cdf ?? []).map((point) => point.day),
      result.p50,
      result.p80,
      result.p90,
    ].filter((value) => Number.isFinite(value));
    if (days.length === 0) return [0, 1];
    let min = Math.min(...days);
    let max = Math.max(...days);
    if (Math.abs(max - min) < 1e-9) {
      min -= 0.5;
      max += 0.5;
    }
    return [min, max];
  }

  function cdfX(result: SimResult, day: number): number {
    const [min, max] = cdfDomain(result);
    return 14 + ((day - min) / (max - min)) * 214;
  }

  function cdfY(probability: number): number {
    return 82 - Math.max(0, Math.min(1, probability)) * 64;
  }

  function cdfPath(result: SimResult): string {
    const points = result.finish_cdf ?? [];
    if (points.length === 0) return '';
    return points
      .map((point, i) => `${i === 0 ? 'M' : 'L'} ${cdfX(result, point.day).toFixed(1)} ${cdfY(point.probability).toFixed(1)}`)
      .join(' ');
  }

  function confidenceMarkers(result: SimResult) {
    return [
      { label: 'cpm.risk.p50' as const, day: result.p50, probability: 0.5, stroke: 'stroke-cyan-300', fill: 'fill-cyan-300' },
      { label: 'cpm.risk.p80' as const, day: result.p80, probability: 0.8, stroke: 'stroke-amber-400', fill: 'fill-amber-400' },
      { label: 'cpm.risk.p90' as const, day: result.p90, probability: 0.9, stroke: 'stroke-red-300', fill: 'fill-red-300' },
    ];
  }

  function tornadoRows(): TornadoDriver[] {
    return result?.tornado_drivers ?? [];
  }

  function tornadoMaxScore(): number {
    return tornadoRows().reduce((max, driver) => Math.max(max, driver.score), 0);
  }

  function tornadoBarWidth(driver: TornadoDriver): string {
    const maxScore = tornadoMaxScore();
    const value = maxScore > 0 ? (driver.score / maxScore) * 100 : driver.critical_frequency * 100;
    return `${Math.max(2, Math.min(100, value))}%`;
  }
</script>

{#snippet stopButton()}
  <Button id="monte-carlo-stop" variant="secondary" size="compact" onclick={stop}>{t('cpm.risk.stop')}</Button>
{/snippet}

{#snippet outcome()}
  {#if error}
    <p role="alert" class="mt-2 break-words text-xs text-amber-300">{error}</p>
  {/if}
  <!-- Present while empty, so that a screen reader announces each change. -->
  <p role="status" class={['break-words text-xs text-cyan-300', { 'mt-2': notice }]}>{notice}</p>
{/snippet}

<section aria-labelledby="monte-carlo-title" aria-busy={activity !== null}>
  <h2 id="monte-carlo-title" class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-2">
    {t('cpm.risk.title')}
  </h2>
  <div class="flex items-center gap-2">
    <label class="flex-1">
      <span class="sr-only">{t('cpm.risk.iterations')}</span>
      <input
        type="number"
        min="100"
        max="10000"
        step="100"
        bind:value={iterations}
        class="w-full bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-cyan-500 outline-none"
        title={t('cpm.risk.iterations.hint')}
      />
    </label>
    <Button id="monte-carlo-run" variant="secondary" size="compact" onclick={run} disabled={activity !== null}>
      {#if activity === 'run'}{waits ? t('heavy.waits.short') : t('cpm.risk.running')}{:else}{t('cpm.risk.run')}{/if}
    </Button>
    {#if activity === 'run'}{@render stopButton()}{/if}
  </div>
  <div class="mt-2 h-1.5 overflow-hidden rounded bg-slate-950">
    <div
      class={['h-full rounded bg-cyan-500 transition-all', { 'animate-pulse': activity === 'run' }]}
      style:width={activity === 'run' || result ? '100%' : '0%'}
    ></div>
  </div>
  {#if about === 'run'}{@render outcome()}{/if}
  {#if result}
    <div class="mt-2 p-2 bg-slate-950 rounded text-xs space-y-2">
      <div class="grid grid-cols-3 gap-2">
        <div>
          <div class="text-[10px] uppercase text-slate-500">{t('cpm.risk.p50')}</div>
          <div class="font-mono text-cyan-300">{days(result.p50)}</div>
        </div>
        <div>
          <div class="text-[10px] uppercase text-slate-500">{t('cpm.risk.p80')}</div>
          <div class="font-mono text-amber-300">{days(result.p80)}</div>
        </div>
        <div>
          <div class="text-[10px] uppercase text-slate-500">{t('cpm.risk.p90')}</div>
          <div class="font-mono text-red-300">{days(result.p90)}</div>
        </div>
      </div>
      {#if result.finish_cdf?.length}
        <div class="rounded border border-slate-800 bg-slate-900/50 p-2">
          <div class="flex justify-between text-[10px] uppercase text-slate-500">
            <span>{t('cpm.risk.finishProbability')}</span>
            <span>{t('cpm.risk.sCurve')}</span>
          </div>
          <svg
            class="mt-1 h-28 w-full"
            viewBox="0 0 242 100"
            role="img"
            aria-label={t('cpm.risk.sCurve.label', { from: days(cdfDomain(result)[0]), to: days(cdfDomain(result)[1]) })}
          >
            <line x1="14" y1="82" x2="228" y2="82" class="stroke-slate-700" stroke-width="1" />
            <line x1="14" y1="18" x2="14" y2="82" class="stroke-slate-700" stroke-width="1" />
            <line x1="14" y1="50" x2="228" y2="50" class="stroke-slate-800" stroke-width="1" stroke-dasharray="3 3" />
            <text x="14" y="95" font-size="8" class="fill-slate-400">{days(cdfDomain(result)[0])}</text>
            <text x="228" y="95" font-size="8" class="fill-slate-400" text-anchor="end">{days(cdfDomain(result)[1])}</text>
            <text x="5" y="84" font-size="8" class="fill-slate-400" text-anchor="end">0</text>
            <text x="5" y="21" font-size="8" class="fill-slate-400" text-anchor="end">1</text>
            <path
              d={cdfPath(result)}
              fill="none"
              class="stroke-cyan-400"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
            {#each confidenceMarkers(result) as marker (marker.label)}
              <line
                x1={cdfX(result, marker.day)}
                y1={cdfY(marker.probability)}
                x2={cdfX(result, marker.day)}
                y2="82"
                class={marker.stroke}
                stroke-width="1"
                stroke-dasharray="3 2"
              />
              <circle
                cx={cdfX(result, marker.day)}
                cy={cdfY(marker.probability)}
                r="2.5"
                class={marker.fill}
              />
              <text
                x={cdfX(result, marker.day)}
                y={Math.max(10, cdfY(marker.probability) - 5)}
                font-size="8"
                text-anchor="middle"
                class={marker.fill}
              >{t(marker.label)}</text>
            {/each}
          </svg>
        </div>
      {/if}
      <div class="border-t border-slate-800 pt-2">
        <div class="flex justify-between text-[10px] uppercase text-slate-500">
          <span>{t('cpm.risk.tornado')}</span>
          <span>{t('cpm.risk.runs', { count: result.iterations })}</span>
        </div>
        <div class="mt-1 space-y-1">
          {#if tornadoRows().length}
            {#each tornadoRows() as driver (driver.task_id)}
              <div class="grid grid-cols-[minmax(0,1fr)_4.25rem] items-center gap-2">
                <div class="min-w-0">
                  <div class="flex items-center justify-between gap-2">
                    <span class="truncate font-mono text-slate-300">{driver.task_title || driver.task_id}</span>
                    <span class="font-mono text-slate-400">{driver.score.toFixed(2)}</span>
                  </div>
                  <div class="mt-1 h-1.5 rounded bg-slate-800">
                    <div
                      class="h-full rounded bg-cyan-500"
                      style:width={tornadoBarWidth(driver)}
                    ></div>
                  </div>
                </div>
                <div class="justify-self-end text-right leading-tight">
                  <div class="font-mono text-[10px] text-slate-300">{pct(driver.critical_frequency)}</div>
                  <div class="font-mono text-[10px] text-slate-500">{days(driver.duration_spread)}</div>
                </div>
              </div>
            {/each}
          {:else}
            <div class="min-w-0">
              <p class="text-[10px] text-slate-500">{t('cpm.risk.noDrivers')}</p>
            </div>
          {/if}
        </div>
      </div>
    </div>
    <div class="mt-2 flex items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <Button id="monte-carlo-export" variant="secondary" size="compact" onclick={exportReport} disabled={activity !== null}>
          {#if activity === 'export'}{waits ? t('heavy.waits.short') : t('cpm.risk.exporting')}{:else}{t('cpm.risk.export')}{/if}
        </Button>
        {#if activity === 'export'}{@render stopButton()}{/if}
      </div>
      <span class="text-[10px] text-slate-500">{t('cpm.risk.report')}</span>
    </div>
    {#if about === 'export'}{@render outcome()}{/if}
    <p class="text-[10px] text-slate-500 mt-1">
      {t('cpm.risk.help')}
    </p>
  {:else if !error && !notice}
    <p class="mt-2 text-[10px] text-slate-500">
      {t('cpm.risk.empty')}
    </p>
  {/if}
</section>
