<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { definedEntries } from '../../desktop-dtos';
  import { desktopApi } from '../../desktop-api';
  import { latestRequest } from '../../latest-request';
  // KanbanBoard renders the project's default board: N columns laid
  // out left-to-right with work-item cards in each column. Cards drag
  // between columns; the backend's MoveWorkItem persists the new
  // state + order in one round-trip.
  //
  // WIP indicators: each column header shows `count / limit`. When
  // count > limit > 0 the badge tints red.

  import { onMount } from 'svelte';
  import { session, goto, requestNavigation } from '../../session.svelte';
  import Button from '../Button.svelte';
  import WorkItemEditor from './WorkItemEditor.svelte';
  import ColumnManager from './ColumnManager.svelte';
  import { isWorkItemGone } from './work-item-errors';

  let board = $state<AgileBoard | null>(null);
  let columns = $state<AgileColumn[]>([]);
  let items = $state<AgileWorkItem[]>([]);
  let sprints = $state<AgileSprint[]>([]);
  let wipCounts = $state<Record<string, number>>({});
  let loading = $state(true);
  let error = $state('');
  let refreshError = $state('');

  // Editor modal state.
  let editing = $state<AgileWorkItem | null>(null);
  let managingColumns = $state(false);

  // Closing the panel drops its rows, so the unsaved-changes prompt asks
  // about edited ones first, as it does for the other editors on a view.
  function closeColumns() {
    requestNavigation(session.view, session.editingId, async () => {
      managingColumns = false;
      return false; // stays on this view
    });
  }

  // Items per column, for the column manager's delete guard.
  const itemCounts = $derived(
    items.reduce<Record<string, number>>((acc, i) => {
      acc[i.state] = (acc[i.state] ?? 0) + 1;
      return acc;
    }, {}),
  );

  // Drag state.
  let draggingID = $state<string | null>(null);

  onMount(async () => {
    loading = true;
    try {
      const res = await desktopApi.EnsureDefaultBoard();
      board = res.board;
      columns = res.columns ?? [];
      await refresh();
    } catch (err: any) {
      error = `Could not load board: ${err}`;
    } finally {
      loading = false;
    }
  });

  const startRequest = latestRequest();

  // An answer or failure that a newer refresh has overtaken is dropped.
  async function refresh() {
    if (!board) return;
    const isLatest = startRequest();
    try {
      const [its, sps, wips] = await Promise.all([
        desktopApi.ListWorkItems('', '', ''),
        desktopApi.ListSprints(),
        desktopApi.WIPCounts(),
      ]);
      if (!isLatest()) return;
      // Items shown on the board: everything that is NOT in the backlog.
      items = (its ?? []).filter((i) => i.state !== 'backlog');
      sprints = sps ?? [];
      wipCounts = definedEntries(wips);
      refreshError = '';
    } catch (err) {
      if (isLatest()) throw err;
    }
  }

  // For use after a change that is already stored: a failure here means that
  // the board may be out of date, not that the change failed.
  async function refreshAfterChange() {
    try {
      await refresh();
    } catch (err) {
      refreshError = `The board may be out of date: ${err}`;
    }
  }

  function itemsInColumn(colID: string): AgileWorkItem[] {
    return items
      .filter((i) => i.state === colID)
      .sort((a, b) => a.order_idx - b.order_idx);
  }

  function openNew() {
    if (columns.length === 0) return;
    editing = {
      id: '',
      project_id: session.project!.id,
      type: 'story',
      title: '',
      description: '',
      state: columns[0].id,
      points: 0,
      assignee: '',
      sprint_id: '',
      priority: 'medium',
      order_idx: 0,
      created_at: '',
      updated_at: '',
    };
  }

  // Open the stored copy, not the list's: the item may have changed or been
  // deleted since the list loaded (in another view, or through autosave).
  // Repeat clicks while it loads are ignored.
  let opening = false;
  async function openExisting(item: AgileWorkItem) {
    if (opening) return;
    opening = true;
    error = '';
    try {
      editing = await desktopApi.GetWorkItem(item.id);
    } catch (err) {
      if (!isWorkItemGone(err)) {
        error = `Could not open the work item: ${err}`;
        return;
      }
      try {
        await refresh();
        error = 'That work item no longer exists. The list has been refreshed.';
      } catch (refreshErr) {
        error = `That work item no longer exists. The list could not be refreshed: ${refreshErr}`;
      }
    } finally {
      opening = false;
    }
  }

  function onSaved(saved: AgileWorkItem) {
    const idx = items.findIndex((i) => i.id === saved.id);
    if (idx >= 0) {
      items[idx] = saved;
    } else if (saved.state !== 'backlog') {
      items = [...items, saved];
    }
    void refreshAfterChange(); // re-fetch counts
  }

  function onDeleted(id: string) {
    items = items.filter((i) => i.id !== id);
    void refreshAfterChange();
  }

  // ----- Drag-and-drop -----

  function onDragStart(e: DragEvent, id: string) {
    draggingID = id;
    e.dataTransfer?.setData('text/plain', id);
  }
  function onDragOver(e: DragEvent) {
    e.preventDefault();
  }
  async function onDrop(e: DragEvent, targetCol: string) {
    e.preventDefault();
    const id = draggingID;
    draggingID = null;
    if (!id) return;
    const item = items.find((i) => i.id === id);
    if (!item || item.state === targetCol) return;

    // New order_idx: append at the end of the target column.
    const newOrder = itemsInColumn(targetCol).length;
    error = '';
    try {
      await desktopApi.MoveWorkItem(id, targetCol, newOrder);
      // Update the current list: a refresh may have replaced it meanwhile.
      items = items.map((i) => (i.id === id ? { ...i, state: targetCol, order_idx: newOrder } : i));
      void refreshAfterChange();
    } catch (err: any) {
      error = `Move failed: ${err}`;
    }
  }

  // Priority → tint class.
  function priorityTint(p: AgilePriority): string {
    switch (p) {
      case 'urgent': return 'border-l-4 border-red-500';
      case 'high':   return 'border-l-4 border-amber-500';
      case 'medium': return 'border-l-4 border-cyan-500';
      default:       return 'border-l-4 border-slate-700';
    }
  }

  // WIP badge state.
  function wipState(col: AgileColumn): { text: string; tone: string } {
    const count = wipCounts[col.id] ?? 0;
    if (col.wip_limit <= 0) {
      return { text: String(count), tone: 'bg-slate-800 text-slate-300' };
    }
    const breached = count > col.wip_limit;
    return {
      text: `${count} / ${col.wip_limit}`,
      tone: breached ? 'bg-red-900 text-red-200' : 'bg-slate-800 text-slate-300',
    };
  }
