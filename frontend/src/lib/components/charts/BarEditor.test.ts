// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

import { expectExactText } from '../__test_harness__/exact-text';
import BarEditor from './BarEditor.svelte';
import * as statsChartConfig from './stats_chart_config';
import { session } from '../../session.svelte';

interface Doc {
  title: string;
  x_label: string;
  y_label: string;
  categories: string[];
  series: { name: string; values: (number | null)[]; type?: string }[];
}

// The value of day d for resource r is r * 1000 + d, so a value names its cell.
function bars(days: number, resources: number): Doc {
  return {
    title: 'Resource usage',
    x_label: 'Day',
    y_label: 'Units',
    categories: Array.from({ length: days }, (_, d) => `day ${d + 1}`),
    series: Array.from({ length: resources }, (_, r) => ({
      name: `person ${r + 1}`,
      values: Array.from({ length: days }, (_, d) => r * 1000 + d),
    })),
  };
}

let saved: Doc[] = [];

async function open(doc: Doc, config = '', layoutOf: (d: Doc) => unknown = () => null) {
  const chart = { id: 'chart-1', project_id: 'p1', kind: 'bar', title: 'Usage', version: 1, config, data: JSON.stringify(doc) };
  desktopApiMock.current = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: { data: string; version: number }) => {
      saved.push(JSON.parse(c.data));
      return { ...c, version: c.version + 1 };
    }),
    LayoutChart: vi.fn(async () => ({ body: layoutOf(saved.at(-1) ?? doc) })),
  };
  const view = render(BarEditor);
  await view.findByRole('spinbutton', { name: 'person 1, day 1' });
  return view;
}

const click = (view: Awaited<ReturnType<typeof open>>, name: string | RegExp) =>
  fireEvent.click(view.getByRole('button', { name }));

beforeEach(() => {
  saved = [];
  session.editingId = 'chart-1';
});

afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
});

// KRN-05: a histogram of 128 resources over 250 days has 64,000 values, and a
// box for each took 2.3 GB of memory in the macOS web view.
describe('bar chart value table', () => {
  it('shows part of a large chart and reaches every value', async () => {
    const view = await open(bars(120, 45));
    const seen = new Set<string>();
    const collect = () => {
      const boxes = view.getAllByRole('spinbutton') as HTMLInputElement[];
      expect(boxes.length).toBeLessThanOrEqual(1000);
      for (const box of boxes) seen.add(`${box.getAttribute('aria-label')} = ${box.value}`);
    };
    const rows = view.getByRole('combobox', { name: 'Categories shown' }) as HTMLSelectElement;
    const series = view.getByRole('combobox', { name: 'Series shown' }) as HTMLSelectElement;
    for (const s of Array.from(series.options, (o) => o.value)) {
      await fireEvent.change(series, { target: { value: s } });
      for (const r of Array.from(rows.options, (o) => o.value)) {
        await fireEvent.change(rows, { target: { value: r } });
        collect();
      }
    }
    expect(seen.size).toBe(120 * 45);
    expect(seen).toContain('person 1, day 1 = 0');
    expect(seen).toContain('person 21, day 51 = 20050');
    expect(seen).toContain('person 45, day 120 = 44119');
  });

  it('writes an edit on a later page to that value only, and moving between pages writes nothing', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const view = await open(bars(120, 45));
    await click(view, 'Next categories');
    await click(view, 'Next series');
    // Announced without the names, so that typing a name announces nothing.
    expect(view.getByText('51–100 of 120').getAttribute('role')).toBe('status');
    await vi.advanceTimersByTimeAsync(1000);
    expect(saved).toEqual([]);

    await fireEvent.input(view.getByRole('spinbutton', { name: 'person 22, day 53' }), { target: { value: '7' } });
    await vi.advanceTimersByTimeAsync(1000);
    await waitFor(() => expect(saved).toHaveLength(1));
    const want = bars(120, 45);
    want.series[21].values[52] = 7;
    expect(saved[0]).toEqual(want);
  });

  it('removes the category and the series whose buttons were pressed on a later page', async () => {
    const view = await open(bars(51, 21));
    await click(view, 'Next categories');
    await click(view, 'Next series');
    // Each is the only one on its page, so the page before it is shown.
    await click(view, 'Remove category');
    await click(view, 'Remove series');
    expect(view.getByRole('spinbutton', { name: 'person 20, day 50' })).toHaveProperty('value', '19049');
    expect(view.queryByRole('combobox')).toBeNull();
    await click(view, 'Save');
    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]).toEqual(bars(50, 20));
  });

  it('stores what is typed in every kind of box, each noticed by itself', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const view = await open(bars(3, 2));
    const want = bars(3, 2);
    const boxes: [string, string, string, (d: Doc) => void][] = [
      ['textbox', 'Title', 'Cranes', (d) => (d.title = 'Cranes')],
      ['textbox', 'X-axis label', 'Date', (d) => (d.x_label = 'Date')],
      ['textbox', 'Y-axis label', 'Hours', (d) => (d.y_label = 'Hours')],
      ['textbox', 'Category 2 name', 'Tue', (d) => (d.categories[1] = 'Tue')],
      ['textbox', 'Series 2 name', 'Ann', (d) => (d.series[1].name = 'Ann')],
      ['spinbutton', 'Ann, Tue', '2.5', (d) => (d.series[1].values[1] = 2.5)],
      ['spinbutton', 'Ann, day 3', '', (d) => (d.series[1].values[2] = null)],
    ];
    for (const [i, [role, name, value, change]] of boxes.entries()) {
      // Opening and saving each start the wait of 350 ms too, and its end
      // would store an edit that the page did not notice.
      await vi.advanceTimersByTimeAsync(1000);
      await fireEvent.input(view.getByRole(role, { name }), { target: { value } });
      await vi.advanceTimersByTimeAsync(400);
      expect(saved, name).toHaveLength(i + 1);
      change(want);
      expect(saved[i]).toEqual(want);
    }
  });

  it('shows a category or series that was just added, with an empty value for each cell', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const view = await open(bars(50, 20));
    expect(view.queryByRole('combobox')).toBeNull();
    await click(view, '+ category');
    expect(view.getByRole('textbox', { name: 'Category 51 name' })).toBeTruthy();
    await click(view, '+ Series');
    expect(view.getByRole('textbox', { name: 'Series 21 name' })).toHaveProperty('value', 'Series 21');
    await vi.advanceTimersByTimeAsync(400);
    const stored = saved.at(-1);
    expect(stored?.series.map((s) => s.values.length)).toEqual(new Array(21).fill(51));
    expect(stored?.series[0].values[50]).toBeNull();
    expect(stored?.series[20].values).toEqual(new Array(51).fill(null));
  });
});

