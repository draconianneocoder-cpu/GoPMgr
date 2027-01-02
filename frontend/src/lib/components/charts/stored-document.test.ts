// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi, type Mock } from 'vitest';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { dismissToast, getToasts } from '../../toast.svelte';
import { session } from '../../session.svelte';
import ActivityEditor from './ActivityEditor.svelte';
import CauseEffectEditor from './CauseEffectEditor.svelte';
import CPMEditor from './CPMEditor.svelte';
import FishboneEditor from './FishboneEditor.svelte';
import GanttEditor from './GanttEditor.svelte';
import LineEditor from './LineEditor.svelte';
import MatrixEditor from './MatrixEditor.svelte';
import NetworkEditor from './NetworkEditor.svelte';
import PERTEditor from './PERTEditor.svelte';
import RACIEditor from './RACIEditor.svelte';
import RiskMatrixEditor from './RiskMatrixEditor.svelte';
import StakeholderEditor from './StakeholderEditor.svelte';
import SWOTEditor from './SWOTEditor.svelte';
import WBSEditor from './WBSEditor.svelte';
import WorkflowEditor from './WorkflowEditor.svelte';

const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  vi.restoreAllMocks();
  autosave.discardAll();
  session.editingId = null;
  for (const toast of getToasts()) dismissToast(toast.id);
});

// A task with fields that the backend leaves out of its answer: they are empty.
const task = { nodes: [{ id: 'n', label: 'Before', owner: '', duration: 2, percent_complete: 0 }], edges: [] };

// LineEditor stands for the editors that share _stats_editor_shell.
const editors = [
  ['activity', ActivityEditor, { swimlanes: [{ id: 'l', name: 'Before' }], nodes: [], edges: [] }],
  ['cpm', CPMEditor, task, /Before/],
  ['cause and effect', CauseEffectEditor, { effect: 'Before', root: { id: 'r', label: 'Root', children: [] } }],
  ['fishbone', FishboneEditor, { effect: 'Before', categories: [] }],
  ['gantt', GanttEditor, { nodes: [{ id: 'A', label: 'Before', duration: 2 }], edges: [] }],
  ['line', LineEditor, { title: 'Before', x_label: '', y_label: '', x_str: [], series: [] }],
  ['matrix', MatrixEditor, { title: 'Before', rows_label: '', cols_label: '', rows: [], cols: [], cells: [] }],
  ['network', NetworkEditor, task, /Before/],
  ['pert', PERTEditor, task, /Before/],
  ['raci', RACIEditor, { roles: ['Lead'], tasks: [{ id: 't', title: 'Before' }], assignments: {} }],
  ['risk matrix', RiskMatrixEditor, { items: [{ id: 'R-1', title: 'Before', probability: 1, impact: 1 }] }, /R-1/],
  ['stakeholder', StakeholderEditor, { stakeholders: [{ id: 's', name: 'Before', power: 'low', interest: 'low' }] }, /Before/],
  ['swot', SWOTEditor, { title: 'Before', strengths: [], weaknesses: [], opportunities: [], threats: [] }],
  ['wbs', WBSEditor, { root: { id: 'n', title: 'Before', children: [] } }, /Before/],
  ['workflow', WorkflowEditor, { nodes: [{ id: 'n', label: 'Before', shape: 'process' }], edges: [] }, /Before/],
] as [string, Component, unknown, RegExp?][];