</script>

<div class="min-h-screen bg-slate-950 text-slate-200 flex flex-col">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">
        Kanban · {board?.name ?? '...'}
      </h1>
    </div>
    <div class="flex gap-2">
      <button
        onclick={() => (managingColumns ? closeColumns() : (managingColumns = true))}
        disabled={!board}
        aria-expanded={managingColumns}
        class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded"
      >
        Columns
      </button>
      <button
        onclick={() => goto('backlog')}
        class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded"
      >
        Backlog
      </button>
      <button
        onclick={openNew}
        disabled={columns.length === 0}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        + Work item
      </button>
    </div>
  </header>

  {#if managingColumns && board}
    <ColumnManager
      boardId={board.id}
      {columns}
      {itemCounts}
      onchange={(cols) => {
        columns = cols;
        void refreshAfterChange();
      }}
      onclose={closeColumns}
    />
  {/if}

  <main class="flex-1 overflow-x-auto p-6">
    {#if error}
      <p class="text-xs text-red-400 mb-3" role="alert">{error}</p>
    {/if}
    {#if refreshError}
      <p class="text-xs text-red-400 mb-3" role="alert">{refreshError}</p>
    {/if}

    {#if loading}
      <p class="text-sm text-slate-500">Loading board...</p>
    {:else if columns.length === 0}
      <p class="text-sm text-slate-500">No columns on this board yet.</p>
    {:else}
      <div class="flex gap-4 min-h-[60vh]">
        {#each columns as col (col.id)}
          {@const wip = wipState(col)}
          <section
            class="flex-shrink-0 w-72 bg-slate-900 border border-slate-800 rounded-lg flex flex-col"
            aria-label={`${col.name} work items`}
            ondragover={onDragOver}
            ondrop={(e) => onDrop(e, col.id)}
          >
            <header class="px-3 py-2 border-b border-slate-800 flex items-center justify-between">
              <span class="text-xs font-bold tracking-widest uppercase text-cyan-400">
                {col.name}
              </span>
              <span class="text-[10px] px-2 py-0.5 rounded {wip.tone}">{wip.text}</span>
            </header>
            <ul class="flex-1 p-2 space-y-2 overflow-y-auto">
              {#each itemsInColumn(col.id) as item (item.id)}
                <li>
                  <button
                    draggable="true"
                    ondragstart={(e) => onDragStart(e, item.id)}
                    onclick={() => openExisting(item)}
                    class="w-full text-left p-2 bg-slate-950 hover:bg-slate-800 rounded {priorityTint(item.priority)} cursor-grab active:cursor-grabbing"
                  >
                    <div class="text-sm font-bold text-slate-50">
                      {item.title || '(untitled)'}
                    </div>
                    <div class="flex items-center justify-between mt-1">
                      <span class="text-[10px] text-slate-500 uppercase">
                        {item.type}{item.points > 0 ? ` · ${item.points}pt` : ''}
                      </span>
                      {#if item.assignee}
                        <span class="text-[10px] text-cyan-400">{item.assignee}</span>
                      {/if}
                    </div>
                  </button>
                </li>
              {/each}
              {#if itemsInColumn(col.id).length === 0}
                <li class="text-[10px] text-slate-500 text-center py-4">
                  Drag a card here, or click + Work item.
                </li>
              {/if}
            </ul>
          </section>
        {/each}
      </div>
    {/if}
  </main>
</div>

<WorkItemEditor
  item={editing}
  {sprints}
  {columns}
  onClose={() => (editing = null)}
  {onSaved}
  {onDeleted}
/>
