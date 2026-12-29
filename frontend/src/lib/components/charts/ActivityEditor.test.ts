// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';

// autosave.register sets up a timer; stub it so the mounted editor doesn't
// leave a live interval running through the test.
vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

import ActivityEditor from './ActivityEditor.svelte';
import { session } from '../../session.svelte';
import { getToasts } from '../../toast.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Narrow, targeted coverage added alongside the 2026-08-19 Button migration
// (see TEST_COVERAGE_LEDGER.md): this file previously had zero test
// coverage. Pins the exact rendered class string of each button migrated
// from a raw <button> to the shared Button component.
//
// 2026-08-25: the "Delete edge" (variant="remove") button now has its own
// reachability test below, closing the gap this comment used to disclose —
// see that describe block.

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'activity',
    title: 'A',
    data: JSON.stringify({ swimlanes: [], nodes: [], edges: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({
      body: { nodes: [], edges: [], swimlanes: [], width: 0, height: 0 },
    })),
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

describe('ActivityEditor open', () => {
  it('lays out the stored chart and does not write it, including the field timer', async () => {
    vi.useFakeTimers();
    const app = installApp();
    render(ActivityEditor);
    await vi.advanceTimersByTimeAsync(0);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledWith('chart-1'));
    await vi.advanceTimersByTimeAsync(350);
    expect(app.SaveChart).not.toHaveBeenCalled();
  });
});

// Selecting an item must not write the chart. A <select bind:value> on a
// field the stored chart omits writes the first option back on mount
// (Svelte's bind_select_value), so one click saved an untouched chart.
describe('ActivityEditor select', () => {
  it('selects a node stored without a swimlane without writing the chart', async () => {
    vi.useFakeTimers();
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'activity', title: 'A',
        data: JSON.stringify({ swimlanes: [{ id: 'l1', name: 'Ops' }], nodes: [{ id: 's', label: 'Start', shape: 'initial' }], edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { nodes: [{ id: 's', label: 'Start', shape: 'initial', x: 10, y: 10, width: 28, height: 28 }], edges: [], swimlanes: [{ id: 'l1', name: 'Ops', x: 0, y: 0, width: 200, height: 100 }], width: 200, height: 100 } })),
    });
    const { getByRole } = render(ActivityEditor);
    await vi.advanceTimersByTimeAsync(0);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Start' }));
    await vi.advanceTimersByTimeAsync(400);
    expect(app.SaveChart).not.toHaveBeenCalled();
  });
});

