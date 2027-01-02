// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Removing a row, series, state or slice in a statistics chart was stored in
// a third of a second and could not be undone. As in the other charts, Undo
// puts back only what was removed and keeps later edits (REL-116).

import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { session } from '../../session.svelte';
import { dismissToast, getToasts } from '../../toast.svelte';
import BarEditor from './BarEditor.svelte';
import BurnDownEditor from './BurnDownEditor.svelte';
import BurnUpEditor from './BurnUpEditor.svelte';
import ControlChartEditor from './ControlChartEditor.svelte';
import CumulativeFlowEditor from './CumulativeFlowEditor.svelte';
import LineEditor from './LineEditor.svelte';
import ParetoEditor from './ParetoEditor.svelte';
import PieEditor from './PieEditor.svelte';

const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));
vi.mock('./StatsChart.svelte', async () => ({ default: (await import('./ChartMessages.svelte')).default })); // no canvas in jsdom

afterEach(() => {
  cleanup();
  autosave.discardAll();
  session.editingId = null;
  for (const toast of getToasts()) dismissToast(toast.id);
});

async function open(kind: string, Editor: Component, doc: unknown) {
  const chart = { id: 'c', project_id: 'p', kind, title: 'Chart', data: JSON.stringify(doc), config: '{}', version: 1 };
  let stored = chart.data;
  backend.current = {
    GetChart: async () => chart,
    SaveChart: async (next: typeof chart) => {
      stored = next.data;
      return { ...next, version: next.version + 1 };
    },
    LayoutChart: async () => ({ body: { x: [], series: [] } }),
  };
  session.editingId = 'c';
  const ui = render(Editor);
  await ui.findByRole('button', { name: 'Save' });
  return {
    ui,
    // stored saves and returns the document that the database then holds.
    async stored(): Promise<unknown> {
      await fireEvent.click(ui.getByRole('button', { name: 'Save' }));
      await waitFor(() => expect(autosave.hasDirty()).toBe(false));
      return JSON.parse(stored);
    },
  };
}

const undo = async () => {
  const offers = getToasts().filter((toast) => toast.undo);
  expect(offers).toHaveLength(1);
  offers[0].undo!();
};

const line = { title: 'T', x_label: '', y_label: '', x_str: ['a', 'b', 'c'], series: [{ name: 'S', y: [1, 2, 3], color: '#123456' }, { name: 'U', y: [4, null, 6] }] };
const bar = { title: 'T', x_label: '', y_label: '', categories: ['a', 'b', 'c'], series: [{ name: 'S', values: [1, 2, 3], color: '#123456' }, { name: 'U', values: [4, null, 6] }] };
const flow = { title: 'T', y_label: 'WIP', days: [1, 2, 3], states: { Doing: [1, 2, 3], Done: [4, null, 6] }, state_order: ['Doing', 'Done'] };

it.each([
  ['line', 'Remove series', 0, LineEditor, line],
  ['line', 'Remove row', 1, LineEditor, line],
  ['bar', 'Remove series', 0, BarEditor, bar],
  ['bar', 'Remove category', 1, BarEditor, bar],
  ['burn-down', 'Remove day', 1, BurnDownEditor, { title: 'T', y_label: '', days: [1, 2, 3], remaining: [9, 5, 1] }],
  ['burn-up', 'Remove day', 1, BurnUpEditor, { title: 'T', y_label: '', days: [1, 2, 3], completed: [1, 5, 9], scope: [9, 9, 10] }],
  ['control', 'Remove sample', 1, ControlChartEditor, { title: 'T', y_label: '', x: [1, 2, 3], y: [7, 8, 9], mean: 0, ucl: 0, lcl: 0 }],
  ['cumulative flow', 'Remove state', 0, CumulativeFlowEditor, flow],
  ['cumulative flow', 'Remove day', 1, CumulativeFlowEditor, flow],
  ['pareto', 'Remove item', 0, ParetoEditor, { title: 'T', y_label: '', items: [{ label: 'a', count: 1 }, { label: 'b', count: 2 }] }],
  ['pie', 'Remove slice', 0, PieEditor, { title: 'T', slices: [{ label: 'a', value: 1, color: '#123456' }, { label: 'b', value: 2 }] }],
] as [string, string, number, Component, { title: string }][])('%s: Undo puts back what "%s" took', async (kind, remove, index, Editor, doc) => {
  const { ui, stored } = await open(kind, Editor, doc);
  await fireEvent.click(ui.getAllByRole('button', { name: remove })[index]);
  expect(await stored()).not.toEqual(doc);
  await fireEvent.input(ui.getByDisplayValue('T'), { target: { value: 'Later' } });
  await undo();
  expect(await stored()).toEqual({ ...doc, title: 'Later' });
});

