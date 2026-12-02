// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';

// autosave.register sets up a timer; stub it so the mounted editor doesn't
// leave a live interval running through the test.
vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

import RiskMatrixEditor from './RiskMatrixEditor.svelte';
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
// class string, reachable on mount once GetChart/LayoutChart resolve — does
// not cover risk/issue/opportunity item CRUD, layout rendering, or
// autosave.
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
    kind: 'risk_matrix',
    title: 'Risk Matrix',
    data: JSON.stringify({ items: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({ body: { cells: [], validation: { error_count: 0 } } })),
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

describe('RiskMatrixEditor migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(RiskMatrixEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('RiskMatrixEditor migrated load-error "Back to dashboard" button', () => {
  it('Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(RiskMatrixEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });
});

// Selecting an item must not write the chart. A <select bind:value> on a
// field the stored chart omits writes the first option back on mount
// (Svelte's bind_select_value), so one click saved an untouched chart.
describe('RiskMatrixEditor select', () => {
  it('selects an item stored without a kind without writing the chart', async () => {
    vi.useFakeTimers();
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'risk_matrix', title: 'R',
        data: JSON.stringify({ items: [{ id: '1', title: 'Supplier delay', probability: 4, impact: 4 }] }) })),
    });
    const { getByText } = render(RiskMatrixEditor);
    await vi.advanceTimersByTimeAsync(0);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByText('Supplier delay'));
    await vi.advanceTimersByTimeAsync(1000);
    expect(app.SaveChart).not.toHaveBeenCalled();
  });
});

// REL-09: Undo puts back only the removed item, and never a second item
// with an ID a newer item has.
describe('RiskMatrixEditor undo keeps a later edit (REL-09)', () => {
  const items = ['R-1', 'R-2', 'R-3'].map((id, i) => ({ id, title: `Risk ${i + 1}`, kind: 'risk', probability: 2, impact: 2, status: 'open' }));
  const mount = () => {
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'risk_matrix', title: 'R', data: JSON.stringify({ items }) })),
    });
    return { app, ...render(RiskMatrixEditor) };
  };
  const pick = async (getAllByText: (t: string) => HTMLElement[], id: string) =>
    fireEvent.click(getAllByText(id)[0].closest('button')!);
  const saved = (app: AppMock) => JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data).items.map((i: Record<string, string>) => `${i.id}:${i.title}`);

  it('restores the removed item without reverting an edit made after it', async () => {
    const { app, getAllByText, getByText, getByDisplayValue } = mount();
    await waitFor(() => expect(getAllByText('R-2').length).toBeGreaterThan(0));
    await pick(getAllByText, 'R-2');
    await fireEvent.click(getByText('Remove item'));
    const toast = getToasts().at(-1)!;
    await pick(getAllByText, 'R-1');
    await fireEvent.input(getByDisplayValue('Risk 1'), { target: { value: 'Supplier fails' } });

    toast.undo!();
    await waitFor(() => expect(saved(app)).toEqual(['R-1:Supplier fails', 'R-2:Risk 2', 'R-3:Risk 3']));
  });

  it('refuses, visibly, when a newer item has the ID', async () => {
    const { app, getAllByText, getByText } = mount();
    await waitFor(() => expect(getAllByText('R-3').length).toBeGreaterThan(0));
    await pick(getAllByText, 'R-3');
    await fireEvent.click(getByText('Remove item'));
    const toast = getToasts().at(-1)!;
    await fireEvent.click(getByText('+ Item')); // takes the freed ID R-3

    toast.undo!();
    await waitFor(() => expect(getToasts().at(-1)!.message).toMatch(/Can't undo/));
    expect(saved(app)).toEqual(['R-1:Risk 1', 'R-2:Risk 2', 'R-3:New risk']);
  });
});
