// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { session } from '../../session.svelte';
import { dismissToast, getToasts } from '../../toast.svelte';
import { createScheduleBaseline } from './schedule-baseline.svelte';
import CPMEditor from './CPMEditor.svelte';
import GanttEditor from './GanttEditor.svelte';

const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));

afterEach(() => {
  cleanup();
  autosave.discardAll();
  session.editingId = null;
  for (const toast of getToasts()) dismissToast(toast.id);
});

interface Task { id: string; label: string; duration: number }

// open shows a stored schedule of unlinked tasks, so each starts on day 0 and
// finishes after its duration. The backend refuses a chart that repeats an ID,
// and compares the chart as stored with the baseline, as the real one does.
// `answer` can hold back one comparison.
async function open(Editor: Component, tasks: Task[], baseline: Record<string, number> | null, answer?: (asked: number) => Promise<void>) {
  const stored = { id: 'c', project_id: 'p', kind: 'k', title: 'Chart', data: JSON.stringify({ nodes: tasks, edges: [] }), config: '{}', version: 1 };
  const read = () => {
    const { nodes } = JSON.parse(stored.data) as { nodes: Task[] };
    if (new Set(nodes.map((n) => n.id)).size !== nodes.length) throw new Error('repeated ID');
    return nodes;
  };
  const CompareScheduleBaseline = vi.fn<(id: string, baselineId: string) => Promise<object>>(async () => {
    const asked = CompareScheduleBaseline.mock.calls.length;
    const compared = Object.fromEntries(read().filter((n) => baseline && n.id in baseline).map((n) => [n.id, { task_id: n.id, start_var_days: 0, finish_var_days: n.duration - baseline![n.id] }]));
    await answer?.(asked);
    return compared;
  });
  backend.current = new Proxy({
    GetChart: async () => ({ ...stored }),
    SaveChart: async (next: typeof stored) => ({ ...Object.assign(stored, next, { version: stored.version + 1 }) }),
    LayoutChart: async () => {
      const nodes = read();
      return {
        body: {
          layout: {
            rows: nodes.map((n) => ({ id: n.id, label: n.label, es: 0, ef: n.duration, float: 0 })), deps: [], horizon: 9, anchored: false,
            nodes: nodes.map((n, i) => ({ id: n.id, depth: 0, x: 0, y: 60 * i, width: 100, height: 50 })), edges: [], width: 100, height: 300,
          },
          doc: Editor === CPMEditor ? { nodes, edges: [] } : {},
        },
      };
    },
    CountScheduleBaselines: async () => (baseline ? 1 : 0),
    CompareScheduleBaseline,
  } as Record<string, unknown>, { get: (target, name: string) => target[name] ?? vi.fn(async () => []) });
  session.editingId = 'c';
  const ui = render(Editor);
  return { ui, stored, CompareScheduleBaseline };
}

const pxPerDay = 28; // the Gantt editor's opening zoom

type Ui = ReturnType<typeof render>;
// baselineFinish reads the day the editor says the changed task finished in the
// baseline, or null while the editor does not show that task and its baseline.
const editors: Record<string, { Editor: Component; durationBox: (ui: Ui, label: string) => Promise<HTMLElement>; baselineFinish: (ui: Ui, duration: number) => number | null }> = {
  Gantt: {
    Editor: GanttEditor,
    durationBox: async (ui, label) => ui.findByLabelText(`Days for ${label}`),
    baselineFinish: (ui, duration) => {
      // The marker is drawn from the task's bar, so wait for the bar itself.
      if (!ui.queryAllByTestId(/^bar-/).some((bar) => Number(bar.getAttribute('width')) === duration * pxPerDay)) return null;
      const ghost = ui.container.querySelector('rect.fill-slate-500');
      return ghost && (Number(ghost.getAttribute('x')) + Number(ghost.getAttribute('width'))) / pxPerDay;
    },
  },
  CPM: {
    Editor: CPMEditor,
    durationBox: async (ui, label) => {
      await fireEvent.click(await ui.findByRole('button', { name: new RegExp(label) }));
      return ui.findByLabelText('Duration (days)');
    },
    baselineFinish: (ui, duration) => {
      const text = ui.queryByText('Finish vs baseline')?.nextElementSibling?.textContent?.trim();
      if (!text) return null;
      const days = Number(/[\d.]+/.exec(text)?.[0] ?? 0);
      return duration - (text.endsWith('early') ? -days : days);
    },
  },
};

async function setDuration(box: HTMLElement, days: number) {
  await fireEvent.input(box, { target: { value: String(days) } });
  await fireEvent.change(box);
}

