<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { newItemID } from '../../item-id';
  import { storedObject } from '../../stored-object';
  import { onMount, onDestroy, untrack } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { separateRepeatedIDs, withDescendants } from './repeated-ids';
  import { once, refuseUndo, restoreChild, undoToasts } from './undo-restore';
  import { autosave } from '../../autosave.svelte';
  import { currentEpoch, saveVersionedChart, unlessChartChanged } from '../../chart-conflict.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';

  // ---------- types & state ----------
  interface WBSNode {
    id: string;
    number?: string;
    title: string;
    note?: string;
    owner?: string;
    effort?: number;
    children?: WBSNode[];
  }
  interface WBSDoc {
    root: WBSNode;
  }
  interface NodeLayout {
    id: string;
    number: string;
    title: string;
    note?: string;
    owner?: string;
    depth: number;
    x: number;
    y: number;
    width: number;
    height: number;
  }
  interface EdgeLayout {
    from: string;
    to: string;
  }
  interface Layout {
    nodes: NodeLayout[];
    edges: EdgeLayout[];
    width: number;
    height: number;
  }

  const offerUndo = undoToasts();
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<WBSDoc>({ root: { id: 'r', title: 'Project', children: [] } });
  // Only replaced whole, so its items need not be followed one by one. Links
  // find theirs by ID: searching the list for each one is slow and, on $state,
  // follows every item it passes (MI-10).
  let layout = $state.raw<Layout>({ nodes: [], edges: [], width: 0, height: 0 });
  const placeById = $derived(new Map(layout.nodes.map((n) => [n.id, n])));
  let selectedId = $state<string | null>(null);
  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  let cleanDocument = '';
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');
  let status = $state('');
  let failure = $state('');

  // ---------- load ----------
  let stopAutosave: (() => void) | null = null;
  let active = true;
  // Saves made after this editor is replaced are dropped (REL-04 prompt).
  const editorEpoch = currentEpoch();
  let pendingWrite: Promise<boolean> | null = null;
  let refreshing = false;
  let refreshAgain = false;

  function snapshot(): string {
    return JSON.stringify(doc);
  }

  onMount(async () => {
    if (!session.editingId) return;
    let repaired = false;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (!active) return;
      const stored = storedObject<WBSDoc>(loaded.data, { root: { id: 'r', title: loaded.title, children: [] } });
      repaired = separateRepeatedIDs(withDescendants(stored.root), 'n', (node) => node.title);
      doc = stored;
      chart = loaded;
    } catch (err: any) {
      if (active) loadError = `Could not load this chart: ${err?.message ?? err}`;
      return;
    }
    // Empty for a repaired chart, so the refresh stores it.
    cleanDocument = repaired ? '' : snapshot();
    stopAutosave = autosave.register(snapshot, persist);
    await refreshLayout();
  });

  async function refreshLayout() {
    if (!active || !chart) return;
    refreshAgain = true;
    if (refreshing) return;
    refreshing = true;
    try {
      while (refreshAgain && active) {
        // The coordinator awaits this exact promise first. Its acknowledgement
        // releases the gate before this later waiter submits the newest draft.
        if (pendingWrite) await pendingWrite;
        if (!active) return;
        refreshAgain = false;
        await save();
      }
    } finally {
      refreshing = false;
    }
  }

  // Keep the promise identity: an async wrapper would acknowledge later than
  // the preview waiter and could cause the next refresh to be refused as busy.
  function persist(): Promise<boolean> {
    pendingWrite = writeChart();
    return pendingWrite;
  }

  // ---------- tree edit operations ----------
  function findById(node: WBSNode, id: string): WBSNode | null {
    if (node.id === id) return node;
    for (const c of node.children ?? []) {
      const f = findById(c, id);
      if (f) return f;
    }
    return null;
  }

  function findParent(node: WBSNode, id: string): WBSNode | null {
    for (const c of node.children ?? []) {
      if (c.id === id) return node;
      const f = findParent(c, id);
      if (f) return f;
    }
    return null;
  }

  function normalizeEffort(value: number | undefined): number | undefined {
    if (value === undefined || value === null || Number.isNaN(value)) return undefined;
    return Math.max(0, value);
  }

  function selectNode(id: string) {
    selectedId = id;
    const node = findById(doc.root, id);
    if (node) node.effort = normalizeEffort(node.effort);
  }

  function addChild() {
    const id = selectedId ?? doc.root.id;
    const parent = findById(doc.root, id);
    if (!parent) return;
    parent.children = parent.children ?? [];
    const child: WBSNode = { id: newItemID('n'), title: 'New work package' };
    parent.children.push(child);
    selectedId = child.id;
    void refreshLayout();
  }

  function addSibling() {
    if (!selectedId || selectedId === doc.root.id) return;
    const parent = findParent(doc.root, selectedId);
    if (!parent) return;
    const sib: WBSNode = { id: newItemID('n'), title: 'New work package' };
    parent.children!.push(sib);
    selectedId = sib.id;
    void refreshLayout();
  }

  function deleteNode() {
    if (!selectedId || selectedId === doc.root.id) return;
    const parent = findParent(doc.root, selectedId);
    if (!parent) return;
    // Removing a WBS node deletes its whole subtree; Undo puts the subtree
    // back under its parent, keeping later edits (REL-09).
    const id = selectedId;
    const index = parent.children!.findIndex((c) => c.id === id);
    const subtree = $state.snapshot(parent.children![index]);
    const parentID = parent.id;
    parent.children = parent.children!.filter((c) => c.id !== id);
    selectedId = null;
    void refreshLayout();
    offerUndo('Node deleted', {
      type: 'info',
      undo: once(() => {
        const outcome = restoreChild(doc.root, parentID, subtree, index);
        if (outcome !== 'restored') return refuseUndo(outcome);
        void refreshLayout();
      }),
    });
  }

  async function save(): Promise<boolean> {
    return active && await autosave.saveRegistered(snapshot);
  }

  async function writeChart(): Promise<boolean> {
    if (!active || !chart) return false;
    const data = snapshot();
    if (data === cleanDocument) {
      try {
        const res = await desktopApi.LayoutChart(chart.id);
        if (active) {
          layout = (res.body as unknown) as Layout;
          failure = '';
        }
      } catch (err: unknown) {
        if (active) failure = t('chart.layoutFailed', { error: String(err) });
      }
      return true;
    }
    const submission = { ...chart, data };
    saving = true;
    status = '';
    failure = '';
    try {
      const updated = await saveVersionedChart(submission, editorEpoch);
      if (!active) return true;
      chart = updated;
      cleanDocument = data;
      lastSavedAt = new Date();
      status = `Saved. Version updated at ${new Date().toLocaleTimeString()}.`;
      try {
        const res = await desktopApi.LayoutChart(updated.id);
        if (active) layout = (res.body as unknown) as Layout;
      } catch (err: unknown) {
        if (active) failure = t('chart.layoutFailed', { error: String(err) });
      }
      return true;
    } catch (err: unknown) {
      if (active) failure = unlessChartChanged(err, t('chart.saveFailed', { error: String(err) }));
      return false;
    } finally {
      if (active) saving = false;
    }
  }

  // ---------- derived: editor panel binds ----------
  let selectedNode = $derived(
    selectedId ? findById(doc.root, selectedId) : null,
  );

  // When the user edits the selected node's fields, re-layout
  // (debounce-via-untrack so we don't loop on every keystroke).
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    if (!selectedNode) return;
    // Touch reactive fields so the effect re-runs on any edit.
    selectedNode.title;
    selectedNode.note;
    selectedNode.owner;
    selectedNode.effort;
    untrack(() => {
      if (debounceTimer) clearTimeout(debounceTimer);
      debounceTimer = setTimeout(() => void refreshLayout(), 300);
    });
  });

  // Concurrency hardening: cancel pending debounce on unmount.
  onDestroy(() => {
    active = false;
    refreshAgain = false;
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
<ChartLoading kind={t('chart.kind.wbs')} />
{:else}
<div class="editor-page bg-slate-950 text-slate-200 flex flex-col">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={t('chart.kind.wbs')} name={chart?.title} />
    </div>
    <div class="flex items-center gap-2">
      <SavedAt at={lastSavedAt} />
      <Button variant="secondary" size="sm" onclick={addChild}>+ Child</Button>
      <Button variant="secondary" size="sm" onclick={addSibling} disabled={!selectedId || selectedId === doc.root.id}>+ Sibling</Button>
      <Button
        variant="canvas-danger"
        size="sm"
        onclick={deleteNode}
        disabled={!selectedId || selectedId === doc.root.id}
      >
        Delete
      </Button>
      <Button variant="primary" size="sm" onclick={save} disabled={saving}>
        {saving ? 'Saving...' : 'Save'}
      </Button>
    </div>
  </header>
  <div class="px-6 [&>p]:mt-2"><ChartMessages {status} {failure} /></div>

  <div class="flex-1 min-h-0 flex">
    <!-- Canvas -->
    <main class="relative flex-1 overflow-auto p-6">
      <svg
        role="application"
        aria-label="Work Breakdown Structure editor"
        width={Math.max(layout.width + 40, 600)}
        height={Math.max(layout.height + 80, 400)}
        class="bg-slate-900 border border-slate-800 rounded"
      >
        <!-- edges -->
        {#each layout.edges as e (e.from + '-' + e.to)}
          {@const from = placeById.get(e.from)}
          {@const to = placeById.get(e.to)}
          {#if from && to}
            <path
              d={`M ${from.x + from.width / 2} ${from.y + from.height} L ${from.x + from.width / 2} ${from.y + from.height + 12} L ${to.x + to.width / 2} ${from.y + from.height + 12} L ${to.x + to.width / 2} ${to.y}`}
              stroke="#475569"
              stroke-width="1.5"
              fill="none"
            />
          {/if}
        {/each}

        <!-- nodes -->
        {#each layout.nodes as n (n.id)}
          <g
            transform={`translate(${n.x},${n.y})`}
            onclick={() => selectNode(n.id)}
            onkeydown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault();
                selectNode(n.id);
              }
            }}
            role="button"
            tabindex="0"
            aria-label={`${n.number} ${n.title}`}
            aria-pressed={selectedId === n.id}
            class="cursor-pointer"
          >
            <rect
              width={n.width}
              height={n.height}
              rx="6"
              fill={selectedId === n.id ? '#0e7490' : '#1e293b'}
              stroke={selectedId === n.id ? '#22d3ee' : '#334155'}
              stroke-width="1.5"
            />
            <text x="8" y="18" font-size="10" fill="#67e8f9" font-weight="bold">
              {n.number}
            </text>
            <text x="8" y="34" font-size="12" fill="#f1f5f9">
              {n.title.length > 24 ? n.title.slice(0, 23) + '…' : n.title}
            </text>
            {#if n.owner}
              <text x="8" y="49" font-size="9" fill="#cbd5e1">
                {n.owner}
              </text>
            {/if}
          </g>
        {/each}
      </svg>
    </main>

    <!-- Side panel -->
    <aside class="relative w-80 border-l border-slate-800 p-4 bg-slate-900 overflow-y-auto">
      <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-4">
        Selected node
      </h2>
      {#if selectedNode}
        <div class="space-y-3 text-sm">
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Title</span>
            <input
              bind:value={selectedNode.title}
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
            <span class="text-xs text-slate-500 uppercase">Effort (units)</span>
            <input
              type="number"
              min="0"
              step="0.25"
              bind:value={selectedNode.effort}
              oninput={() => (selectedNode!.effort = normalizeEffort(selectedNode!.effort))}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Note</span>
            <textarea
              bind:value={selectedNode.note}
              rows="4"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            ></textarea>
          </label>
          <p class="text-[10px] text-slate-500">
            ID: {selectedNode.id} · Number: {selectedNode.number ?? '—'}
          </p>
        </div>
      {:else}
        <p class="text-xs text-slate-500">
          Click a node in the diagram to edit its fields.
        </p>
      {/if}
    </aside>
  </div>
</div>
{/if}