// start shows a stored chart, and does not wait for its first layout.
function start(kind: string, Editor: Component, doc: unknown) {
  const chart = { id: 'c', project_id: 'p', kind, title: 'Chart', data: JSON.stringify(doc), config: '{}', version: 1 };
  const SaveChart = vi.fn(async (next: typeof chart) => ({ ...next, version: next.version + 1 }));
  const place = { shape: 'process', x: 0, y: 0, width: 10, height: 10 };
  const nodes = (doc as Partial<typeof task>).nodes?.map(({ id, label }) => ({ id, label, title: label, ...place }));
  const node = { id: 'n', label: 'Before', title: 'Before', ...place };
  const risk = { id: 'R-1', title: 'Before', probability: 1, impact: 1 };
  const body = {
    nodes: nodes?.length ? nodes : [node], edges: [], lanes: [], swimlanes: [], quadrants: kind === 'swot' ? [{ key: 'S', title: 'Strengths', items: [], tone: 'positive', row: 0, col: 0 }] : [], roles: ['Lead'], tasks: [{ id: 't', title: 'Before' }],
    points: [{ id: 's', name: 'Before', x: 0, y: 0 }], cells: [{ probability: 1, impact: 1, score: 1, band: 'low', items: [risk] }],
    categories: [], critical_path: [], layout: { rows: (nodes ?? []).map(({ id, label }) => ({ id, label, es: 0, ef: 2, percent_complete: 0 })), deps: [], horizon: 0, anchored: false }, x: [], series: [], width: 100, height: 100, validation: { error_count: 0 },
  };
  // The three layered charts answer with the stored document too, less its empty fields.
  const omitEmpty = (_: string, value: unknown) => (value === 0 || value === '' || value === false || value === null ? undefined : value);
  const answer = () => ({ layout: body, doc: JSON.parse(SaveChart.mock.lastCall?.[0].data ?? chart.data, omitEmpty) });
  const LayoutChart = vi.fn(async (): Promise<unknown> => ({ body: ['cpm', 'network', 'pert'].includes(kind) ? answer() : body }));
  backend.current = new Proxy({ GetChart: vi.fn(async () => chart), SaveChart, LayoutChart } as Record<string, unknown>, {
    get: (target, name: string) => target[name] ?? vi.fn(async () => []),
  });
  session.editingId = 'c';
  return { ui: render(Editor), chart, app: backend.current as Record<string, Mock>, SaveChart, LayoutChart };
}

// open shows a stored chart and returns the field that holds 'Before'.
async function open(kind: string, Editor: Component, doc: unknown, select?: RegExp) {
  const register = vi.spyOn(autosave, 'register');
  const { ui, chart, app, SaveChart, LayoutChart } = start(kind, Editor, doc);
  await waitFor(() => expect(register).toHaveBeenCalled()); // an edit before this is part of the baseline
  expect(autosave.hasDirty()).toBe(false); // or the timer would store an untouched chart
  if (select) await fireEvent.click((await ui.findAllByText(select))[0]);
  const field = await ui.findByDisplayValue('Before');
  return { ui, field, app, SaveChart, LayoutChart, stored: chart.data };
}

// Every editor must tell the unsaved-changes guard what its own Save button
// stored. An editor that does not lets a user save an edit, type the old text
// again and leave without the prompt, although the database holds the edit.
it.each(editors)('%s: an edit back to the text before the last save is unsaved', async (kind, Editor, doc, select) => {
  const { ui, field, SaveChart } = await open(kind, Editor, doc, select);
  await fireEvent.input(field, { target: { value: 'After' } });
  await fireEvent.click(ui.getByRole('button', { name: /^save$/i }));
  await waitFor(() => expect(SaveChart.mock.lastCall?.[0].data).toContain('After'));
  await waitFor(() => expect(autosave.hasDirty()).toBe(false));

  SaveChart.mockImplementation(() => new Promise(() => {})); // keep a layout refresh from storing the next edit
  await fireEvent.input(field, { target: { value: 'Before' } });
  expect(autosave.hasDirty()).toBe(true);
});

// The editors learned what a save had stored only after the layout that
// followed it. An edit taken back before then looked saved: it was not
// stored, and leaving did not ask.
it.each(editors)('%s: an edit taken back while it is being saved is stored', async (kind, Editor, doc, select) => {
  const { ui, field, SaveChart, stored } = await open(kind, Editor, doc, select);
  expect(SaveChart).not.toHaveBeenCalled();
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  SaveChart.mockImplementationOnce(async (next) => {
    await held;
    return { ...next, version: next.version + 1 };
  });
  const type = async (value: string) => {
    await fireEvent.input(field, { target: { value } });
    await fireEvent.change(field);
    await fireEvent.blur(field);
  };

  await type('After');
  await waitFor(() => expect(SaveChart.mock.lastCall?.[0].data).toContain('After'));
  await type('Before');
  expect(autosave.hasDirty()).toBe(true);
  release();
  await waitFor(() => expect(SaveChart.mock.lastCall?.[0].data).toBe(stored));
  await waitFor(() => expect(autosave.hasDirty()).toBe(false));
  expect(ui.queryByRole('alert')).toBeNull();
});

// The shared editor of the statistics charts also watched the chart, which each
// refresh replaces, and so refreshed again every 350 ms after an edit.
it.each(editors)('%s: an edit is laid out once', async (kind, Editor, doc, select) => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const { field, SaveChart, LayoutChart } = await open(kind, Editor, doc, select);
  await vi.advanceTimersByTimeAsync(1000);
  LayoutChart.mockClear();
  await fireEvent.input(field, { target: { value: 'After' } });
  await fireEvent.change(field);
  await fireEvent.blur(field);
  await vi.advanceTimersByTimeAsync(5000);
  expect(SaveChart).toHaveBeenCalledTimes(1);
  expect(LayoutChart).toHaveBeenCalledTimes(kind === 'matrix' ? 0 : 1); // a matrix draws itself
});

