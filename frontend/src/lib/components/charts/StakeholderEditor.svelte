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
  // StakeholderEditor: Power × Interest 2x2 plot.
  //
  // Each stakeholder has a Power (low/high) and Interest (low/high)
  // classification. The backend places them inside the appropriate
  // quadrant and assigns the canonical engagement strategy:
  //
  //   high power, high interest  → Manage Closely
  //   high power, low interest   → Keep Satisfied
  //   low  power, high interest  → Keep Informed
  //   low  power, low interest   → Monitor
  //
  // Left pane: editable stakeholder list. Right pane: SVG plot.

  import { onMount, onDestroy } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import SavedAt from './SavedAt.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { separateRepeatedIDs } from './repeated-ids';
  import { insertAt, once, refuseUndo, undoToasts } from './undo-restore';
  import { autosave } from '../../autosave.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';

  interface Stakeholder {
    id: string;
    name: string;
    role?: string;
    power: string;    // 'low' | 'high'
    interest: string; // 'low' | 'high'
    strategy?: string;
    note?: string;
  }
  interface StakeholderDoc {
    stakeholders: Stakeholder[];
  }
  interface PlotPoint {
    id: string;
    name: string;
    role?: string;
    power: string;
    interest: string;
    strategy: string;
    x: number;
    y: number;
  }
  interface QuadrantLabel {
    power: string;
    interest: string;
    title: string;
    strategy: string;
  }
  interface StakeholderLayout {
    points: PlotPoint[];
    quadrants: QuadrantLabel[];
  }

  const offerUndo = undoToasts();
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<StakeholderDoc>({ stakeholders: [] });
  let layout = $state<StakeholderLayout>({ points: [], quadrants: [] });
  let selectedId = $state<string | null>(null);
  let status = $state('');
  let failure = $state('');
  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');

  // Canvas dimensions for the plot. The backend returns x/y in 0..1
  // so the canvas scale is up to us.
  const W = 560;
  const H = 480;

  let stopAutosave: (() => void) | null = null;
  // Set when the editor closes, which can be before its chart is there.
  let closed = false;

  onMount(async () => {
    if (!session.editingId) return;
    let repaired = false;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (closed) return;
      const stored = storedObject<StakeholderDoc>(loaded.data, { stakeholders: [] });
      repaired = separateRepeatedIDs(stored.stakeholders, 'sh', (person) => person.name);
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
    const r = await writer.refresh({ chart: () => chart!, data: () => JSON.stringify(doc) });
    if (r.stored) {
      chart = r.stored.chart;
      if (r.stored.wrote) lastSavedAt = new Date();
    }
    if (r.layout) layout = r.layout.body as StakeholderLayout;
    failure = refreshFailure(r);
  }


  function addStakeholder() {
    const s: Stakeholder = {
      id: newItemID('sh'),
      name: 'New stakeholder',
      power: 'low',
      interest: 'low',
    };
    doc.stakeholders.push(s);
    doc.stakeholders = [...doc.stakeholders];
    selectedId = s.id;
    void refreshLayout();
  }
  function removeStakeholder(id: string) {
    const index = doc.stakeholders.findIndex((s) => s.id === id);
    if (index < 0) return;
    const removed = $state.snapshot(doc.stakeholders[index]);
    doc.stakeholders = doc.stakeholders.filter((s) => s.id !== id);
    if (selectedId === id) selectedId = null;
    void refreshLayout();
    offerUndo('Stakeholder deleted', {
      type: 'info',
      // Put back only this stakeholder, keeping later edits (REL-09).
      undo: once(() => {
        if (doc.stakeholders.some((s) => s.id === id)) return refuseUndo('conflict');
        doc.stakeholders = insertAt(doc.stakeholders, removed, index);
        void refreshLayout();
      }),
    });
  }

  let selected = $derived(
    selectedId ? doc.stakeholders.find((s) => s.id === selectedId) : null,
  );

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

  // Debounced re-layout on selected stakeholder edits.
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    if (!selected) return;
    selected.name;
    selected.role;
    selected.power;
    selected.interest;
    selected.note;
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

  // Tone for the four quadrants — colour-coded by engagement intensity.
  function quadrantTone(power: string, interest: string): string {
    if (power === 'high' && interest === 'high') return 'fill-red-950/40';
    if (power === 'high' && interest === 'low')  return 'fill-amber-950/40';
    if (power === 'low' && interest === 'high')  return 'fill-cyan-950/40';
    return 'fill-slate-900/30';
  }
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
<ChartLoading kind={t('chart.kind.stakeholder')} />
{:else}
<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <ChartHeading kind={t('chart.kind.stakeholder')} name={chart?.title} />
    </div>
    <div class="flex items-center gap-2">
      <SavedAt at={lastSavedAt} />
      <button
        onclick={addStakeholder}
        class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded"
      >
        + Stakeholder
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

  <div class="flex">
    <!-- Stakeholder list -->
    <aside class="w-72 lg:w-96 shrink-0 border-r border-slate-800 p-4 overflow-y-auto h-[calc(100vh-50px)]">
      <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-3">
        Stakeholders
      </h2>
      {#if doc.stakeholders.length === 0}
        <p class="text-xs text-slate-500">
          No stakeholders yet. Click <strong>+ Stakeholder</strong>.
        </p>
      {:else}
        <ul class="space-y-2">
          {#each doc.stakeholders as s (s.id)}
            <li>
              <button
                onclick={() => (selectedId = s.id)}
                class="w-full text-left p-2 rounded border {selectedId === s.id ? 'border-cyan-500 bg-slate-900' : 'border-slate-800 hover:bg-slate-900'}"
              >
                <div class="font-bold text-sm">{s.name}</div>
                <div class="text-[10px] text-slate-500 uppercase tracking-widest">
                  {s.power} power · {s.interest} interest
                </div>
                {#if s.role}
                  <div class="text-xs text-slate-400">{s.role}</div>
                {/if}
              </button>
            </li>
          {/each}
        </ul>
      {/if}

      {#if selected}
        <div class="mt-6 border-t border-slate-800 pt-4 space-y-3 text-sm">
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Name</span>
            <input
              bind:value={selected.name}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Role</span>
            <input
              bind:value={selected.role}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <div class="grid grid-cols-2 gap-2">
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Power</span>
              <!-- One-way plus onchange: bind:value on a <select> writes its first option into a field the stored chart omits, so selecting an item saved the chart. -->
              <select
                value={selected.power || 'low'}
                onchange={(e) => (selected.power = e.currentTarget.value)}
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded"
              >
                <option value="low">Low</option>
                <option value="high">High</option>
              </select>
            </label>
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Interest</span>
              <select
                value={selected.interest || 'low'}
                onchange={(e) => (selected.interest = e.currentTarget.value)}
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded"
              >
                <option value="low">Low</option>
                <option value="high">High</option>
              </select>
            </label>
          </div>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Notes</span>
            <textarea
              bind:value={selected.note}
              rows="3"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            ></textarea>
          </label>
          <button
            onclick={() => removeStakeholder(selected!.id)}
            class="text-xs text-red-400 hover:text-red-300"
          >
            Remove stakeholder
          </button>
        </div>
      {/if}
    </aside>

    <!-- Plot -->
    <!-- min-w-0 lets the plot scroll inside main; without it the fixed-width
         grid widened the page past the window and squeezed the list away. -->
    <main class="flex-1 min-w-0 overflow-auto p-6">
      <ChartMessages {status} {failure} />
      <svg
        role="application"
        aria-label="Stakeholder power-interest grid"
        width={W + 80}
        height={H + 80}
        class="bg-slate-900 border border-slate-800 rounded"
      >
        <!-- Axis labels -->
        <text x={40 + W / 2} y="20" font-size="11" class="fill-cyan-300" text-anchor="middle" font-weight="bold"
              style="text-transform: uppercase; letter-spacing: 2px;">
          Interest →
        </text>
        <text x="20" y={40 + H / 2} font-size="11" class="fill-cyan-300" text-anchor="middle" font-weight="bold"
              transform={`rotate(-90 20 ${40 + H / 2})`}
              style="text-transform: uppercase; letter-spacing: 2px;">
          Power →
        </text>

        <g transform="translate(40, 40)">
          <!-- Quadrant backgrounds -->
          {#each layout.quadrants as q (q.power + q.interest)}
            {@const x = q.interest === 'high' ? W / 2 : 0}
            {@const y = q.power === 'high' ? 0 : H / 2}
            <rect
              x={x}
              y={y}
              width={W / 2}
              height={H / 2}
              class="{quadrantTone(q.power, q.interest)} stroke-slate-700"
              stroke-width="1"
            />
            <text x={x + 10} y={y + 18} font-size="10" class="fill-slate-400"
                  style="text-transform: uppercase; letter-spacing: 1px;">
              {q.title}
            </text>
            <text x={x + 10} y={y + 36} font-size="14" class="fill-slate-100" font-weight="bold">
              {q.strategy}
            </text>
          {/each}

          <!-- Quadrant boundary lines emphasized -->
          <line x1={W / 2} y1="0" x2={W / 2} y2={H} stroke="#475569" stroke-width="1.5" />
          <line x1="0" y1={H / 2} x2={W} y2={H / 2} stroke="#475569" stroke-width="1.5" />

          <!-- Axis tick labels -->
          <text x="6" y={H - 6} font-size="9" class="fill-slate-400">low</text>
          <text x={W - 26} y={H - 6} font-size="9" class="fill-slate-400">high</text>
          <text x="6" y={H - 6 - H / 4} font-size="9" class="fill-slate-400"></text>

          <!-- Stakeholder points -->
          {#each layout.points as p (p.id)}
            <g
              transform={`translate(${p.x * W}, ${p.y * H})`}
              onclick={() => (selectedId = p.id)}
              role="button"
              tabindex="0"
              aria-label={p.name}
              aria-pressed={selectedId === p.id}
              onkeydown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  selectedId = p.id;
                }
              }}
              class="cursor-pointer"
            >
              <circle
                r="14"
                fill={selectedId === p.id ? '#0e7490' : '#1e293b'}
                stroke={selectedId === p.id ? '#22d3ee' : '#334155'}
                stroke-width="2"
              />
              <text y="4" font-size="10" fill="#f1f5f9" text-anchor="middle" font-weight="bold">
                {p.name.charAt(0).toUpperCase()}
              </text>
              <text y="32" font-size="10" class="fill-slate-300" text-anchor="middle">
                {p.name.length > 16 ? p.name.slice(0, 15) + '…' : p.name}
              </text>
            </g>
          {/each}
        </g>
      </svg>
    </main>
  </div>
</div>
{/if}
