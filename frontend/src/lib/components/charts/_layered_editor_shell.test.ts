// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, waitFor, fireEvent } from '@testing-library/svelte';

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

import NetworkEditor from './NetworkEditor.svelte';
import { session } from '../../session.svelte';
import { getToasts } from '../../toast.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Added 2026-08-19 alongside migrating this shell's "Connect…"/"Clear
// edges"/"Delete node" buttons to the canvas/canvas-danger Button variants.
// This file (shared by NetworkEditor, PERTEditor, and CPMEditor) had zero
// prior test coverage, and — unlike CPMEditor, which has its own dedicated
// test file — neither NetworkEditor nor PERTEditor has ever had any test
// coverage at all. Gate C on the prior cycle explicitly flagged this as the
// risk to address before migrating this shared file: "migrating its three
// canvas-toolbar buttons changes two untested consumers at once."
//
// Mounted through NetworkEditor specifically (not PERTEditor) because it is
// the thinner of the two real consumers (45 lines, no own onMount/state —
// see its own file header comment: "the shell handles node/edge CRUD; this
// component supplies only the kind-specific bits"), making it the more
// representative, lower-noise way to exercise the shell's own markup. The
// shell owns all three migrated buttons identically regardless of which
// chart kind wraps it, so this is not NetworkEditor-specific coverage — it
// is coverage of the shared file, reached through the thinnest available
// door. PERTEditor remains untested by this pass; migrating shared markup
// is what this row closes, not adding first-time coverage to every
// consumer.

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'network',
    title: 'N',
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

it('says that a chart is loading before it says that it is empty', async () => {
  let load: (value: unknown) => void;
  const app = installApp({ GetChart: vi.fn(() => new Promise((r) => (load = r))) });
  const { getByText, queryByText } = render(NetworkEditor);
  await waitFor(() => expect(app.GetChart).toHaveBeenCalled());
  expect(getByText('Loading…')).toBeInTheDocument();
  expect(queryByText(/Empty diagram/)).toBeNull();

  load({ id: 'chart-1', project_id: 'p1', kind: 'network', title: 'N', data: '{"nodes":[],"edges":[]}' });
  await waitFor(() => expect(getByText(/Empty diagram/)).toBeInTheDocument());
  expect(queryByText('Loading…')).toBeNull();
});