describe.each(Object.entries(editors))('the baseline comparison in the %s editor', (_name, { Editor, durationBox, baselineFinish }) => {
  it('stays where the baseline put it when the task is changed', async () => {
    const { ui, stored } = await open(Editor, [{ id: 'a', label: 'Pour', duration: 1 }], { a: 1 });
    const box = await durationBox(ui, 'Pour');
    await waitFor(() => expect(baselineFinish(ui, 1)).toBe(1));

    await setDuration(box, 4);
    await waitFor(() => expect(JSON.parse(stored.data).nodes[0].duration).toBe(4), { timeout: 3000 });
    await waitFor(() => expect(baselineFinish(ui, 4)).toBe(1));
  });

  it('is shown for a chart whose repeated ID was repaired on opening', async () => {
    const { ui } = await open(Editor, [{ id: '7', label: 'Dig', duration: 4 }, { id: '7', label: 'Pour', duration: 2 }], { 7: 1 });
    await durationBox(ui, 'Pour');
    await waitFor(() => expect(baselineFinish(ui, 2)).toBe(1));
    if (Editor === CPMEditor) expect(ui.getByText('Re-baseline (1)')).toBeTruthy();
  });

  it('ignores an older comparison that arrives after a newer one', async () => {
    let release = () => {};
    let held = 0;
    const { ui, stored, CompareScheduleBaseline } = await open(Editor, [{ id: 'a', label: 'Pour', duration: 1 }], { a: 1 }, async (asked) => {
      if (asked === held) await new Promise<void>((resolve) => (release = resolve));
    });
    const box = await durationBox(ui, 'Pour');
    await waitFor(() => expect(baselineFinish(ui, 1)).toBe(1));
    await new Promise((r) => setTimeout(r, 400)); // the CPM editor lays out again after a task is selected

    held = CompareScheduleBaseline.mock.calls.length + 1;
    for (const duration of [4, 6]) {
      const asked = CompareScheduleBaseline.mock.calls.length;
      await setDuration(box, duration);
      await waitFor(() => expect(JSON.parse(stored.data).nodes[0].duration).toBe(duration), { timeout: 3000 });
      await waitFor(() => expect(CompareScheduleBaseline.mock.calls.length).toBeGreaterThan(asked));
    }
    await waitFor(() => expect(baselineFinish(ui, 6)).toBe(1));
    release();
    await new Promise((r) => setTimeout(r, 0));
    expect(baselineFinish(ui, 6)).toBe(1);
  });

  it('shows no baseline figure and says why when the changed schedule cannot be compared', async () => {
    let fail = false;
    const { ui } = await open(Editor, [{ id: 'a', label: 'Pour', duration: 1 }], { a: 1 }, async () => {
      if (fail) throw new Error('refused');
    });
    const box = await durationBox(ui, 'Pour');
    await waitFor(() => expect(baselineFinish(ui, 1)).toBe(1));
    fail = true;
    await setDuration(box, 4);
    await waitFor(() => expect(baselineFinish(ui, 4)).toBeNull(), { timeout: 3000 });
    await waitFor(() => expect(ui.container.querySelector('rect.fill-slate-500')).toBeNull());
    await fireEvent.click(ui.getByRole('button', { name: 'Baselines: not compared' }));
    expect(await ui.findByRole('alert')).toHaveTextContent('refused');

    fail = false;
    await setDuration(box, 5);
    await waitFor(() => expect(baselineFinish(ui, 5)).toBe(1), { timeout: 3000 });
    expect(ui.getByRole('button', { name: 'Baselines' })).toBeTruthy();
    expect(ui.queryByText('refused')).toBeNull();
  });

  it('compares the displayed chart when the route changes before the editor is replaced', async () => {
    const { ui, CompareScheduleBaseline } = await open(Editor, [{ id: 'a', label: 'Pour', duration: 1 }], { a: 1 });
    const box = await durationBox(ui, 'Pour');
    await waitFor(() => expect(baselineFinish(ui, 1)).toBe(1));

    const prior = CompareScheduleBaseline.mock.calls.length;
    session.editingId = 'next';
    await setDuration(box, 4);
    await waitFor(() => expect(CompareScheduleBaseline.mock.calls.length).toBeGreaterThan(prior));
    for (const call of CompareScheduleBaseline.mock.calls.slice(prior)) {
      expect(call).toEqual(['c', '']);
    }
  });

  it('asks for no comparison while the chart has no baseline', async () => {
    const { ui, stored, CompareScheduleBaseline } = await open(Editor, [{ id: 'a', label: 'Pour', duration: 1 }], null);
    await setDuration(await durationBox(ui, 'Pour'), 4);
    await waitFor(() => expect(JSON.parse(stored.data).nodes[0].duration).toBe(4), { timeout: 3000 });
    await new Promise((r) => setTimeout(r, 0));
    expect(CompareScheduleBaseline).not.toHaveBeenCalled();
  });
});

it('ignores a count for a chart that has been replaced', async () => {
  let chartId = 'old';
  let reply!: (count: number) => void;
  const old = new Promise<number>((resolve) => { reply = resolve; });
  const count = async (id: string) => id === 'old' ? old : 0;
  const compare = vi.fn(async () => ({}));
  backend.current = {
    CountScheduleBaselines: count,
    CompareScheduleBaseline: compare,
  };
  const baseline = createScheduleBaseline(() => chartId);
  const oldLoad = baseline.load();
  chartId = 'new';
  await baseline.load();
  reply(1);
  await oldLoad;
  expect(baseline.count).toBe(0);
  expect(compare).not.toHaveBeenCalled();
});
