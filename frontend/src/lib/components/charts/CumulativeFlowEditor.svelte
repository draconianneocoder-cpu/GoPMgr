<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { t } from '../../i18n/i18n.svelte';
  // CumulativeFlowEditor: Days × States grid. Each cell is the WIP
  // count for a state on a day. State order (bottom-to-top of the
  // stack) is editable via the up/down arrows on each state header.
  import StatsEditorShell from './_stats_editor_shell.svelte';
  import Button from '../Button.svelte';
  import { insertAt, ItemKeys, once, RemovedCells, undoToasts } from './undo-restore';
  import { aligned, nextRowNumber } from './_stats_types';

  interface CumFlowDoc {
    title?: string;
    y_label?: string;
    days: (number | null)[];
    states: Record<string, (number | null)[]>;
    state_order: string[];
  }

  const offerUndo = undoToasts();
  const dayKeys = new ItemKeys();
  // A state is known by its name, which cannot be changed.
  const removedCells = new RemovedCells<number | null>(null);
  let doc = $state<CumFlowDoc>({
    title: '',
    y_label: 'WIP',
    days: [],
    states: {},
    state_order: [],
  });

  let newStateName = $state('');
  // The name that was refused because a state has it, while it is in the box.
  let refusedName = $state('');

  function addDay() {
    const next = nextRowNumber(doc.days, 1);
    for (const name of doc.state_order) {
      doc.states[name] = [...counts(name), null];
    }
    doc.days = [...doc.days, next];
    doc.states = { ...doc.states };
  }
  function removeDay(i: number) {
    const day = doc.days[i];
    const key = dayKeys.remove(i, doc.days.length);
    for (const name of doc.state_order) removedCells.put(key, name, counts(name)[i]);
    for (const name of doc.state_order) {
      doc.states[name] = counts(name).filter((_, idx) => idx !== i);
    }
    doc.days = doc.days.filter((_, idx) => idx !== i);
    doc.states = { ...doc.states };
    offerUndo(t('chart.dayDeleted'), {
      type: 'info',
      undo: once(() => {
        for (const name of doc.state_order) {
          doc.states[name] = insertAt(counts(name), removedCells.get(key, name), i);
        }
        dayKeys.insert(key, i, doc.days.length);
        doc.days = insertAt(doc.days, day, i);
        doc.states = { ...doc.states };
      }),
    });
  }
  function addState() {
    const name = newStateName.trim();
    if (!name) return;
    if (doc.state_order.includes(name)) {
      refusedName = name;
      return;
    }
    doc.state_order = [...doc.state_order, name];
    doc.states[name] = new Array(doc.days.length).fill(null);
    doc.states = { ...doc.states };
    newStateName = '';
  }
  function removeState(name: string) {
    const index = doc.state_order.indexOf(name);
    const values = counts(name);
    const days = dayKeys.now(doc.days.length);
    days.forEach((day, n) => removedCells.put(day, name, values[n]));
    const beyond = values.slice(days.length); // counts that have no day
    doc.state_order = doc.state_order.filter((s) => s !== name);
    delete doc.states[name];
    doc.states = { ...doc.states };
    offerUndo(t('chart.stateDeleted'), {
      type: 'info',
      undo: once(() => {
        if (doc.state_order.includes(name)) return void offerUndo(t('cfd.stateExists', { name }), { type: 'error' });
        doc.states = { ...doc.states, [name]: [...dayKeys.now(doc.days.length).map((day) => removedCells.get(day, name)), ...beyond] };
        doc.state_order = insertAt(doc.state_order, name, index);
      }),
    });
  }
  function moveState(name: string, dir: -1 | 1) {
    const i = doc.state_order.indexOf(name);
    const j = i + dir;
    if (i < 0 || j < 0 || j >= doc.state_order.length) return;
    const next = [...doc.state_order];
    [next[i], next[j]] = [next[j], next[i]];
    doc.state_order = next;
  }
  // A count missing from the stored document is 0; null is an empty box.
  function cell(state: string, day: number) {
    const value = doc.states[state]?.[day];
    return value === undefined ? 0 : value;
  }
  const counts = (state: string) => aligned(doc.states[state], doc.days.length, 0);
  function setCell(state: string, day: number, value: number | null) {
    doc.states[state] = counts(state);
    doc.states[state][day] = value;
    doc.states = { ...doc.states };
  }
