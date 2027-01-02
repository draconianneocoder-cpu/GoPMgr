<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { unlessChartChanged } from '../../chart-conflict.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { desktopApi } from '../../desktop-api';
  import { storedObject } from '../../stored-object';
  import { createChartWriter, refreshFailure } from './chart-document';
  // FishboneEditor edits an Ishikawa diagram: one central Effect plus
  // N Categories, each containing a list of Causes.
  //
  // The right pane is a form. The left pane is the SVG diagram that
  // the backend's LayoutFishbone produced. We don't bind directly to
  // SVG primitives because the categories' bone geometry is computed
  // server-side from the data — every form change triggers a save +
  // re-layout, similar to the WBSEditor pattern.

  import { onMount, onDestroy } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { insertAt, once, refuseUndo, undoToasts } from './undo-restore';
  import { autosave } from '../../autosave.svelte';
  import ConfirmDialog from '../ConfirmDialog.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';

  interface FishboneCategory {
    name: string;
    causes: string[];
  }
  interface FishboneDoc {
    effect: string;
    categories: FishboneCategory[];
  }
  interface FishboneNode {
    id: string;
    type: 'effect' | 'category' | 'cause' | 'spine_start';
    label: string;
    x: number;
    y: number;
    width: number;
    height: number;
    side?: 'above' | 'below';
  }
  interface FishboneEdge {
    x1: number;
    y1: number;
    x2: number;
    y2: number;
    kind: 'spine' | 'bone' | 'cause';
  }
  interface FishboneLayout {
    nodes: FishboneNode[];
    edges: FishboneEdge[];
    width: number;
    height: number;
  }

  // The canonical Ishikawa "6 Ms" preset users can apply with one click.
  const SIX_MS = ['People', 'Process', 'Equipment', 'Materials', 'Environment', 'Measurement'];

  const offerUndo = undoToasts();
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<FishboneDoc>({ effect: '', categories: [] });
  let layout = $state.raw<FishboneLayout>({ nodes: [], edges: [], width: 0, height: 0 });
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
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (closed) return;
      doc = storedObject<FishboneDoc>(loaded.data, { effect: '', categories: [] });
      chart = loaded;
    } catch (err: any) {
      if (closed) return;
      loadError = `Could not load this chart: ${err?.message ?? err}`;
      return;
    }
    writer.opened(chart, JSON.stringify(doc));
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
    if (r.layout) layout = r.layout.body as FishboneLayout;
    failure = refreshFailure(r);
  }


  // Used `confirm()` — silently a no-op in the packaged macOS build, since
  // Wails v2.17.0's darwin WKUIDelegate implements none of the JS
  // confirm/alert/prompt panel methods (verified: no `runJavaScript*Panel`
  // implementation anywhere in the vendored module). Now routed through the
  // shared ConfirmDialog (a real DOM modal) instead; the replace-and-refresh
  // that used to run right after the guarded `confirm()` call now runs
  // inside the dialog's onConfirm callback instead.
  let confirmingSixMs = $state(false);
  // Guards against a second "Apply 6 Ms preset" click re-opening the dialog
  // while the first confirm's refreshLayout() (SaveChart + LayoutChart) is
  // still in flight — the button is enabled again the instant the dialog
  // closes, but the categories it would ask to replace are already the
  // preset's own categories mid-save.
  let applyingSixMs = $state(false);

  function applySixMs() {
    if (applyingSixMs) return;
    if (doc.categories.length > 0) {
      confirmingSixMs = true;
      return;
    }
    doc.categories = SIX_MS.map((name) => ({ name, causes: [] }));
    applyingSixMs = true;
    void refreshLayout().finally(() => {
      applyingSixMs = false;
    });
  }

  function confirmSixMs() {
    confirmingSixMs = false;
    doc.categories = SIX_MS.map((name) => ({ name, causes: [] }));
    applyingSixMs = true;
    void refreshLayout().finally(() => {
      applyingSixMs = false;
    });
  }

  function cancelSixMs() {
    confirmingSixMs = false;
  }

  function addCategory() {
    doc.categories.push({ name: 'New category', causes: [] });
    doc.categories = [...doc.categories];
    void refreshLayout();
  }
  function removeCategory(i: number) {
    // Removing a category deletes all its causes; Undo puts back the
    // category with them, keeping later edits (REL-09).
    const category = $state.snapshot(doc.categories[i]);
    doc.categories = doc.categories.filter((_, idx) => idx !== i);
    void refreshLayout();
    offerUndo('Category deleted', {
      type: 'info',
      undo: once(() => {
        doc.categories = insertAt(doc.categories, category, i);
        void refreshLayout();
      }),
    });
  }
  function addCause(catIdx: number) {
    doc.categories[catIdx].causes.push('');
    doc.categories = [...doc.categories];
  }
  function removeCause(catIdx: number, cIdx: number) {
    const cause = doc.categories[catIdx].causes[cIdx];
    const categoryName = doc.categories[catIdx].name;
    const categoryCount = doc.categories.length;
    doc.categories[catIdx].causes = doc.categories[catIdx].causes.filter((_, idx) => idx !== cIdx);
    doc.categories = [...doc.categories];
    void refreshLayout();
    offerUndo('Cause deleted', {
      type: 'info',
      // Put back only this cause, into its category (REL-09): the one in the
      // same place if it still has that name; else the only category with
      // that name (new categories share one, so a name alone is not enough);
      // else the one in the same place when only names changed.
      undo: once(() => {
        const named = doc.categories.flatMap((c, i) => (c.name === categoryName ? [i] : []));
        let at = -1;
        if (doc.categories[catIdx]?.name === categoryName) at = catIdx;
        else if (named.length === 1) at = named[0];
        else if (doc.categories.length === categoryCount) at = catIdx;
        if (at < 0) return refuseUndo('parentGone');
        doc.categories[at].causes = insertAt(doc.categories[at].causes, cause, cIdx);
        doc.categories = [...doc.categories];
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

  // Debounced re-layout on any field edit.
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    doc.effect;
    for (const c of doc.categories) {
      c.name;
      for (const cause of c.causes) {
        // touch each cause so the effect re-runs on edits
        void cause;
      }
    }
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => void refreshLayout(), 400);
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
<ChartLoading kind={t('chart.kind.fishbone')} />
{:else}
<div class="editor-page bg-slate-950 text-slate-200 flex flex-col">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={t('chart.kind.fishbone')} name={chart?.title} />
    </div>
    <div class="flex items-center gap-2">
      <SavedAt at={lastSavedAt} />
      <button
        onclick={applySixMs}
        disabled={applyingSixMs}
        class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded disabled:opacity-50"
      >
        Apply 6 Ms preset
      </button>
      <button onclick={addCategory} class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded">
        + Category
      </button>
      <button
        onclick={save}
        disabled={saving}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        {saving ? 'Saving...' : 'Save'}
      </button>
    </div>
  </header>
  <div class="px-6 [&>p]:mt-2"><ChartMessages {status} {failure} /></div>

  <div class="flex-1 min-h-0 flex">
    <!-- Diagram -->
    <main class="relative flex-1 overflow-auto p-6">
      {#if doc.categories.length === 0}
        <p class="text-sm text-slate-500 text-center mt-12">
          Empty diagram. Use the <strong>6 Ms preset</strong> or click <strong>+ Category</strong>.
        </p>
      {:else}
        <!-- Nothing in the drawing takes the focus, so it does itself: then the arrow keys scroll it. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <svg
          role="application"
          tabindex="0"
          aria-label="Fishbone diagram"
          width={Math.max(layout.width + 40, 700)}
          height={Math.max(layout.height + 40, 400)}
          class="bg-slate-900 border border-slate-800 rounded"
        >
          <g transform="translate(20,20)">
            <!-- edges first so nodes overlay them -->
            {#each layout.edges as e, i (i)}
              <line
                x1={e.x1}
                y1={e.y1}
                x2={e.x2}
                y2={e.y2}
                class={e.kind === 'spine' ? 'stroke-cyan-400' : e.kind === 'bone' ? 'stroke-slate-400' : 'stroke-slate-600'}
                stroke-width={e.kind === 'spine' ? 2.5 : e.kind === 'bone' ? 2 : 1}
              />
            {/each}
            <!-- nodes -->
            {#each layout.nodes as n (n.id)}
              {#if n.type === 'effect'}
                <rect
                  x={n.x}
                  y={n.y}
                  width={n.width}
                  height={n.height}
                  rx="6"
                  fill="#0e7490"
                  stroke="#22d3ee"
                  stroke-width="2"
                />
                <text
                  x={n.x + n.width / 2}
                  y={n.y + n.height / 2 + 5}
                  font-size="13"
                  fill="#f1f5f9"
                  text-anchor="middle"
                  font-weight="bold"
                >
                  {n.label || 'Effect'}
                </text>
              {:else if n.type === 'category'}
                <text
                  x={n.x + n.width / 2}
                  y={n.y + n.height / 2 + 4}
                  font-size="12"
                  class="fill-cyan-300"
                  text-anchor="middle"
                  font-weight="bold"
                >
                  {n.label}
                </text>
              {:else}
                <text
                  x={n.x + n.width}
                  y={n.y + n.height / 2 + 4}
                  font-size="10"
                  class="fill-slate-300"
                  text-anchor="end"
                >
                  {n.label}
                </text>
              {/if}
            {/each}
          </g>
        </svg>
      {/if}
    </main>

    <!-- Side editor -->
    <aside class="relative w-96 border-l border-slate-800 p-4 bg-slate-900 overflow-y-auto">
      <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-4">
        Effect &amp; categories
      </h2>

      <label class="block mb-4">
        <span class="text-xs text-slate-500 uppercase">Effect (the problem)</span>
        <input
          bind:value={doc.effect}
          placeholder="e.g. Production line defects"
          class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>

      {#each doc.categories as cat, i (i)}
        <div class="border border-slate-800 rounded p-3 mb-3 space-y-2">
          <div class="flex items-center gap-2">
            <input
              bind:value={cat.name}
              aria-label={t('fishbone.categoryName', { n: i + 1 })}
              class="flex-1 bg-slate-950 border border-slate-800 p-2 text-sm rounded focus:border-cyan-500 outline-none"
            />
            <Button
              variant="remove"
              onclick={() => removeCategory(i)}
              class="text-xs px-2"
              aria-label="Remove category" title="Remove category"
            >
              ×
            </Button>
          </div>

          {#each cat.causes as _, ci (ci)}
            <div class="flex gap-2">
              <input
                bind:value={cat.causes[ci]}
                placeholder="cause"
                aria-label={t('fishbone.causeName', { n: ci + 1, category: cat.name || t('fishbone.categoryName', { n: i + 1 }) })}
                class="flex-1 bg-slate-950 border border-slate-800 p-2 text-xs rounded focus:border-cyan-500 outline-none"
              />
              <Button
                variant="remove"
                onclick={() => removeCause(i, ci)}
                class="text-xs px-1"
                aria-label="Remove cause" title="Remove cause"
              >
                ×
              </Button>
            </div>
          {/each}

          <button
            onclick={() => addCause(i)}
            class="text-xs bg-slate-800 hover:bg-slate-700 px-2 py-1 rounded"
          >
            + Cause
          </button>
        </div>
      {/each}
    </aside>
  </div>
</div>
{/if}

<ConfirmDialog
  open={confirmingSixMs}
  title="Replace categories"
  message="Replace existing categories with the 6 Ms preset? This cannot be undone."
  tone="caution"
  confirmLabel="Replace"
  onConfirm={confirmSixMs}
  onCancel={cancelSixMs}
/>
