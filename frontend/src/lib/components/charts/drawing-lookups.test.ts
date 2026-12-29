// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, render, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { session } from '../../session.svelte';
import ActivityEditor from './ActivityEditor.svelte';
import CPMEditor from './CPMEditor.svelte';
import CauseEffectEditor from './CauseEffectEditor.svelte';
import GanttEditor from './GanttEditor.svelte';
import WBSEditor from './WBSEditor.svelte';
import WorkflowEditor from './WorkflowEditor.svelte';

const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));

afterEach(() => {
  vi.restoreAllMocks();
  cleanup();
  autosave.discardAll();
  session.editingId = null;
});

interface Item { id: string; label: string }
const tree = (items: Item[]) => ({ ...items[0], children: items.slice(1) });

// CPM stands for the editors that share _layered_editor_shell.
const editors = [
  ['cpm', CPMEditor, (nodes: Item[]) => ({ nodes, edges: [] })],
  ['gantt', GanttEditor, (nodes: Item[]) => ({ nodes, edges: [] })],
  ['activity', ActivityEditor, (nodes: Item[]) => ({ swimlanes: [{ id: 'l', name: 'Lane' }], nodes, edges: [] })],
  ['cause and effect', CauseEffectEditor, (nodes: Item[]) => ({ effect: 'Effect', root: tree(nodes) })],
  ['wbs', WBSEditor, (nodes: Item[]) => ({ root: tree(nodes) })],
  ['workflow', WorkflowEditor, (nodes: Item[]) => ({ nodes, edges: [] })],
] as [string, Component, (nodes: Item[]) => unknown][];

// idReads opens a chart of `count` items in a chain, waits until every link is
// drawn, and returns how often the drawing read the ID of an item.
async function idReads(kind: string, Editor: Component, doc: (nodes: Item[]) => unknown, count: number): Promise<number> {
  let reads = 0;
  const ids = Array.from({ length: count }, (_, i) => `T${i}`);
  const nodes = ids.map((id, i) =>
    Object.defineProperty(
      { id, label: id, title: id, shape: 'process', depth: i, x: i * 5, y: 0, width: 10, height: 10, es: i, ef: i + 1, percent_complete: 0 },
      'id',
      { enumerable: true, get: () => (reads++, id) },
    ),
  );
  const edges = ids.slice(1).map((to, i) => ({ from: ids[i], to }));
  const drawing = { nodes, edges, swimlanes: [], width: 100, height: 100 };
  const body =
    kind === 'cpm' ? { layout: drawing }
    : kind === 'gantt' ? { layout: { rows: nodes, deps: edges, horizon: count } }
    : drawing;
  const chart = { id: 'c', project_id: 'p', kind, title: 'Chart', data: JSON.stringify(doc(ids.map((id) => ({ id, label: id })))), config: '{}', version: 1 };
  backend.current = new Proxy({ GetChart: async () => chart, LayoutChart: async () => ({ body }) } as Record<string, unknown>, {
    get: (target, name: string) => target[name] ?? (async () => []),
  });
  session.editingId = 'c';
  const ui = render(Editor);
  // A link is a path without a fill; a task shape or an arrowhead has one.
  await waitFor(() => expect(ui.container.querySelectorAll('path[fill="none"]')).toHaveLength(count - 1));
  cleanup();
  return reads;
}

// Each link searched all items for its two ends. Svelte then followed every
// item from every link, so memory grew with their product: opening 10,000
// tasks in the CPM editor needed more than 6 GB (MI-9, MI-10).
it.each(editors)('%s: opening a chart reads its items in proportion to their number', async (kind, Editor, doc) => {
  // Some editors draw only what is in and near the window: show all of it.
  vi.spyOn(window, 'innerWidth', 'get').mockReturnValue(10_000);
  vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(10_000);
  const small = await idReads(kind, Editor, doc, 40);
  const large = await idReads(kind, Editor, doc, 160);
  expect(large).toBeLessThan(6 * small);
});