</script>

<StatsEditorShell
  headingLabel="Cumulative Flow Diagram"
  initialDoc={{ title: '', y_label: 'WIP', days: [], states: {}, state_order: [] } as CumFlowDoc}
  bind:doc
>
  {#snippet dataEditor()}
    <div class="grid grid-cols-1 md:grid-cols-2 gap-4 mb-4 max-w-2xl">
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">Title</span>
        <input bind:value={doc.title} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
      <label class="block">
        <span class="text-xs text-slate-500 uppercase">Y-axis label</span>
        <input bind:value={doc.y_label} class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none" />
      </label>
    </div>

    <!-- State management -->
    <section class="mb-4">
      <h3 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">States (bottom to top)</h3>
      <ul class="flex flex-wrap gap-2 mb-3">
        {#each doc.state_order as name, i (name)}
          <li class="flex items-center gap-1 bg-slate-950 border border-slate-800 rounded px-2 py-1 text-xs">
            <button onclick={() => moveState(name, -1)} disabled={i === 0} class="text-slate-500 hover:text-cyan-400 disabled:opacity-30" aria-label="Move down">▼</button>
            <button onclick={() => moveState(name, 1)} disabled={i === doc.state_order.length - 1} class="text-slate-500 hover:text-cyan-400 disabled:opacity-30" aria-label="Move up">▲</button>
            <span class="font-bold">{name}</span>
            <Button variant="remove" class="ml-1" onclick={() => removeState(name)} aria-label="Remove state" title="Remove state">×</Button>
          </li>
        {/each}
      </ul>
      <form onsubmit={(e) => { e.preventDefault(); addState(); }} class="flex gap-2 max-w-md">
        <input
          bind:value={newStateName}
          placeholder="e.g. todo / doing / done"
          aria-label={t('cfd.newState')}
          class="flex-1 bg-slate-950 border border-slate-800 p-2 text-sm rounded focus:border-cyan-500 outline-none"
        />
        <button class="bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs rounded">+ State</button>
      </form>
      {#if refusedName && refusedName === newStateName.trim()}
        <p class="mt-1 text-xs text-red-400" role="alert">{t('cfd.stateExists', { name: refusedName })}</p>
      {/if}
    </section>

    <!-- Daily counts grid -->
    {#if doc.state_order.length > 0}
      <div class="overflow-x-auto">
        <table class="text-sm border border-slate-800">
          <thead class="bg-slate-950">
            <tr>
              <th class="p-2 text-left text-[10px] text-slate-500 uppercase border-b border-slate-800 w-20">Day</th>
              {#each doc.state_order as name (name)}
                <th class="p-2 text-center text-[10px] text-cyan-400 uppercase border-b border-l border-slate-800 min-w-[100px]">{name}</th>
              {/each}
              <th class="p-2 border-b border-l border-slate-800 w-12"></th>
            </tr>
          </thead>
          <tbody>
            {#each doc.days as _, di}
              <tr>
                <td class="p-1 border-b border-slate-800">
                  <input type="number" bind:value={doc.days[di]} aria-label={t('a11y.rowField', { field: t('a11y.col.day'), row: di + 1 })} class="w-full bg-transparent text-sm px-2 py-1 focus:bg-slate-950 rounded text-right" />
                </td>
                {#each doc.state_order as name (name)}
                  <td class="p-1 border-b border-l border-slate-800">
                    <input
                      type="number"
                      bind:value={() => cell(name, di), (value) => setCell(name, di, value)}
                      aria-label={t('a11y.dayValue', { series: name, day: doc.days[di] ?? di + 1 })}
                      class="w-full bg-transparent text-sm px-2 py-1 focus:bg-slate-950 rounded text-right"
                    />
                  </td>
                {/each}
                <td class="p-1 border-b border-l border-slate-800 text-center">
                  <Button variant="remove" class="text-xs" onclick={() => removeDay(di)} aria-label="Remove day" title="Remove day">×</Button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <button onclick={addDay} class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-2 rounded mt-3">+ Day</button>
    {:else}
      <p class="text-sm text-slate-500">Add at least one state to start the diagram.</p>
    {/if}
  {/snippet}
</StatsEditorShell>
