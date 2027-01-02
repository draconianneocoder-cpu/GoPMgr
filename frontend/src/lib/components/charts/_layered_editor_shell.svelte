<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later

Shared editor shell for the three layered-DAG editors (Network, PERT,
CPM). Provides node/edge CRUD, save, and a slot for kind-specific
node-detail panels.

This is a helper composed inside NetworkEditor/PERTEditor/CPMEditor;
not routed directly.
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { newItemID } from '../../item-id';
  import { storedObject } from '../../stored-object';
  import { onMount, onDestroy } from 'svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { autosave } from '../../autosave.svelte';
  import { separateRepeatedIDs } from './repeated-ids';
  import { once, refuseUndo, restoreEdges, restoreNode, undoToasts } from './undo-restore';
  import { t } from '../../i18n/i18n.svelte';
  import { createChartWriter, LevelledChartUnreadable } from './chart-document';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { unreadLinks, unreadLinksMessage } from './link-labels';
  import { ChartTooLargeError, unlessChartChanged } from '../../chart-conflict.svelte';
  import LayeredDiagram from './LayeredDiagram.svelte';
  import { emptyDurationBoxes } from './no_duration';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';
  import type { Snippet } from 'svelte';

  interface LayeredNode {
    id: string;
    label: string;
    [k: string]: unknown;
    note?: string;
    owner?: string;
    duration?: number | null;
    duration_estimate?: DurationEstimate;
    o?: number | null;
    m?: number | null;
    p?: number | null;
    expected?: number;
    variance?: number;
    std_dev?: number;
    es?: number;
    ef?: number;
    ls?: number;
    lf?: number;
    float?: number;
    is_critical?: boolean;
    start_date?: string;
    finish_date?: string;
    constraint?: string;
    constraint_date?: string;
    constraint_violated?: boolean;
    constraint_unapplied?: string;
    level_start?: string;
    level_start_fraction?: number;
    percent_complete?: number;
    milestone?: boolean;
    actual_start?: string;
    actual_finish?: string;
    budgeted_cost?: number;
    budgeted_cost_minor_units?: number;
    actual_cost?: number;
    actual_cost_minor_units?: number;
    assignments?: {
      resource: string;
      units?: number;
      calendar_id?: string;
      skill_tags?: string[];
      max_units?: number;
    }[];
    overallocated?: boolean;
  }
  interface LayeredEdge {
    from: string;
    to: string;
    label?: string;
  }
  interface LayeredLayoutNode {
    id: string;
    title: string;
    note?: string;
    owner?: string;
    depth: number;
    x: number;
    y: number;
    width: number;
    height: number;
  }
  interface LayeredDoc {
    nodes: LayeredNode[];
    edges: LayeredEdge[];
    // Stored by resource levelling: what it read (a digest).
    levelled_inputs?: string;
    // Computed by the CPM layout: the schedule changed since levelling.
    levelling_stale?: boolean;
  }

  // Props
  let {
    chartKind,
    headingLabel,
    nodeDetailPanel,
    nodeContent,
    toolbarExtra,
    asideExtra,
    onLaidOut,
  }: {
    chartKind: string; // 'network' | 'pert' | 'cpm'
    headingLabel: string;
    nodeDetailPanel?: Snippet<[LayeredNode]>;
    nodeContent?: Snippet<[LayeredNode, LayeredLayoutNode]>;
    /** Optional kind-specific toolbar buttons (e.g. CPM's Set baseline). */
    toolbarExtra?: Snippet<[string | null]>;
    /** Optional chart-level panel at the bottom of the aside (e.g. CPM's EVM card). */
    asideExtra?: Snippet<[]>;
    /** Called after a new layout of the stored chart is shown. */
    onLaidOut?: () => void;
  } = $props();

  // State
  const offerUndo = undoToasts();
  // Links of a restored task whose other end is still deleted.
  const waitingLinks: LayeredEdge[] = [];
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<LayeredDoc>({ nodes: [], edges: [] });
  // Only replaced whole, so its entries need not be followed one by one.
  let layout = $state.raw<{ nodes: any[]; edges: any[]; width: number; height: number }>({
    nodes: [],
    edges: [],
    width: 0,
    height: 0,
  });
  let selectedId = $state<string | null>(null);
  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');
  let failure = $state('');
  // Set when a refresh failed, so the drawing may be older than the document.
  // The next save that works draws it again.
  let layoutOwed = false;
  let pendingEdge = $state<string | null>(null); // ID of from-node when picking the to-node

  let destroyed = false;

  // Load
  // Skip layout until autosave owns the stored document. A repaired chart
  // must also be saved before requesting layout.
  async function loadChart(): Promise<boolean> {
    if (!session.editingId) return false;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (destroyed) return false;
      return showChart(loaded);
    } catch (err: any) {
      if (destroyed) return false;
      loadError = `Could not load this chart: ${err?.message ?? err}`;
      return false;
    }
  }

  // showChart makes `loaded` the chart this editor holds and shows. It
  // throws, and changes nothing, if the stored data is damaged. It returns
  // true when it repaired repeated IDs, which are then to be stored.
  function showChart(loaded: ChartRecord): boolean {
    const stored = storedObject<LayeredDoc>(loaded.data, { nodes: [], edges: [] });
    // The backend reads a missing label as an empty one; so do the charts.
    for (const node of stored.nodes) node.label ??= '';
    const repaired = separateRepeatedIDs(stored.nodes, 'n', (node) => node.label, { linked: true });
    doc = stored;
    chart = loaded;
    return repaired;
  }

  let stopAutosave: (() => void) | null = null;
  // Layout writes these onto the nodes it returns. They are not part of the
  // stored chart. The next layout computes them again.
  const layoutOutputKeys = [
    'expected', 'variance', 'std_dev',
    'es', 'ef', 'ls', 'lf', 'float', 'is_critical',
    'start_date', 'finish_date',
    'constraint_violated', 'constraint_unapplied',
    'overallocated',
  ] as const;

  // withResults adds what a layout calculated to the document it was asked
  // for. Nothing else is taken from the reply: it leaves out every empty field
  // and every 0, so the chart then looked edited, and a 0 being typed went.
  function withResults(sent: LayeredDoc, laidOut: LayeredDoc): LayeredDoc {
    const results = new Map(laidOut.nodes.map((node) => [node.id, node]));
    return {
      ...sent,
      nodes: sent.nodes.map((node) => {
        const shown: LayeredNode = { ...node };
        const result = results.get(node.id);
        for (const key of layoutOutputKeys) if (result?.[key] !== undefined) shown[key as string] = result[key];
        // A calculated 0 is left out too, and the charts showed it as a dash,
        // like a value that was not calculated.
        const calculated =
          chartKind === 'cpm' ? ['es', 'ef', 'ls', 'lf', 'float']
          : chartKind === 'pert' && emptyDurationBoxes('pert', node).length < 3 ? ['expected', 'variance', 'std_dev']
          : [];
        for (const key of calculated) shown[key] ??= 0;
        return shown;
      }),
      levelling_stale: laidOut.levelling_stale,
    };
  }

  function storedNode(node: LayeredNode): LayeredNode {
    const stored = { ...node };
    for (const key of layoutOutputKeys) delete stored[key];
    return stored;
  }

  function storedDoc(): LayeredDoc {
    const plain = $state.snapshot(doc);
    return {
      nodes: plain.nodes.map(storedNode),
      edges: plain.edges,
      // Keep levelling's stored digest; levelling_stale is a layout output.
      ...(plain.levelled_inputs ? { levelled_inputs: plain.levelled_inputs } : {}),
    };
  }

  const withoutDuration = $derived(doc.nodes.filter((n) => emptyDurationBoxes(chartKind, n).length > 0).length);

  // Set only for CPM: elsewhere a link label is free text.
  const unread = $derived(unreadLinks(doc.edges, layout.edges));
  const nameOf = (id: string) => doc.nodes.find((n) => n.id === id)?.label ?? id;

  // The stale-levelling note can be dismissed; it returns the next time
  // the schedule goes stale after being current.
  let staleDismissed = $state(false);
  let capacityUnread = $state(false);
  $effect(() => {
    if (!doc.levelling_stale) staleDismissed = false;
  });

  // One function, so saveIfDirty addresses this editor's auto-save entry.
  // The string is the stored chart, not the layout result.
  const snapshotDoc = () => JSON.stringify(storedDoc());

  function registerAutosave() {
    stopAutosave = autosave.register(snapshotDoc, () => writeChart('registered'));
  }

  onMount(async () => {
    const repaired = await loadChart();
    if (destroyed || !chart || loadError) return; // failed load: no editor to auto-save
    // Register after load so the baseline snapshot is the saved doc and
    // auto-save only fires on real edits.
    registerAutosave();
    // Through auto-save, so an edit made meanwhile still counts as unsaved.
    if (repaired && !(await autosave.saveRegisteredNow(snapshotDoc))) return;
    await refreshLayout();
  });

  // levelling is set while runLevelling runs. The editing controls are
  // disabled and the canvas and inspector inert, because levelling replaces
  // the document and an edit made meanwhile could not be kept (REL-07).
  let levelling = $state(false);

  // runLevelling stores this editor's edits, runs `level` (a backend call that
  // rewrites the stored chart, such as App.LevelChartResources) and shows the
  // chart it stored. Levelling and the read of its result are one write in
  // this editor's queue, so a save asked for meanwhile runs after it and saves
  // the levelled chart, which stores nothing new, instead of being refused
  // as a change made elsewhere (REL-07). 'unsaved' when the edits could not be
  // stored first, or this editor closed meanwhile, so levelling did not run.
  // discarded reports an edit made while levelling ran, which the levelled
  // chart replaced.
  export async function runLevelling<T>(
    level: (chartId: string) => Promise<T>,
  ): Promise<'unsaved' | { result: T; discarded: boolean }> {
    if (!chart) return 'unsaved';
    levelling = true;
    // Stays set when the levelled chart cannot be read back: this editor
    // would then save its older chart over the levelling, so it stays frozen
    // until the chart is opened again.
    let unreadable = false;
    try {
      if (!(await storeEdits())) return 'unsaved';
      const id = chart.id;
      const before = snapshotDoc();
      // Nothing in this job may queue on the writer (save, refresh or load):
      // it would wait for the job itself.
      const out = await writer.write(async () => {
        // The user left while the edits were stored: do not change the chart.
        if (destroyed) return 'unsaved' as const;
        const result = await level(id);
        let discarded = false;
        try {
          const levelled = await desktopApi.GetChart(id);
          discarded = snapshotDoc() !== before;
          showChart(levelled);
        } catch (err) {
          // Levelling stored its result, but this editor still holds the
          // chart from before it.
          unreadable = true;
          throw new LevelledChartUnreadable(t('chart.level.reloadFailed', { error: String((err as Error)?.message ?? err) }));
        }
        return { result, discarded };
      });
      // A replaced editor has stopped auto-save, so this stores nothing.
      await refreshLayout();
      return out;
    } finally {
      levelling = unreadable;
    }
  }

  // relayout stores an edit made outside the canvas (such as CPM clearing a
  // levelled start) and lays the chart out again.
  export async function relayout() {
    await refreshLayout();
  }

  // Each layout request is numbered, and only the newest applies. A layout
  // replaces the document (it annotates nodes), so one requested before an
  // edit and answered after it put the old text back on screen, and auto-save
  // could then write the old document over the new one (REL-03). A response
  // for a document or stored version that has changed since is dropped, and
  // the newer document is laid out instead.
  const writer = createChartWriter();
  // The text of the document that the drawing shows.
  let drawnText = '';

  async function refreshLayout() {
    if (destroyed || !chart) return;
    const current = writer.begin();
    layoutOwed = false;
    failure = '';
    try {
      const sentDoc = storedDoc();
      const sent = JSON.stringify(sentDoc);
      // Opening a chart does not save. After registration, persist a user
      // edit through auto-save before layout reads the stored chart.
      if (stopAutosave) {
        const saved = await autosave.saveRegisteredIfDirty(snapshotDoc);
        if (!saved) {
          // writeChart, or the reload-or-overwrite prompt, says why.
          if (!destroyed && current()) layoutOwed = true;
          return;
        }
      }
      const { id, version } = chart;
      const res = await desktopApi.LayoutChart(id);
      if (destroyed || !current()) return;
      if (saving || chart.version !== version || snapshotDoc() !== sent) {
        void refreshLayout();
        return;
      }
      capacityUnread = !!res.capacity_unread;
      // For layered kinds the body shape is {layout, doc}.
      const body = res.body as { layout?: any; doc?: LayeredDoc } | any;
      if (body && body.layout) {
        layout = body.layout;
        if (body.doc) doc = withResults(sentDoc, body.doc);
      } else {
        layout = body;
      }
      drawnText = sent;
      onLaidOut?.();
    } catch (err: any) {
      if (destroyed || !current()) return;
      layoutOwed = true;
      failure = t('chart.layoutFailed', { error: String(err?.message ?? err) });
    }
  }

  // Node CRUD
  function addNode() {
    const id = newItemID('n');
    doc.nodes.push({ id, label: 'New activity' });
    doc.nodes = [...doc.nodes];
    selectedId = id;
    void refreshLayout();
  }
  // Destructive edits persist immediately (refreshLayout saves), so each
  // offers an undo toast. Undo puts back only what the delete removed,
  // merged into the chart as it is now, so later edits are kept (REL-09).
  function deleteNode() {
    if (!selectedId) return;
    const id = selectedId;
    const index = doc.nodes.findIndex((n) => n.id === id);
    if (index < 0) return;
    const node = $state.snapshot(doc.nodes[index]);
    const links = $state.snapshot(doc.edges.filter((e) => e.from === id || e.to === id));
    doc.nodes = doc.nodes.filter((n) => n.id !== id);
    doc.edges = doc.edges.filter((e) => e.from !== id && e.to !== id);
    selectedId = null;
    pendingEdge = null;
    void refreshLayout();
    offerUndo('Node deleted', {
      type: 'info',
      // Put back only this node and its links, keeping later edits (REL-09).
      undo: once(() => {
        const r = restoreNode(doc.nodes, doc.edges, node, index, links, waitingLinks);
        if (r.outcome !== 'restored') return refuseUndo(r.outcome);
        doc.nodes = r.nodes;
        doc.edges = r.edges;
        void refreshLayout();
      }),
    });
  }

  // Edge CRUD via two-click "connect" mode
  function toggleConnect() {
    pendingEdge = pendingEdge ? null : selectedId;
  }
  function handleNodeClick(id: string) {
    // A deleted node stays in the drawing until the next layout.
    if (!doc.nodes.some((n) => n.id === id)) return;
    if (pendingEdge && pendingEdge !== id) {
      // Avoid duplicates and self-loops.
      const exists = doc.edges.some((e) => e.from === pendingEdge && e.to === id);
      if (!exists) {
        doc.edges.push({ from: pendingEdge, to: id });
        doc.edges = [...doc.edges];
      }
      pendingEdge = null;
      void refreshLayout();
    } else {
      selectedId = id;
    }
  }
  function clearEdgesFromSelected() {
    if (!selectedId) return;
    const id = selectedId;
    const links = $state.snapshot(doc.edges.filter((e) => e.from === id || e.to === id));
    doc.edges = doc.edges.filter((e) => e.from !== id && e.to !== id);
    void refreshLayout();
    offerUndo('Edges cleared', {
      type: 'info',
      // Put back only these links, where both ends still exist (REL-09).
      undo: once(() => {
        doc.edges = restoreEdges(new Set(doc.nodes.map((n) => n.id)), doc.edges, links, waitingLinks);
        void refreshLayout();
      }),
    });
  }

  // save is the manual save (Ctrl/Cmd+S, the Save button and editor
  // actions). Once registered it goes through auto-save, which waits for a
  // save in flight and records what was saved, so saveIfDirty does not
  // rewrite a chart the user has just saved.
  export async function save(): Promise<boolean> {
    // While frozen a save would force this editor's chart out; when the
    // levelled chart could not be read back, that is the chart from before
    // levelling, and storing it would undo the levelling (REL-07).
    if (!chart || levelling) return false;
    if (stopAutosave) return autosave.saveRegisteredNow(snapshotDoc);
    return writeChart();
  }

  // writeChart writes the editor's content to the stored chart.
  async function writeChart(source: 'direct' | 'registered' = 'direct'): Promise<boolean> {
    if (!chart) return false;
    saving = true;
    failure = '';
    try {
      const updated = await writer.saveChart(() => ({ ...chart!, data: snapshotDoc() }));
      chart = updated;
      lastSavedAt = new Date();
      // Not awaited: the refresh waits for this save to be recorded.
      if (layoutOwed) void refreshLayout();
      return true;
    } catch (err: any) {
      failure = unlessChartChanged(err, t('chart.saveFailed', { error: String(err) }));
      // Autosave uses the rejection to explain why navigation stopped.
      if (source === 'registered' && err instanceof ChartTooLargeError) throw err;
      return false;
    } finally {
      saving = false;
    }
  }

  // saveIfDirty saves only edits auto-save has not recorded yet, waiting for
  // a save already in flight. A read-only check such as the schedule audit
  // calls it first, so it reads the chart as shown without rewriting an
  // unchanged chart (which would change its revision). True when the stored
  // chart now holds the editor's content, so false while frozen (see save).
  export async function saveIfDirty(): Promise<boolean> {
    return !levelling && storeEdits();
  }

  async function storeEdits(): Promise<boolean> {
    if (!chart) return false;
    if (!stopAutosave) return writeChart();
    return autosave.saveRegisteredIfDirty(snapshotDoc);
  }

  // loadedChartId is the ID of the chart this editor holds and saves. The
  // router can reuse the editor after session.editingId changes, so callers
  // that act on the stored chart use this ID rather than the session's.
  export function loadedChartId(): string | null {
    return chart?.id ?? null;
  }

  // hasNode reports whether the chart has a node with this ID.
  export function hasNode(id: string): boolean {
    return doc.nodes.some((n) => n.id === id);
  }

  // selectNode selects an existing node, as a click on it would, and returns
  // false when the chart has no node with that ID.
  export function selectNode(id: string): boolean {
    if (!hasNode(id)) return false;
    pendingEdge = null; // leave connect mode rather than link to this task
    selectedId = id;
    return true;
  }

  let selectedNode = $derived(
    selectedId ? doc.nodes.find((n) => n.id === selectedId) : null,
  );

  // What the user can edit in the inspector, as text: each layout puts new
  // objects in the document, and following those asked for the next layout,
  // without end, for as long as a node was selected.
  const inspectorText = $derived(
    selectedNode
      ? JSON.stringify([storedNode($state.snapshot(selectedNode)), doc.edges.filter((e) => e.to === selectedId)])
      : '',
  );

  // Draw the chart again once an edit in the inspector pauses.
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    if (!inspectorText) return;
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => {
      if (layoutOwed || snapshotDoc() !== drawnText) void refreshLayout();
    }, 300);
  });

  // Concurrency hardening: cancel pending debounce on unmount so
  // navigation away from a half-edited chart doesn't fire a save
  // call on an unmounted component. (DEVELOPER_HANDBOOK.md §10.5.)
  onDestroy(() => {
    destroyed = true;
    stopAutosave?.();
    // Levelling that has not started must not change the chart later.
    if (levelling) void desktopApi.StopWaitingWork('levelling').catch(() => {});
    if (debounceTimer) {
      clearTimeout(debounceTimer);
      debounceTimer = null;
    }
  });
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
<ChartLoading kind={headingLabel} />
{:else}
<div class="editor-page bg-slate-950 text-slate-200 flex flex-col">
  <!-- flex-wrap: at narrow widths (WCAG 1.4.10 reflow) the toolbar drops
       below the title instead of pushing the page wider than the window. -->
  <header class="border-b border-slate-800 px-6 py-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={headingLabel} name={chart?.title} />
    </div>
    <div class="flex flex-wrap items-center justify-end gap-2">
      <SavedAt at={lastSavedAt} />
      {#if toolbarExtra}
        {@render toolbarExtra(chart?.id ?? null)}
      {/if}
      <button onclick={addNode} disabled={levelling} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded">
        + Node
      </button>
      <Button variant="canvas" size="sm" onclick={toggleConnect} disabled={levelling || !selectedId}>
        {pendingEdge ? t('chart.connect.cancel') : t('chart.connect')}
      </Button>
      <Button variant="canvas" size="sm" onclick={clearEdgesFromSelected} disabled={levelling || !selectedId}>
        Clear edges
      </Button>
      <Button variant="canvas-danger" size="sm" onclick={deleteNode} disabled={levelling || !selectedId}>
        Delete node
      </Button>
      <button
        onclick={save}
        disabled={saving || levelling}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        {saving ? 'Saving...' : 'Save'}
      </button>
    </div>
  </header>
  <div class="px-6 [&>p]:mt-2"><ChartMessages status={pendingEdge ? t('chart.connect.mode') : ''} {failure} /></div>

  <div class="flex-1 min-h-0 flex">
    <main class="relative flex-1 overflow-auto p-6" inert={levelling} aria-busy={levelling}>
      {#if doc.levelling_stale && !staleDismissed}
        <div class="mb-2 flex items-center gap-2 text-xs text-amber-300" role="status">
          <span>{t('leveling.stale')}</span>
          <Button variant="secondary" size="compact" onclick={() => (staleDismissed = true)}>{t('leveling.stale.dismiss')}</Button>
        </div>
      {/if}
      <div class="text-xs text-amber-300" role="status">
        {#if capacityUnread}<p class="mb-2">{t('leveling.capacityUnread')}</p>{/if}
        {#if withoutDuration > 0}<p class="mb-2">{t('chart.noDuration.count', { count: withoutDuration })}</p>{/if}
        {#if unread.size > 0}<p class="mb-2">{unreadLinksMessage(unread, nameOf)}</p>{/if}
      </div>
      {#if doc.nodes.length === 0}
        <p class="text-sm text-slate-500 text-center mt-12">
          Empty diagram. Click <strong>+ Node</strong> to start.
        </p>
      {:else}
        <LayeredDiagram
          {layout}
          nodes={doc.nodes}
          {selectedId}
          onselect={handleNodeClick}
          {nodeContent}
        />
      {/if}
    </main>

    <aside class="relative w-96 border-l border-slate-800 p-4 bg-slate-900 overflow-y-auto" inert={levelling} aria-busy={levelling}>
      <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-4">
        Selected node
      </h2>
      {#if selectedNode}
        <div class="space-y-3 text-sm">
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Label</span>
            <input
              bind:value={selectedNode.label}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Owner</span>
            <input
              bind:value={selectedNode.owner}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Note</span>
            <textarea
              bind:value={selectedNode.note}
              rows="3"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            ></textarea>
          </label>

          {#if doc.edges.some((e) => e.to === selectedNode.id)}
            <div class="border-t border-slate-800 pt-3">
              <span class="text-xs text-slate-500 uppercase">Incoming links</span>
              {#each doc.edges.filter((e) => e.to === selectedNode.id) as edge, i (i)}
                <div class="flex items-center gap-2 mt-1">
                  <span class="flex-1 text-xs text-slate-400 truncate">
                    from {doc.nodes.find((n) => n.id === edge.from)?.label ?? edge.from}
                  </span>
                  <input
                    bind:value={edge.label}
                    placeholder="FS"
                    aria-invalid={unread.has(edge)}
                    aria-label={t('a11y.fieldFor', { field: t('gantt.link.lagLabel'), item: doc.nodes.find((n) => n.id === edge.from)?.label ?? edge.from })}
                    class="w-24 bg-slate-950 border {unread.has(edge) ? 'border-amber-400' : 'border-slate-800'} p-1 rounded text-xs font-mono focus:border-cyan-500 outline-none"
                  />
                </div>
              {/each}
              {#if chartKind === 'cpm'}
                <p class="text-[10px] text-slate-500 mt-1">
                  Link type and lag in days: FS, SS, FF, SF with optional
                  +n/-n (e.g. SS+2, FS-1). Blank = FS. Drives the schedule.
                </p>
              {/if}
            </div>
          {/if}

          {#if nodeDetailPanel}
            <div class="border-t border-slate-800 pt-3">
              {@render nodeDetailPanel(selectedNode)}
            </div>
          {/if}

          <p class="text-[10px] text-slate-500">ID: {selectedNode.id}</p>
        </div>
      {:else}
        <p class="text-xs text-slate-500">
          Click a node in the diagram to edit it. Click <strong>+ Node</strong> to add one.
        </p>
      {/if}

      {#if asideExtra}
        <div class="border-t border-slate-800 mt-4 pt-4">
          {@render asideExtra()}
        </div>
      {/if}
    </aside>
  </div>
</div>
{/if}