describe('ActivityEditor migrated buttons', () => {
  it('load-error "Back to dashboard": Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(ActivityEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });

  it('"+ Swimlane": Button variant="secondary" size="sm"', async () => {
    const app = installApp();
    const { getByRole } = render(ActivityEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    // getByText would also match the empty-state hint text ("...adding one
    // or more <strong>+ Swimlane</strong>s..."); the button is the only
    // element with this exact accessible name.
    const btn = getByRole('button', { name: '+ Swimlane' });
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-1 bg-slate-800 hover:bg-slate-700'.split(/\s+/).sort(),
    );

    await fireEvent.click(btn);
    expect(app.SaveChart).toHaveBeenCalled();
  });

  it('"Save": Button variant="primary" size="sm"', async () => {
    const app = installApp();
    const { getByText } = render(ActivityEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('Save');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-1 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });

  // Added 2026-08-19: these two were previously excluded from the initial
  // migration pass (Button had no way to express the app-wide
  // canvas-toolbar disabled:opacity-30 idiom), now closed by adding the
  // `canvas`/`canvas-danger` variants. Pinned in their default,
  // no-node-selected state (disabled — reachable on mount without any
  // canvas interaction), per Gate A: an enabled-state-only assertion
  // cannot prove the migration preserved the opacity-30, not opacity-50,
  // dimming these two buttons actually rely on.
  it('"Connect…"/"Delete node": Button variant="canvas"/"canvas-danger" size="sm", disabled by default with no node selected', async () => {
    const app = installApp();
    const { getByText } = render(ActivityEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const connect = getByText('Connect…') as HTMLButtonElement;
    expect(connect.disabled).toBe(true);
    expect(connect.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs px-3 py-1 bg-slate-800 hover:bg-slate-700 disabled:opacity-30'.split(/\s+/).sort(),
    );

    const deleteNode = getByText('Delete node') as HTMLButtonElement;
    expect(deleteNode.disabled).toBe(true);
    expect(deleteNode.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs px-3 py-1 bg-slate-800 hover:bg-red-900 disabled:opacity-30'.split(/\s+/).sort(),
    );
  });

  // Added 2026-08-19 (second pass, same date): the header "&larr; Dashboard"
  // nav link, previously a raw <button>, migrated to the new `nav` Button
  // variant (a distinct, unpadded exempt-branch idiom, like `link`/`remove`).
  it('"&larr; Dashboard": Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(ActivityEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

// Added 2026-08-25: closes the reachability gap the file header above used
// to disclose. Rather than driving the canvas's "+ Node"/"Connect…" flow,
// the chart is seeded pre-loaded with two nodes and one edge between them
// (via a custom GetChart/LayoutChart mock), so clicking the first node's
// canvas element (role="button", accessible name = its label) selects it
// directly and renders the "Connected edges" panel immediately.
describe('ActivityEditor "Delete edge" button (variant="remove")', () => {
  it('reachable by selecting a node with a connected edge; correct accessible name/class, removes the edge on click', async () => {
    const chart = {
      id: 'chart-1',
      project_id: 'p1',
      kind: 'activity',
      title: 'A',
      data: JSON.stringify({
        swimlanes: [],
        nodes: [
          { id: 'n1', label: 'Start', shape: 'activity', swimlane_id: '' },
          { id: 'n2', label: 'End', shape: 'activity', swimlane_id: '' },
        ],
        edges: [{ from: 'n1', to: 'n2' }],
      }),
    };
    const layoutNode = (id: string, label: string, x: number) => ({
      id, label, shape: 'activity', swimlane_id: '', rank: 0, x, y: 10, width: 80, height: 40,
    });
    const app = installApp({
      GetChart: vi.fn(async () => chart),
      LayoutChart: vi.fn(async () => ({
        body: {
          nodes: [layoutNode('n1', 'Start', 10), layoutNode('n2', 'End', 200)],
          edges: [{ from: 'n1', to: 'n2' }],
          swimlanes: [],
          width: 300,
          height: 100,
        },
      })),
    });
    const { getByRole, findByRole, queryByRole } = render(ActivityEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: 'Start' }));

    const deleteEdgeBtn = await findByRole('button', { name: 'Delete edge' });
    expect(deleteEdgeBtn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-slate-500 hover:text-red-400 disabled:opacity-50'.split(/\s+/).sort(),
    );

    // Which link this is, in the words of the diagram and not its stored ids.
    expect(deleteEdgeBtn.closest('li')).toHaveTextContent('Start → End');

    await fireEvent.click(deleteEdgeBtn);
    expect(queryByRole('button', { name: 'Delete edge' })).toBeNull();
  });
});

// Added 2026-08-25 alongside the "Delete edge" test above, found via a
// completeness grep for `variant="remove"` in this file that turned up a
// second, previously-untested site: "Remove swimlane." Unlike "Delete
// edge," this one already had both `aria-label` and `title` before this
// pass — no accessibility defect here, just the same reachability gap.
// Simpler to reach than "Delete edge": clicking the already-tested "+
// Swimlane" button is enough, no node selection needed.
describe('ActivityEditor "Remove swimlane" button (variant="remove")', () => {
  it('reachable via + Swimlane; correct accessible name/class, removes the swimlane on click', async () => {
    const app = installApp();
    const { getByRole, findByRole, queryByRole } = render(ActivityEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: '+ Swimlane' }));

    const removeBtn = await findByRole('button', { name: 'Remove swimlane' });
    expect(removeBtn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-slate-500 hover:text-red-400 disabled:opacity-50 text-xs px-1'.split(/\s+/).sort(),
    );

    await fireEvent.click(removeBtn);
    expect(queryByRole('button', { name: 'Remove swimlane' })).toBeNull();
  });
});

// REL-09: Undo after a delete puts back only what the delete removed.
describe('ActivityEditor undo keeps a later edit (REL-09)', () => {
  it('restores the deleted node and its links without reverting a rename made after the delete', async () => {
    const chart = {
      id: 'chart-1', project_id: 'p1', kind: 'activity', title: 'A', version: 1,
      data: JSON.stringify({
        swimlanes: [],
        nodes: [
          { id: 'n1', label: 'Start', shape: 'activity', swimlane_id: '' },
          { id: 'n2', label: 'Middle', shape: 'activity', swimlane_id: '' },
          { id: 'n3', label: 'End', shape: 'activity', swimlane_id: '' },
        ],
        edges: [{ from: 'n1', to: 'n2' }, { from: 'n2', to: 'n3' }],
      }),
    };
    const box = (id: string, label: string, x: number) => ({ id, label, shape: 'activity', swimlane_id: '', rank: 0, x, y: 10, width: 80, height: 40 });
    const app = installApp({
      GetChart: vi.fn(async () => chart),
      SaveChart: vi.fn(async (c: { version?: number }) => ({ ...c, version: (c.version ?? 0) + 1 })),
      LayoutChart: vi.fn(async () => ({
        body: { nodes: [box('n1', 'Start', 10), box('n2', 'Middle', 150), box('n3', 'End', 300)], edges: [], swimlanes: [], width: 400, height: 100 },
      })),
    });
    const { getByRole, getByText, getByDisplayValue } = render(ActivityEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: 'Middle' }));
    await fireEvent.click(getByText('Delete node'));
    const toast = getToasts().at(-1)!;

    await fireEvent.click(getByRole('button', { name: 'Start' }));
    await fireEvent.input(getByDisplayValue('Start'), { target: { value: 'Begin' } });

    toast.undo!();
    await waitFor(() => {
      const saved = JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data);
      expect(saved.nodes.map((n: Record<string, string>) => `${n.id}:${n.label}`)).toEqual(['n1:Begin', 'n2:Middle', 'n3:End']);
      expect(saved.edges).toEqual([{ from: 'n1', to: 'n2' }, { from: 'n2', to: 'n3' }]);
    });
  });
});

