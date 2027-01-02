<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { newItemID } from '../../item-id';
  import { storedObject } from '../../stored-object';
  import { createChartWriter, LevelledChartUnreadable, refreshFailure } from './chart-document';
  // GanttEditor: the first-class Gantt chart kind. Shares the
  // layered/CPM data model ({nodes, edges}); the backend computes the
  // full schedule (typed links + lag, constraints, overallocation,
  // anchored dates) via dag.LayoutGantt[Scheduled]. The editor is an
  // editable task grid on the left and a scaled bar canvas on the
  // right with dependency arrows, critical colouring, progress
  // overlay, and baseline ghost bars.
  import { onMount, onDestroy } from 'svelte';
  import { session, goto } from '../../session.svelte';
  import { autosave } from '../../autosave.svelte';
  import { separateRepeatedIDs } from './repeated-ids';
  import { once, refuseUndo, restoreNode, undoToasts } from './undo-restore';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import GanttBars from './GanttBars.svelte';
  import BaselineList from './BaselineList.svelte';
  import { DrawnArea } from './drawn-area.svelte';
  import { createScheduleBaseline } from './schedule-baseline.svelte';
  import { GANTT_ROW_H as rowH, type GanttLayout, type GanttRow } from './gantt_geometry';
  import { splitLevelStatus, splitPreviewMessage } from './leveling_messages';
  import { formatList, t } from '../../i18n/i18n.svelte';
  import SavedAt from './SavedAt.svelte';
  import { unreadLinks, unreadLinksMessage } from './link-labels';

  // Link-label syntax samples. They are input syntax, not text to translate.
  const LINK_TYPE_EXAMPLE = 'FS';
  const LINK_LAG_EXAMPLE = 'FS+1';

  interface GNode {
    id: string;
    label: string;
    duration?: number | null;
    milestone?: boolean;
    percent_complete?: number;
    [k: string]: unknown;
  }
  interface GDoc {
    nodes: GNode[];
    edges: { from: string; to: string; label?: string }[];
  }

  const offerUndo = undoToasts();
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<GDoc>({ nodes: [], edges: [] });
  // Only replaced whole, so its rows need not be followed one by one.
  let layout = $state.raw<GanttLayout>({ rows: [], deps: [], horizon: 0, anchored: false });
  // The layout's annotated document says when the schedule changed since
  // levelling; the editor keeps its own stored document.
  let levellingStale = $state(false);
  let capacityUnread = $state(false);
  let staleDismissed = $state(false);
  const baselineChartId = $derived(chart?.id ?? null);
  const baseline = createScheduleBaseline(() => baselineChartId);
  let status = $state('');
  let failure = $state('');
  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');
  // Until the chart's first layout is there, or has failed.
  let opening = $state(true);
  let pxPerDay = $state(28);
  // DEVELOPER_HANDBOOK.md §10.5: every timer must be cleared on destroy.
  let statusTimer: ReturnType<typeof setTimeout> | null = null;

  function clearStatusAfter(delayMs: number) {
    if (statusTimer) clearTimeout(statusTimer);
    statusTimer = setTimeout(() => {
      status = '';
      statusTimer = null;
    }, delayMs);
  }

  async function loadChart() {
    if (!session.editingId) return;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (destroyed) return;
      showChart(loaded);
    } catch (err: any) {
      if (destroyed) return;
      loadError = t('chart.loadFailed', { error: String(err?.message ?? err) });
      return;
    }
    // Before the first layout: an edit made while that is under way counts.
    stopAutosave = autosave.register(
      () => JSON.stringify(doc),
      () => save('registered'),
      true,
      writer.storedText,
    );
    await refreshLayout();
    if (destroyed) return;
    opening = false;
    void baseline.load();
  }

  // showChart makes `loaded` the chart this editor holds, shows and has saved.
  // It throws, and changes nothing, if the stored data is damaged.
  function showChart(loaded: ChartRecord) {
    const stored = storedObject<GDoc>(loaded.data, { nodes: [], edges: [] });
    const repaired = separateRepeatedIDs(stored.nodes, 'n', (node) => node.label, { linked: true });
    doc = stored;
    chart = loaded;
    // Empty for a repaired chart, so the next refresh stores it.
    writer.opened(chart, repaired ? '' : JSON.stringify(doc));
  }

  const writer = createChartWriter();

  // Reports whether the chart saved; a newer refresh draws its own layout.
  async function refreshLayout(source: 'manual' | 'registered' = 'manual'): Promise<boolean> {
    if (!chart) return false;
    status = '';
    const r = await writer.refresh({ chart: () => chart!, data: () => JSON.stringify(doc) });
    if (r.stored) {
      chart = r.stored.chart;
      if (r.stored.wrote) lastSavedAt = new Date();
    }
    failure = refreshFailure(r);
    // Let the navigation prompt report this save's cause instead of a generic refusal.
    if (source === 'registered' && r.failed === 'save') throw r.error;
    if (failure) return false;
    if (r.layout) {
      const body = r.layout.body as { layout: GanttLayout; doc?: { levelling_stale?: boolean } };
      layout = body.layout;
      levellingStale = !!body.doc?.levelling_stale;
      capacityUnread = !!r.layout.capacity_unread;
      if (!levellingStale) staleDismissed = false;
      void baseline.compare();
    }
    return !!r.stored;
  }

  async function save(source: 'manual' | 'registered' = 'manual') {
    saving = true;
    try {
      const saved = await refreshLayout(source);
      if (saved && !failure) {
        status = t('chart.saved');
        clearStatusAfter(2000);
      }
      return saved;
    } finally {
      saving = false;
    }
  }

  // storeEdits stores the edits shown, for a call that reads the stored chart,
  // and reports whether it holds them now. `failure` says why not: the answer
  // would be about an older chart (REL-112).
  async function storeEdits(): Promise<boolean> {
    if (JSON.stringify(doc) === writer.storedText() || (await refreshLayout())) return true;
    failure ||= t('chart.editsNotStored');
    return false;
  }

  async function setBaseline() {
    const chartId = baselineChartId;
    if (!chartId || saving || levelling) return;
    saving = true;
    failure = '';
    try {
      if (!(await storeEdits())) return;
      await desktopApi.SetScheduleBaseline(chartId, '');
      await baseline.load();
      status = t('chart.baselineSet');
      clearStatusAfter(2000);
    } catch (err: any) {
      failure = String(err?.message ?? err);
    } finally {
      saving = false;
    }
  }

  // previewSplit reports (read-only) whether interrupting tasks across
  // non-contiguous days would resolve overallocation, without changing the
  // saved schedule — the non-destructive counterpart to levelSplit.
  async function previewSplit() {
    if (!chart || saving || levelling) return;
    saving = true;
    status = '';
    failure = '';
    try {
      if (!(await storeEdits())) return;
      const p = await desktopApi.PreviewSplitLeveling(chart.id);
      status = splitPreviewMessage(p).msg;
      clearStatusAfter(4000);
    } catch (err: any) {
      failure = String(err?.message ?? err);
    } finally {
      saving = false;
    }
  }

  // levelling is set while levelSplit runs. Adding tasks is disabled and the
  // task grid and bars are inert, because levelling replaces the document
  // and an edit made meanwhile could not be kept (REL-07).
  let levelling = $state(false);
  let destroyed = false;
  // A note from levelling that must outlast `status`, which every save
  // clears: an edit made while it ran was not kept, or the levelled chart
  // could not be read back. Shown until dismissed or the next levelling.
  let levelNote = $state('');

  // levelSplit runs resource leveling with activity splitting on this chart
  // and shows the result, so split tasks render as interrupted bars. The
  // split working-day runs are persisted on each node as work_segments.
  async function levelSplit() {
    if (!chart || saving || levelling) return;
    saving = true;
    levelling = true;
    status = '';
    failure = '';
    levelNote = '';
    // Stays set when the levelled chart cannot be read back: this editor
    // would then save its older chart over the levelling, so it stays frozen
    // until the chart is opened again.
    let unreadable = false;
    try {
      // Store this editor's edits first, so levelling reads them.
      if (!(await refreshLayout())) {
        failure ||= t('cpm.level.saveFirst');
        return;
      }
      const id = chart.id;
      const before = JSON.stringify(doc);
      // Levelling and the read of its result are one write in this editor's
      // queue, so a save asked for meanwhile runs after it and saves the
      // levelled chart, which stores nothing new, instead of being refused
      // as a change made elsewhere. Nothing in this job may queue on the
      // writer: it would wait for the job itself.
      const out = await writer.write(async () => {
        // The user left while the edits were stored: do not change the chart.
        if (destroyed) return null;
        const res = await desktopApi.LevelChartResources(id, 'ltf', false, true /* allow splitting */);
        let discarded = false;
        try {
          const levelled = await desktopApi.GetChart(id);
          // A replaced editor shows nothing more.
          if (destroyed) return { res, discarded, shown: false };
          discarded = JSON.stringify(doc) !== before;
          showChart(levelled);
        } catch (err) {
          unreadable = true;
          throw new LevelledChartUnreadable(t('chart.level.reloadFailed', { error: String((err as Error)?.message ?? err) }));
        }
        return { res, discarded, shown: true };
      });
      if (!out?.shown) return;
      await refreshLayout();
      if (out.discarded) levelNote = t('chart.level.editsDiscarded');
      status = splitLevelStatus(out.res);
      clearStatusAfter(4000);
    } catch (err: any) {
      // The editor stays frozen when unreadable; say why until it is reopened.
      if (err instanceof LevelledChartUnreadable) levelNote = err.message;
      else failure = String(err?.message ?? err);
    } finally {
      saving = false;
      levelling = unreadable;
    }
  }

  // onEdit handles any manual change to the schedule. It keeps the split
  // work_segments levelling saved: the schedule uses them while they still
  // fit the task and draws split bars only then (kernel.RebuildSplitDays),
  // and an edit that changes a levelling input shows the stale-levelling
  // note. Clearing them here lost the levelled plan on any edit, a rename
  // included.
  function onEdit() {
    void refreshLayout();
  }

  function addTask() {
    // Never a deleted task's ID: baselines match tasks by ID, so the new task
    // would be compared with the deleted one's dates.
    doc.nodes.push({ id: newItemID('n'), label: t('chart.newTask'), duration: 1, percent_complete: 0 });
    onEdit();
  }

  function deleteTask(id: string) {
    const index = doc.nodes.findIndex((n) => n.id === id);
    if (index < 0) return;
    const task = $state.snapshot(doc.nodes[index]);
    const links = $state.snapshot(doc.edges.filter((e) => e.from === id || e.to === id));
    doc.nodes = doc.nodes.filter((n) => n.id !== id);
    doc.edges = doc.edges.filter((e) => e.from !== id && e.to !== id);
    if (linkFrom === id) linkFrom = '';
    if (linkTo === id) linkTo = '';
    onEdit();
    offerUndo(t('chart.taskDeleted'), {
      type: 'info',
      // Put back only this task and its links, keeping later edits and a
      // later levelling run (REL-09). A newer task given the same ID wins.
      undo: once(() => {
        const r = restoreNode(doc.nodes, doc.edges, task, index, links);
        if (r.outcome !== 'restored') return refuseUndo(r.outcome);
        doc.nodes = r.nodes;
        doc.edges = r.edges;
        void refreshLayout();
      }),
    });
  }

  // Link editing
  let linkFrom = $state('');
  let linkTo = $state('');
  let linkLabel = $state('');

  const canLink = $derived(
    !!linkFrom && !!linkTo && linkFrom !== linkTo && !doc.edges.some((e) => e.from === linkFrom && e.to === linkTo),
  );

  function addLink() {
    if (!canLink) return;
    doc.edges.push({ from: linkFrom, to: linkTo, label: linkLabel || undefined });
    linkLabel = '';
    onEdit();
  }

  function deleteLink(i: number) {
    doc.edges = doc.edges.filter((_, j) => j !== i);
    onEdit();
  }

  // Found by ID and not by searching: each table row and link that searches
  // the tasks follows every one it passes (MI-10).
  const nodeById = $derived(new Map(doc.nodes.map((n) => [n.id, n])));

  function labelFor(id: string): string {
    return nodeById.get(id)?.label ?? id;
  }

  // The table and the list of links build only the rows in and near the
  // window, and those that Tab needs (MI-10).
  const tableArea = new DrawnArea();
  let focusedTask = $state('');
  const drawnTasks = $derived(
    tableArea.tabRows(layout.rows.length, rowH, focusedTask ? layout.rows.findIndex((r) => r.id === focusedTask) : -1),
  );
  const LINK_H = 30;
  const linkArea = new DrawnArea();
  let focusedLink = $state(-1);
  const drawnLinks = $derived(linkArea.tabRows(doc.edges.length, LINK_H, focusedLink));

  const withoutDuration = $derived(layout.rows.filter((r) => r.no_duration).length);
  const unread = $derived(unreadLinks(doc.edges, layout.deps));

  // The bar canvas is a visual view of data that is fully editable in the
  // task grid on the left, so it stays a labelled image rather than a second
  // set of tab stops. Give it a description that summarises the schedule, and
  // a per-bar <title> so pointer users get a tooltip identifying each bar.
  const ganttSummary = $derived.by(() => {
    const n = layout.rows.length;
    const critical = layout.rows.filter((r) => r.is_critical).length;
    const days = Math.max(0, Math.ceil(layout.horizon));
    const counts = { tasks: t('gantt.summary.tasks', { count: n }), days: t('gantt.summary.days', { count: days }) };
    return critical > 0 ? t('gantt.summary.critical', { ...counts, critical }) : t('gantt.summary', counts);
  });

  function barTitle(r: GanttRow): string {
    const parts = [r.label || t('gantt.bar.untitled')];
    if (r.no_duration) {
      parts.push(t('gantt.bar.noDuration', { day: r.es }));
    } else if (r.milestone) {
      parts.push(t('gantt.bar.milestone', { day: r.es }));
    } else {
      parts.push(t('gantt.bar.days', { start: r.es, finish: r.ef }));
      if (r.percent_complete > 0) parts.push(t('gantt.bar.complete', { percent: Math.min(100, r.percent_complete) }));
    }
    if (r.is_critical) parts.push(t('gantt.bar.critical'));
    if (r.overallocated) parts.push(t('gantt.bar.overallocated'));
    if (r.constraint_violated) parts.push(t('gantt.bar.constraintViolated'));
    if (r.constraint_unapplied) parts.push(t('gantt.bar.constraintUnapplied'));
    if (r.start_date && r.finish_date) parts.push(t('gantt.bar.dates', { start: r.start_date, finish: r.finish_date }));
    return t('common.sentence', { text: formatList(parts) });
  }

  function handleKeyDown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault();
      if (levelling) return;
      void save();
    }
  }

  let stopAutosave: (() => void) | null = null;

  onMount(() => {
    window.addEventListener('keydown', handleKeyDown);
    void loadChart();
  });
  onDestroy(() => {
    destroyed = true;
    window.removeEventListener('keydown', handleKeyDown);
    stopAutosave?.();
    // Levelling that has not started must not change the chart later.
    if (levelling) void desktopApi.StopWaitingWork('levelling').catch(() => {});
    if (statusTimer) clearTimeout(statusTimer);
  });
