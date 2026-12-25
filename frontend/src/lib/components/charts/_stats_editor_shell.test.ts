// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

// autosave.register sets up a timer; stub it so the mounted editor doesn't
// leave a live interval running through the test.
vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

import BarEditor from './BarEditor.svelte';
import PieEditor from './PieEditor.svelte';
import * as statsChartConfig from './stats_chart_config';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Added 2026-08-19 alongside migrating this shell's header "&larr;
// Dashboard" nav link to the new `Button variant="nav"` (design-critique
// Priority #2 continuation — see `Button.test.ts`'s row for the full
// 28-site/26-file inventory and Gate A scoping). This shared file (`import
// StatsEditorShell from './_stats_editor_shell.svelte'`, consumed by
// BarEditor, BurnDownEditor, BurnUpEditor, ControlChartEditor,
// CumulativeFlowEditor, LineEditor, ParetoEditor, and PieEditor) had zero
// prior test coverage — and unlike `_layered_editor_shell.svelte` (which
// had `CPMEditor.test.ts` covering one consumer before this same migration
// reached it), *none* of this shell's 8 consumers have ever had any test
// coverage at all. Mounted through `PieEditor` — the thinnest of the 8 (72
// lines, no own `onMount`/`$state` beyond a local doc object, no side
// effects) — so this is coverage of the shared shell reached through the
// thinnest available door, not `PieEditor`-specific coverage; the shell
// owns this header markup identically regardless of which chart kind wraps
// it. `LayoutChart`'s mock resolves `{ body: null }` deliberately: the
// shell's own template only renders `<StatsChart>` `{#if layout}`, and a
// null layout keeps this test from exercising `StatsChart`'s Chart.js/
// canvas rendering path (a separate, unrelated component this migration
// does not touch) — jsdom has no real `<canvas>` implementation, so
// forcing that path here would only add noise, not coverage. Narrow by
// design: pins only the migrated button's exact class string, reachable on
// mount once `GetChart`/`SaveChart`/`LayoutChart` resolve — does not cover
// slice CRUD, chart rendering, or autosave.
//
// 2026-08-19 (second pass, same date): the load-error "Back to dashboard"
// button also migrated (variant="primary" size="md" — the same pattern
// already used by WorkflowEditor/ActivityEditor/WBSEditor/CauseEffectEditor's
// equivalent buttons), also mounted via `PieEditor` as the shared shell's
// thinnest door.

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'pie',
    title: 'Pie',
    data: JSON.stringify({ title: '', slices: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({ body: null })),
    ...overrides,
  };
  desktopApiMock.current = app;
  return app;
}

beforeEach(() => {
  session.editingId = 'chart-1';
});

afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
});

describe('stats editor open', () => {
  it('lays out the stored chart and does not write it, including the field timer', async () => {
    vi.useFakeTimers();
    const app = installApp();
    render(PieEditor);
    await vi.advanceTimersByTimeAsync(0);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledWith('chart-1'));
    await vi.advanceTimersByTimeAsync(350);
    expect(app.SaveChart).not.toHaveBeenCalled();
  });
});

describe('stats editor animation', () => {
  it.each([
    { name: 'a saved histogram after renaming', kind: 'bar', title: 'Labour', config: '{ "source_chart_id": "cpm-1" }', animation: false },
    { name: 'an ordinary bar with a histogram title', kind: 'bar', title: 'Resource Histogram', config: '{}', animation: undefined },
    { name: 'a bar with invalid JSON', kind: 'bar', title: 'Labour', config: '{', animation: undefined },
    { name: 'a bar with a blank source ID', kind: 'bar', title: 'Labour', config: '{"source_chart_id":" "}', animation: undefined },
    { name: 'a bar with a nonstring source ID', kind: 'bar', title: 'Labour', config: '{"source_chart_id":42}', animation: undefined },
    { name: 'a non-bar chart with a source ID', kind: 'pie', title: 'Labour', config: '{"source_chart_id":"cpm-1"}', animation: undefined },
  ])('selects the animation default for $name', async ({ kind, title, config, animation }) => {
    const bar = { categories: ['Monday'], series: [{ name: 'Labour', values: [1] }] };
    const pie = { slices: [{ label: 'Labour', value: 1, pct: 100 }] };
    const data = kind === 'bar' ? bar : pie;
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind, title, config, data: JSON.stringify(data) })),
      LayoutChart: vi.fn(async () => ({ body: { kind, title, x_axis: {}, y_axis: {}, ...data } })),
    });
    const buildConfig = vi.spyOn(statsChartConfig, 'buildStatsChartConfig');
    try {
      const { findByRole } = render(kind === 'bar' ? BarEditor : PieEditor);
      await findByRole('img', { name: new RegExp(title) });
      await waitFor(() => expect(buildConfig).toHaveBeenCalled());
      expect(buildConfig.mock.results.at(-1)?.value.options?.animation).toBe(animation);
      expect(app.SaveChart).not.toHaveBeenCalled();
    } finally {
      buildConfig.mockRestore();
    }
  });
});