describe('ActivityEditor swimlane undo keeps later edits (REL-09)', () => {
  it('restores the lane and its nodes, but not a node moved to another lane since', async () => {
    const chart = {
      id: 'chart-1', project_id: 'p1', kind: 'activity', title: 'A', version: 1,
      data: JSON.stringify({
        swimlanes: [{ id: 'l1', name: 'Ops' }, { id: 'l2', name: 'Dev' }],
        nodes: [
          { id: 'n1', label: 'Deploy', shape: 'activity', swimlane_id: 'l1' },
          { id: 'n2', label: 'Monitor', shape: 'activity', swimlane_id: 'l1' },
          { id: 'n3', label: 'Build', shape: 'activity', swimlane_id: 'l2' },
        ],
        edges: [],
      }),
    };
    const box = (id: string, label: string, x: number) => ({ id, label, shape: 'activity', swimlane_id: '', rank: 0, x, y: 10, width: 80, height: 40 });
    const app = installApp({
      GetChart: vi.fn(async () => chart),
      LayoutChart: vi.fn(async () => ({
        body: { nodes: [box('n1', 'Deploy', 10), box('n2', 'Monitor', 150), box('n3', 'Build', 300)], edges: [], swimlanes: [], width: 400, height: 100 },
      })),
    });
    const { getAllByRole, getByRole, getByLabelText, getByDisplayValue } = render(ActivityEditor);
    await waitFor(() => expect(getByDisplayValue('Ops')).toBeTruthy());

    await fireEvent.click(getAllByRole('button', { name: 'Remove swimlane' })[0]);
    const toast = getToasts().at(-1)!;
    // Later: rename the other lane, and move Monitor into it.
    await fireEvent.input(getByDisplayValue('Dev'), { target: { value: 'Engineering' } });
    await fireEvent.click(getByRole('button', { name: 'Monitor' }));
    await fireEvent.change(getByLabelText('Swimlane'), { target: { value: 'l2' } });

    toast.undo!();
    await waitFor(() => {
      const saved = JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data);
      expect(saved.swimlanes).toEqual([{ id: 'l1', name: 'Ops' }, { id: 'l2', name: 'Engineering' }]);
      expect(saved.nodes.map((n: Record<string, string>) => `${n.id}:${n.swimlane_id}`)).toEqual(['n1:l1', 'n2:l2', 'n3:l2']);
    });
  });
});
