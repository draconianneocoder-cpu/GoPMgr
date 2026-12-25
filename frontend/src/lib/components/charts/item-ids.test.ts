// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { t } from '../../i18n/i18n.svelte';
import { session } from '../../session.svelte';
import { dismissToast, getToasts } from '../../toast.svelte';
import ActivityEditor from './ActivityEditor.svelte';
import CauseEffectEditor from './CauseEffectEditor.svelte';
import CPMEditor from './CPMEditor.svelte';
import GanttEditor from './GanttEditor.svelte';
import NetworkEditor from './NetworkEditor.svelte';
import PERTEditor from './PERTEditor.svelte';
import RACIEditor from './RACIEditor.svelte';
import StakeholderEditor from './StakeholderEditor.svelte';
import WBSEditor from './WBSEditor.svelte';
import WorkflowEditor from './WorkflowEditor.svelte';

const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  autosave.discardAll();
  session.editingId = null;
  for (const toast of getToasts()) dismissToast(toast.id);
});

type Item = { id: string; children?: Item[]; swimlane_id?: string } & Record<string, unknown>;
// Doc holds the parts of every editor's document that these tests read.
type Doc = Record<'nodes' | 'swimlanes' | 'stakeholders' | 'tasks', Item[]> & {
  root: Item;
  edges?: unknown[];
  assignments?: Record<string, Record<string, string>>;
};
const tree = (item: Item): Item[] => [item, ...(item.children ?? []).flatMap(tree)];

// open shows a stored chart. LayoutChart refuses a chart that repeats an ID,
// as the backend does, so an editor that does not store the repair fails.
async function open(Editor: Component, doc: unknown, items: (doc: Doc) => Item[], beforeSave = async () => {}, waits = false) {
  const stored = { id: 'c', project_id: 'p', kind: 'k', title: 'Chart', data: JSON.stringify(doc), config: '{}', version: 1 };
  const read = () => items(JSON.parse(stored.data) as Doc);
  const layoutErrors: string[] = [];
  const layouts: string[] = [];
  backend.current = new Proxy({
    GetChart: async () => ({ ...stored }),
    SaveChart: async (next: typeof stored) => {
      const sent = { ...next };
      await beforeSave();
      return { ...Object.assign(stored, sent, { version: stored.version + 1 }) };
    },
    LayoutChart: async () => {
      if (new Set(read().map((i) => i.id ?? '')).size !== read().length) {
        layoutErrors.push('repeated ID');
        throw new Error('repeated ID');
      }
      layouts.push(stored.data);
      const empty = { nodes: [], edges: [], rows: [], deps: [], swimlanes: [], roles: [], tasks: [], points: [], quadrants: [], critical_path: [], horizon: 0, anchored: false, width: 1, height: 1, validation: { error_count: 0 } };
      return { body: { ...empty, layout: empty } };
    },
  } as Record<string, unknown>, { get: (target, name: string) => target[name] ?? vi.fn(async () => []) });
  session.editingId = 'c';
  const register = vi.spyOn(autosave, 'register');
  const ui = render(Editor);
  if (!waits) await waitFor(() => expect(register).toHaveBeenCalled());
  return { ui, stored, read, layoutErrors, layouts };
}

const layered = { nodes: [], edges: [] };
const nodes = (doc: Doc) => doc.nodes;

