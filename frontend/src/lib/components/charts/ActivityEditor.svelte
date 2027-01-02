<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { unlessChartChanged } from '../../chart-conflict.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { desktopApi } from '../../desktop-api';
  import { newItemID } from '../../item-id';
  import { storedObject } from '../../stored-object';
  import { createChartWriter, refreshFailure } from './chart-document';
  // ActivityEditor renders a UML 2.5 activity diagram with horizontal
  // swimlanes. Each swimlane is an actor / role / team; activities
  // assigned to a swimlane render in its column.
  //
  // Node shapes:
  //   initial     — small filled circle (the "start" of the activity)
  //   final       — bullseye (the "end")
  //   activity    — rounded rectangle
  //   a_decision  — diamond (the "a_" prefix avoids clashing with
  //                 workflow's `decision` shape constant)
  //   fork        — horizontal bar (splits flow into parallel paths)
  //   join        — horizontal bar (merges parallel paths)

  import { onMount, onDestroy } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { separateRepeatedIDs } from './repeated-ids';
  import { insertAt, once, refuseUndo, restoreNode, undoToasts } from './undo-restore';
  import { autosave } from '../../autosave.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';
  import {
    shapePath,
    shapeFill,
    shapeTextFill,
    edgePath,
    edgeLabelPosition,
    type FlowNode,
  } from './_flow_shapes';

  interface Swimlane {
    id: string;
    name: string;
  }
  interface AcNode {
    id: string;
    label: string;
    shape: string;
    swimlane_id: string;
  }
  interface AcEdge {
    from: string;
    to: string;
    label?: string;
  }
  interface AcDoc {
    swimlanes: Swimlane[];
    nodes: AcNode[];
    edges: AcEdge[];
  }
  interface SwimlaneLayout {
    id: string;
    name: string;
    x: number;
    y: number;
    width: number;
    height: number;
  }
  interface Layout {
    nodes: FlowNode[];
    edges: { from: string; to: string; label?: string }[];
    swimlanes: SwimlaneLayout[];
    width: number;
    height: number;
  }

  const NODE_SHAPES: { value: string; label: string }[] = [
    { value: 'initial', label: 'Initial (●)' },
    { value: 'activity', label: 'Activity' },
    { value: 'a_decision', label: 'Decision (◆)' },
    { value: 'fork', label: 'Fork (━)' },
    { value: 'join', label: 'Join (━)' },
    { value: 'final', label: 'Final (◉)' },
  ];

  const offerUndo = undoToasts();
  // The lane, put back, of each node that was in it and is still deleted.
  const waitingLanes = new Map<string, string>();
  // Links of a restored task whose other end is still deleted.
  const waitingLinks: AcEdge[] = [];
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<AcDoc>({ swimlanes: [], nodes: [], edges: [] });
  // Only replaced whole, so its items need not be followed one by one. Links
  // find theirs by ID: searching the list for each one is slow and, on $state,
  // follows every item it passes (MI-10).
  let layout = $state.raw<Layout>({ nodes: [], edges: [], swimlanes: [], width: 0, height: 0 });
  const placeById = $derived(new Map(layout.nodes.map((n) => [n.id, n])));
  let selectedId = $state<string | null>(null);
  let pendingEdge = $state<string | null>(null);
  let failure = $state('');
  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');

  let stopAutosave: (() => void) | null = null;
  // Set when the editor closes, which can be before its chart is there.
  let closed = false;

  onMount(async () => {
    if (!session.editingId) return;
    let repaired = false;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (closed) return;
      const stored = storedObject<AcDoc>(loaded.data, { swimlanes: [], nodes: [], edges: [] });
      const lanes = separateRepeatedIDs(stored.swimlanes, 'sw', (lane) => lane.name, { linked: true });
      const nodes = separateRepeatedIDs(stored.nodes, 'ac', (node) => node.label, { linked: true });
      repaired = lanes || nodes;
      doc = stored;
      chart = loaded;
    } catch (err: any) {
      if (closed) return;
      loadError = `Could not load this chart: ${err?.message ?? err}`;
      return;
    }
    // Empty for a repaired chart, so the refresh stores it.
    writer.opened(chart, repaired ? '' : JSON.stringify(doc));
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
    if (r.layout) layout = r.layout.body as Layout;
    failure = refreshFailure(r);
  }


  // Swimlane CRUD
  function addSwimlane() {
    doc.swimlanes.push({ id: newItemID('sw'), name: 'New role' });
    doc.swimlanes = [...doc.swimlanes];
    void refreshLayout();
  }
  function removeSwimlane(id: string) {
    const index = doc.swimlanes.findIndex((s) => s.id === id);
    if (index < 0) return;
    const lane = $state.snapshot(doc.swimlanes[index]);
    const members = new Set(doc.nodes.filter((n) => n.swimlane_id === id).map((n) => n.id));
    doc.swimlanes = doc.swimlanes.filter((s) => s.id !== id);
    // Re-home any node previously in that lane.
    for (const n of doc.nodes) {
      if (n.swimlane_id === id) n.swimlane_id = '';
    }
    doc.nodes = [...doc.nodes];
    void refreshLayout();
    offerUndo('Swimlane deleted', {
      type: 'info',
      // Put back the lane and the nodes that were in it and still have no
      // lane; a node moved to another lane since stays there (REL-09).
      undo: once(() => {
        if (doc.swimlanes.some((s) => s.id === id)) return refuseUndo('conflict');
        doc.swimlanes = insertAt(doc.swimlanes, lane, index);
        for (const n of doc.nodes) {
          if (members.delete(n.id) && n.swimlane_id === '') n.swimlane_id = id;
        }
        for (const gone of members) waitingLanes.set(gone, id);
        doc.nodes = [...doc.nodes];
        void refreshLayout();
      }),
    });
  }

  // Node CRUD
  function addNode(shape: string) {
    // Default to the selected swimlane, or the first one if none.
    const defaultLane = selectedSwimlane()?.id ?? doc.swimlanes[0]?.id ?? '';
    const id = newItemID('ac');
    doc.nodes.push({
      id,
      label: defaultLabel(shape),
      shape,
      swimlane_id: defaultLane,
    });
    doc.nodes = [...doc.nodes];
    selectedId = id;
    void refreshLayout();
  }

  function defaultLabel(shape: string): string {
    switch (shape) {
      case 'initial': return '';
      case 'final': return '';
      case 'fork': return 'fork';
      case 'join': return 'join';
      case 'a_decision': return 'Decision?';
      default: return 'Activity';
    }
  }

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
        const lane = doc.swimlanes.find((s) => s.id === waitingLanes.get(node.id));
        for (const n of doc.nodes) if (lane && n.id === node.id && n.swimlane_id === '') n.swimlane_id = lane.id;
        doc.edges = r.edges;
        void refreshLayout();
      }),
    });
  }

  function toggleConnect() {
    pendingEdge = pendingEdge ? null : selectedId;
  }
  function handleNodeClick(id: string) {
    // A deleted node stays in the drawing until the next layout.
    if (!doc.nodes.some((n) => n.id === id)) return;
    if (pendingEdge && pendingEdge !== id) {
      if (!doc.edges.some((e) => e.from === pendingEdge && e.to === id)) {
        doc.edges.push({ from: pendingEdge, to: id });
        doc.edges = [...doc.edges];
      }
      pendingEdge = null;
      void refreshLayout();
    } else {
      selectedId = id;
    }
  }
  function labelFor(id: string): string {
    return doc.nodes.find((n) => n.id === id)?.label || id;
  }

  function deleteEdge(idx: number) {
    doc.edges = doc.edges.filter((_, i) => i !== idx);
    void refreshLayout();
  }

  async function save() {
    if (!chart) return false;
    saving = true;
    failure = '';
    try {
      const data = JSON.stringify(doc);
      const updated = await writer.saveChart(() => ({ ...chart!, data }));
      chart = updated;
      lastSavedAt = new Date();
      if (writer.layoutOwed()) void refreshLayout();
      return true;
    } catch (err: any) {
      failure = unlessChartChanged(err, t('chart.saveFailed', { error: String(err) }));
      return false;
    } finally {
      saving = false;
    }
  }

  let selectedNode = $derived(
    selectedId ? doc.nodes.find((n) => n.id === selectedId) : null,
  );
  function selectedSwimlane(): Swimlane | undefined {
    return selectedNode
      ? doc.swimlanes.find((s) => s.id === selectedNode!.swimlane_id)
      : undefined;
  }
  let selectedEdges = $derived(
    selectedId
      ? doc.edges
          .map((e, i) => ({ ...e, idx: i }))
          .filter((e) => e.from === selectedId || e.to === selectedId)
      : [],
  );

  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    for (const s of doc.swimlanes) void s.name;
    if (selectedNode) {
      selectedNode.label;
      selectedNode.shape;
      selectedNode.swimlane_id;
    }
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => void refreshLayout(), 350);
  });

  // Concurrency hardening: cancel pending debounce on unmount.
  onDestroy(() => {
    closed = true;
    stopAutosave?.();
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
<ChartLoading kind={t('chart.kind.activity')} />
{:else}
<div class="editor-page bg-slate-950 text-slate-200 flex flex-col">
  <header class="border-b border-slate-800 px-6 py-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={t('chart.kind.activity')} name={chart?.title} />
    </div>
    <div class="flex flex-wrap items-center justify-end gap-2">
      <SavedAt at={lastSavedAt} />
      <Button variant="secondary" size="sm" onclick={addSwimlane}>
        + Swimlane
      </Button>
      <details class="relative">
        <summary class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded cursor-pointer list-none">
          + Node
        </summary>
        <div class="absolute right-0 mt-1 z-10 w-44 bg-slate-900 border border-slate-700 rounded shadow-xl">
          {#each NODE_SHAPES as s (s.value)}
            <button
              onclick={() => addNode(s.value)}
              class="w-full text-left px-3 py-2 text-xs hover:bg-slate-800"
            >
              {s.label}
            </button>
          {/each}
        </div>
      </details>
      <Button variant="canvas" size="sm" onclick={toggleConnect} disabled={!selectedId}>
        {pendingEdge ? t('chart.connect.cancel') : t('chart.connect')}
      </Button>
      <Button variant="canvas-danger" size="sm" onclick={deleteNode} disabled={!selectedId}>
        Delete node
      </Button>
      <Button variant="primary" size="sm" onclick={save} disabled={saving}>
        {saving ? 'Saving...' : 'Save'}
      </Button>
    </div>
  </header>
  <div class="px-6 [&>p]:mt-2"><ChartMessages status={pendingEdge ? t('chart.connect.mode') : ''} {failure} /></div>

  <div class="flex-1 min-h-0 flex">
    <main class="relative flex-1 overflow-auto p-6">
      {#if doc.swimlanes.length === 0 && doc.nodes.length === 0}
        <p class="text-sm text-slate-500 text-center mt-12">
          Empty diagram. Start by adding one or more <strong>+ Swimlane</strong>s
          (one per actor or role), then add nodes.
        </p>
      {:else}
        <svg
          role="application"
          aria-label="Activity diagram"
          width={Math.max(layout.width + 40, 700)}
          height={Math.max(layout.height + 60, 400)}
          class="bg-slate-900 border border-slate-800 rounded"
        >
          <defs>
            <marker id="ac-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
              <path d="M 0 0 L 10 5 L 0 10 z" fill="#64748b" />
            </marker>
          </defs>

          <g transform="translate(20,20)">
            <!-- Swimlane bands (drawn behind everything) -->
            {#each layout.swimlanes as s, i (s.id || '__default_' + i)}
              <rect
                x={s.x}
                y={s.y}
                width={s.width}
                height={s.height}
                fill={i % 2 === 0 ? '#0f172a' : '#111827'}
                stroke="#334155"
                stroke-width="1"
              />
              <rect
                x={s.x}
                y={s.y}
                width={s.width}
                height="30"
                fill="#1e293b"
                stroke="#334155"
                stroke-width="1"
              />
              <text
                x={s.x + s.width / 2}
                y={s.y + 19}
                font-size="11"
                font-weight="bold"
                fill="#67e8f9"
                text-anchor="middle"
                style="text-transform: uppercase; letter-spacing: 1px;"
              >
                {s.name}
              </text>
            {/each}

            <!-- Edges -->
            {#each layout.edges as e, i (i)}
              {@const from = placeById.get(e.from)}
              {@const to = placeById.get(e.to)}
              {#if from && to}
                <path
                  d={edgePath(from, to)}
                  stroke="#64748b"
                  stroke-width="1.5"
                  fill="none"
                  marker-end="url(#ac-arrow)"
                />
                {#if e.label}
                  {@const pos = edgeLabelPosition(from, to)}
                  <text x={pos.x} y={pos.y} font-size="10" fill="#cbd5e1">
                    [{e.label}]
                  </text>
                {/if}
              {/if}
            {/each}

            <!-- Nodes -->
            {#each layout.nodes as n (n.id)}
              <g
                transform={`translate(${n.x},${n.y})`}
                onclick={() => handleNodeClick(n.id)}
                onkeydown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    handleNodeClick(n.id);
                  }
                }}
                role="button"
                tabindex="0"
                aria-label={n.label || n.shape}
                aria-pressed={selectedId === n.id}
                class="cursor-pointer"
              >
                <path
                  d={shapePath(n)}
                  fill={shapeFill(n.shape, selectedId === n.id)}
                  stroke={selectedId === n.id ? '#22d3ee' : '#334155'}
                  stroke-width={n.shape === 'fork' || n.shape === 'join' ? 0 : 1.5}
                />
                <!-- Inner dot for final node (bullseye) -->
                {#if n.shape === 'final'}
                  <circle
                    cx={n.width / 2}
                    cy={n.height / 2}
                    r={Math.min(n.width, n.height) / 4}
                    fill="#f1f5f9"
                  />
                {/if}
                {#if n.label && n.shape !== 'initial' && n.shape !== 'final'}
                  <text
                    x={n.shape === 'fork' || n.shape === 'join' ? -6 : n.width / 2}
                    y={n.shape === 'fork' || n.shape === 'join' ? n.height + 2 : n.height / 2 + 4}
                    font-size="11"
                    font-weight="bold"
                    fill={shapeTextFill(n.shape)}
                    text-anchor={n.shape === 'fork' || n.shape === 'join' ? 'end' : 'middle'}
                  >
                    {n.label.length > 20 ? n.label.slice(0, 19) + '…' : n.label}
                  </text>
                {/if}
              </g>
            {/each}
          </g>
        </svg>
      {/if}
    </main>

    <aside class="relative w-96 border-l border-slate-800 p-4 bg-slate-900 overflow-y-auto">
      <!-- Swimlane manager -->
      <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-3">
        Swimlanes
      </h2>
      <ul class="space-y-2 mb-6">
        {#each doc.swimlanes as s, si (s.id)}
          <li class="flex gap-2 items-center">
            <input
              bind:value={s.name}
              aria-label={t('activity.swimlaneName', { n: si + 1 })}
              class="flex-1 bg-slate-950 border border-slate-800 p-2 text-xs rounded focus:border-cyan-500 outline-none"
            />
            <Button
              variant="remove"
              onclick={() => removeSwimlane(s.id)}
              class="text-xs px-1"
              aria-label="Remove swimlane" title="Remove swimlane"
            >
              ×
            </Button>
          </li>
        {/each}
      </ul>

      <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-3">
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
            <span class="text-xs text-slate-500 uppercase">Shape</span>
            <select
              bind:value={selectedNode.shape}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded"
            >
              {#each NODE_SHAPES as s (s.value)}
                <option value={s.value}>{s.label}</option>
              {/each}
            </select>
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Swimlane</span>
            <!-- One-way plus onchange: bind:value on a <select> writes its first option into a field the stored chart omits, so selecting an item saved the chart. -->
            <select
              value={selectedNode.swimlane_id ?? ''}
              onchange={(e) => (selectedNode.swimlane_id = e.currentTarget.value)}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded"
            >
              <option value="">(unassigned)</option>
              {#each doc.swimlanes as s (s.id)}
                <option value={s.id}>{s.name}</option>
              {/each}
            </select>
          </label>

          {#if selectedEdges.length > 0}
            <div class="border-t border-slate-800 pt-3 mt-3">
              <h3 class="text-[10px] text-slate-500 uppercase tracking-widest mb-2">
                Connected edges
              </h3>
              <ul class="space-y-2">
                {#each selectedEdges as e (e.idx)}
                  <li class="bg-slate-950 border border-slate-800 rounded p-2 text-xs">
                    <div class="flex justify-between items-center">
                      <span class="min-w-0 break-words text-slate-400">
                        {labelFor(e.from)} → {labelFor(e.to)}
                      </span>
                      <Button
                        variant="remove"
                        onclick={() => deleteEdge(e.idx)}
                        aria-label="Delete edge" title="Delete edge"
                      >
                        ×
                      </Button>
                    </div>
                    <input
                      placeholder="Edge condition (e.g. approved)"
                      aria-label={t('activity.edgeCondition')}
                      bind:value={doc.edges[e.idx].label}
                      onblur={refreshLayout}
                      class="w-full mt-1 bg-slate-900 border border-slate-800 p-1 text-xs rounded focus:border-cyan-500 outline-none"
                    />
                  </li>
                {/each}
              </ul>
            </div>
          {/if}

          <p class="text-[10px] text-slate-500 mt-2">ID: {selectedNode.id}</p>
        </div>
      {:else}
        <p class="text-xs text-slate-500">
          Pick a node to edit it, or use <strong>+ Node</strong> to add one
          to the selected swimlane.
        </p>
      {/if}
    </aside>
  </div>
</div>
{/if}