// A task's other fields were drawn again only because CPM and PERT asked for a
// layout over and over while one was selected (REL-110).
it.each([
  ['cpm', '% Complete', CPMEditor],
  ['cpm', 'Owner', CPMEditor],
  ['network', 'Owner', NetworkEditor],
  ['pert', 'Most likely', PERTEditor],
] as [string, string, Component][])('%s: selecting a task asks for no layout, and an edit of "%s" for one', async (kind, label, Editor) => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const { ui, SaveChart, LayoutChart } = await open(kind, Editor, task, /Before/);
  await vi.advanceTimersByTimeAsync(2000);
  expect(LayoutChart).toHaveBeenCalledTimes(1); // opening
  expect(SaveChart).not.toHaveBeenCalled();
  await fireEvent.input(ui.getByLabelText(label), { target: { value: '7' } });
  await vi.advanceTimersByTimeAsync(2000);
  expect(LayoutChart).toHaveBeenCalledTimes(2);
  expect(SaveChart.mock.lastCall?.[0].data).toMatch(/:"?7"?[,}]/);
});

// The layout's reply leaves out a 0, so a pause after the 0 of 0.5 emptied the
// box being typed in (REL-110).
it('cpm: a 0 stays in its box when the chart is laid out', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const { ui } = await open('cpm', CPMEditor, task, /Before/);
  const box = ui.getByLabelText('Duration (days)') as HTMLInputElement;
  await fireEvent.input(box, { target: { value: '0' } });
  await vi.advanceTimersByTimeAsync(2000);
  expect(box.value).toBe('0');
  expect(autosave.hasDirty()).toBe(false);
});

// The editors registered with auto-save only after their first layout, even
// when the user had left by then. The closed editor then stayed registered: its
// text counted as unsaved on every page, and could not be saved (REL-111).
it.each(editors)('%s: an editor left during its first layout is gone', async (kind, Editor, doc) => {
  const { ui, app, SaveChart, LayoutChart } = start(kind, Editor, doc);
  let answer = () => {};
  const held = new Promise<void>((resolve) => (answer = resolve));
  const layout = LayoutChart.getMockImplementation()!;
  LayoutChart.mockImplementation(() => held.then(layout));
  if (kind !== 'matrix') await waitFor(() => expect(LayoutChart).toHaveBeenCalled()); // a matrix draws itself
  ui.unmount();
  answer();
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(app.GetChart).toHaveBeenCalledTimes(1);
  await autosave.saveAllNow();
  expect(SaveChart).not.toHaveBeenCalled();
});

it.each(editors)('%s: an editor left before its chart is read is gone', async (kind, Editor, doc) => {
  const { ui, LayoutChart, SaveChart } = start(kind, Editor, doc);
  ui.unmount();
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(LayoutChart).not.toHaveBeenCalled();
  await autosave.saveAllNow();
  expect(SaveChart).not.toHaveBeenCalled();
});

// Text typed before the first layout answered was dropped without asking.
it('activity: text typed during the first layout is unsaved', async () => {
  const [kind, Editor, doc] = editors[0];
  const { ui, LayoutChart } = start(kind, Editor, doc);
  LayoutChart.mockImplementation(() => new Promise(() => {}));
  await fireEvent.input(await ui.findByDisplayValue('Before'), { target: { value: 'After' } });
  expect(autosave.hasDirty()).toBe(true);
});

// These read the stored chart, which did not hold the last edit yet: a
// baseline set just after a change kept the old plan (REL-112).
const readers = [
  ['cpm', 'Set baseline', CPMEditor, 'SetScheduleBaseline'],
  ['cpm', 'Preview splitting', CPMEditor, 'PreviewSplitLeveling'],
  ['cpm', 'Histogram', CPMEditor, 'GenerateResourceHistogram'],
  ['cpm', 'Compute', CPMEditor, 'ComputeScheduleEVM'],
  ['gantt', 'Set baseline', GanttEditor, 'SetScheduleBaseline'],
  ['gantt', 'Preview splitting', GanttEditor, 'PreviewSplitLeveling'],
] as [string, string, Component, string][];

