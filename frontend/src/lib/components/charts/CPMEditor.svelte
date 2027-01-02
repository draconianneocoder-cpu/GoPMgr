<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { levelledStartText } from '../../local-date';
  // CPMEditor records each activity's Duration. The backend runs the
  // full CPM forward/backward pass (kernel.CalculateCPM) and writes
  // ES/EF/LS/LF/Float plus IsCritical back per node. Critical-path
  // activities are tinted red on the canvas.
  import { onMount, onDestroy } from 'svelte';
  import { session } from '../../session.svelte';
  import LayeredEditorShell from './_layered_editor_shell.svelte';
  import { emptyDurationBoxes } from './no_duration';
  import { LevelledChartUnreadable } from './chart-document';
  import Button from '../Button.svelte';
  import BaselineList from './BaselineList.svelte';
  import { createScheduleBaseline } from './schedule-baseline.svelte';
  import MonteCarloPanel from './MonteCarloPanel.svelte';
  import ScheduleAuditPanel from './ScheduleAuditPanel.svelte';
  import { levelResourcesMessages, splitPreviewMessage } from './leveling_messages';
  import { formatPerformanceIndex } from '../../evm-index';
  import { formatNumber, t } from '../../i18n/i18n.svelte';

  // ----- Scheduling constraints -----
  // The six constraint types that carry a date (the kernel's
  // IsDateConstraint). ASAP and ALAP need none.
  const DATED_CONSTRAINTS = new Set(['SNET', 'SNLT', 'MSO', 'FNET', 'FNLT', 'MFO']);

  // unappliedMessage explains a date constraint the scheduler could not
  // apply (the kernel's ConstraintIssue). An unknown reason from newer data
  // still says the constraint is not applied rather than nothing.
  function unappliedMessage(reason: string | undefined): string {
    switch (reason) {
      case 'invalid_date':
        return t('cpm.constraint.unapplied.invalid_date');
      case 'out_of_range':
        return t('cpm.constraint.unapplied.out_of_range');
      case 'no_start':
        return t('cpm.constraint.unapplied.no_start');
      default:
        return reason ? t('cpm.constraint.unapplied.marker') : '';
    }
  }

  // constraintKey reads a stored constraint as the editor shows it: upper
  // case, with "" and ASAP meaning the default. It only reads: a chart's
  // stored value (which may be lower case from hand-edited data) is
  // rewritten only when the user picks a constraint.
  function constraintKey(stored: string | undefined): string | undefined {
    const key = stored?.trim().toUpperCase();
    return key && key !== 'ASAP' ? key : undefined;
  }

  // setConstraint writes a choice the user made. The select also writes
  // its current value when it mounts; a write that changes nothing the
  // editor shows is ignored, so opening a task never rewrites "ASAP",
  // "asap" or "" (a chart's stored data changes only when the user acts).
  function setConstraint(node: { constraint?: string }, value: string | undefined) {
    if (value === constraintKey(node.constraint)) return;
    node.constraint = value;
  }

  function fmt(n: unknown, digits = 1): string {
    return typeof n === 'number' ? n.toFixed(digits) : '—';
  }

  let shellRef = $state<{
    runLevelling: <T>(level: (chartId: string) => Promise<T>) => Promise<'unsaved' | { result: T; discarded: boolean }>;
    relayout: () => Promise<void>;
    save: () => Promise<boolean>;
    saveIfDirty: () => Promise<boolean>;
    selectNode: (id: string) => boolean;
    hasNode: (id: string) => boolean;
    loadedChartId: () => string | null;
  } | null>(null);

  // ----- Schedule baseline (roadmap item 17) -----
  const baselineChartId = () => shellRef?.loadedChartId() ?? null;
  const baseline = createScheduleBaseline(baselineChartId);
  let baselineBusy = $state(false);
  let baselineMsg = $state('');
  // DEVELOPER_HANDBOOK.md §10.5: every timer must be cleared on destroy.
  let baselineMsgTimer: ReturnType<typeof setTimeout> | null = null;
  let resourceMsgTimer: ReturnType<typeof setTimeout> | null = null;
  onDestroy(() => {
    if (baselineMsgTimer) clearTimeout(baselineMsgTimer);
    if (resourceMsgTimer) clearTimeout(resourceMsgTimer);
  });

  // storedChartId stores the edits shown and returns the chart's ID, for a call
  // that reads the stored chart. It throws, with the reason to show, when they
  // could not be stored: the answer would be about an older chart (REL-112).
  async function storedChartId(): Promise<string> {
    const chartId = baselineChartId();
    if (!chartId || !(await shellRef?.saveIfDirty())) throw new Error(t('chart.editsNotStored'));
    return chartId;
  }

  async function setBaseline() {
    if (baselineBusy || resourceBusy) return;
    baselineBusy = true;
    baselineMsg = failure = '';
    try {
      await desktopApi.SetScheduleBaseline(await storedChartId(), '');
      await baseline.load();
      baselineMsg = t('chart.baselineSet');
      if (baselineMsgTimer) clearTimeout(baselineMsgTimer);
      baselineMsgTimer = setTimeout(() => (baselineMsg = ''), 2500);
    } catch (err: any) {
      failure = String(err?.message ?? err);
    } finally {
      baselineBusy = false;
    }
  }

  function varFmt(days: number): string {
    if (Math.abs(days) < 1e-9) return t('cpm.variance.onPlan');
    return days > 0 ? t('cpm.variance.late', { days: oneDecimal(days) }) : t('cpm.variance.early', { days: oneDecimal(days) });
  }

  // ----- Earned Value (roadmap item 18) -----
  let evm = $state<EVMetrics | null>(null);
  let evmAsOf = $state(''); // YYYY-MM-DD; '' = the previous working day
  let evmError = $state('');
  let evmBusy = $state(false);

  async function computeEVM() {
    if (evmBusy || resourceBusy) return;
    evmBusy = true;
    evmError = '';
    try {
      const loaded = await desktopApi.ComputeScheduleEVM(await storedChartId(), evmAsOf);
      evm = { ...loaded, tasks: loaded.tasks ?? [] };
    } catch (err: any) {
      evm = null;
      evmError = String(err?.message ?? err);
    } finally {
      evmBusy = false;
    }
  }

  function money(n: number): string {
    return n.toLocaleString(undefined, { maximumFractionDigits: 0 });
  }

  // oneDecimal formats a day count with one decimal place in the format locale.
  function oneDecimal(n: number): string {
    return formatNumber(n, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  }

  function syncMinorUnits(node: any, valueKey: 'budgeted_cost' | 'actual_cost', raw: string) {
    const minorKey = valueKey === 'budgeted_cost'
      ? 'budgeted_cost_minor_units'
      : 'actual_cost_minor_units';
    const value = Number(raw || 0);
    node[minorKey] = Number.isFinite(value) ? Math.round(value * 100) : 0;
  }

  // ----- Resource assignments (roadmap item 19) -----
  let stakeholders = $state<Stakeholder[]>([]);
  let resourceBusy = $state(false);
  let resourceMsg = $state('');
  // Why the last baseline, levelling, preview or histogram was not made.
  let failure = $state('');
  // Persistent (not auto-cleared) warning for tasks the leveller could not
  // fit within capacity. resourceWarnTitle holds the full task list for the
  // tooltip when the inline text is truncated.
  let resourceWarn = $state('');
  let resourceWarnTitle = $state('');
  // Leveling heuristic: 'ltf' (least total float, default) or 'edf'
  // (earliest deadline). Passed through to App.LevelChartResources.
  let levelStrategy = $state('ltf');
  // When on, critical-path tasks win resource contention ahead of floating
  // tasks so leveling never delays the critical path.
  let priorityCritical = $state(false);
  // Read-only splitting preview message (activity splitting is analysis-only
  // because a split task can't be stored as a single start pin).
  let splitPreviewMsg = $state('');
  let splitPreviewTitle = $state('');

  async function loadStakeholders() {
    try {
      stakeholders = (await desktopApi.ListStakeholders('')) ?? [];
    } catch {
      stakeholders = []; // suggestions only; free text still works
    }
  }

  function flashResourceMsg(msg: string) {
    resourceMsg = msg;
    if (resourceMsgTimer) clearTimeout(resourceMsgTimer);
    resourceMsgTimer = setTimeout(() => (resourceMsg = ''), 4000);
  }

  function skillTagsText(assignment: { skill_tags?: string[] }): string {
    return (assignment.skill_tags ?? []).join(', ');
  }

  function setSkillTags(assignment: { skill_tags?: string[] }, raw: string) {
    assignment.skill_tags = raw
      .split(',')
      .map((tag) => tag.trim())
      .filter(Boolean);
  }

  // The list as typed, until the box is left: written from the tags at each
  // key, the box lost its last comma and moved the cursor to its end.
  let typedSkills = $state<{ box: string; text: string } | null>(null);

  function seedDurationEstimate(node: any) {
    // Without a duration there is nothing to estimate from: start empty.
    const days = (factor: number) =>
      typeof node.duration === 'number' ? Number((Math.max(0, node.duration) * factor).toFixed(2)) : null;
    node.duration_estimate = {
      optimistic: days(0.8),
      most_likely: days(1),
      pessimistic: days(1.25),
      distribution: 'triangular',
    };
  }

  function clearDurationEstimate(node: any) {
    delete node.duration_estimate;
  }

  async function levelResources() {
    if (!session.editingId || resourceBusy) return;
    resourceBusy = true;
    failure = resourceMsg = '';
    resourceWarn = '';
    resourceWarnTitle = '';
    try {
      // The shell stores this editor's edits first, so levelling reads them,
      // and shows the levelled chart (REL-07).
      const out = await shellRef?.runLevelling((chartId) =>
        desktopApi.LevelChartResources(
          chartId,
          levelStrategy,
          priorityCritical,
          false // CPM editor applies pins only; splitting is applied from the Gantt view
        )
      );
      if (!out || out === 'unsaved') {
        failure = t('cpm.level.saveFirst');
        return;
      }
      // Success flash plus a persistent warning for tasks whose demand
      // exceeds capacity (still overallocated; badges also show it).
      const m = levelResourcesMessages(out.result);
      // The flash is announced; the warning stays until dismissed.
      const discarded = out.discarded ? t('chart.level.editsDiscarded') : '';
      flashResourceMsg([discarded, m.flash].filter(Boolean).join(' '));
      resourceWarn = [discarded, m.warn].filter(Boolean).join(' ');
      resourceWarnTitle = m.warnTitle;
    } catch (err: any) {
      if (err instanceof LevelledChartUnreadable) {
        // The editor stays frozen; say why until the chart is reopened.
        flashResourceMsg(err.message);
        resourceWarn = err.message;
      } else failure = String(err?.message ?? err);
    } finally {
      resourceBusy = false;
    }
  }

  // clearLevelStart removes the start levelling gave a task, then saves and
  // lays the chart out, so the task is scheduled from its links and
  // constraint again straight away (levelling recomputes it on its next run).
  async function clearLevelStart(node: { level_start?: string; level_start_fraction?: number }) {
    if (resourceBusy) return;
    resourceBusy = true;
    try {
      node.level_start = undefined;
      node.level_start_fraction = undefined;
      await shellRef?.relayout();
    } finally {
      resourceBusy = false;
    }
  }

  // previewSplitting reports (read-only) whether interrupting tasks across
  // non-contiguous days would resolve overallocation, without changing the
  // saved schedule. Splitting isn't persisted: a split task can't be stored
  // as the single levelled start the CPM editor applies.
  async function previewSplitting() {
    if (resourceBusy) return;
    resourceBusy = true;
    failure = resourceMsg = '';
    splitPreviewMsg = '';
    splitPreviewTitle = '';
    try {
      const p = await desktopApi.PreviewSplitLeveling(await storedChartId());
      const m = splitPreviewMessage(p);
      splitPreviewMsg = m.msg;
      splitPreviewTitle = m.title;
    } catch (err: any) {
      failure = String(err?.message ?? err);
    } finally {
      resourceBusy = false;
    }
  }

  async function generateHistogram() {
    if (resourceBusy) return;
    resourceBusy = true;
    failure = resourceMsg = '';
    try {
      const chart = await desktopApi.GenerateResourceHistogram(await storedChartId());
      flashResourceMsg(t('cpm.histogramSaved', { title: chart.title }));
    } catch (err: any) {
      failure = String(err?.message ?? err);
    } finally {
      resourceBusy = false;
    }
  }

  onMount(() => {
    void loadStakeholders();
  });

  // The router can reuse this editor instance across chart IDs (same "cpm"
  // view, different session.editingId), so onMount won't re-run. Clear the
  // persistent leveling warning when the edited chart changes so a warning
  // from one schedule never bleeds into another.
  $effect(() => {
    session.editingId;
    failure = resourceMsg = '';
    resourceWarn = '';
    resourceWarnTitle = '';
    splitPreviewMsg = '';
    splitPreviewTitle = '';
  });
</script>

<LayeredEditorShell bind:this={shellRef} chartKind="cpm" headingLabel={t('cpm.title')} onLaidOut={baseline.refresh}>
  {#snippet toolbarExtra(chartId)}
    {#if failure}<span class="text-xs text-red-400" role="alert">{failure}</span>{/if}
    {#if baselineMsg}
      <span class="text-[10px] text-cyan-300">{baselineMsg}</span>
    {/if}
    {#if resourceMsg}
      <span class="text-[10px] text-orange-300" role="status" aria-live="polite">{resourceMsg}</span>
    {/if}
    {#if resourceWarn}
      <button
        type="button"
        class="text-[10px] text-amber-400 hover:text-amber-300"
        title={resourceWarnTitle}
        onclick={() => {
          resourceWarn = '';
          resourceWarnTitle = '';
        }}
      >{t('cpm.resourceWarn.dismiss', { warning: resourceWarn })}</button>
    {/if}
    <select
      bind:value={levelStrategy}
      disabled={resourceBusy}
      title={t('cpm.level.strategy.hint')}
      aria-label={t('cpm.level.strategy')}
      class="text-[10px] bg-slate-800 border border-slate-700 rounded px-1 py-0.5 text-slate-200"
    >
      <option value="ltf">{t('cpm.level.leastFloat')}</option>
      <option value="edf">{t('cpm.level.earliestDeadline')}</option>
    </select>
    <label
      class="text-[10px] text-slate-300 flex items-center gap-1"
      title={t('cpm.level.protectCritical.hint')}
    >
      <input type="checkbox" bind:checked={priorityCritical} disabled={resourceBusy} />
      {t('cpm.level.protectCritical')}
    </label>
    <Button
      variant="secondary"
      size="sm"
      onclick={levelResources}
      disabled={resourceBusy}
      title={t('cpm.level.hint')}
    >
      {t('cpm.level')}
    </Button>
    <Button
      variant="secondary"
      size="sm"
      onclick={previewSplitting}
      disabled={resourceBusy}
      title={t('cpm.previewSplitting.hint')}
    >
      {t('chart.previewSplitting')}
    </Button>
    {#if splitPreviewMsg}
      <span class="text-[10px] text-sky-300" role="status" title={splitPreviewTitle}>{splitPreviewMsg}</span>
    {/if}
    <Button
      variant="secondary"
      size="sm"
      onclick={generateHistogram}
      disabled={resourceBusy}
      title={t('cpm.histogram.hint')}
    >
      {t('cpm.histogram')}
    </Button>
    <Button
      variant="secondary"
      size="sm"
      onclick={setBaseline}
      disabled={baselineBusy || resourceBusy}
      title={t('cpm.baseline.hint')}
    >
      {baseline.count > 0 ? t('cpm.rebaseline', { count: baseline.count }) : t('chart.setBaseline')}
    </Button>
    {#if chartId}
      <BaselineList chartId={chartId} count={baseline.count} problem={baseline.problem} onchange={baseline.load} />
    {/if}
  {/snippet}
  {#snippet nodeContent(data, n)}
    <!-- Critical-path tint overrides the shell's default fill. -->
    {#if data.is_critical}
      <rect
        width={n.width as number}
        height={n.height as number}
        rx="6"
        fill="#7f1d1d"
        opacity="0.6"
      />
    {/if}
    {#if data.constraint_violated}
      <!-- Amber dashed outline + marker: constraint unsatisfiable. -->
      <rect
        width={n.width as number}
        height={n.height as number}
        rx="6"
        fill="none"
        stroke="#f59e0b"
        stroke-width="2"
        stroke-dasharray="4 3"
      />
      <text
        x={(n.width as number) - 12}
        y="16"
        font-size="12"
        font-weight="bold"
        fill="#f59e0b"
      >!</text>
    {:else if data.constraint_unapplied}
      <!-- Dotted outline + marker: a date constraint is not in force. -->
      <rect
        width={n.width as number}
        height={n.height as number}
        rx="6"
        fill="none"
        stroke="#94a3b8"
        stroke-width="1.5"
        stroke-dasharray="1 3"
      />
      <text
        x={(n.width as number) - 12}
        y="16"
        font-size="12"
        font-weight="bold"
        fill="#cbd5e1"
      ><title>{t('cpm.constraint.unapplied.marker')}</title>?</text>
    {/if}
    {#if data.milestone}
      <text
        x={(n.width as number) - 16}
        y={(n.height as number) - 8}
        font-size="10"
        fill="#67e8f9"
      >◆</text>
    {/if}
    {#if (data.percent_complete ?? 0) > 0}
      <!-- Progress strip along the node's bottom edge. -->
      <rect
        x="2"
        y={(n.height as number) - 5}
        width={((n.width as number) - 4) * Math.min(100, Math.max(0, data.percent_complete as number)) / 100}
        height="3"
        rx="1.5"
        fill="#22d3ee"
      />
    {/if}
    {#if data.overallocated}
      <!-- Orange strip on the left edge: a resource is over capacity. -->
      <rect x="0" y="2" width="3" height={(n.height as number) - 4} rx="1.5" fill="#fb923c" />
    {/if}
    <text x="8" y="18" font-size="11" fill="#f1f5f9" font-weight="bold">
      {(data.label as string).length > 22
        ? (data.label as string).slice(0, 21) + '…'
        : data.label as string}
    </text>
    <text x="8" y="34" font-size="9" fill="#cbd5e1">
      {t('cpm.node.durationFloat', { duration: fmt(data.duration), float: fmt(data.float, 2) })}
    </text>
    <text x="8" y="48" font-size="9" fill="#67e8f9">
      {#if data.start_date}
        {data.start_date} → {data.finish_date}
      {:else}
        {t('cpm.node.early', { es: fmt(data.es), ef: fmt(data.ef) })}
      {/if}
    </text>
    <text x="8" y="62" font-size="9" fill="#fbbf24">
      {t('cpm.node.late', { ls: fmt(data.ls), lf: fmt(data.lf) })}
    </text>
    {#if emptyDurationBoxes('cpm', data).length > 0}
      <text x="8" y="73" font-size="9" fill="#fbbf24" font-weight="bold">{t('chart.noDuration')}</text>
    {/if}
  {/snippet}

  {#snippet nodeDetailPanel(node)}
    <label class="block">
      <span class="text-xs text-slate-500 uppercase">{t('cpm.duration')}</span>
      <input
        type="number"
        bind:value={node.duration}
        aria-describedby="cpm-no-duration"
        class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
      />
    </label>
    <p id="cpm-no-duration" class="mt-1 text-[10px] text-amber-300">
      {#if emptyDurationBoxes('cpm', node).length > 0}{t('cpm.noDuration.hint')}{/if}
    </p>
    <div class="mt-3 rounded border border-slate-800 bg-slate-950/40 p-2">
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs text-slate-500 uppercase">{t('cpm.estimate')}</span>
        {#if node.duration_estimate}
          <button
            onclick={() => clearDurationEstimate(node)}
            class="text-[10px] text-slate-500 hover:text-red-300"
          >
            {t('cpm.estimate.clear')}
          </button>
        {:else}
          <button
            onclick={() => seedDurationEstimate(node)}
            class="text-[10px] bg-slate-800 hover:bg-slate-700 px-2 py-1 rounded"
          >
            {t('cpm.estimate.use')}
          </button>
        {/if}
      </div>
      {#if node.duration_estimate}
        <div class="mt-2 grid grid-cols-3 gap-2">
          <label class="block">
            <span class="text-[10px] text-slate-500 uppercase">{t('cpm.estimate.optimistic')}</span>
            <input
              type="number"
              min="0"
              step="0.25"
              bind:value={node.duration_estimate.optimistic}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-[10px] text-slate-500 uppercase">{t('cpm.estimate.likely')}</span>
            <input
              type="number"
              min="0"
              step="0.25"
              bind:value={node.duration_estimate.most_likely}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-[10px] text-slate-500 uppercase">{t('cpm.estimate.pessimistic')}</span>
            <input
              type="number"
              min="0"
              step="0.25"
              bind:value={node.duration_estimate.pessimistic}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-cyan-500 outline-none"
            />
          </label>
        </div>
        <label class="block mt-2">
          <span class="text-[10px] text-slate-500 uppercase">{t('cpm.estimate.distribution')}</span>
          <select
            bind:value={node.duration_estimate.distribution}
            class="w-full mt-1 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-cyan-500 outline-none"
          >
            <option value="triangular">{t('cpm.estimate.triangular')}</option>
            <option value="beta-pert">{t('cpm.estimate.betaPert')}</option>
            <option value="normal">{t('cpm.estimate.normal')}</option>
          </select>
        </label>
        {#if [node.duration_estimate.optimistic, node.duration_estimate.most_likely, node.duration_estimate.pessimistic].some((v) => typeof v !== 'number')}
          <p class="mt-2 text-[10px] text-amber-300">{t('cpm.estimate.empty')}</p>
        {/if}
      {:else}
        <p class="mt-2 text-[10px] text-slate-500">
          {t('cpm.estimate.hint')}
        </p>
      {/if}
    </div>
    <div class="flex gap-2 mt-2">
      <label class="block flex-1">
        <span class="text-xs text-slate-500 uppercase">{t('cpm.percentComplete')}</span>
        <input
          type="number"
          min="0"
          max="100"
          bind:value={node.percent_complete}
          class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
      <label class="flex items-end gap-2 pb-2">
        <!-- One-way plus onchange: bind:checked writes `false` into a task
             stored without `milestone`, so selecting a task saved the chart. -->
        <input
          type="checkbox"
          checked={node.milestone ?? false}
          onchange={(e) => (node.milestone = e.currentTarget.checked)}
          class="accent-cyan-500"
        />
        <span class="text-xs text-slate-500 uppercase">{t('chart.milestone')}</span>
      </label>
    </div>
    <div class="flex gap-2 mt-2">
      <label class="block flex-1">
        <span class="text-xs text-slate-500 uppercase">{t('cpm.budgetedCost')}</span>
        <input
          type="number"
          min="0"
          bind:value={node.budgeted_cost}
          oninput={(e) => syncMinorUnits(node, 'budgeted_cost', (e.target as HTMLInputElement).value)}
          class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
      <label class="block flex-1">
        <span class="text-xs text-slate-500 uppercase">{t('cpm.actualCost')}</span>
        <input
          type="number"
          min="0"
          bind:value={node.actual_cost}
          oninput={(e) => syncMinorUnits(node, 'actual_cost', (e.target as HTMLInputElement).value)}
          class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
    </div>
    <div class="flex gap-2 mt-2">
      <label class="block flex-1">
        <span class="text-xs text-slate-500 uppercase">{t('cpm.actualStart')}</span>
        <input
          type="date"
          bind:value={node.actual_start}
          class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
      <label class="block flex-1">
        <span class="text-xs text-slate-500 uppercase">{t('cpm.actualFinish')}</span>
        <input
          type="date"
          bind:value={node.actual_finish}
          class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
    </div>
    <div class="mt-3">
      <span class="text-xs text-slate-500 uppercase">{t('cpm.assignments')}</span>
      {#each node.assignments ?? [] as assignment, i (i)}
        <div class="mt-1 rounded border border-slate-800 bg-slate-950/40 p-2">
          <div class="flex items-center gap-2">
            <input
              bind:value={assignment.resource}
              autocapitalize="none"
              autocorrect="off"
              spellcheck="false"
              list="cpm-stakeholders"
              placeholder={t('cpm.assignment.resource')}
              aria-label={t('cpm.assignment.resource')}
              class="flex-1 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-cyan-500 outline-none"
            />
            <input
              type="number"
              min="0.1"
              step="0.1"
              bind:value={assignment.units}
              title={t('cpm.assignment.units')}
              aria-label={t('cpm.assignment.units')}
              class="w-16 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-cyan-500 outline-none"
            />
            <Button
              variant="remove"
              class="px-1 text-xs"
              onclick={() => {
                node.assignments = (node.assignments ?? []).filter((_, j) => j !== i);
              }}
              aria-label={t('cpm.assignment.remove')} title={t('cpm.assignment.remove')}
            >✕</Button>
          </div>
          <div class="mt-2 grid grid-cols-3 gap-2">
            <input
              bind:value={assignment.calendar_id}
              autocapitalize="none"
              autocorrect="off"
              spellcheck="false"
              placeholder={t('cpm.assignment.calendar')}
              title={t('cpm.assignment.calendar.hint')}
              aria-label={t('cpm.assignment.calendar')}
              class="bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-cyan-500 outline-none"
            />
            <input
              type="number"
              min="0"
              step="0.1"
              bind:value={assignment.max_units}
              placeholder={t('cpm.assignment.max')}
              title={t('cpm.assignment.max.hint')}
              aria-label={t('cpm.assignment.max')}
              class="bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-cyan-500 outline-none"
            />
            <input
              value={typedSkills?.box === `${node.id} ${i}` ? typedSkills.text : skillTagsText(assignment)}
              oninput={(e) => {
                typedSkills = { box: `${node.id} ${i}`, text: e.currentTarget.value };
                setSkillTags(assignment, e.currentTarget.value);
              }}
              onblur={() => (typedSkills = null)}
              autocapitalize="none"
              autocorrect="off"
              spellcheck="false"
              placeholder={t('cpm.assignment.skills')}
              title={t('cpm.assignment.skills.hint')}
              aria-label={t('cpm.assignment.skills')}
              class="bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-cyan-500 outline-none"
            />
          </div>
        </div>
      {/each}
      <button
        onclick={() => {
          node.assignments = [...(node.assignments ?? []), { resource: '', units: 1 }];
        }}
        class="mt-1 text-xs bg-slate-800 hover:bg-slate-700 px-2 py-1 rounded"
      >
        {t('cpm.assignment.add')}
      </button>
      <datalist id="cpm-stakeholders">
        {#each stakeholders as s (s.id)}
          <option value={s.name}></option>
        {/each}
      </datalist>
    </div>
    {#if node.overallocated}
      <p class="mt-2 p-2 bg-orange-950 border border-orange-600 rounded text-xs text-orange-300">
        {t('cpm.overallocated')}
      </p>
    {/if}
    <label class="block mt-3">
      <span class="text-xs text-slate-500 uppercase">{t('cpm.constraint')}</span>
      <select
        bind:value={() => constraintKey(node.constraint), (v) => setConstraint(node, v)}
        title={t('cpm.constraint.hint')}
        class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
      >
        <option value={undefined}>{t('cpm.constraint.asap')}</option>
        <option value="ALAP">{t('cpm.constraint.alap')}</option>
        <option value="SNET">{t('cpm.constraint.snet')}</option>
        <option value="SNLT">{t('cpm.constraint.snlt')}</option>
        <option value="FNET">{t('cpm.constraint.fnet')}</option>
        <option value="FNLT">{t('cpm.constraint.fnlt')}</option>
        <option value="MSO">{t('cpm.constraint.mso')}</option>
        <option value="MFO">{t('cpm.constraint.mfo')}</option>
      </select>
    </label>
    {#if DATED_CONSTRAINTS.has(constraintKey(node.constraint) ?? '')}
      <label class="block mt-2">
        <span class="text-xs text-slate-500 uppercase">{t('cpm.constraint.date')}</span>
        <input
          type="date"
          bind:value={node.constraint_date}
          class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
    {/if}
    {#if node.constraint_violated}
      <p class="mt-2 p-2 bg-amber-950 border border-amber-600 rounded text-xs text-amber-300">
        {t('cpm.constraint.violated')}
      </p>
    {:else if node.constraint_unapplied}
      <p role="status" class="mt-2 p-2 bg-slate-900 border border-slate-500 rounded text-xs text-slate-200">
        {unappliedMessage(node.constraint_unapplied)}
      </p>
    {/if}
    {#if node.level_start}
      <div class="mt-2 flex items-center justify-between gap-2 text-xs" title={t('cpm.levelStart.hint')}>
        <span class="text-slate-500">{t('cpm.levelStart')}</span>
        <span class="font-mono text-cyan-300">{levelledStartText(node.level_start, node.level_start_fraction)}</span>
        <Button
          variant="secondary"
          size="compact"
          disabled={resourceBusy}
          aria-label={t('cpm.levelStart.clear.label', { label: node.label || node.id })}
          onclick={() => clearLevelStart(node)}
        >{t('cpm.levelStart.clear')}</Button>
      </div>
    {/if}
    <div class="mt-3 p-2 bg-slate-950 rounded text-xs space-y-1">
      {#if node.start_date}
        <div class="flex justify-between">
          <span class="text-slate-500">{t('cpm.startDate')}</span>
          <span class="text-cyan-300 font-mono">{node.start_date}</span>
        </div>
        <div class="flex justify-between border-b border-slate-800 pb-1 mb-1">
          <span class="text-slate-500">{t('cpm.finishDate')}</span>
          <span class="text-cyan-300 font-mono">{node.finish_date}</span>
        </div>
      {/if}
      <div class="flex justify-between">
        <span class="text-slate-500">{t('cpm.es')}</span>
        <span class="text-cyan-300 font-mono">{fmt(node.es)}</span>
      </div>
      <div class="flex justify-between">
        <span class="text-slate-500">{t('cpm.ef')}</span>
        <span class="text-cyan-300 font-mono">{fmt(node.ef)}</span>
      </div>
      <div class="flex justify-between">
        <span class="text-slate-500">{t('cpm.ls')}</span>
        <span class="text-amber-300 font-mono">{fmt(node.ls)}</span>
      </div>
      <div class="flex justify-between">
        <span class="text-slate-500">{t('cpm.lf')}</span>
        <span class="text-amber-300 font-mono">{fmt(node.lf)}</span>
      </div>
      <div class="flex justify-between border-t border-slate-800 pt-1 mt-1">
        <span class="text-slate-500">{t('cpm.float')}</span>
        <span class="font-mono" class:text-red-400={node.is_critical} class:text-cyan-300={!node.is_critical}>
          {node.is_critical ? t('cpm.float.critical', { float: fmt(node.float, 2) }) : fmt(node.float, 2)}
        </span>
      </div>
      {#if baseline.variances[node.id]}
        {@const v = baseline.variances[node.id]}
        <div class="border-t border-slate-800 pt-1 mt-1 space-y-1">
          {#if v.baseline_start}
            <div class="flex justify-between">
              <span class="text-slate-500">{t('cpm.baseline')}</span>
              <span class="text-slate-400 font-mono">{v.baseline_start} → {v.baseline_finish}</span>
            </div>
          {/if}
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.startVsBaseline')}</span>
            <span
              class="font-mono"
              class:text-red-400={v.start_var_days > 1e-9}
              class:text-emerald-400={v.start_var_days < -1e-9}
              class:text-slate-400={Math.abs(v.start_var_days) <= 1e-9}
            >{varFmt(v.start_var_days)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.finishVsBaseline')}</span>
            <span
              class="font-mono"
              class:text-red-400={v.finish_var_days > 1e-9}
              class:text-emerald-400={v.finish_var_days < -1e-9}
              class:text-slate-400={Math.abs(v.finish_var_days) <= 1e-9}
            >{varFmt(v.finish_var_days)}</span>
          </div>
        </div>
      {/if}
    </div>
    <p class="text-[10px] text-slate-500 mt-2">
      {t('cpm.help')}
    </p>
  {/snippet}

  {#snippet asideExtra()}
    <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-2">
      {t('cpm.evm.title')}
    </h2>
    <div class="flex items-center gap-2">
      <input
        type="date"
        bind:value={evmAsOf}
        title={t('cpm.evm.statusDate')}
        aria-label={t('cpm.evm.statusDate')}
        class="flex-1 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-cyan-500 outline-none"
      />
      <Button variant="secondary" size="compact" onclick={computeEVM} disabled={evmBusy || resourceBusy}>
        {evmBusy ? t('cpm.evm.computing') : t('cpm.evm.compute')}
      </Button>
    </div>
    {#if evmError}
      <p class="mt-2 text-xs text-amber-300" role="alert">{evmError}</p>
    {/if}
    {#if evm}
      <div class="mt-2 p-2 bg-slate-950 rounded text-xs space-y-1">
        {#if evm.status_date}
          <p class="text-slate-400">{t('cpm.evm.through', { date: evm.status_date })}</p>
        {/if}
        <div class="grid grid-cols-2 gap-x-4 gap-y-1">
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.bac')}</span>
            <span class="font-mono text-slate-300">{money(evm.bac)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.pv')}</span>
            <span class="font-mono text-slate-300">{money(evm.pv)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.ev')}</span>
            <span class="font-mono text-slate-300">{money(evm.ev)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.ac')}</span>
            <span class="font-mono text-slate-300">{money(evm.ac)}</span>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-x-4 gap-y-1 border-t border-slate-800 pt-1 mt-1">
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.sv')}</span>
            <span class="font-mono" class:text-red-400={evm.sv < 0} class:text-emerald-400={evm.sv > 0} class:text-slate-300={evm.sv === 0}>{money(evm.sv)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.cv')}</span>
            <span class="font-mono" class:text-red-400={evm.cv < 0} class:text-emerald-400={evm.cv > 0} class:text-slate-300={evm.cv === 0}>{money(evm.cv)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.spi')}</span>
            <span class="font-mono" class:text-red-400={evm.spi_defined && evm.spi < 1} class:text-emerald-400={evm.spi_defined && evm.spi >= 1} class:text-slate-300={!evm.spi_defined}>{formatPerformanceIndex(evm.spi, evm.spi_defined)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.cpi')}</span>
            <span class="font-mono" class:text-red-400={evm.cpi_defined && evm.cpi < 1} class:text-emerald-400={evm.cpi_defined && evm.cpi >= 1} class:text-slate-300={!evm.cpi_defined}>{formatPerformanceIndex(evm.cpi, evm.cpi_defined)}</span>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-x-4 gap-y-1 border-t border-slate-800 pt-1 mt-1">
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.eac')}</span>
            <span class="font-mono text-slate-300">{money(evm.eac)}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-slate-500">{t('cpm.evm.etc')}</span>
            <span class="font-mono text-slate-300">{money(evm.etc)}</span>
          </div>
          <div class="flex justify-between col-span-2">
            <span class="text-slate-500">{t('cpm.evm.vac')}</span>
            <span class="font-mono" class:text-red-400={evm.vac < 0} class:text-emerald-400={evm.vac > 0} class:text-slate-300={evm.vac === 0}>{money(evm.vac)}</span>
          </div>
        </div>
      </div>
      <p class="text-[10px] text-slate-500 mt-1">
        {t('cpm.evm.help')}
      </p>
    {/if}

    {#if session.editingId}
      <!-- Keyed: a chart switch starts fresh panels, so results of one
           chart never stay beside another, and stops a simulation. -->
      {#key session.editingId}
      <div class="border-t border-slate-800 mt-4 pt-4">
        <MonteCarloPanel
          currentChartId={() => shellRef?.loadedChartId() ?? null}
          saveIfDirty={() => shellRef?.saveIfDirty() ?? Promise.resolve(false)}
        />
      </div>
      <div class="border-t border-slate-800 mt-4 pt-4">
        <ScheduleAuditPanel
          currentChartId={() => shellRef?.loadedChartId() ?? null}
          saveIfDirty={() => shellRef?.saveIfDirty() ?? Promise.resolve(false)}
          selectTask={(id) => shellRef?.selectNode(id) ?? false}
          taskExists={(id) => shellRef?.hasNode(id) ?? false}
        />
      </div>
      {/key}
    {/if}
  {/snippet}
</LayeredEditorShell>