describe('_stats_editor_shell migrated header "&larr; Dashboard" button (via PieEditor)', () => {
  it('Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(PieEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('_stats_editor_shell migrated load-error "Back to dashboard" button (via PieEditor)', () => {
  it('Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(PieEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });
});

// Opening an editor must not write the chart (0c7d6e8). A checkbox bound
// with `bind:checked` to a missing field writes its unchecked state back on
// mount, so a stored line chart whose series omit `dashed` (as the stored
// documents do) became "dirty" and was saved as soon as it opened.
describe('LineEditor open', () => {
  it('lays out a stored chart whose series omit `dashed` without writing it', async () => {
    vi.useFakeTimers();
    const { default: LineEditor } = await import('./LineEditor.svelte');
    const app = installApp({
      GetChart: vi.fn(async () => ({
        id: 'chart-1',
        project_id: 'p1',
        kind: 'line',
        title: 'Line',
        data: JSON.stringify({ x_str: ['Jan', 'Feb'], series: [{ name: 'Plan', y: [1, 2] }] }),
      })),
    });
    render(LineEditor);
    await vi.advanceTimersByTimeAsync(0);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledWith('chart-1'));
    await vi.advanceTimersByTimeAsync(400);
    expect(app.SaveChart).not.toHaveBeenCalled();
  });
});

// The layout leaves a negative slice out of the pie (internal/charts/stats
// LayoutPie). The editor must say so: a slice that vanished from the chart
// with no reason reads as data loss.
describe('PieEditor negative slices', () => {
  it('names the slices the pie leaves out, and only those', async () => {
    installApp({
      GetChart: vi.fn(async () => ({
        id: 'chart-1',
        project_id: 'p1',
        kind: 'pie',
        title: 'Pie',
        data: JSON.stringify({
          slices: [
            { label: 'Labour', value: 30 },
            { label: 'Refund', value: -5 },
            { label: 'Materials', value: 10 },
          ],
        }),
      })),
    });
    const { findByText, getByRole } = render(PieEditor);

    await findByText('Left out of the pie: Refund. A slice needs a number of 0 or more.');
    expect(getByRole('spinbutton', { name: 'Value, row 2' })).toHaveAttribute('aria-invalid', 'true');
    expect(getByRole('spinbutton', { name: 'Value, row 1' })).toHaveAttribute('aria-invalid', 'false');
  });
});

// REL-04. Each edit saves the chart and asks for its layout. When the
// answers came back out of order, the older one was drawn last: the chart
// showed data the user had already changed.
describe('stats editor overlapping refreshes', () => {
  it('draws the newest layout when an older one answers last', async () => {
    let saved = JSON.stringify({ slices: [{ label: 'Start', value: 1 }] });
    const held: Array<() => void> = [];
    const pieLayout = (data: string) => ({
      body: {
        kind: 'pie',
        x_axis: {},
        y_axis: {},
        slices: JSON.parse(data).slices.map((s: { label: string; value: number }) => ({ ...s, pct: 100 })),
      },
    });
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'pie', title: 'Pie', data: saved })),
      SaveChart: vi.fn(async (c: { data: string }) => {
        saved = c.data;
        return c;
      }),
      LayoutChart: vi.fn(() => {
        const answer = pieLayout(saved);
        // Hold the second layout (the first edit's) until the third has drawn.
        if (app.LayoutChart.mock.calls.length === 2) return new Promise((r) => held.push(() => r(answer)));
        return Promise.resolve(answer);
      }),
    });
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const { getByRole, findByRole } = render(PieEditor);
    const label = await findByRole('textbox', { name: 'Label, row 1' });

    await fireEvent.input(label, { target: { value: 'Older' } });
    await waitFor(() => expect(held.length).toBe(1), { timeout: 2000 });
    await fireEvent.input(getByRole('textbox', { name: 'Label, row 1' }), { target: { value: 'Newest' } });
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledTimes(3), { timeout: 2000 });
    await waitFor(() => expect(getByRole('img').getAttribute('aria-label')).toContain('Newest'));

    held.shift()!();
    await new Promise((r) => setTimeout(r, 0));
    expect(getByRole('img').getAttribute('aria-label')).toContain('Newest');
  });
});

