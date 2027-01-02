// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';

// The real auto-save module starts a timer. This stub saves a dirty
// document and leaves an unchanged document unsaved.
const autosaveMock = vi.hoisted(() => {
  let persist: () => Promise<boolean> = async () => true;
  let read: () => string = () => '';
  let last = '';
  return {
    register: (snapshot: () => string, save: () => Promise<boolean>) => {
      read = snapshot;
      persist = save;
      last = snapshot();
      return () => {};
    },
    saveRegisteredIfDirty: async () => {
      if (read() === last) return true;
      const ok = await persist();
      if (ok) last = read();
      return ok;
    },
    saveRegisteredNow: async () => {
      const ok = await persist();
      if (ok) last = read();
      return ok;
    },
    lastError: '',
  };
});
vi.mock('../../autosave.svelte', () => ({ autosave: autosaveMock }));

import PERTEditor from './PERTEditor.svelte';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Added 2026-08-19 to close the residual gap the prior cycle disclosed:
// _layered_editor_shell.test.ts (see that file's row in
// TEST_COVERAGE_LEDGER.md) closed the "two untested consumers" risk Gate C
// flagged by mounting the shared shell through NetworkEditor, but PERTEditor
// itself still had zero *direct* coverage — a shared-pattern inference isn't
// the same as this file's own test suite actually mounting it. This file
// closes that specifically, mirroring _layered_editor_shell.test.ts's
// NetworkEditor-based test exactly, substituting PERTEditor as the mount
// target: same installApp/mountLoaded pattern (GetChart/SaveChart/
// LayoutChart on desktopApi are the shell's only 3 backend calls,
// confirmed via grep — PERTEditor itself has no onMount/backend calls of its
// own, only its nodeContent/nodeDetailPanel snippets, which never execute
// with an empty node list on initial mount). Does not cover PERTEditor's own
// O/M/P estimate fields or expected/variance display — those render only
// once a node exists and is selected, out of scope for this pass, whose
// purpose is closing the untested-mount gap, not full PERTEditor coverage.

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'pert',
    title: 'P',
    data: JSON.stringify({ nodes: [], edges: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: [], edges: [], width: 0, height: 0 } } })),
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

describe('PERTEditor mounts and renders the shared shell\'s canvas-toolbar buttons', () => {
  it('"Connect…"/"Clear edges": Button variant="canvas" size="sm"; "Delete node": variant="canvas-danger" — all disabled by default with no node selected', async () => {
    const app = installApp();
    const { getByText } = render(PERTEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const canvasExpected = 'rounded text-xs px-3 py-1 bg-slate-800 hover:bg-slate-700 disabled:opacity-30'
      .split(/\s+/)
      .sort();
    for (const label of ['Connect…', 'Clear edges']) {
      const btn = getByText(label) as HTMLButtonElement;
      expect(btn.disabled).toBe(true);
      expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(canvasExpected);
    }

    const deleteNode = getByText('Delete node') as HTMLButtonElement;
    expect(deleteNode.disabled).toBe(true);
    expect(deleteNode.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs px-3 py-1 bg-slate-800 hover:bg-red-900 disabled:opacity-30'.split(/\s+/).sort(),
    );
  });
});

// Owner decision 2026-12-24: an estimate with an empty box is still
// calculated, and the task says which box is empty.
describe('PERTEditor task without a full estimate', () => {
  it('names the empty boxes and does not mark an entered 0', async () => {
    const nodes = [
      { id: 'gap', label: 'Dig', o: 2, p: 8, duration: 10 / 6, expected: 10 / 6 },
      { id: 'zero', label: 'Sign', o: 0, m: 3, p: 6, duration: 3, expected: 3 },
      { id: 'empty', label: 'Open', duration: 4 },
      { id: 'sure', label: 'Close', o: 5, m: 5, p: 5, duration: 5, expected: 5 },
    ];
    const layout = { nodes: nodes.map((n, i) => ({ id: n.id, title: n.label, depth: 0, x: 0, y: i * 108, width: 160, height: 80 })), edges: [], width: 160, height: 296 };
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'pert', title: 'P', data: JSON.stringify({ nodes, edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout, doc: { nodes: structuredClone(nodes), edges: [] } } })),
    });
    const { findByRole, getByRole, getByLabelText, getByText } = render(PERTEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const gap = await findByRole('button', { name: 'Dig' });
    expect(gap).toHaveTextContent('No duration entered: M');
    expect(gap).toHaveTextContent('E = 1.67');
    expect(getByRole('button', { name: 'Sign' })).not.toHaveTextContent('No duration entered');
    expect(getByRole('button', { name: 'Open' })).toHaveTextContent('No duration entered: O, M, P');
    // A calculated 0 is shown, and what was not calculated is not.
    expect(getByRole('button', { name: 'Close' })).toHaveTextContent('σ = 0.00');
    expect(getByRole('button', { name: 'Open' })).toHaveTextContent('E = —σ = —');
    expect(getByText('No duration entered for 2 tasks. An empty box counts as 0 days.')).toBeInTheDocument();

    await fireEvent.click(gap);
    expect(getByText('An empty box counts as 0 in the expected duration. Enter 0 if that is right.')).toBeInTheDocument();
    await fireEvent.input(getByLabelText('Most likely'), { target: { value: '5' } });
    expect(getByRole('button', { name: 'Dig' })).not.toHaveTextContent('No duration entered');
  });
});
