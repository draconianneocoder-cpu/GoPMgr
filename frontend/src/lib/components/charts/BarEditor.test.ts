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

import BarEditor from './BarEditor.svelte';
import { session } from '../../session.svelte';

interface Doc {
  title: string;
  x_label: string;
  y_label: string;
  categories: string[];
  series: { name: string; values: (number | null)[] }[];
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

async function open(doc: Doc) {
  const chart = { id: 'chart-1', project_id: 'p1', kind: 'bar', title: 'Usage', version: 1, config: '', data: JSON.stringify(doc) };
  desktopApiMock.current = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: { data: string; version: number }) => {
      saved.push(JSON.parse(c.data));
      return { ...c, version: c.version + 1 };
    }),
    LayoutChart: vi.fn(async () => ({ body: null })),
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

  it('shows a category or series that was just added', async () => {
    const view = await open(bars(50, 20));
    expect(view.queryByRole('combobox')).toBeNull();
    await click(view, '+ category');
    expect(view.getByRole('textbox', { name: 'Category 51 name' })).toBeTruthy();
    await click(view, '+ Series');
    expect(view.getByRole('textbox', { name: 'Series 21 name' })).toHaveProperty('value', 'Series 21');
  });
});