it.each(readers)('%s: "%s" stores the last edit first', async (kind, button, Editor, method) => {
  const { ui, field, app, SaveChart } = await open(kind, Editor, task, kind === 'cpm' ? /Before/ : undefined);
  let stored = '';
  app[method] = vi.fn(async () => {
    stored = SaveChart.mock.lastCall?.[0].data ?? 'nothing';
    throw new Error('enough');
  });
  await fireEvent.input(field, { target: { value: 'After' } });
  await fireEvent.click(ui.getByRole('button', { name: button }));
  await waitFor(() => expect(app[method]).toHaveBeenCalledWith('c', ...(app[method].mock.lastCall?.slice(1) ?? [])));
  expect(stored).toContain('After');
});

it.each(readers)('%s: "%s" does not run when the last edit cannot be stored', async (kind, button, Editor, method) => {
  const { ui, field, app, SaveChart } = await open(kind, Editor, task, kind === 'cpm' ? /Before/ : undefined);
  app[method] = vi.fn(async () => ({}));
  SaveChart.mockImplementation(async () => {
    throw new Error('disk full');
  });
  await fireEvent.input(field, { target: { value: 'After' } });
  await fireEvent.click(ui.getByRole('button', { name: button }));
  await waitFor(() => expect(ui.getAllByRole('alert').map((a) => a.textContent).join()).toMatch(/could not be saved|Save failed/));
  expect(app[method]).not.toHaveBeenCalled();
});

it.each([
  ['cpm', CPMEditor, 'Level'],
  ['gantt', GanttEditor, 'Level (split)'],
] as [string, Component, string][])('%s: no baseline can be set while the chart is levelled', async (kind, Editor, level) => {
  const { ui, app } = await open(kind, Editor, task, kind === 'cpm' ? /Before/ : undefined);
  app.LevelChartResources = vi.fn(() => new Promise(() => {}));
  await fireEvent.click(ui.getByRole('button', { name: level }));
  await waitFor(() => expect(app.LevelChartResources).toHaveBeenCalled());
  expect(ui.getByRole('button', { name: 'Set baseline' })).toBeDisabled();
  if (kind === 'cpm') expect(ui.getByRole('button', { name: 'Compute' })).toBeDisabled();
});

// Undo stays on screen for a few seconds, also after its editor is closed.
// Pressed then, it did nothing and said nothing (REL-113).
it.each([
  ['activity', ActivityEditor, { swimlanes: [{ id: 'l', name: 'Before' }], nodes: [], edges: [] }, 'Remove swimlane'],
  ['activity', ActivityEditor, { swimlanes: [], ...task }, 'Delete node', 'Before'],
  ['cause and effect', CauseEffectEditor, { effect: '', root: { id: 'r', label: 'Root', children: [{ id: 'n', label: 'Before' }] } }, 'Delete', 'Before'],
  ['fishbone', FishboneEditor, { effect: '', categories: [{ name: 'Before', causes: [] }] }, 'Remove category'],
  ['fishbone', FishboneEditor, { effect: '', categories: [{ name: 'Before', causes: ['x'] }] }, 'Remove cause'],
  ['gantt', GanttEditor, task, 'Delete task'],
  ['matrix', MatrixEditor, { rows: ['a'], cols: ['b'], cells: [['']] }, 'Remove row'],
  ['matrix', MatrixEditor, { rows: ['a'], cols: ['b'], cells: [['']] }, 'Remove column'],
  ['network', NetworkEditor, task, 'Delete node', 'Before'],
  ['network', NetworkEditor, task, 'Clear edges', 'Before'],
  ['raci', RACIEditor, { roles: ['Lead'], tasks: [{ id: 't', title: 'Before' }], assignments: {} }, 'Remove task'],
  ['raci', RACIEditor, { roles: ['Lead'], tasks: [{ id: 't', title: 'Before' }], assignments: {} }, 'Remove role Lead'],
  ['risk matrix', RiskMatrixEditor, { items: [{ id: 'R-1', title: 'Before', probability: 1, impact: 1 }] }, 'Remove item', /R-1.*Before/],
  ['stakeholder', StakeholderEditor, { stakeholders: [{ id: 's', name: 'Before', power: 'low', interest: 'low' }] }, 'Remove stakeholder', /Before/],
  ['swot', SWOTEditor, { strengths: ['Before'], weaknesses: [], opportunities: [], threats: [] }, 'Remove item'],
  ['wbs', WBSEditor, { root: { id: 'r', title: 'Root', children: [{ id: 'n', title: 'Before' }] } }, 'Delete', /Before/],
  ['workflow', WorkflowEditor, task, 'Delete node', 'Before'],
] as [string, Component, unknown, string, (string | RegExp)?][])('%s: Undo is not offered once the editor is closed', async (kind, Editor, doc, remove, select) => {
  const { ui } = start(kind, Editor, doc);
  if (select) await fireEvent.click((await ui.findAllByRole('button', { name: select }))[0]);
  await fireEvent.click(await ui.findByRole('button', { name: remove }));
  const offered = () => getToasts().filter((toast) => toast.undo);
  expect(offered()).toHaveLength(1);
  ui.unmount();
  expect(offered()).toHaveLength(0);
});

