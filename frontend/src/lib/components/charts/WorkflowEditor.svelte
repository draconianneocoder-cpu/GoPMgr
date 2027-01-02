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
  // WorkflowEditor renders a classic process flowchart with six node
  // shapes:
  //
  //   start      — green oval
  //   end        — red oval
  //   action     — rounded rectangle
  //   decision   — yellow diamond
  //   io         — blue parallelogram
  //   subprocess — purple rectangle with double vertical bars
  //
  // Layout is top-to-bottom, rank-based. Edges support optional labels
  // ("Yes" / "No" / etc.) drawn near the midpoint of the connector.
  //
  // UX pattern matches NetworkEditor: pick a node, edit its label and
  // shape in the side panel; connect-mode (click source, click target)
  // creates edges; selected node can be deleted.

  import { onMount, onDestroy } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { separateRepeatedIDs } from './repeated-ids';
  import { once, refuseUndo, restoreNode, undoToasts } from './undo-restore';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';
  import { autosave } from '../../autosave.svelte';
  import {
    shapePath,
    shapeFill,
    shapeTextFill,
    edgePath,
    edgeLabelPosition,
    type FlowNode,
  } from './_flow_shapes';

  interface WfNode {
    id: string;
    label: string;
    shape: string;
  }
  interface WfEdge {
    from: string;
    to: string;
    label?: string;
  }
  interface WfDoc {
    nodes: WfNode[];
    edges: WfEdge[];
  }
  interface Layout {
    nodes: FlowNode[];
    edges: { from: string; to: string; label?: string }[];
    width: number;
    height: number;
  }

  const SHAPES: { value: string; label: string }[] = [
    { value: 'start', label: 'Start (oval)' },
    { value: 'end', label: 'End (oval)' },
    { value: 'action', label: 'Action (rectangle)' },
    { value: 'decision', label: 'Decision (diamond)' },
    { value: 'io', label: 'Input/Output (parallelogram)' },
    { value: 'subprocess', label: 'Subprocess' },
  ];

  const offerUndo = undoToasts();
  // Links of a restored task whose other end is still deleted.
  const waitingLinks: WfEdge[] = [];
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<WfDoc>({ nodes: [], edges: [] });
  // Only replaced whole, so its items need not be followed one by one. Links
  // find theirs by ID: searching the list for each one is slow and, on $state,
  // follows every item it passes (MI-10).
  let layout = $state.raw<Layout>({ nodes: [], edges: [], width: 0, height: 0 });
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
      const stored = storedObject<WfDoc>(loaded.data, { nodes: [], edges: [] });
      repaired = separateRepeatedIDs(stored.nodes, 'wf', (node) => node.label, { linked: true });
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


  function addNode(shape: string) {
    const id = newItemID('wf');
    doc.nodes.push({
      id,
      label: defaultLabel(shape),
      shape,
    });
    doc.nodes = [...doc.nodes];
    selectedId = id;
    void refreshLayout();
  }

  function defaultLabel(shape: string): string {
    switch (shape) {
      case 'start': return 'Start';
      case 'end': return 'End';
      case 'decision': return 'Decision?';
      case 'io': return 'Input';
      case 'subprocess': return 'Subprocess';
      default: return 'Action';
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

  // Edges relating to the selected node (so they can be relabelled
  // or deleted from the side panel).
  let selectedEdges = $derived(
    selectedId
      ? doc.edges
          .map((e, i) => ({ ...e, idx: i }))
          .filter((e) => e.from === selectedId || e.to === selectedId)
      : [],
  );

  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    if (!selectedNode) return;
    selectedNode.label;
    selectedNode.shape;
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => void refreshLayout(), 300);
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
<ChartLoading kind={t('chart.kind.workflow')} />
{:else}
<div class="editor-page bg-slate-950 text-slate-200 flex flex-col">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={t('chart.kind.workflow')} name={chart?.title} />
    </div>
    <div class="flex items-center gap-2">
      <SavedAt at={lastSavedAt} />
      <details class="relative">
        <summary class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded cursor-pointer list-none">
          + Node
        </summary>
        <div class="absolute right-0 mt-1 z-10 w-56 bg-slate-900 border border-slate-700 rounded shadow-xl">
          {#each SHAPES as s (s.value)}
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
      {#if doc.nodes.length === 0}
        <p class="text-sm text-slate-500 text-center mt-12">
          Empty workflow. Click <strong>+ Node</strong> and pick a shape.
        </p>
      {:else}
        <svg
          role="application"
          aria-label="Workflow diagram"
          width={Math.max(layout.width + 40, 600)}
          height={Math.max(layout.height + 60, 400)}
          class="bg-slate-900 border border-slate-800 rounded"
        >
          <defs>
            <marker id="wf-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
              <path d="M 0 0 L 10 5 L 0 10 z" fill="#64748b" />
            </marker>
          </defs>

          <g transform="translate(20,20)">
            <!-- Edges + labels -->
            {#each layout.edges as e, i (i)}
              {@const from = placeById.get(e.from)}
              {@const to = placeById.get(e.to)}
              {#if from && to}
                <path
                  d={edgePath(from, to)}
                  stroke="#64748b"
                  stroke-width="1.5"
                  fill="none"
                  marker-end="url(#wf-arrow)"
                />
                {#if e.label}
                  {@const pos = edgeLabelPosition(from, to)}
                  <text x={pos.x} y={pos.y} font-size="10" class="fill-slate-300">
                    {e.label}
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
                  stroke-width="1.5"
                />
                {#if n.shape === 'subprocess'}
                  <line x1="8" y1="6" x2="8" y2={n.height - 6} stroke="#a5b4fc" stroke-width="1.5" />
                  <line x1={n.width - 8} y1="6" x2={n.width - 8} y2={n.height - 6} stroke="#a5b4fc" stroke-width="1.5" />
                {/if}
                <text
                  x={n.width / 2}
                  y={n.height / 2 + 4}
                  font-size="12"
                  font-weight="bold"
                  fill={shapeTextFill(n.shape)}
                  text-anchor="middle"
                >
                  {n.label.length > 20 ? n.label.slice(0, 19) + '…' : n.label}
                </text>
              </g>
            {/each}
          </g>
        </svg>
      {/if}
    </main>

    <aside class="relative w-96 border-l border-slate-800 p-4 bg-slate-900 overflow-y-auto">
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
            <span class="text-xs text-slate-500 uppercase">Shape</span>
            <select
              bind:value={selectedNode.shape}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded"
            >
              {#each SHAPES as s (s.value)}
                <option value={s.value}>{s.label}</option>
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
                      placeholder="Edge label (e.g. Yes / No)"
                      aria-label={t('workflow.edgeLabel')}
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
          Click a node to edit it, or click <strong>+ Node</strong> in the
          header and pick a shape to add one.
        </p>
      {/if}
    </aside>
  </div>
</div>
{/if}