// What App.GenerateResourceHistogram stores: every resource's demand, then
// every resource's capacity as a line. Everyone has 1 a day and needs 1,
// except those in over, who need 3 on day 2.
function histogram(resources: number, over: number[] = []): Doc {
  const people = Array.from({ length: resources }, (_, r) => r + 1);
  return {
    title: 'Resource usage',
    x_label: 'Day',
    y_label: 'Units',
    categories: ['day 1', 'day 2'],
    series: [
      ...people.map((n) => ({ name: `person ${n}`, values: [1, over.includes(n) ? 3 : 1] })),
      ...people.map((n) => ({ name: `person ${n} capacity`, values: [1, 1], type: 'line' })),
    ],
  };
}

const GENERATED = '{"source_chart_id":"cpm-1"}';
const layoutOf = (d: Doc) => ({
  kind: 'bar', title: d.title, x_axis: {}, y_axis: {}, categories: d.categories,
  series: d.series.map((s) => ({ ...s, type: s.type ?? 'bar' })),
});

type View = Awaited<ReturnType<typeof open>>;

// The names of the series that the chart draws.
async function drawn(view: View): Promise<string[]> {
  const label = (await view.findByRole('img')).getAttribute('aria-label') ?? '';
  return /Series: (.*)\. \d+ categories/.exec(label)?.[1].split(', ') ?? [];
}
const pairs = (...people: number[]) => [...people.map((n) => `person ${n}`), ...people.map((n) => `person ${n} capacity`)];
const upTo = (n: number) => Array.from({ length: n }, (_, i) => i + 1);