describe('_layered_editor_shell migrated canvas-toolbar buttons (via NetworkEditor)', () => {
  it('"Connect…"/"Clear edges": Button variant="canvas" size="sm"; "Delete node": variant="canvas-danger" — all disabled by default with no node selected', async () => {
    const app = installApp();
    const { getByText } = render(NetworkEditor);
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

// Added 2026-08-19 (second pass, same date): the header "&larr; Dashboard"
// nav link, previously a raw <button>, migrated to the new `nav` Button
// variant. Same disposition as the describe block above: coverage of the
// shared shell file, reached through NetworkEditor as the thinnest door.
describe('_layered_editor_shell migrated header "&larr; Dashboard" button (via NetworkEditor)', () => {
  it('Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(NetworkEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

// Added 2026-08-19 (third pass, same date): the load-error "Back to
// dashboard" button also migrated (variant="primary" size="md"), found in
// passing via a completeness grep after the second pass above. Same
// disposition: coverage of the shared shell file, reached through
// NetworkEditor as the thinnest door.
describe('_layered_editor_shell migrated load-error "Back to dashboard" button (via NetworkEditor)', () => {
  it('Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(NetworkEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });
});

// Owner decision 2026-11-21: after levelling, an edit to the schedule shows
// a dismissible note. The note comes from the layout's annotated document;
// the shell saves levelling's stored digest (levelled_inputs) back with
// the chart, never the computed levelling_stale flag, and opening the
// chart writes nothing.
describe('_layered_editor_shell stale-levelling note', () => {
  it('shows the note from the layout, keeps the stored digest on save, and never saves the computed flag', async () => {
    const stored = { nodes: [{ id: 'A', label: 'A' }], edges: [], levelled_inputs: 'v1:abc' };
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'network', title: 'N', data: JSON.stringify(stored) })),
      LayoutChart: vi.fn(async () => ({
        body: {
          layout: { nodes: [{ id: 'A', title: 'A', depth: 0, x: 0, y: 0, width: 120, height: 40 }], edges: [], width: 200, height: 80 },
          doc: { ...stored, levelling_stale: true },
        },
      })),
    });
    const { findByText, getByRole, queryByText } = render(NetworkEditor);
    const note = 'The schedule changed since levelling. Level again to update the levelled starts.';
    expect(await findByText(note)).toBeTruthy();
    expect(app.SaveChart).not.toHaveBeenCalled();

    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    for (const [chart] of app.SaveChart.mock.calls) {
      const saved = JSON.parse((chart as { data: string }).data);
      expect(saved.levelled_inputs).toBe('v1:abc');
      expect('levelling_stale' in saved).toBe(false);
    }

    await fireEvent.click(getByRole('button', { name: 'Dismiss' }));
    await waitFor(() => expect(queryByText(note)).toBeNull());
  });
});

// REL-90. Overbooking is then marked against full-time capacity, so the
// editor says which marks cannot be relied on, until capacity reads again.
// Only CPM and Gantt layouts report it; NetworkEditor only mounts the shell.
describe('_layered_editor_shell unread capacity', () => {
  it('says so until a layout reads the capacity', async () => {
    let unread = true;
    const app = installApp({
      LayoutChart: vi.fn(async () => ({
        ...(unread ? { capacity_unread: true } : {}),
        body: { layout: { nodes: [], edges: [], width: 200, height: 80 }, doc: { nodes: [], edges: [] } },
      })),
    });
    const { findByText, getByRole, queryByText } = render(NetworkEditor);
    const notice = /^Resource capacity could not be read/;
    expect(await findByText(notice)).toBeTruthy();
    unread = false;
    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(queryByText(notice)).toBeNull());
  });
});

// REL-03. The shell replaces its document with the one a layout returns
// (PERT and CPM annotate nodes). A layout requested before the user typed
// came back after it and put the old label back on screen; auto-save then
// saw a "change" and could write the old document over the new one.
describe('_layered_editor_shell stale layout responses (via NetworkEditor)', () => {
  it('keeps text typed while a layout was in flight', async () => {
    let saved = JSON.stringify({ nodes: [], edges: [] });
    const held: Array<() => void> = [];
    const app = installApp({
      SaveChart: vi.fn(async (c: { data: string }) => {
        saved = c.data;
        return c;
      }),
      LayoutChart: vi.fn(() => {
        // The backend lays out, and echoes, the document stored at request time.
        const doc = JSON.parse(saved);
        const body = { layout: { nodes: [], edges: [], width: 0, height: 0 }, doc };
        if (app.LayoutChart.mock.calls.length === 1) return Promise.resolve({ body });
        return new Promise((resolve) => held.push(() => resolve({ body })));
      }),
    });
    const { getByRole } = render(NetworkEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledTimes(1));

    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(held.length).toBe(1));
    const label = getByRole('textbox', { name: 'Label' }) as HTMLInputElement;
    await fireEvent.input(label, { target: { value: 'Typed while waiting' } });

    held.shift()!();
    await waitFor(() => expect(app.LayoutChart.mock.calls.length).toBeGreaterThanOrEqual(2));
    await new Promise((r) => setTimeout(r, 0));
    expect((getByRole('textbox', { name: 'Label' }) as HTMLInputElement).value).toBe('Typed while waiting');
    // The typed label is then saved, not the one the old layout carried.
    await waitFor(() => expect(saved).toContain('Typed while waiting'));
  });
});

// REL-09: Undo after "Delete node" or "Clear edges" puts back only what was
// removed, merged into the chart as it is now.
// The diagram never learned which task was selected, so a click did not mark
// it. A second click on the task was remembered instead, and the next change of
// selection, such as by + Node, was taken back (REL-58).
describe('_layered_editor_shell selection (via NetworkEditor)', () => {
  it('marks the clicked task, and + Node then selects the new one', async () => {
    const place = (id: string, x: number) => ({ id, title: id, depth: 0, x, y: 0, width: 160, height: 80 });
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'network', title: 'N', data: JSON.stringify({ nodes: [{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }], edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: [place('a', 0), place('b', 216)], edges: [], width: 376, height: 80 } } })),
    });
    const { findByRole, getByText, getByLabelText } = render(NetworkEditor);
    const task = await findByRole('button', { name: 'a' });
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(task);
    expect(task).toHaveAttribute('aria-pressed', 'true');
    await fireEvent.click(task);
    expect(getByLabelText('Label')).toHaveValue('A');

    await fireEvent.click(getByText('+ Node'));
    expect(task).toHaveAttribute('aria-pressed', 'false');
    expect(getByLabelText('Label')).not.toHaveValue('A');
  });
});

