<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { unlessChartChanged } from '../../chart-conflict.svelte';
  import { desktopApi } from '../../desktop-api';
  import { newItemID } from '../../item-id';
  import { storedObject } from '../../stored-object';
  import { createChartWriter, refreshFailure } from './chart-document';
  // CauseEffectEditor is the generic cause-tree editor. Unlike Fishbone
  // (which has a fixed effect + categories + causes structure), this
  // chart represents an arbitrary tree of nested causes — useful for
  // 5-Whys drill-downs and other branching analyses.
  //
  // Mirrors the WBSEditor UX: visual tree on the left, side panel
  // on the right, "add child / sibling / delete" actions in the
  // header. The backend independently reimplements WBS's subtree-
  // sizing approach with axes swapped so the diagram grows leftward
  // from the effect (internal/charts/dag/causal_tree.go).

  import { onMount, onDestroy, untrack } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { separateRepeatedIDs, withDescendants } from './repeated-ids';
  import { once, refuseUndo, restoreChild, undoToasts } from './undo-restore';
  import { autosave } from '../../autosave.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';

  interface CauseNode {
    id: string;
    label: string;
    note?: string;
    children?: CauseNode[];
  }
  interface CausalDoc {
    effect: string;
    root: CauseNode | null;
  }
  interface NodeLayout {
    id: string;
    title: string;
    note?: string;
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
  let doc = $state<CausalDoc>({
    effect: '',
    root: { id: 'r', label: 'Root cause', children: [] },
  });
  // Only replaced whole, so its items need not be followed one by one. Links
  // find theirs by ID: searching the list for each one is slow and, on $state,
  // follows every item it passes (MI-10).
  let layout = $state.raw<Layout>({ nodes: [], edges: [], width: 0, height: 0 });
  const placeById = $derived(new Map(layout.nodes.map((n) => [n.id, n])));
  let selectedId = $state<string | null>('r');
  let status = $state('');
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
      const stored = storedObject<CausalDoc>(loaded.data, { effect: '', root: { id: 'r', label: 'Root cause', children: [] } });
      repaired = separateRepeatedIDs(withDescendants(stored.root), 'c', (cause) => cause.label);
      doc = stored;
      selectedId = stored.root?.id ?? null;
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
    const r = await writer.refresh({ chart: () => chart!, data: () => JSON.stringify(doc) });
    if (r.stored) {
      chart = r.stored.chart;
      if (r.stored.wrote) lastSavedAt = new Date();
    }
    if (r.layout) layout = r.layout.body as Layout;
    failure = refreshFailure(r);
  }


  function findById(n: CauseNode | null, id: string): CauseNode | null {
    if (!n) return null;
    if (n.id === id) return n;
    for (const c of n.children ?? []) {
      const f = findById(c, id);
      if (f) return f;
    }
    return null;
  }
  function findParent(n: CauseNode | null, id: string): CauseNode | null {
    if (!n) return null;
    for (const c of n.children ?? []) {
      if (c.id === id) return n;
      const f = findParent(c, id);
      if (f) return f;
    }
    return null;
  }
  function addChild() {
    const id = selectedId ?? doc.root?.id ?? 'r';
    if (!doc.root) return;
    const parent = findById(doc.root, id);
    if (!parent) return;
    parent.children = parent.children ?? [];
    const c: CauseNode = { id: newItemID('c'), label: 'Why?' };
    parent.children.push(c);
    selectedId = c.id;
    void refreshLayout();
  }
  function addSibling() {
    if (!doc.root || !selectedId || selectedId === doc.root.id) return;
    const parent = findParent(doc.root, selectedId);
    if (!parent) return;
    parent.children = parent.children ?? [];
    const c: CauseNode = { id: newItemID('c'), label: 'Why?' };
    parent.children.push(c);
    selectedId = c.id;
    void refreshLayout();
  }
  function deleteNode() {
    if (!doc.root || !selectedId || selectedId === doc.root.id) return;
    const parent = findParent(doc.root, selectedId);
    if (!parent || !parent.children) return;
    const id = selectedId;
    const index = parent.children.findIndex((c) => c.id === id);
    const subtree = $state.snapshot(parent.children[index]);
    const parentID = parent.id;
    parent.children = parent.children.filter((c) => c.id !== id);
    selectedId = null;
    void refreshLayout();
    offerUndo('Cause deleted', {
      type: 'info',
      // Put the cause and its children back under its parent, keeping later
      // edits (REL-09).
      undo: once(() => {
        if (!doc.root) return refuseUndo('parentGone');
        const outcome = restoreChild(doc.root, parentID, subtree, index);
        if (outcome !== 'restored') return refuseUndo(outcome);
        void refreshLayout();
      }),
    });
  }

  async function save() {
    if (!chart) return false;
    saving = true;
    status = '';
    failure = '';
    try {
      const data = JSON.stringify(doc);
      const updated = await writer.saveChart(() => ({ ...chart!, data }));
      chart = updated;
      lastSavedAt = new Date();
      status = `Saved at ${new Date().toLocaleTimeString()}.`;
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
    selectedId && doc.root ? findById(doc.root, selectedId) : null,
  );

  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    doc.effect;
    selectedNode?.label;
    selectedNode?.note;
    untrack(() => {
      if (debounceTimer) clearTimeout(debounceTimer);
      debounceTimer = setTimeout(() => void refreshLayout(), 350);
    });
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
<ChartLoading kind={t('chart.kind.causeEffect')} />
{:else}
<div class="editor-page bg-slate-950 text-slate-200 flex flex-col">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={t('chart.kind.causeEffect')} name={chart?.title} />
    </div>
    <div class="flex items-center gap-2">
      <SavedAt at={lastSavedAt} />
      <Button variant="secondary" size="sm" onclick={addChild}>+ Child cause</Button>
      <Button variant="secondary" size="sm" onclick={addSibling} disabled={!selectedId || selectedId === doc.root?.id}>+ Sibling</Button>
      <Button
        variant="canvas-danger"
        size="sm"
        onclick={deleteNode}
        disabled={!selectedId || selectedId === doc.root?.id}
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
    <main class="relative flex-1 overflow-auto p-6">
      <label class="block mb-4 max-w-md">
        <span class="text-xs text-slate-500 uppercase">Effect (final outcome)</span>
        <input
          bind:value={doc.effect}
          placeholder="e.g. Customer churn"
          class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
      <svg
        role="application"
        aria-label="Cause-and-Effect diagram"
        width={Math.max(layout.width + 40, 700)}
        height={Math.max(layout.height + 40, 300)}
        class="bg-slate-900 border border-slate-800 rounded"
      >
        <g transform="translate(20,20)">
          <!-- edges -->
          {#each layout.edges as e (e.from + '-' + e.to)}
            {@const from = placeById.get(e.from)}
            {@const to = placeById.get(e.to)}
            {#if from && to}
              <path
                d={`M ${from.x} ${from.y + from.height / 2} L ${(from.x + to.x + to.width) / 2} ${from.y + from.height / 2} L ${(from.x + to.x + to.width) / 2} ${to.y + to.height / 2} L ${to.x + to.width} ${to.y + to.height / 2}`}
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
              onclick={() => (selectedId = n.id)}
              onkeydown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  selectedId = n.id;
                }
              }}
              role="button"
              tabindex="0"
              aria-label={n.title}
              aria-pressed={selectedId === n.id}
              class="cursor-pointer"
            >
              <rect
                width={n.width}
                height={n.height}
                rx="6"
                fill={n.id === doc.root?.id ? '#0e7490' : selectedId === n.id ? '#155e75' : '#1e293b'}
                stroke={selectedId === n.id ? '#22d3ee' : '#334155'}
                stroke-width="1.5"
              />
              <text x="8" y="22" font-size="11" fill="#f1f5f9" font-weight="bold">
                {n.title.length > 22 ? n.title.slice(0, 21) + '…' : n.title}
              </text>
              {#if n.note}
                <text x="8" y="38" font-size="9" fill="#cbd5e1">
                  {n.note.length > 28 ? n.note.slice(0, 27) + '…' : n.note}
                </text>
              {/if}
            </g>
          {/each}
        </g>
      </svg>
    </main>

    <aside class="relative w-80 border-l border-slate-800 p-4 bg-slate-900 overflow-y-auto">
      <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-4">
        Selected cause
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
            <span class="text-xs text-slate-500 uppercase">Note</span>
            <textarea
              bind:value={selectedNode.note}
              rows="4"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            ></textarea>
          </label>
          <p class="text-[10px] text-slate-500">ID: {selectedNode.id}</p>
        </div>
      {:else}
        <p class="text-xs text-slate-500">Click a cause in the diagram to edit it.</p>
      {/if}
    </aside>
  </div>
</div>
{/if}