// Values go back to the row or series that they belonged to.
it.each([
  ['line', LineEditor, line, 'Remove row', { ...line, x_str: ['b', 'c'], series: [{ ...line.series[0], y: [2, 3] }, { name: 'U', y: [null, 6] }] }],
  ['bar', BarEditor, bar, 'Remove category', { ...bar, categories: ['b', 'c'], series: [{ ...bar.series[0], values: [2, 3] }, { name: 'U', values: [null, 6] }] }],
] as [string, Component, unknown, string, unknown][])('%s: a series comes back in line with the rows left', async (kind, Editor, doc, removeRow, expected) => {
  const { ui, stored } = await open(kind, Editor, doc);
  await fireEvent.click(ui.getAllByRole('button', { name: 'Remove series' })[0]);
  const offer = getToasts().at(-1)!.undo!;
  await fireEvent.click(ui.getAllByRole('button', { name: removeRow })[0]);
  offer();
  expect(await stored()).toEqual(expected);
});

// A label is not what a value belongs to: renamed meanwhile, its value came
// back empty.
it.each([
  ['line', 'Remove row', 'S', LineEditor, { ...line, series: [{ ...line.series[0], name: 'New' }, line.series[1]] }, line],
  ['line', 'Remove series', 'b', LineEditor, { ...line, x_str: ['a', 'New', 'c'] }, line],
  ['bar', 'Remove category', 'S', BarEditor, { ...bar, series: [{ ...bar.series[0], name: 'New' }, bar.series[1]] }, bar],
  ['bar', 'Remove series', 'b', BarEditor, { ...bar, categories: ['a', 'New', 'c'] }, bar],
] as [string, string, string, Component, unknown, unknown][])('%s: "%s" can be undone after "%s" is renamed', async (kind, remove, label, Editor, expected, doc) => {
  const { ui, stored } = await open(kind, Editor, doc);
  await fireEvent.click(ui.getAllByRole('button', { name: remove })[0]);
  await fireEvent.input(ui.getByDisplayValue(label), { target: { value: 'New' } });
  await undo();
  expect(await stored()).toEqual(expected);
});

// Two offers can show at once and be pressed in either order. Pressed first,
// the older one does not know the place of a value that the other took.
it.each([
  ['line', 'Remove series', 'Remove row', LineEditor, line],
  ['line', 'Remove row', 'Remove series', LineEditor, line],
  ['bar', 'Remove series', 'Remove category', BarEditor, bar],
  ['bar', 'Remove category', 'Remove series', BarEditor, bar],
  ['cumulative flow', 'Remove state', 'Remove day', CumulativeFlowEditor, flow],
] as [string, string, string, Component, unknown][])('%s: "%s" and "%s" can both be undone', async (kind, first, second, Editor, doc) => {
  const { ui, stored } = await open(kind, Editor, doc);
  for (const order of ['newest first', 'oldest first']) {
    const before = getToasts().length;
    await fireEvent.click(ui.getAllByRole('button', { name: first })[0]);
    await fireEvent.click(ui.getAllByRole('button', { name: second })[0]);
    const offers = getToasts().slice(before).map((toast) => toast.undo!);
    if (order === 'newest first') offers.reverse();
    for (const offer of offers) offer();
    expect(await stored(), order).toEqual(doc);
  }
});

it('line: a series keeps values that have no row, as in a chart with numbers for x', async () => {
  const doc = { title: 'T', x: [1, 2], series: [{ name: 'S', y: [5, 6] }] };
  const { ui, stored } = await open('line', LineEditor, doc);
  await fireEvent.click(ui.getByRole('button', { name: 'Remove series' }));
  await undo();
  expect(await stored()).toMatchObject(doc);
});

it('cumulative flow: a state is not put back over a new one of that name', async () => {
  const { ui, stored } = await open('cumulative flow', CumulativeFlowEditor, flow);
  await fireEvent.click(ui.getAllByRole('button', { name: 'Remove state' })[0]);
  await fireEvent.input(ui.getByLabelText('New state name'), { target: { value: 'Doing' } });
  await fireEvent.click(ui.getByRole('button', { name: '+ State' }));
  await undo();
  expect(await stored()).toMatchObject({ state_order: ['Done', 'Doing'], states: { Doing: [null, null, null] } });
  expect(getToasts().at(-1)?.type).toBe('error');
});