describe('_layered_editor_shell incoming links', () => {
  it('lists both links when a task has two from one other task', async () => {
    const place = (id: string, x: number) => ({ id, title: id, depth: 0, x, y: 0, width: 160, height: 80 });
    installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'network', title: 'N', data: JSON.stringify({ nodes: [{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }], edges: [{ from: 'a', to: 'b', label: 'SS' }, { from: 'a', to: 'b', label: 'FF' }] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: [place('a', 0), place('b', 216)], edges: [], width: 376, height: 80 } } })),
    });
    const { findByRole, findAllByPlaceholderText } = render(NetworkEditor);
    await fireEvent.click(await findByRole('button', { name: 'b' }));
    const lags = (await findAllByPlaceholderText('FS')) as HTMLInputElement[];
    expect(lags.map((input) => input.value)).toEqual(['SS', 'FF']);
  });
});

describe('_layered_editor_shell undo keeps a later edit (REL-09)', () => {
  function seeded() {
    const chart = {
      id: 'chart-1', project_id: 'p1', kind: 'network', title: 'N', version: 1,
      data: JSON.stringify({
        nodes: [{ id: 'a', label: 'Alpha' }, { id: 'b', label: 'Beta' }, { id: 'c', label: 'Gamma' }],
        edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }],
      }),
    };
    const box = (id: string, title: string, x: number) => ({ id, title, depth: 0, x, y: 0, width: 120, height: 40 });
    return installApp({
      GetChart: vi.fn(async () => chart),
      SaveChart: vi.fn(async (c: { version?: number }) => ({ ...c, version: (c.version ?? 0) + 1 })),
      LayoutChart: vi.fn(async () => ({
        body: { layout: { nodes: [box('a', 'Alpha', 0), box('b', 'Beta', 150), box('c', 'Gamma', 300)], edges: [], width: 450, height: 80 } },
      })),
    });
  }
  const lastSaved = (app: AppMock) => JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data);

  it('Delete node: restores the node and its links without reverting a later rename', async () => {
    const app = seeded();
    const { getByRole, getByText, getByDisplayValue } = render(NetworkEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: 'Beta' }));
    await fireEvent.click(getByText('Delete node'));
    const toast = getToasts().at(-1)!;
    await fireEvent.click(getByRole('button', { name: 'Alpha' }));
    await fireEvent.input(getByDisplayValue('Alpha'), { target: { value: 'Alef' } });

    toast.undo!();
    await waitFor(() => {
      const saved = lastSaved(app);
      expect(saved.nodes.map((n: Record<string, string>) => `${n.id}:${n.label}`)).toEqual(['a:Alef', 'b:Beta', 'c:Gamma']);
      expect(saved.edges).toEqual([{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }]);
    });
  });

  it('Clear edges: restores the cleared links without reverting a later rename', async () => {
    const app = seeded();
    const { getByRole, getByText, getByDisplayValue } = render(NetworkEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: 'Beta' }));
    await fireEvent.click(getByText('Clear edges'));
    const toast = getToasts().at(-1)!;
    await fireEvent.input(getByDisplayValue('Beta'), { target: { value: 'Bet' } });

    toast.undo!();
    await waitFor(() => {
      const saved = lastSaved(app);
      expect(saved.nodes.map((n: Record<string, string>) => `${n.id}:${n.label}`)).toEqual(['a:Alpha', 'b:Bet', 'c:Gamma']);
      expect(saved.edges).toEqual([{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }]);
    });
  });
});