describe('an added chart item', () => {
  // Math.random gave 4 to 7 characters, so a large chart could repeat an ID.
  it.each([
    ['network', NetworkEditor, layered, nodes, '+ Node', 'n'],
    ['pert', PERTEditor, layered, nodes, '+ Node', 'n'],
    ['cpm', CPMEditor, layered, nodes, '+ Node', 'n'],
    ['gantt', GanttEditor, layered, nodes, '+ Task', 'n'],
    ['workflow', WorkflowEditor, layered, nodes, 'Subprocess', 'wf'],
    ['activity node', ActivityEditor, { swimlanes: [], ...layered }, nodes, 'Activity', 'ac'],
    ['swimlane', ActivityEditor, { swimlanes: [], ...layered }, (d: Doc) => d.swimlanes, '+ Swimlane', 'sw'],
    ['raci', RACIEditor, { roles: [], tasks: [], assignments: {} }, (d: Doc) => d.tasks, '+ Task', 't'],
    ['stakeholder', StakeholderEditor, { stakeholders: [] }, (d: Doc) => d.stakeholders, '+ Stakeholder', 'sh'],
    ['wbs', WBSEditor, { root: { id: 'r', title: 'Site', children: [] } }, (d: Doc) => tree(d.root).slice(1), '+ Child', 'n'],
    ['cause', CauseEffectEditor, { effect: '', root: { id: 'r', label: 'Root', children: [] } }, (d: Doc) => tree(d.root).slice(1), '+ Child cause', 'c'],
  ] as [string, Component, unknown, (d: Doc) => Item[], string, string][])('gets a version 7 UUID: %s', async (_name, Editor, doc, items, add, prefix) => {
    vi.spyOn(Math, 'random').mockReturnValue(0.5);
    const { ui, read } = await open(Editor, doc, items);
    if (Editor === (RACIEditor as Component)) await fireEvent.input(ui.getByPlaceholderText(t('raci.newTask.example')), { target: { value: 'Dig' } });
    // By its text: jsdom counts a button in a closed menu as hidden.
    await fireEvent.click(ui.getAllByText(add, { selector: 'button' })[0]);
    await waitFor(() => expect(read()).toHaveLength(1));
    expect(read()[0].id).toMatch(new RegExp(`^${prefix}_[0-9a-f]{12}7[0-9a-f]{3}[89ab][0-9a-f]{15}$`));
  });
});

