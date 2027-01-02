<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { newItemID } from '../../item-id';
  import { storedObject } from '../../stored-object';
  import { createChartWriter, refreshFailure } from './chart-document';
  import { unlessChartChanged } from '../../chart-conflict.svelte';
  // RACIEditor renders a Roles × Tasks grid with R/A/C/I dropdowns
  // per cell. The backend's LayoutRACI runs validation (each task
  // must have exactly one A; should have at least one R) and the
  // results render as a coloured tray under the table.
  //
  // Storage shape (in db.charts.data):
  //   {
  //     "roles": ["PM", "Dev", "QA"],
  //     "tasks": [{"id":"t1","title":"Plan"}, ...],
  //     "assignments": {
  //       "t1": {"PM": "A", "Dev": "R", "QA": "C"},
  //       ...
  //     }
  //   }

  import { onMount, onDestroy } from 'svelte';
  import ChartMessages from './ChartMessages.svelte';
  import { session, goto } from '../../session.svelte';
  import { onSaveKey } from '../../save-key';
  import { separateRepeatedIDs } from './repeated-ids';
  import { insertAt, once, refuseUndo, RemovedCells, undoToasts } from './undo-restore';
  import { autosave } from '../../autosave.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';
  import ChartLoading from './ChartLoading.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import SavedAt from './SavedAt.svelte';

  interface RACITask {
    id: string;
    title: string;
    note?: string;
  }
  interface RACIDoc {
    roles: string[];
    tasks: RACITask[];
    assignments: Record<string, Record<string, string>>;
  }
  interface RACICell {
    task_id: string;
    role: string;
    value: string;
  }
  interface Validation {
    issues?: string[];
    error_count: number;
  }
  interface RACILayout {
    roles: string[];
    tasks: RACITask[];
    cells: RACICell[];
    validation: Validation;
  }

  const VALUES: { value: string; label: string; tone: string }[] = [
    { value: '', label: '—', tone: 'bg-slate-900 text-slate-500' },
    { value: 'R', label: 'R', tone: 'bg-cyan-900 text-cyan-200' },
    { value: 'A', label: 'A', tone: 'bg-emerald-900 text-emerald-200' },
    { value: 'C', label: 'C', tone: 'bg-amber-900 text-amber-200' },
    { value: 'I', label: 'I', tone: 'bg-slate-700 text-slate-200' },
  ];

  const offerUndo = undoToasts();
  const removedCells = new RemovedCells<string | undefined>(undefined);
  let chart = $state<ChartRecord | null>(null);
  let doc = $state<RACIDoc>({ roles: [], tasks: [], assignments: {} });
  let layout = $state<RACILayout>({ roles: [], tasks: [], cells: [], validation: { error_count: 0 } });
  let status = $state('');
  let failure = $state('');
  let saving = $state(false);
  // Set on every successful SaveChart (auto-persist and manual save alike).
  let lastSavedAt = $state<Date | null>(null);
  // Set when the initial GetChart fails: renders a full-screen error with
  // a way back instead of a stuck editor + unhandled promise rejection.
  let loadError = $state('');

  // Form state for new-role / new-task quick-add inputs.
  let newRole = $state('');
  let newTaskTitle = $state('');

  let stopAutosave: (() => void) | null = null;
  // Set when the editor closes, which can be before its chart is there.
  let closed = false;

  onMount(async () => {
    if (!session.editingId) return;
    let repaired = false;
    try {
      const loaded = await desktopApi.GetChart(session.editingId);
      if (closed) return;
      const stored = storedObject<RACIDoc>(loaded.data, { roles: [], tasks: [], assignments: {} });
      repaired = separateRepeatedIDs(stored.tasks, 't', (task) => task.title, {
        // Both tasks showed the row kept under the shared ID.
        onChange: (task, oldID) => {
          if (stored.assignments[oldID]) stored.assignments[task.id] = { ...stored.assignments[oldID] };
        },
      });
      doc = stored;
      chart = loaded;
    } catch (err: any) {
      if (closed) return;
      loadError = t('chart.loadFailed', { error: String(err?.message ?? err) });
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

  onDestroy(() => {
    closed = true;
    stopAutosave?.();
  });

  const writer = createChartWriter();

  async function refreshLayout() {
    if (!chart) return;
    const r = await writer.refresh({ chart: () => chart!, data: () => JSON.stringify(doc) });
    if (r.stored) {
      chart = r.stored.chart;
      if (r.stored.wrote) lastSavedAt = new Date();
    }
    if (r.layout) layout = r.layout.body as RACILayout;
    failure = refreshFailure(r);
  }


  function addRole() {
    const name = newRole.trim();
    if (!name) return;
    if (doc.roles.includes(name)) {
      status = t('raci.roleExists', { name });
      return;
    }
    doc.roles.push(name);
    doc.roles = [...doc.roles];
    newRole = '';
    status = '';
    void refreshLayout();
  }
  function removeRole(name: string) {
    // Removing a role also deletes its column of assignments; Undo puts
    // back the role and those cells for tasks that still exist, keeping
    // later edits. A role added since under the same name wins (REL-09).
    const index = doc.roles.indexOf(name);
    for (const task of doc.tasks) removedCells.put(task.id, name, doc.assignments[task.id]?.[name]);
    doc.roles = doc.roles.filter((r) => r !== name);
    for (const task of doc.tasks) {
      const row = doc.assignments[task.id];
      if (row) delete row[name];
    }
    void refreshLayout();
    offerUndo(t('raci.roleDeleted', { name }), {
      type: 'info',
      undo: once(() => {
        if (doc.roles.includes(name)) return refuseUndo('conflict');
        doc.roles = insertAt(doc.roles, name, index);
        for (const task of doc.tasks) {
          const value = removedCells.get(task.id, name);
          if (value === undefined) continue;
          doc.assignments[task.id] ??= {};
          doc.assignments[task.id][name] ??= value;
        }
        doc.assignments = { ...doc.assignments };
        void refreshLayout();
      }),
    });
  }

  function addTask() {
    const title = newTaskTitle.trim();
    if (!title) return;
    doc.tasks.push({ id: newItemID('t'), title });
    doc.tasks = [...doc.tasks];
    newTaskTitle = '';
    void refreshLayout();
  }
  function removeTask(id: string) {
    const index = doc.tasks.findIndex((task) => task.id === id);
    if (index < 0) return;
    const removed = $state.snapshot(doc.tasks[index]);
    const row = $state.snapshot(doc.assignments[id]);
    for (const role of doc.roles) removedCells.put(id, role, row?.[role]);
    doc.tasks = doc.tasks.filter((task) => task.id !== id);
    delete doc.assignments[id];
    void refreshLayout();
    offerUndo(t('chart.taskDeleted'), {
      type: 'info',
      // Put back only this task and its row, keeping later edits (REL-09).
      undo: once(() => {
        if (doc.tasks.some((task) => task.id === id)) return refuseUndo('conflict');
        doc.tasks = insertAt(doc.tasks, removed, index);
        const cells = doc.roles.flatMap((role) => {
          const value = removedCells.get(id, role);
          return value === undefined ? [] : [[role, value]];
        });
        if (row || cells.length) doc.assignments = { ...doc.assignments, [id]: { ...row, ...Object.fromEntries(cells) } };
        void refreshLayout();
      }),
    });
  }
  function renameTask(id: string, title: string) {
    const task = doc.tasks.find((x) => x.id === id);
    if (task) task.title = title;
  }

  function getCell(taskId: string, role: string): string {
    return doc.assignments[taskId]?.[role] ?? '';
  }

  function setCell(taskId: string, role: string, value: string) {
    doc.assignments[taskId] ??= {};
    if (value === '') {
      delete doc.assignments[taskId][role];
    } else {
      doc.assignments[taskId][role] = value;
    }
    doc.assignments = { ...doc.assignments };
    void refreshLayout();
  }

  function valueTone(v: string): string {
    return VALUES.find((x) => x.value === v)?.tone ?? VALUES[0].tone;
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
      if (writer.layoutOwed()) void refreshLayout();
      return true;
    } catch (err: any) {
      failure = unlessChartChanged(err, t('chart.saveFailed', { error: String(err) }));
      return false;
    } finally {
      saving = false;
    }
  }
</script>

<svelte:window onkeydown={onSaveKey(save)} />

{#if loadError}
  <div class="min-h-screen bg-slate-950 text-slate-200 flex items-center justify-center">
    <div class="text-center space-y-4 px-6">
      <p class="text-sm text-red-400 break-words" role="alert">{loadError}</p>
      <Button variant="primary" size="md" onclick={() => goto('dashboard')}>
        {t('chart.backToDashboard')}
      </Button>
    </div>
  </div>
{:else if !chart}
<ChartLoading kind={t('raci.title')} />
{:else}
<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        {t('chart.dashboard')}
      </Button>
      <ChartHeading kind={t('raci.title')} name={chart?.title} />
      {#if layout.validation.error_count > 0}
        <span class="text-xs px-2 py-1 bg-red-900 text-red-200 rounded-full">
          {t('raci.issues', { count: layout.validation.error_count })}
        </span>
      {/if}
    </div>
    <div class="flex items-center gap-3">
      <SavedAt at={lastSavedAt} />
      <button
        onclick={save}
        disabled={saving}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        {saving ? t('common.saving') : t('common.save')}
      </button>
    </div>
  </header>

  <main class="p-6 space-y-6">
    <ChartMessages {status} {failure} />

    <!-- Add controls -->
    <section class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <form
        onsubmit={(e) => { e.preventDefault(); addRole(); }}
        class="flex gap-2 items-end"
      >
        <label class="flex-1">
          <span class="text-xs text-slate-500 uppercase">{t('raci.newRole')}</span>
          <input
            bind:value={newRole}
            placeholder={t('raci.newRole.example')}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          />
        </label>
        <button
          type="submit"
          class="bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs rounded"
        >
          {t('raci.addRole')}
        </button>
      </form>
      <form
        onsubmit={(e) => { e.preventDefault(); addTask(); }}
        class="flex gap-2 items-end"
      >
        <label class="flex-1">
          <span class="text-xs text-slate-500 uppercase">{t('raci.newTask')}</span>
          <input
            bind:value={newTaskTitle}
            placeholder={t('raci.newTask.example')}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          />
        </label>
        <button
          type="submit"
          class="bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs rounded"
        >
          {t('chart.addTask')}
        </button>
      </form>
    </section>

    <!-- The matrix -->
    {#if doc.tasks.length === 0 || doc.roles.length === 0}
      <p class="text-sm text-slate-500 text-center py-8">
        {t('raci.empty')}
      </p>
    {:else}
      <div class="overflow-x-auto">
        <table class="w-full border border-slate-800 text-sm">
          <thead class="bg-slate-900">
            <tr>
              <th class="text-left p-2 border-b border-slate-800 sticky left-0 bg-slate-900">
                {t('chart.task')}
              </th>
              {#each doc.roles as role (role)}
                <th class="p-2 border-b border-slate-800 border-l text-center">
                  <div class="flex flex-col items-center gap-1">
                    <span>{role}</span>
                    <Button
                      variant="remove"
                      onclick={() => removeRole(role)}
                      class="text-[10px]"
                      aria-label={t('raci.removeRole', { role })} title={t('raci.removeRole', { role })}
                    >
                      {t('raci.remove')}
                    </Button>
                  </div>
                </th>
              {/each}
              <th class="p-2 border-b border-slate-800 w-8"></th>
            </tr>
          </thead>
          <tbody>
            {#each doc.tasks as task (task.id)}
              <tr>
                <td class="p-2 border-b border-slate-800 sticky left-0 bg-slate-950">
                  <input
                    value={task.title}
                    oninput={(e) => renameTask(task.id, (e.target as HTMLInputElement).value)}
                    onblur={refreshLayout}
                    aria-label={t('raci.taskName')}
                    class="w-full bg-transparent focus:bg-slate-900 px-2 py-1 rounded focus:outline focus:outline-cyan-500"
                  />
                </td>
                {#each doc.roles as role (role)}
                  {@const v = getCell(task.id, role)}
                  <td class="p-1 border-b border-slate-800 border-l text-center">
                    <select
                      value={v}
                      onchange={(e) => setCell(task.id, role, (e.target as HTMLSelectElement).value)}
                      aria-label={t('raci.cell', { task: task.title || t('chart.task'), role })}
                      class="w-full text-center font-bold rounded p-1 pl-6 cursor-pointer border-none {valueTone(v)}"
                    >
                      {#each VALUES as opt (opt.value)}
                        <option value={opt.value}>{opt.label}</option>
                      {/each}
                    </select>
                  </td>
                {/each}
                <td class="p-1 border-b border-slate-800 text-center">
                  <Button
                    variant="remove"
                    onclick={() => removeTask(task.id)}
                    class="text-xs"
                    aria-label={t('raci.removeTask')} title={t('raci.removeTask')}
                  >
                    ×
                  </Button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>

      <!-- Validation tray -->
      {#if layout.validation.issues && layout.validation.issues.length > 0}
        <section class="border border-red-900 bg-red-950/40 rounded p-4">
          <h2 class="text-xs font-bold tracking-widest uppercase text-red-300 mb-2">
            {t('raci.validation')}
          </h2>
          <ul class="space-y-1 text-xs text-red-200">
            <!-- Tasks with one title give the same sentence, so the text is no key. -->
            {#each layout.validation.issues as issue, i (i)}
              <li>· {issue}</li>
            {/each}
          </ul>
        </section>
      {/if}

      <!-- Legend -->
      <section class="text-xs text-slate-500 space-y-1">
        <div><span class="text-cyan-300 font-bold">R</span> {t('raci.legend.responsible')}</div>
        <div><span class="text-emerald-300 font-bold">A</span> {t('raci.legend.accountable')}</div>
        <div><span class="text-amber-300 font-bold">C</span> {t('raci.legend.consulted')}</div>
        <div><span class="text-slate-200 font-bold">I</span> {t('raci.legend.informed')}</div>
      </section>
    {/if}
  </main>
</div>
{/if}