// Connect mode kept the task it started from when that was deleted, and then
// stored a link from a task that was gone. It could not be left, and a save
// took its message away (REL-113).
const two = { nodes: [{ id: 'n', label: 'Before' }, { id: 'm', label: 'Other' }], edges: [] };
const connecting = [
  ['network', NetworkEditor, two],
  ['workflow', WorkflowEditor, two],
  ['activity', ActivityEditor, { swimlanes: [], ...two }],
] as [string, Component, unknown][];
it.each(connecting)('%s: deleting the task a link starts from ends the link', async (kind, Editor, doc) => {
  const { ui, SaveChart } = await open(kind, Editor, doc, /Before/);
  await fireEvent.click(ui.getByRole('button', { name: 'Connect…' }));
  await fireEvent.click(ui.getByRole('button', { name: 'Delete node' }));
  await fireEvent.click(ui.getByRole('button', { name: 'Other' }));
  await ui.findByDisplayValue('Other'); // selected, not linked
  await waitFor(() => expect(JSON.parse(SaveChart.mock.lastCall![0].data)).toMatchObject({ nodes: [{ id: 'm' }], edges: [] }));
});
it.each(connecting)('%s: connect mode is shown until it is used or left', async (kind, Editor, doc) => {
  const { ui, SaveChart } = await open(kind, Editor, doc, /Before/);
  await fireEvent.click(ui.getByRole('button', { name: 'Connect…' }));
  await fireEvent.click(ui.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(SaveChart).toHaveBeenCalled());
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(ui.getByText(/^Connect mode/)).toBeInTheDocument();
  await fireEvent.click(ui.getByRole('button', { name: 'Cancel connect' }));
  expect(ui.queryByText(/^Connect mode/)).toBeNull();
  await fireEvent.click(ui.getByRole('button', { name: 'Other' }));
  await ui.findByDisplayValue('Other');
  await fireEvent.click(ui.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(SaveChart).toHaveBeenCalledTimes(2));
  expect(JSON.parse(SaveChart.mock.lastCall![0].data).edges).toEqual([]);
});

it('gantt: a link cannot start from a deleted task', async () => {
  const { ui, SaveChart } = await open('gantt', GanttEditor, two);
  await fireEvent.change(ui.getByLabelText('Link from task'), { target: { value: 'n' } });
  await fireEvent.change(ui.getByLabelText('Link to task'), { target: { value: 'm' } });
  const add = ui.getByRole('button', { name: 'Add link' });
  expect(add).toBeEnabled();
  await fireEvent.click(ui.getAllByRole('button', { name: 'Delete task' })[0]);
  expect(add).toBeDisabled();
  await fireEvent.click(add);
  await waitFor(() => expect(JSON.parse(SaveChart.mock.lastCall![0].data)).toMatchObject({ nodes: [{ id: 'm' }], edges: [] }));
});

// The selection is a place in the list, so putting an item back above it
// moved it to another item, and the next text typed went there (REL-113).
it('risk matrix: Undo keeps the selected item selected', async () => {
  const items = ['R-1', 'R-2', 'R-3'].map((id) => ({ id, title: `Risk ${id}`, probability: 1, impact: 1 }));
  const { ui } = start('risk matrix', RiskMatrixEditor, { items });
  await fireEvent.click(await ui.findByRole('button', { name: /R-1.*Risk/ }));
  await fireEvent.click(ui.getByRole('button', { name: 'Remove item' }));
  await fireEvent.click(ui.getByRole('button', { name: /R-3.*Risk/ }));
  getToasts().at(-1)!.undo!();
  await ui.findByRole('button', { name: /R-1.*Risk/ });
  expect(ui.getByLabelText('ID')).toHaveValue('R-3');
});

// The layout gives an ID without the spaces around it.
it('risk matrix: an item typed with a space in its ID opens from its cell', async () => {
  const { ui } = start('risk matrix', RiskMatrixEditor, { items: [{ id: 'R-1 ', title: 'Spaced', probability: 1, impact: 1 }] });
  await fireEvent.click(await ui.findByTitle('Before')); // the cell's button
  expect(ui.getByLabelText('ID')).toHaveValue('R-1 ');
});
