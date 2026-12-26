// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import type { Component } from 'svelte';

import { session } from '../../session.svelte';
import BarEditor from './BarEditor.svelte';
import BurnDownEditor from './BurnDownEditor.svelte';
import BurnUpEditor from './BurnUpEditor.svelte';
import ControlChartEditor from './ControlChartEditor.svelte';
import CumulativeFlowEditor from './CumulativeFlowEditor.svelte';
import LineEditor from './LineEditor.svelte';

vi.mock('../../autosave.svelte', () => ({ autosave: { register: () => () => {} } }));
const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));

type Values = (number | null)[];
type Doc = Record<string, unknown>;

// Each stored chart has five rows and only two values. A row without a value
// is empty, except in the cumulative flow diagram, which shows it as 0. The
// added row takes over the last value only where the editor does so.
const DAYS = [1, 2, 3, 4, 5];
const NAMES = ['a', 'b', 'c', 'd', 'e'];
const editors: [string, Component, RegExp, Doc, (doc: Doc) => Values, number | null, number | null][] = [
  ['bar', BarEditor, /\+ category/i, { categories: NAMES, series: [{ name: 's', values: [10, 20] }] },
    (d) => (d.series as { values: Values }[])[0].values, null, null],
  ['burn-down', BurnDownEditor, /\+ day/i, { days: DAYS, remaining: [10, 20] }, (d) => d.remaining as Values, null, 9],
  ['burn-up, completed', BurnUpEditor, /\+ day/i, { days: DAYS, completed: [10, 20], scope: [] }, (d) => d.completed as Values, null, null],
  ['burn-up, scope', BurnUpEditor, /\+ day/i, { days: DAYS, completed: [], scope: [10, 20] }, (d) => d.scope as Values, null, 9],
  ['control', ControlChartEditor, /\+ sample/i, { x: DAYS, y: [10, 20], mean: 0, ucl: 0, lcl: 0 }, (d) => d.y as Values, null, null],
  ['cumulative flow', CumulativeFlowEditor, /\+ day/i, { days: DAYS, states: { s: [10, 20] }, state_order: ['s'] },
    (d) => (d.states as Record<string, Values>).s, 0, null],
  ['line', LineEditor, /\+ x point/i, { x_str: NAMES, series: [{ name: 's', y: [10, 20] }] },
    (d) => (d.series as { y: Values }[])[0].y, null, null],
];

// open shows the chart and returns save, which stores it and gives its values.
async function open(Editor: Component, doc: Doc, values: (doc: Doc) => Values) {
  const saved: Doc[] = [];
  const chart = { id: 'c', project_id: 'p', kind: 'x', title: 'Chart', version: 1, config: '', data: JSON.stringify(doc) };
  backend.current = {
    GetChart: async () => chart,
    SaveChart: async (c: typeof chart) => (saved.push(JSON.parse(c.data)), { ...c, version: c.version + 1 }),
    LayoutChart: async () => ({ body: null }),
  };
  session.editingId = 'c';
  const ui = render(Editor);
  const rows = () => [...ui.container.querySelectorAll('tbody tr')].slice(0, 5);
  await waitFor(() => expect(rows()).toHaveLength(5));
  const save = async () => {
    const before = saved.length;
    await fireEvent.click(ui.getByRole('button', { name: /^save$/i }));
    await waitFor(() => expect(saved.length).toBeGreaterThan(before));
    return values(saved.at(-1)!);
  };
  return { ui, rows, save };
}

it.each(editors)('%s: values keep their rows when there are fewer values than rows', async (name, Editor, add, doc, values, missing, added) => {
  const { ui, rows, save } = await open(Editor, doc, values);
  // A burn-up row holds its two values side by side; the last box is Scope.
  const boxes = rows()[4].querySelectorAll('input');
  await fireEvent.input(boxes[name === 'burn-up, completed' ? 1 : boxes.length - 1], { target: { value: '9' } });
  expect(await save()).toEqual([10, 20, missing, missing, 9]);
  await fireEvent.click([...rows()[0].querySelectorAll('button')].at(-1)!);
  expect(await save()).toEqual([20, missing, missing, 9]);
  await fireEvent.click(ui.getByRole('button', { name: add }));
  expect(await save()).toEqual([20, missing, missing, 9, added]);
});

it.each(editors)('%s: a new row leaves the rows without a value as they are', async (_name, Editor, add, doc, values, missing) => {
  const { ui, save } = await open(Editor, doc, values);
  await fireEvent.click(ui.getByRole('button', { name: add }));
  // The row above the new one has no value to take over.
  expect(await save()).toEqual([10, 20, missing, missing, missing, null]);
});

it('keeps values that have no row', async () => {
  const doc = { categories: NAMES, series: [{ name: 's', values: [1, 2, 3, 4, 5, 6, 7] }] };
  const { rows, save } = await open(BarEditor, doc, (d) => (d.series as { values: Values }[])[0].values);
  await fireEvent.click([...rows()[0].querySelectorAll('button')].at(-1)!);
  expect(await save()).toEqual([2, 3, 4, 5, 6, 7]);
});