// KRN-05, owner decision of 2026-12-26: a very large histogram draws only the
// resources that the user chooses.
describe('resources drawn in a large histogram', () => {
  it('starts with the resources furthest above capacity and says what is left out', async () => {
    const view = await open(histogram(25, [24, 25]), GENERATED, layoutOf);
    expect(await drawn(view)).toEqual(pairs(...upTo(6), 24, 25));
    expect(view.getByText('8 of 25 resources drawn.')).toBeTruthy();
    expect(view.queryByText(/above capacity on some day/)).toBeNull();
    await fireEvent.click(view.getByRole('checkbox', { name: /^person 24\b/ }));
    expect(await drawn(view)).toEqual(pairs(...upTo(6), 25));
    expect(view.getByText('1 resource not drawn is above capacity on some day.')).toBeTruthy();
  });

  it('draws a chosen resource with its capacity and stores no choice', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const view = await open(histogram(25), GENERATED, layoutOf);
    await drawn(view);
    await fireEvent.click(view.getByRole('checkbox', { name: 'person 23' }));
    expect(await drawn(view)).toEqual(pairs(...upTo(8), 23));
    await vi.advanceTimersByTimeAsync(1000);
    expect(saved).toEqual([]);
  });

  it('draws the same resources after an edit, and stores the ones it leaves out', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const view = await open(histogram(25, [24, 25]), GENERATED, layoutOf);
    await drawn(view);
    await fireEvent.input(view.getByRole('spinbutton', { name: 'person 19, day 1' }), { target: { value: '7' } });
    await vi.advanceTimersByTimeAsync(1000);
    await waitFor(() => expect(saved).toHaveLength(1));
    const want = histogram(25, [24, 25]);
    want.series[18].values[0] = 7;
    expect(saved[0]).toEqual(want);
    // Person 19 is now furthest above capacity, and is counted as left out.
    expect(await drawn(view)).toEqual(pairs(...upTo(6), 24, 25));
    expect(view.getByText('1 resource not drawn is above capacity on some day.')).toBeTruthy();
  });

  it('gives each resource its own colour and keeps it while others come and go', async () => {
    const buildConfig = vi.spyOn(statsChartConfig, 'buildStatsChartConfig');
    try {
      const view = await open(histogram(25), GENERATED, layoutOf);
      await drawn(view);
      const colours = () => new Map(
        buildConfig.mock.results.at(-1)?.value.data.datasets.map((d: { label: string; borderColor: string }) => [d.label, d.borderColor]),
      );
      const before = colours();
      expect(new Set(upTo(8).map((n) => before.get(`person ${n}`))).size).toBe(8);

      await fireEvent.click(view.getByRole('checkbox', { name: 'person 2' }));
      await fireEvent.click(view.getByRole('checkbox', { name: 'person 23' }));
      await waitFor(() => expect(colours().has('person 23')).toBe(true));
      const after = colours();
      for (const n of [1, 3, 4, 5, 6, 7, 8]) expect(after.get(`person ${n}`)).toBe(before.get(`person ${n}`));
      // The free colour, not a second use of one.
      expect(after.get('person 23')).toBe(before.get('person 2'));
    } finally {
      buildConfig.mockRestore();
    }
  });

  it('asks for a resource when none is chosen, and finds one by name', async () => {
    const doc = histogram(25);
    doc.series[21].name = 'Ann';
    doc.series[46].name = 'Ann capacity';
    const view = await open(doc, GENERATED, layoutOf);
    await drawn(view);
    await click(view, 'Clear choice');
    expect(view.queryByRole('img')).toBeNull();
    expect(view.getByText('Choose at least one resource to draw.')).toBeTruthy();
    const find = view.getByRole('searchbox', { name: 'Find a resource' });
    expectExactText(find);
    await fireEvent.input(find, { target: { value: 'aNN' } });
    expect(view.getAllByRole('checkbox')).toHaveLength(1);
    await fireEvent.click(view.getByRole('checkbox', { name: 'Ann' }));
    expect(await drawn(view)).toEqual(['Ann', 'Ann capacity']);
  });

  it('still draws a chart after the only chosen resource is renamed', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const view = await open(histogram(25), GENERATED, layoutOf);
    await drawn(view);
    await click(view, 'Clear choice');
    await fireEvent.click(view.getByRole('checkbox', { name: 'person 3' }));
    await fireEvent.input(view.getByRole('textbox', { name: 'Series 3 name' }), { target: { value: 'Ann' } });
    await vi.advanceTimersByTimeAsync(1000);
    await waitFor(() => expect(saved).toHaveLength(1));
    expect(await drawn(view)).toHaveLength(15);
  });

  it.each([
    { name: 'a histogram of 20 resources', doc: histogram(20), config: GENERATED, want: 40 },
    { name: 'an ordinary bar chart', doc: bars(2, 45), config: '{}', want: 45 },
  ])('draws all of $name', async ({ doc, config, want }) => {
    const view = await open(doc, config, layoutOf);
    expect(await drawn(view)).toHaveLength(want);
    expect(view.queryByText(/resources drawn/)).toBeNull();
  });
});
