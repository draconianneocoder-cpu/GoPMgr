// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

// autosave.register sets up a timer; stub it so the mounted editor doesn't
// leave a live interval running through the test.
vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

import MatrixEditor from './MatrixEditor.svelte';
import { session } from '../../session.svelte';
import { getToasts } from '../../toast.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Added 2026-08-19 alongside migrating this file's header "&larr;
// Dashboard" nav link to the new `Button variant="nav"` (design-critique
// Priority #2 continuation — see `Button.test.ts`'s row for the full
// 28-site/26-file inventory and Gate A scoping). This file had zero prior
// test coverage. Narrow by design: pins only the migrated button's exact
// class string. Opening does not save. This editor lays the grid out
// itself, so the mount gate is GetChart.
//
// 2026-08-19 (second pass, same date): the load-error "Back to dashboard"
// button also migrated (variant="primary" size="md" — the same pattern
// already used by WorkflowEditor/ActivityEditor/WBSEditor/CauseEffectEditor's
// equivalent buttons).

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'matrix',
    title: 'Matrix',
    data: JSON.stringify({ title: '', rows_label: '', cols_label: '', rows: [], cols: [], cells: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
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

describe('MatrixEditor migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(MatrixEditor);
    await waitFor(() => expect(app.GetChart).toHaveBeenCalled());
    expect(app.SaveChart).not.toHaveBeenCalled();

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('MatrixEditor migrated load-error "Back to dashboard" button', () => {
  it('Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(MatrixEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });
});

// REL-09: Undo puts back only the removed row or column, lined up with the
// columns or rows the matrix has now.
describe('MatrixEditor undo keeps a later edit (REL-09)', () => {
  const mount = () => {
    const app = installApp({
      GetChart: vi.fn(async () => ({
        id: 'chart-1', project_id: 'p1', kind: 'matrix', title: 'M',
        data: JSON.stringify({ title: '', rows_label: '', cols_label: '', rows: ['R1', 'R2'], cols: ['A', 'B'], cells: [['1', '2'], ['3', '4']] }),
      })),
    });
    return { app, ...render(MatrixEditor) };
  };
  const saved = (app: AppMock) => {
    const d = JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data);
    return { rows: d.rows, cols: d.cols, cells: d.cells };
  };
  const add = async (u: ReturnType<typeof mount>, label: 'New row' | 'New column', value: string) => {
    await fireEvent.input(u.getByLabelText(label), { target: { value } });
    await fireEvent.click(u.getByText(label === 'New row' ? '+ Row' : '+ Column'));
  };

  it('restores a removed row without dropping a column added after it', async () => {
    const u = mount();
    await waitFor(() => expect(u.getAllByRole('button', { name: 'Remove row' })).toHaveLength(2));
    await fireEvent.click(u.getAllByRole('button', { name: 'Remove row' })[0]);
    const toast = getToasts().at(-1)!;
    await add(u, 'New column', 'C');

    toast.undo!();
    await waitFor(() => expect(saved(u.app)).toEqual({ rows: ['R1', 'R2'], cols: ['A', 'B', 'C'], cells: [['1', '2', ''], ['3', '4', '']] }));
  });

  it('lines a restored row up with the columns that are left', async () => {
    const u = mount();
    await waitFor(() => expect(u.getAllByRole('button', { name: 'Remove row' })).toHaveLength(2));
    await fireEvent.click(u.getAllByRole('button', { name: 'Remove row' })[0]);
    const rowToast = getToasts().at(-1)!;
    await fireEvent.click(u.getAllByRole('button', { name: 'Remove column' })[0]);

    rowToast.undo!();
    await waitFor(() => expect(saved(u.app)).toEqual({ rows: ['R1', 'R2'], cols: ['B'], cells: [['2'], ['4']] }));
  });

  it('restores a removed column without dropping a row added after it', async () => {
    const u = mount();
    await waitFor(() => expect(u.getAllByRole('button', { name: 'Remove column' })).toHaveLength(2));
    await fireEvent.click(u.getAllByRole('button', { name: 'Remove column' })[0]);
    const toast = getToasts().at(-1)!;
    await add(u, 'New row', 'R3');

    toast.undo!();
    await waitFor(() => expect(saved(u.app)).toEqual({ rows: ['R1', 'R2', 'R3'], cols: ['A', 'B'], cells: [['1', '2'], ['3', '4'], ['', '']] }));
  });

  it.each([
    ['row', 'A', { rows: ['R1', 'R2'], cols: ['New', 'B'] }],
    ['column', 'R1', { rows: ['New', 'R2'], cols: ['A', 'B'] }],
  ])('restores a removed %s whole after "%s" is renamed', async (kind, label, names) => {
    const u = mount();
    await waitFor(() => expect(u.getAllByRole('button', { name: `Remove ${kind}` })).toHaveLength(2));
    await fireEvent.click(u.getAllByRole('button', { name: `Remove ${kind}` })[0]);
    await fireEvent.input(u.getByDisplayValue(label), { target: { value: 'New' } });

    getToasts().at(-1)!.undo!();
    await waitFor(() => expect(saved(u.app)).toEqual({ ...names, cells: [['1', '2'], ['3', '4']] }));
  });

  it.each([
    ['row', 'column', 'newest'],
    ['row', 'column', 'oldest'],
    ['column', 'row', 'newest'],
    ['column', 'row', 'oldest'],
  ])('restores a %s and a %s that were both removed, the %s first', async (first, second, order) => {
    const u = mount();
    await waitFor(() => expect(u.getAllByRole('button', { name: 'Remove row' })).toHaveLength(2));
    const offers: (() => void)[] = [];
    for (const kind of [first, second]) {
      await fireEvent.click(u.getAllByRole('button', { name: `Remove ${kind}` })[0]);
      offers.push(getToasts().at(-1)!.undo!);
    }

    for (const undo of order === 'newest' ? offers.reverse() : offers) undo();
    await waitFor(() => expect(saved(u.app)).toEqual({ rows: ['R1', 'R2'], cols: ['A', 'B'], cells: [['1', '2'], ['3', '4']] }));
  });
});