describe('a stored chart that repeats an ID', () => {
  const twoTasks = { nodes: [{ id: 'a', label: 'Dig', duration: 4 }, { id: 'a', label: 'Pour', duration: 5 }], edges: [{ from: 'a', to: 'b' }] };
  it.each([
    ['network', NetworkEditor, twoTasks, nodes, true],
    ['pert', PERTEditor, twoTasks, nodes, true],
    ['cpm', CPMEditor, twoTasks, nodes, true],
    ['gantt', GanttEditor, twoTasks, nodes, true],
    ['workflow', WorkflowEditor, twoTasks, nodes, true],
    ['activity node', ActivityEditor, { swimlanes: [], ...twoTasks }, nodes, true],
    ['swimlane', ActivityEditor, { swimlanes: [{ id: 'a', name: 'Dig' }, { id: 'a', name: 'Pour' }], nodes: [{ id: 'x', label: 'X', swimlane_id: 'a' }], edges: [] }, (d: Doc) => d.swimlanes, true],
    ['stakeholder', StakeholderEditor, { stakeholders: [{ id: 'a', name: 'Dig', power: 'low', interest: 'low' }, { id: 'a', name: 'Pour', power: 'high', interest: 'low' }] }, (d: Doc) => d.stakeholders, false],
    ['no ID at all', StakeholderEditor, { stakeholders: [{ id: '', name: 'Dig', power: 'low', interest: 'low' }, { name: 'Pour', power: 'high', interest: 'low' }] }, (d: Doc) => d.stakeholders, false],
    ['raci', RACIEditor, { roles: ['PM'], tasks: [{ id: 'a', title: 'Dig' }, { id: 'a', title: 'Pour' }], assignments: { a: { PM: 'R' } } }, (d: Doc) => d.tasks, false],
    ['wbs', WBSEditor, { root: { id: 'r', title: 'Site', children: [{ id: 'a', title: 'Dig', children: [] }, { id: 'a', title: 'Pour', children: [] }] } }, (d: Doc) => tree(d.root), false],
    ['cause', CauseEffectEditor, { effect: '', root: { id: 'r', label: 'Root', children: [{ id: 'a', label: 'Dig', children: [] }, { id: 'a', label: 'Pour', children: [] }] } }, (d: Doc) => tree(d.root), false],
  ] as [string, Component, unknown, (d: Doc) => Item[], boolean][])('opens with every item kept, the last one under the shared ID: %s', async (kind, Editor, given, items, linked) => {
    const doc = given as Doc;
    const before = items(doc);
    const { stored, read, layoutErrors, layouts } = await open(Editor, doc, items);
    await waitFor(() => expect(new Set(read().map((i) => i.id)).size).toBe(before.length));

    const name = (i: Item) => i.label ?? i.name ?? i.title;
    expect(read().map(name)).toEqual(before.map(name));
    // The backend kept the last task with an ID in a baseline and in every
    // calculation, so that one keeps it, or it would be compared with the
    // dates of the other.
    const renamed = before.length - 2;
    const ids = (list: Item[]) => list.map((i) => i.id ?? '').filter((_, i) => i !== renamed);
    expect(ids(read())).toEqual(ids(before));
    expect(layoutErrors).toEqual([]);
    await waitFor(() => expect(layouts.at(-1)).toBe(stored.data));
    const after = JSON.parse(stored.data) as Doc;
    if (doc.edges) expect(after.edges).toEqual(doc.edges);
    if (kind === 'swimlane') expect(after.nodes[0].swimlane_id).toBe('a');
    // Both tasks showed this row, so both keep it.
    if (kind === 'raci') expect(after.assignments).toEqual({ a: { PM: 'R' }, [read()[0].id]: { PM: 'R' } });
    expect(getToasts().map((toast) => toast.message)).toEqual([
      'Dig had the same internal ID as another item, so it was given its own.' +
        (linked ? ' What was linked to that ID stays with the last item that had it. Check the links.' : ''),
    ]);
  });

  const adding = [
    ['network', NetworkEditor, twoTasks, nodes, '+ Node'],
    ['gantt', GanttEditor, twoTasks, nodes, '+ Task'],
    ['workflow', WorkflowEditor, twoTasks, nodes, 'Subprocess'],
    ['activity', ActivityEditor, { swimlanes: [], ...twoTasks }, nodes, 'Activity'],
    ['wbs', WBSEditor, { root: { id: 'r', title: 'Site', children: [{ id: 'a', title: 'Dig', children: [] }, { id: 'a', title: 'Pour', children: [] }] } }, (d: Doc) => tree(d.root), '+ Child'],
    ['cause', CauseEffectEditor, { effect: '', root: { id: 'r', label: 'Dig', children: [{ id: 'r', label: 'Pour', children: [] }] } }, (d: Doc) => tree(d.root), '+ Child cause'],
  ] as [string, Component, unknown, (d: Doc) => Item[], string][];

  // The editor is usable while the repair is being stored. An edit made then
  // must not be taken for the stored chart, or leaving would lose it.
  it.each(adding)('keeps an edit made while the repair is stored: %s', async (_name, Editor, doc, items, add) => {
    let release = () => {};
    const held = new Promise<void>((resolve) => { release = resolve; });
    const beforeSave = vi.fn(() => held);
    const { ui, read } = await open(Editor, doc, items, beforeSave, true);
    await waitFor(() => expect(beforeSave).toHaveBeenCalled());
    await fireEvent.click(ui.getAllByText(add, { selector: 'button' })[0]);
    release();
    // Leaving saves what still counts as unsaved.
    await waitFor(async () => {
      await autosave.saveAll();
      expect(read()).toHaveLength(items(doc as Doc).length + 1);
    });
  });

  it.each(adding)('says so when the repair cannot be stored, and keeps later edits as unsaved: %s', async (_name, Editor, doc, items, add) => {
    const { ui, stored } = await open(Editor, doc, items, () => Promise.reject(new Error('disk full')));
    await waitFor(() => expect(ui.container.textContent).toContain('disk full'));
    await fireEvent.click(ui.getAllByText(add, { selector: 'button' })[0]);
    expect(autosave.hasDirty()).toBe(true);
    expect(stored.data).toBe(JSON.stringify(doc));
  });
});

// The editor selected 'r' whatever the root's ID was: with another ID the
// button did nothing, and after a repair 'r' can be a cause below the root.
it.each([
  ['a root with another ID', { id: 'top', label: 'Late', children: [] }],
  ['a root that shared its ID', { id: 'r', label: 'Late', children: [{ id: 'r', label: 'Rain', children: [] }] }],
])('adds the first child cause to %s', async (_, root) => {
  const { ui, read } = await open(CauseEffectEditor, { effect: '', root }, (d: Doc) => tree(d.root));
  await fireEvent.click(ui.getByText('+ Child cause', { selector: 'button' }));
  await autosave.saveAll();
  await waitFor(() => expect(read()[0].children?.at(-1)?.label).toBe('Why?'));
});

it('names five changed items in chart order and counts the rest', async () => {
  const labels = ['One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven'];
  await open(NetworkEditor, { nodes: labels.map((label) => ({ id: 'a', label })), edges: [] }, nodes);
  await waitFor(() => expect(getToasts().map((toast) => toast.message).join()).toContain('each was given its own: One, Two, Three, Four, Five and 1 more.'));
});
