// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

// autosave.register sets up a timer; stub it so the mounted editor doesn't
// leave a live interval running through the test.
vi.mock('../../autosave.svelte', () => ({
  autosave: { register: () => () => {} },
}));

import RACIEditor from './RACIEditor.svelte';
import { session } from '../../session.svelte';
import { getToasts } from '../../toast.svelte';
import { t } from '../../i18n/i18n.svelte';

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
// not cover role/task/assignment CRUD, layout rendering, or autosave.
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
    kind: 'raci',
    title: 'RACI',
    data: JSON.stringify({ roles: [], tasks: [], assignments: {} }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({
      body: { roles: [], tasks: [], cells: [], validation: { error_count: 0 } },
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

describe('RACIEditor migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = render(RACIEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('RACIEditor migrated load-error "Back to dashboard" button', () => {
  it('Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(RACIEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });
});

// REL-09: Undo puts back only the removed role or task and its cells.
describe('RACIEditor undo keeps a later edit (REL-09)', () => {
  const data = {
    roles: ['PM', 'Dev'],
    tasks: [{ id: 't1', title: 'Plan' }, { id: 't2', title: 'Code' }],
    assignments: { t1: { PM: 'A', Dev: 'R' }, t2: { Dev: 'R' } },
  };
  const mount = () => {
    const app = installApp({ GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'raci', title: 'R', data: JSON.stringify(data) })) });
    return { app, ...render(RACIEditor) };
  };
  const saved = (app: AppMock) => JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data);
  const cell = (task: string, role: string) => t('raci.cell', { task, role });

  it('restores a removed role and its cells without reverting a cell set after it', async () => {
    const { app, getByRole } = mount();
    await waitFor(() => expect(getByRole('button', { name: t('raci.removeRole', { role: 'Dev' }) })).toBeTruthy());
    await fireEvent.click(getByRole('button', { name: t('raci.removeRole', { role: 'Dev' }) }));
    const toast = getToasts().at(-1)!;
    await fireEvent.change(getByRole('combobox', { name: cell('Code', 'PM') }), { target: { value: 'R' } });

    toast.undo!();
    await waitFor(() => {
      expect(saved(app).roles).toEqual(['PM', 'Dev']);
      expect(saved(app).assignments).toEqual({ t1: { PM: 'A', Dev: 'R' }, t2: { PM: 'R', Dev: 'R' } });
    });
  });

  it('refuses, visibly, when a role of the same name was added since', async () => {
    const { app, getByRole, getByPlaceholderText, getByText } = mount();
    await waitFor(() => expect(getByRole('button', { name: t('raci.removeRole', { role: 'Dev' }) })).toBeTruthy());
    await fireEvent.click(getByRole('button', { name: t('raci.removeRole', { role: 'Dev' }) }));
    const toast = getToasts().at(-1)!;
    await fireEvent.input(getByPlaceholderText(t('raci.newRole.example')), { target: { value: 'Dev' } });
    await fireEvent.click(getByText(t('raci.addRole')));
    await waitFor(() => expect(saved(app).roles).toEqual(['PM', 'Dev']));

    toast.undo!();
    await waitFor(() => expect(getToasts().at(-1)!.message).toMatch(/Can't undo/));
    expect(saved(app).assignments).toEqual({ t1: { PM: 'A' }, t2: {} });
  });

  it('restores a removed task and its cells without reverting a cell set after it', async () => {
    const { app, getAllByRole, getByRole } = mount();
    await waitFor(() => expect(getAllByRole('button', { name: t('raci.removeTask') })).toHaveLength(2));
    await fireEvent.click(getAllByRole('button', { name: t('raci.removeTask') })[0]);
    const toast = getToasts().at(-1)!;
    await fireEvent.change(getByRole('combobox', { name: cell('Code', 'PM') }), { target: { value: 'C' } });

    toast.undo!();
    await waitFor(() => {
      expect(saved(app).tasks.map((x: Record<string, string>) => x.id)).toEqual(['t1', 't2']);
      expect(saved(app).assignments).toEqual({ t1: { PM: 'A', Dev: 'R' }, t2: { Dev: 'R', PM: 'C' } });
    });
  });

  it.each(['role', 'task'])('restores a task and a role that were both removed, the %s first and its Undo first', async (first) => {
    const { app, getAllByRole, getByRole } = mount();
    await waitFor(() => expect(getAllByRole('button', { name: t('raci.removeTask') })).toHaveLength(2));
    const removals = {
      role: () => getByRole('button', { name: t('raci.removeRole', { role: 'Dev' }) }),
      task: () => getAllByRole('button', { name: t('raci.removeTask') })[0],
    };
    const offers: (() => void)[] = [];
    for (const kind of first === 'role' ? (['role', 'task'] as const) : (['task', 'role'] as const)) {
      await fireEvent.click(removals[kind]());
      offers.push(getToasts().at(-1)!.undo!);
    }

    for (const undo of offers) undo();
    await waitFor(() => expect(saved(app)).toMatchObject(data));
  });

  it('restores a task as it was, not as a role removed and put back before it was', async () => {
    const { app, getAllByRole, getByRole } = mount();
    await waitFor(() => expect(getAllByRole('button', { name: t('raci.removeTask') })).toHaveLength(2));
    await fireEvent.click(getByRole('button', { name: t('raci.removeRole', { role: 'Dev' }) }));
    getToasts().at(-1)!.undo!();
    await fireEvent.change(await waitFor(() => getByRole('combobox', { name: cell('Plan', 'Dev') })), { target: { value: '' } });
    await fireEvent.click(getAllByRole('button', { name: t('raci.removeTask') })[0]);
    getToasts().at(-1)!.undo!();
    await waitFor(() => expect(saved(app)).toMatchObject({ tasks: data.tasks, assignments: { t1: { PM: 'A' }, t2: { Dev: 'R' } } }));
    expect(saved(app).assignments.t1).toEqual({ PM: 'A' });
  });
});

describe('RACIEditor check of the assignments', () => {
  // The backend names a task by its title, so two tasks of one title give the
  // same sentence twice. That once stopped the page from drawing anything new.
  it('lists the problems of two tasks with one title', async () => {
    const tasks = [{ id: 't1', title: 'New task' }, { id: 't2', title: 'New task' }];
    const issue = 'Task "New task" has no Responsible role.';
    installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'raci', title: 'R', data: JSON.stringify({ roles: ['PM'], tasks, assignments: {} }) })),
      LayoutChart: vi.fn(async () => ({ body: { roles: ['PM'], tasks, cells: [], validation: { error_count: 2, issues: [issue, issue] } } })),
    });
    const { findAllByText } = render(RACIEditor);
    expect(await findAllByText(`· ${issue}`)).toHaveLength(2);
  });
});
