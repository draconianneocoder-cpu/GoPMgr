// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';

// autosave.register sets up a timer; stub it so the mounted editor doesn't
// leave a live interval running through the test.
vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

import WorkflowEditor from './WorkflowEditor.svelte';
import { session } from '../../session.svelte';
import { getToasts } from '../../toast.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Narrow, targeted coverage added alongside the 2026-08-19 Button migration
// (see TEST_COVERAGE_LEDGER.md): this file previously had zero test
// coverage. Rather than backfill the whole editor, this pins the exact
// rendered class string of each button migrated from a raw <button> to the
// shared Button component, so a silent divergence (missing text-xs, wrong
// opacity, etc.) fails a test instead of only showing up as a visual
// regression.
//
// 2026-08-25: the "Delete edge" (variant="remove") button now has its own
// reachability test below, closing the gap this comment used to disclose —
// see that describe block.

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'workflow',
    title: 'W',
    data: JSON.stringify({ nodes: [], edges: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({ body: { nodes: [], edges: [], width: 0, height: 0 } })),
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

describe('WorkflowEditor migrated buttons', () => {
  it('load-error "Back to dashboard": Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(WorkflowEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });

  it('"Save": Button variant="primary" size="sm"', async () => {
    const app = installApp();
    const { getByText } = render(WorkflowEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('Save');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-1 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );

    await fireEvent.click(btn);
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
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
    const { getByText } = render(WorkflowEditor);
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
  // variant.
  it('"&larr; Dashboard": Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(WorkflowEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

// Added 2026-08-25: closes the reachability gap the file header above used
// to disclose. Same technique as ActivityEditor's equivalent test: the
// chart is seeded pre-loaded with two nodes and one edge (via a custom
// GetChart/LayoutChart mock), so clicking the first node's canvas element
// selects it directly and renders the "Connected edges" panel immediately —
// no "+ Node"/"Connect…" canvas flow needed.
describe('WorkflowEditor "Delete edge" button (variant="remove")', () => {
  it('reachable by selecting a node with a connected edge; correct accessible name/class, removes the edge on click', async () => {
    const chart = {
      id: 'chart-1',
      project_id: 'p1',
      kind: 'workflow',
      title: 'W',
      data: JSON.stringify({
        nodes: [
          { id: 'n1', label: 'Start', shape: 'start' },
          { id: 'n2', label: 'End', shape: 'end' },
        ],
        edges: [{ from: 'n1', to: 'n2' }],
      }),
    };
    const layoutNode = (id: string, label: string, x: number) => ({
      id, label, shape: 'start', rank: 0, x, y: 10, width: 80, height: 40,
    });
    const app = installApp({
      GetChart: vi.fn(async () => chart),
      LayoutChart: vi.fn(async () => ({
        body: {
          nodes: [layoutNode('n1', 'Start', 10), layoutNode('n2', 'End', 200)],
          edges: [{ from: 'n1', to: 'n2' }],
          width: 300,
          height: 100,
        },
      })),
    });
    const { getByRole, findByRole, queryByRole } = render(WorkflowEditor);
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

// REL-09: Undo after a delete puts back the deleted node and its links into
// the chart as it is now, so an edit made after the delete is kept.
describe('WorkflowEditor undo keeps a later edit (REL-09)', () => {
  it('restores the deleted node and its links without reverting a rename made after the delete', async () => {
    const chart = {
      id: 'chart-1', project_id: 'p1', kind: 'workflow', title: 'W', version: 1,
      data: JSON.stringify({
        nodes: [
          { id: 'n1', label: 'Start', shape: 'start' },
          { id: 'n2', label: 'Middle', shape: 'action' },
          { id: 'n3', label: 'End', shape: 'end' },
        ],
        edges: [{ from: 'n1', to: 'n2' }, { from: 'n2', to: 'n3' }],
      }),
    };
    const box = (id: string, label: string, x: number) => ({ id, label, shape: 'action', rank: 0, x, y: 10, width: 80, height: 40 });
    const app = installApp({
      GetChart: vi.fn(async () => chart),
      SaveChart: vi.fn(async (c: { version?: number }) => ({ ...c, version: (c.version ?? 0) + 1 })),
      LayoutChart: vi.fn(async () => ({
        body: { nodes: [box('n1', 'Start', 10), box('n2', 'Middle', 150), box('n3', 'End', 300)], edges: [], width: 400, height: 100 },
      })),
    });
    const { getByRole, getByText, getByDisplayValue } = render(WorkflowEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: 'Middle' }));
    await fireEvent.click(getByText('Delete node'));
    const toast = getToasts().at(-1)!;
    expect(toast.undo).toBeTypeOf('function');

    // A later edit: rename Start.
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