</script>

{#if loadError}
  <div class="min-h-screen bg-slate-950 text-slate-200 flex items-center justify-center">
    <div class="text-center space-y-4 px-6">
      <p class="text-sm text-red-400 break-words" role="alert">{loadError}</p>
      <Button variant="primary" size="md" onclick={() => goto('dashboard')}>
        {t('chart.backToDashboard')}
      </Button>
    </div>
  </div>
{:else}
<div class="min-h-screen bg-slate-950 text-slate-200 flex flex-col">
  <header class="editor-bar bg-slate-950 border-b border-slate-800 px-6 py-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        {t('chart.dashboard')}
      </Button>
      <ChartHeading kind={t('gantt.title')} name={chart?.title} />
      {#if failure}<span class="text-xs text-red-400" role="alert">{failure}</span>{/if}
      {#if status}<span class="text-xs text-cyan-300" role="status" aria-live="polite">{status}</span>{/if}
      {#if levelNote}
        <span class="flex items-center gap-2 text-xs text-amber-300" role="status">
          {levelNote}
          <Button variant="secondary" size="compact" onclick={() => (levelNote = '')}>{t('leveling.stale.dismiss')}</Button>
        </span>
      {/if}
      <span class="text-xs text-amber-300" role="status">
        {#if withoutDuration > 0}{t('chart.noDuration.count', { count: withoutDuration })}{/if}
      </span>
      <span class="text-xs text-amber-300" role="status">
        {#if unread.size > 0}{unreadLinksMessage(unread, labelFor)}{/if}
      </span>
      {#if capacityUnread}<span class="text-xs text-amber-300" role="status">{t('leveling.capacityUnread')}</span>{/if}
      {#if levellingStale && !staleDismissed}
        <span class="flex items-center gap-2 text-xs text-amber-300" role="status">
          {t('leveling.stale')}
          <Button variant="secondary" size="compact" onclick={() => (staleDismissed = true)}>{t('leveling.stale.dismiss')}</Button>
        </span>
      {/if}
    </div>
    <div class="flex flex-wrap items-center justify-end gap-2">
      <SavedAt at={lastSavedAt} />
      <button onclick={() => (pxPerDay = Math.max(8, pxPerDay - 6))} class="text-xs bg-slate-800 hover:bg-slate-700 px-2 py-1 rounded" title={t('gantt.zoomOut')} aria-label={t('gantt.zoomOut')}>−</button>
      <button onclick={() => (pxPerDay = Math.min(80, pxPerDay + 6))} class="text-xs bg-slate-800 hover:bg-slate-700 px-2 py-1 rounded" title={t('gantt.zoomIn')} aria-label={t('gantt.zoomIn')}>+</button>
      <button onclick={setBaseline} disabled={saving || levelling} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded" title={t('gantt.setBaseline.hint')}>{t('chart.setBaseline')}</button>
      {#if baselineChartId}
        <BaselineList chartId={baselineChartId} problem={baseline.problem} onchange={baseline.load} />
      {/if}
      <button onclick={previewSplit} disabled={saving || levelling} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded" title={t('chart.previewSplitting.hint')}>{t('chart.previewSplitting')}</button>
      <button onclick={levelSplit} disabled={saving || levelling} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded" title={t('gantt.levelSplit.hint')}>{t('gantt.levelSplit')}</button>
      <button onclick={addTask} disabled={levelling} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded">{t('chart.addTask')}</button>
      <button onclick={() => save()} disabled={saving || levelling} class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded">
        {saving ? t('common.saving') : t('common.save')}
      </button>
    </div>
  </header>

  <!-- In a group, because WebKit goes through the whole <select> again for each
       option that is added to it directly: 10,000 took 4 seconds (MI-10). -->
  {#snippet taskOptions()}
    <optgroup label={t('gantt.link.tasks')}>
      {#each doc.nodes as n (n.id)}<option value={n.id}>{n.label}</option>{/each}
    </optgroup>
  {/snippet}

  <span id="gantt-no-duration" hidden>{t('chart.noDuration')}</span>
  <div class="flex-1 flex overflow-hidden">
    <!-- Task grid -->
    <aside class="w-[420px] border-r border-slate-800 overflow-y-auto" inert={levelling} aria-busy={levelling}>
      <table class="w-full text-xs" aria-rowcount={layout.rows.length + 1}>
        <thead class="text-slate-500 uppercase text-[10px] sticky top-0 bg-slate-950">
          <tr style="height: {rowH}px">
            <th class="text-left px-2">{t('chart.task')}</th>
            <th class="w-16 p-1">{t('gantt.days')}</th>
            <th class="w-16 p-1">%</th>
            <th class="w-8 p-1" title={t('chart.milestone')}>◆</th>
            <th class="w-8"></th>
          </tr>
        </thead>
        <tbody {@attach tableArea.follow}>
          {#each drawnTasks as { index, gap } (layout.rows[index].id)}
            {@const r = layout.rows[index]}
            {@const n = nodeById.get(r.id)}
            {#if gap}<tr aria-hidden="true" style="height: {gap * rowH}px"></tr>{/if}
            {#if n}
              <tr
                class="border-t border-slate-900"
                style="height: {rowH}px"
                aria-rowindex={index + 2}
                onfocusin={() => (focusedTask = r.id)}
              >
                <td class="px-2">
                  <input
                    bind:value={n.label}
                    onchange={onEdit}
                    aria-label={t('chart.task')}
                    class="w-full bg-transparent border border-transparent hover:border-slate-800 focus:border-cyan-500 rounded p-1 outline-none"
                  />
                </td>
                <td class="px-1">
                  <input
                    type="number"
                    min="0"
                    bind:value={n.duration}
                    onchange={onEdit}
                    aria-describedby={r.no_duration ? 'gantt-no-duration' : undefined}
                    aria-label={t('a11y.fieldFor', { field: t('gantt.days'), item: n.label || t('chart.task') })}
                    class="w-full bg-slate-900 border border-slate-800 rounded p-1 font-mono text-right outline-none focus:border-cyan-500"
                  />
                </td>
                <td class="px-1">
                  <input
                    type="number"
                    min="0"
                    max="100"
                    bind:value={n.percent_complete}
                    onchange={onEdit}
                    aria-label={t('a11y.fieldFor', { field: t('gantt.percentComplete'), item: n.label || t('chart.task') })}
                    class="w-full bg-slate-900 border border-slate-800 rounded p-1 font-mono text-right outline-none focus:border-cyan-500"
                  />
                </td>
                <td class="text-center">
                  <!-- One-way plus onchange: bind:checked writes false into a task saved without the field, so opening the chart changed it. -->
                  <input type="checkbox" checked={n.milestone ?? false} onchange={(e) => { n.milestone = e.currentTarget.checked; onEdit(); }} aria-label={t('a11y.fieldFor', { field: t('chart.milestone'), item: n.label || t('chart.task') })} class="accent-cyan-500" />
                </td>
                <td class="text-center">
                  <button onclick={() => deleteTask(r.id)} class="text-slate-500 hover:text-red-400" title={t('chart.deleteTask')} aria-label={t('chart.deleteTask')}>✕</button>
                </td>
              </tr>
            {/if}
          {/each}
        </tbody>
      </table>

      <div class="p-3 border-t border-slate-800">
        <span class="text-[10px] uppercase text-slate-500">{t('gantt.links')}</span>
        <div {@attach linkArea.follow}>
        {#each drawnLinks as { index: i, gap } (i)}
          {@const e = doc.edges[i]}
          {#if gap}<div aria-hidden="true" style="height: {gap * LINK_H}px"></div>{/if}
          <div class="flex items-center gap-1 text-xs" style="height: {LINK_H}px" data-link onfocusin={() => (focusedLink = i)}>
            <span class="flex-1 truncate text-slate-400" title={`${labelFor(e.from)} → ${labelFor(e.to)}`}>{labelFor(e.from)} → {labelFor(e.to)}</span>
            <input
              bind:value={e.label}
              onchange={onEdit}
              placeholder={LINK_TYPE_EXAMPLE}
              aria-invalid={unread.has(e)}
              aria-label={t('a11y.fieldFor', { field: t('gantt.link.lagLabel'), item: `${labelFor(e.from)} → ${labelFor(e.to)}` })}
              class="w-16 bg-slate-900 border {unread.has(e) ? 'border-amber-400' : 'border-slate-800'} rounded p-1 font-mono outline-none focus:border-cyan-500"
            />
            <button onclick={() => deleteLink(i)} class="text-slate-500 hover:text-red-400" title={t('chart.deleteLink')} aria-label={t('chart.deleteLink')}>✕</button>
          </div>
        {/each}
        </div>
        <div class="flex items-center gap-1 mt-2">
          <select bind:value={linkFrom} aria-label={t('gantt.link.fromLabel')} class="flex-1 bg-slate-900 border border-slate-800 rounded p-1 text-xs outline-none">
            <option value="">{t('gantt.link.from')}</option>
            {@render taskOptions()}
          </select>
          <select bind:value={linkTo} aria-label={t('gantt.link.toLabel')} class="flex-1 bg-slate-900 border border-slate-800 rounded p-1 text-xs outline-none">
            <option value="">{t('gantt.link.to')}</option>
            {@render taskOptions()}
          </select>
          <input bind:value={linkLabel} placeholder={LINK_LAG_EXAMPLE} aria-label={t('gantt.link.lagLabel')} class="w-16 bg-slate-900 border border-slate-800 rounded p-1 text-xs font-mono outline-none" />
          <button onclick={addLink} disabled={!canLink} aria-label={t('gantt.link.add')} title={t('gantt.link.add')} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-2 py-1 rounded">+</button>
        </div>
      </div>
    </aside>

    <!-- Bar canvas -->
    <!-- The space above the bars is the table's header row, so that each bar is
         beside its task. -->
    <main class="flex-1 overflow-auto px-4 pb-4" style="padding-top: {rowH}px" inert={levelling} aria-busy={levelling}>
      {#if opening}
        <p class="text-slate-500 text-sm">{t('common.loading')}</p>
      {:else if layout.rows.length > 0 || doc.nodes.length === 0}
        <GanttBars {layout} {pxPerDay} variances={baseline.variances} ariaLabel={ganttSummary} {barTitle} />
      {/if}
      {#if layout.rows.length > 0}
        <p class="text-[10px] text-slate-500 mt-2 max-w-xl">
          {t('gantt.legend')}
        </p>
      {/if}
    </main>
  </div>
</div>
{/if}