describe('stats editor write order', () => {
  it('starts a manual save only after the write in flight, and saves the newest document', async () => {
    const releases: Array<() => void> = [];
    const app = installApp({
      GetChart: vi.fn(async () => ({
        id: 'chart-1', project_id: 'p1', kind: 'pie', title: 'Pie',
        data: JSON.stringify({ slices: [{ label: 'Start', value: 1 }] }),
      })),
      SaveChart: vi.fn((c: unknown) => new Promise((r) => releases.push(() => r(c)))),
    });
    const { findByRole, getByRole } = render(PieEditor);
    await fireEvent.input(await findByRole('textbox', { name: 'Label, row 1' }), { target: { value: 'First' } });
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalledTimes(1), { timeout: 2000 });

    await fireEvent.input(getByRole('textbox', { name: 'Label, row 1' }), { target: { value: 'Second' } });
    await fireEvent.keyDown(window, { key: 's', ctrlKey: true });
    await new Promise((r) => setTimeout(r, 0));
    expect(app.SaveChart).toHaveBeenCalledTimes(1);

    releases.shift()!();
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalledTimes(2));
    expect(JSON.parse(app.SaveChart.mock.calls[1][0].data).slices[0].label).toBe('Second');
    releases.forEach((r) => r());
  });
});

// A cleared number box is stored as null. Go counted it as 0 (see
// TestLayout_StatsEmptyNumberIsAGap); the cumulative flow editor stored and
// showed the 0 itself.
describe('empty number boxes', () => {
  async function openEditor(name: string, kind: string, doc: object, layout: object | null = null) {
    const { default: Editor } = await import(`./${name}.svelte`);
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind, title: 'C', data: JSON.stringify(doc) })),
      LayoutChart: vi.fn(async () => ({ body: layout })),
    });
    const ui = render(Editor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    const stored = async () => {
      app.SaveChart.mockClear();
      await fireEvent.click(ui.getByRole('button', { name: /^save$/i }));
      await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
      return JSON.parse((app.SaveChart.mock.lastCall![0] as { data: string }).data);
    };
    return { ui, stored };
  }

  it.each([
    ['LineEditor', 'line', { x_str: ['Jan'], series: [{ name: 'S', y: [7] }] }, 'S, Jan', { series: [{ name: 'S', y: [null] }] }],
    ['BarEditor', 'bar', { categories: ['Jan'], series: [{ name: 'S', values: [7] }] }, 'S, Jan', { series: [{ name: 'S', values: [null] }] }],
    ['BurnUpEditor', 'burnup', { days: [1], completed: [7], scope: [9] }, 'Completed, row 1', { completed: [null], scope: [9] }],
    ['BurnDownEditor', 'burndown', { days: [1], remaining: [7] }, 'Remaining, row 1', { remaining: [null] }],
    ['ControlChartEditor', 'control', { x: [1], y: [7] }, 'Measurement, row 1', { y: [null] }],
    ['CumulativeFlowEditor', 'cumulative_flow', { days: [1], states: { todo: [7] }, state_order: ['todo'] }, /^todo/, { states: { todo: [null] } }],
    ['ParetoEditor', 'pareto', { items: [{ label: 'A', count: 7 }] }, 'Count, row 1', { items: [{ label: 'A', count: null }] }],
    ['PieEditor', 'pie', { slices: [{ label: 'A', value: 7 }] }, 'Value, row 1', { slices: [{ label: 'A', value: null }] }],
  ] as [string, string, object, string | RegExp, object][])('%s stores an empty box as no number and keeps it empty', async (name, kind, doc, label, want) => {
    const { ui, stored } = await openEditor(name, kind, doc);
    const box = await ui.findByRole('spinbutton', { name: label });
    expect(box).toHaveValue(7);
    await fireEvent.input(box, { target: { value: '' } });
    expect(await stored()).toMatchObject(want);
    expect(ui.getByRole('spinbutton', { name: label })).toHaveValue(null);
  });

  it('stores a 0 typed into the cumulative flow table as 0', async () => {
    const { ui, stored } = await openEditor('CumulativeFlowEditor', 'cumulative_flow', { days: [1], states: { todo: [null] }, state_order: ['todo'] });
    const box = await ui.findByRole('spinbutton', { name: /^todo/ });
    expect(box).toHaveValue(null);
    await fireEvent.input(box, { target: { value: '0' } });
    expect(await stored()).toMatchObject({ states: { todo: [0] } });
  });

  // A new row waits for its measurement. It used to start at 0, which moved a
  // control chart's limits as soon as the row was added. Remaining work and
  // scope carry over from the row above, as they did.
  it.each([
    ['BurnDownEditor', 'burndown', '+ Day', { days: [1, 2, null], remaining: [9, 8, 7] }, { days: [1, 2, null, 4], remaining: [9, 8, 7, 7] }],
    ['BurnUpEditor', 'burnup', '+ Day', { days: [1, 2, null], completed: [1, 2, 3], scope: [9, 9, 9] }, { days: [1, 2, null, 4], completed: [1, 2, 3, null], scope: [9, 9, 9, 9] }],
    ['ControlChartEditor', 'control', '+ Sample', { x: [1, 2, null], y: [5, 5, 5] }, { x: [1, 2, null, 4], y: [5, 5, 5, null] }],
    ['CumulativeFlowEditor', 'cumulative_flow', '+ Day', { days: [1, 2, null], states: { a: [1, 1, 1] }, state_order: ['a'] }, { days: [1, 2, null, 4], states: { a: [1, 1, 1, null] } }],
    ['LineEditor', 'line', '+ x point', { x_str: ['Jan'], series: [{ name: 'S', y: [5] }] }, { series: [{ name: 'S', y: [5, null] }] }],
    ['LineEditor', 'line', '+ Series', { x_str: ['Jan'], series: [] }, { series: [{ y: [null] }] }],
    ['BarEditor', 'bar', '+ category', { categories: ['Jan'], series: [{ name: 'S', values: [5] }] }, { series: [{ name: 'S', values: [5, null] }] }],
    ['BarEditor', 'bar', '+ Series', { categories: ['Jan'], series: [] }, { series: [{ values: [null] }] }],
  ])('%s (%s): "%s" counts the rows on and leaves the new numbers empty', async (name, kind, button, doc, want) => {
    const { ui, stored } = await openEditor(name, kind, doc);
    await fireEvent.click(await ui.findByRole('button', { name: button }));
    expect(await stored()).toMatchObject(want);
  });

  it('leaves the numbers of a new cumulative flow state empty', async () => {
    const { ui, stored } = await openEditor('CumulativeFlowEditor', 'cumulative_flow', { days: [1], states: { a: [3] }, state_order: ['a'] });
    await fireEvent.input(await ui.findByRole('textbox', { name: /state/i }), { target: { value: 'b' } });
    await fireEvent.click(ui.getByRole('button', { name: /^(\+ |add )?state$/i }));
    expect(await stored()).toMatchObject({ states: { a: [3], b: [null] } });
  });

  it.each([
    [[5, null], true],
    [[5, 0], false],
  ])('says that the chart leaves a gap (values %j)', async (values, shown) => {
    const layout = { kind: 'control', x_axis: {}, y_axis: {}, categories: ['1', '2'], series: [{ name: 'M', values }] };
    const { ui } = await openEditor('ControlChartEditor', 'control', { x: [1, 2], y: values }, layout);
    await ui.findByRole('img', { name: /Control chart/ });
    expect(!!ui.queryByText(/leaves a gap/)).toBe(shown);
  });

  it.each([
    ['PieEditor', 'pie', { slices: [{ label: 'A', value: 3 }, { label: 'B', value: null }] }, 'Left out of the pie: B. A slice needs a number of 0 or more.', 'Value, row 2'],
    ['ParetoEditor', 'pareto', { items: [{ label: 'A', count: 3 }, { label: 'B', count: null }] }, 'Left out of the chart: B. An item needs a count of 0 or more.', 'Count, row 2'],
  ])('%s names an item without a number', async (name, kind, doc, message, label) => {
    const { ui } = await openEditor(name, kind, doc);
    await ui.findByText(message);
    expect(ui.getByRole('spinbutton', { name: label })).toHaveAttribute('aria-invalid', 'true');
  });
});
