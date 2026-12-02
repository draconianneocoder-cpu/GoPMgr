// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

// autosave.register sets up a timer; stub it so the mounted editor doesn't
// leave a live interval running through the test.
vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

import SWOTEditor from './SWOTEditor.svelte';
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
// not cover quadrant CRUD, layout rendering, or autosave.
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
    kind: 'swot',
    title: 'SWOT',
    data: JSON.stringify({ strengths: [], weaknesses: [], opportunities: [], threats: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({ body: { quadrants: [] } })),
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

describe('SWOTEditor open', () => {
  it('lays out the stored chart and does not write it', async () => {
    const app = installApp();
    render(SWOTEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledWith('chart-1'));
    expect(app.SaveChart).not.toHaveBeenCalled();
  });
});

describe('SWOTEditor migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(SWOTEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('SWOTEditor migrated load-error "Back to dashboard" button', () => {
  it('Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(SWOTEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });
});

// REL-09: Undo puts back only the removed item, keeping later edits.
describe('SWOTEditor undo keeps a later edit (REL-09)', () => {
  it('restores the removed strength without reverting an edit made after it', async () => {
    const quadrants = [
      { key: 'S', title: 'Strengths', row: 0, col: 0, tone: 'good' },
      { key: 'W', title: 'Weaknesses', row: 0, col: 1, tone: 'bad' },
      { key: 'O', title: 'Opportunities', row: 1, col: 0, tone: 'good' },
      { key: 'T', title: 'Threats', row: 1, col: 1, tone: 'bad' },
    ];
    const app = installApp({
      GetChart: vi.fn(async () => ({
        id: 'chart-1', project_id: 'p1', kind: 'swot', title: 'S',
        data: JSON.stringify({ strengths: ['Brand', 'Staff', 'Cash'], weaknesses: [], opportunities: [], threats: [] }),
      })),
      LayoutChart: vi.fn(async () => ({ body: { quadrants } })),
    });
    const { getAllByRole, getByRole } = render(SWOTEditor);
    await waitFor(() => expect(getByRole('textbox', { name: 'Strengths item 3' })).toBeTruthy());

    await fireEvent.click(getAllByRole('button', { name: 'Remove item' })[1]);
    const toast = getToasts().at(-1)!;
    await fireEvent.input(getByRole('textbox', { name: 'Strengths item 1' }), { target: { value: 'Brand name' } });

    toast.undo!();
    await waitFor(() => expect(JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data).strengths).toEqual(['Brand name', 'Staff', 'Cash']));
  });
});
