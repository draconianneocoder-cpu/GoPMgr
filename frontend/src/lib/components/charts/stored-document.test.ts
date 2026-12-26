// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { session } from '../../session.svelte';
import ActivityEditor from './ActivityEditor.svelte';
import CauseEffectEditor from './CauseEffectEditor.svelte';
import FishboneEditor from './FishboneEditor.svelte';
import GanttEditor from './GanttEditor.svelte';
import LineEditor from './LineEditor.svelte';
import MatrixEditor from './MatrixEditor.svelte';
import RACIEditor from './RACIEditor.svelte';
import RiskMatrixEditor from './RiskMatrixEditor.svelte';
import StakeholderEditor from './StakeholderEditor.svelte';
import SWOTEditor from './SWOTEditor.svelte';
import WorkflowEditor from './WorkflowEditor.svelte';

const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  vi.restoreAllMocks();
  autosave.discardAll();
  session.editingId = null;
});

// LineEditor stands for the editors that share _stats_editor_shell.
const editors = [
  ['activity', ActivityEditor, { swimlanes: [{ id: 'l', name: 'Before' }], nodes: [], edges: [] }],
  ['cause and effect', CauseEffectEditor, { effect: 'Before', root: { id: 'r', label: 'Root', children: [] } }],
  ['fishbone', FishboneEditor, { effect: 'Before', categories: [] }],
  ['gantt', GanttEditor, { nodes: [{ id: 'A', label: 'Before', duration: 2 }], edges: [] }],
  ['line', LineEditor, { title: 'Before', x_label: '', y_label: '', x_str: [], series: [] }],
  ['matrix', MatrixEditor, { title: 'Before', rows_label: '', cols_label: '', rows: [], cols: [], cells: [] }],
  ['raci', RACIEditor, { roles: ['Lead'], tasks: [{ id: 't', title: 'Before' }], assignments: {} }],
  ['risk matrix', RiskMatrixEditor, { items: [{ id: 'R-1', title: 'Before', probability: 1, impact: 1 }] }, /R-1/],
  ['stakeholder', StakeholderEditor, { stakeholders: [{ id: 's', name: 'Before', power: 'low', interest: 'low' }] }, /Before/],
  ['swot', SWOTEditor, { title: 'Before', strengths: [], weaknesses: [], opportunities: [], threats: [] }],
  ['workflow', WorkflowEditor, { nodes: [{ id: 'n', label: 'Before', shape: 'process' }], edges: [] }, /Before/],
] as [string, Component, unknown, RegExp?][];

// open shows a stored chart and returns the field that holds 'Before'.
async function open(kind: string, Editor: Component, doc: unknown, select?: RegExp) {
  const chart = { id: 'c', project_id: 'p', kind, title: 'Chart', data: JSON.stringify(doc), config: '{}', version: 1 };
  const SaveChart = vi.fn(async (next: typeof chart) => ({ ...next, version: next.version + 1 }));
  const node = { id: 'n', label: 'Before', title: 'Before', shape: 'process', x: 0, y: 0, width: 10, height: 10 };
  const risk = { id: 'R-1', title: 'Before', probability: 1, impact: 1 };
  const body = {
    nodes: [node], edges: [], lanes: [], swimlanes: [], quadrants: [], roles: ['Lead'], tasks: [{ id: 't', title: 'Before' }],
    points: [{ id: 's', name: 'Before', x: 0, y: 0 }], cells: [{ probability: 1, impact: 1, score: 1, band: 'low', items: [risk] }],
    categories: [], critical_path: [], layout: { rows: [{ id: 'A', label: 'Before', es: 0, ef: 2, percent_complete: 0 }], deps: [], horizon: 0, anchored: false }, x: [], series: [], width: 100, height: 100, validation: { error_count: 0 },
  };
  const LayoutChart = vi.fn(async () => ({ body }));
  backend.current = new Proxy({ GetChart: vi.fn(async () => chart), SaveChart, LayoutChart } as Record<string, unknown>, {
    get: (target, name: string) => target[name] ?? vi.fn(async () => []),
  });
  session.editingId = 'c';
  const register = vi.spyOn(autosave, 'register');
  const ui = render(Editor);
  await waitFor(() => expect(register).toHaveBeenCalled()); // an edit before this is part of the baseline
  expect(autosave.hasDirty()).toBe(false); // or the timer would store an untouched chart
  if (select) await fireEvent.click((await ui.findAllByText(select))[0]);
  const field = await ui.findByDisplayValue('Before');
  return { ui, field, SaveChart, LayoutChart, stored: chart.data };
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
