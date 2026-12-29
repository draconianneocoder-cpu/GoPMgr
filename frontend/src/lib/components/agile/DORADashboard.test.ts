// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';

import DORADashboard from './DORADashboard.svelte';
import { session } from '../../session.svelte';
import { autosave } from '../../autosave.svelte';
import {
  cancelNavigation,
  navigation,
  requestNavigation,
  saveAndContinueNavigation,
  session as navSession,
} from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

const metric = (value: number): DORAMetric => ({ value, class: 'medium', label: String(value), caption: '' });

function makeDoraResult(): DORAResult {
  return {
    window_days: 30,
    from: '2026-07-18',
    to: '2026-08-17',
    total_deploys: 1,
    successful_deploys: 1,
    failed_deploys: 0,
    deploy_frequency: metric(1),
    lead_time: metric(2),
    change_failure_rate: metric(0),
    mttr: metric(0),
    daily_deploy_trend: [],
  };
}

function makeDeployment(overrides: Partial<AgileDeployment> = {}): AgileDeployment {
  return {
    id: 'dep-1',
    project_id: 'p1',
    ts: '2026-08-16T10:00:00Z',
    version: 'v1.2.3',
    successful: true,
    lead_time_hours: 4,
    restore_time_hours: 0,
    notes: '',
    ...overrides,
  };
}

function installApp(deploys: AgileDeployment[]): AppMock {
  const app: AppMock = {
    ComputeDORA: vi.fn(async () => makeDoraResult()),
    ListDeployments: vi.fn(async () => deploys),
    SaveDeployment: vi.fn(async (d: unknown) => d),
    DeleteDeployment: vi.fn(async () => undefined),
  };
  desktopApiMock.current = app;
  return app;
}

beforeEach(() => {
  session.project = { id: 'p1' } as unknown as typeof session.project;
});

afterEach(() => {
  vi.restoreAllMocks();
  session.project = null;
});

async function mountLoaded(app: AppMock) {
  const utils = render(DORADashboard);
  await waitFor(() => expect(app.ComputeDORA).toHaveBeenCalled());
  await waitFor(() => expect(app.ListDeployments).toHaveBeenCalled());
  return utils;
}

describe('DORADashboard', () => {
  it('renders the deployment log with the seeded record', async () => {
    const app = installApp([makeDeployment()]);
    const { getByText } = await mountLoaded(app);
    await waitFor(() => expect(getByText('v1.2.3')).toBeTruthy());
  });

  // Delete used `confirm()` — silently a no-op in the packaged macOS build,
  // since Wails v2.17.0's darwin WKUIDelegate implements none of the JS
  // confirm/alert/prompt panel methods. Now routed through the shared
  // ConfirmDialog instead.
  it('opens the shared confirm dialog on delete and does not call window.confirm', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm');
    const app = installApp([makeDeployment()]);
    const { container } = await mountLoaded(app);
    const deleteBtn = await waitFor(
      () => container.querySelector('[aria-label="Delete deployment"]') as HTMLButtonElement,
    );
    // Migrated from a raw <button> to `Button variant="remove"` — pins the
    // exact rendered class string so the row's appearance is provably
    // unchanged by the migration, not just assumed safe.
    expect(deleteBtn.className.trim()).toBe(
      'text-slate-500 hover:text-red-400 disabled:opacity-50 text-xs',
    );
    await fireEvent.click(deleteBtn);

    const dialog = document.querySelector('[role="alertdialog"]');
    expect(dialog).not.toBeNull();
    expect(dialog?.textContent).toContain('v1.2.3');
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(app.DeleteDeployment).not.toHaveBeenCalled();
  });

  it('deletes the deployment when the dialog is confirmed', async () => {
    const app = installApp([makeDeployment()]);
    const { container } = await mountLoaded(app);
    const deleteBtn = await waitFor(
      () => container.querySelector('[aria-label="Delete deployment"]') as HTMLButtonElement,
    );
    await fireEvent.click(deleteBtn);
    const confirmBtn = Array.from(document.querySelectorAll('[role="alertdialog"] button')).find(
      (b) => b.textContent?.trim() === 'Delete',
    )!;
    await fireEvent.click(confirmBtn);

    await waitFor(() => expect(app.DeleteDeployment).toHaveBeenCalledWith('dep-1'));
    await waitFor(() => expect(document.querySelector('[role="alertdialog"]')).toBeNull());
  });

  // The error is on the page, which the dialog would cover.
  it('closes the delete dialog when deleting fails and shows why', async () => {
    const app = installApp([makeDeployment()]);
    app.DeleteDeployment.mockRejectedValueOnce(new Error('database is locked'));
    const { container, findByRole, findByText, queryByRole } = await mountLoaded(app);
    await fireEvent.click(await waitFor(() => container.querySelector('[aria-label="Delete deployment"]') as HTMLButtonElement));
    const dialog = await findByRole('alertdialog');
    await fireEvent.click(Array.from(dialog.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Delete')!);
    expect(await findByText(/Delete failed: Error: database is locked/)).toBeInTheDocument();
    await waitFor(() => expect(queryByRole('alertdialog')).toBeNull());
  });

  it('keeps the deployment when the dialog is cancelled', async () => {
    const app = installApp([makeDeployment()]);
    const { container } = await mountLoaded(app);
    const deleteBtn = await waitFor(
      () => container.querySelector('[aria-label="Delete deployment"]') as HTMLButtonElement,
    );
    await fireEvent.click(deleteBtn);
    const cancelBtn = Array.from(document.querySelectorAll('[role="alertdialog"] button')).find(
      (b) => b.textContent?.trim() === 'Cancel',
    )!;
    await fireEvent.click(cancelBtn);

    expect(document.querySelector('[role="alertdialog"]')).toBeNull();
    expect(app.DeleteDeployment).not.toHaveBeenCalled();
  });

  // Added 2026-08-19 alongside migrating the header "&larr; Dashboard" nav
  // link (previously a raw <button>) to the new `nav` Button variant.
  it('header "&larr; Dashboard": Button variant="nav"', async () => {
    const app = installApp([]);
    const { getByText } = await mountLoaded(app);

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});


// Owner decision 2026-11-24 ("All five forms"): a deployment typed into
// the open form asks before it is discarded by leaving the view.
describe('DORADashboard unsaved deployment', () => {
  afterEach(() => {
    autosave.discardAll();
    cancelNavigation();
    navigation.saving = false;
    navigation.error = '';
  });

  // The page is taller than the window, so a form that opens out of sight looks
  // like a button that does nothing. Focus also scrolls it into view.
  it('opens the form ahead of the metrics, ready to type', async () => {
    const ui = await mountLoaded(installApp([]));
    await fireEvent.click(ui.getByRole('button', { name: '+ Deployment' }));
    const version = ui.getByPlaceholderText('e.g. v1.4.2');
    expect(version).toHaveFocus();
    const metrics = ui.getByRole('heading', { name: 'Deployment frequency' });
    expect(version.compareDocumentPosition(metrics) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('leaves an empty form without asking, and asks for a typed one, then saves it', async () => {
    const app = installApp([]);
    const ui = await mountLoaded(app);
    await fireEvent.click(ui.getByRole('button', { name: '+ Deployment' }));
    navSession.view = 'dora';
    requestNavigation('dashboard');
    expect(navigation.pending).toBeNull();
    await waitFor(() => expect(navSession.view).toBe('dashboard'));

    // Cancel hides the form: what was typed is set aside, not a draft.
    navSession.view = 'dora';
    await fireEvent.input(ui.getByPlaceholderText('e.g. v1.4.2'), { target: { value: 'v1.9' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Cancel' }));
    requestNavigation('dashboard');
    expect(navigation.pending).toBeNull();
    await waitFor(() => expect(navSession.view).toBe('dashboard'));

    navSession.view = 'dora';
    await fireEvent.click(ui.getByRole('button', { name: '+ Deployment' }));
    await fireEvent.input(ui.getByPlaceholderText('e.g. v1.4.2'), { target: { value: 'v2.0' } });
    requestNavigation('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');

    await saveAndContinueNavigation();
    expect(app.SaveDeployment).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ version: 'v2.0' }));
    expect(navSession.view).toBe('dashboard');
  });
});

// A deployment is created with a blank ID, so a second click while the
// first save is in flight would record it twice and skew the metrics.
describe('DORADashboard record deployment while a save is in flight', () => {
  it('records the deployment once when Save is clicked twice', async () => {
    const app = installApp([]);
    let finish: (value: unknown) => void = () => {};
    app.SaveDeployment.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    const ui = await mountLoaded(app);
    await fireEvent.click(ui.getByRole('button', { name: '+ Deployment' }));
    await fireEvent.input(ui.getByPlaceholderText('e.g. v1.4.2'), { target: { value: 'v3.0' } });
    const save = ui.getByRole('button', { name: /Save deployment|Saving/ });
    await fireEvent.click(save);
    await fireEvent.click(save);
    finish(undefined);
    await waitFor(() => expect(app.ComputeDORA).toHaveBeenCalledTimes(2));
    expect(app.SaveDeployment).toHaveBeenCalledTimes(1);
  });

  // The save clears the form, so text typed meanwhile would be lost. jsdom
  // does not enforce `inert`, so this checks the property.
  it('locks the form until the save ends', async () => {
    const app = installApp([]);
    let fail!: () => void;
    app.SaveDeployment.mockImplementation(() => new Promise((_, reject) => { fail = () => reject(new Error('disk is full')); }));
    const ui = await mountLoaded(app);
    await fireEvent.click(ui.getByRole('button', { name: '+ Deployment' }));
    const version = ui.getByPlaceholderText('e.g. v1.4.2');
    await fireEvent.input(version, { target: { value: 'v3.0' } });
    const form = version.closest('section') as HTMLElement;
    expect(form.inert).toBeFalsy();
    await fireEvent.click(ui.getByRole('button', { name: 'Save deployment' }));
    expect(form.inert).toBe(true);
    requestNavigation('portfolio');
    await saveAndContinueNavigation();
    expect(navigation.error).toMatch(/still being saved/i);
    cancelNavigation();
    expect(app.SaveDeployment).toHaveBeenCalledOnce();
    fail();
    await waitFor(() => expect(form.inert).toBe(false));
    expect(version).toHaveValue('v3.0');
  });

  // A chart's Overwrite saves every registered draft, so one left behind
  // would be saved from a dashboard that is gone.
  it('leaves no draft behind when the dashboard is closed during a save', async () => {
    const app = installApp([]);
    let finish!: () => void;
    app.SaveDeployment.mockImplementation(() => new Promise<void>((resolve) => { finish = resolve; }));
    const ui = await mountLoaded(app);
    await fireEvent.click(ui.getByRole('button', { name: '+ Deployment' }));
    await fireEvent.input(ui.getByPlaceholderText('e.g. v1.4.2'), { target: { value: 'v3.0' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Save deployment' }));
    ui.unmount();
    finish();
    await new Promise((resolve) => setTimeout(resolve));
    expect(await autosave.saveAllNow()).toBe(true);
  });
});

describe('DORADashboard window changes', () => {
  type Reply = { resolve: (value: DORAResult) => void; reject: (reason: Error) => void };

  // Each request waits, so a test can answer them in any order.
  function holdReplies(app: AppMock): Map<number, Reply> {
    const replies = new Map<number, Reply>();
    app.ComputeDORA.mockImplementation((days: number) =>
      new Promise((resolve, reject) => { replies.set(days, { resolve, reject }); }));
    return replies;
  }
  const result = (days: number): DORAResult =>
    ({ ...makeDoraResult(), window_days: days, deploy_frequency: metric(days) });

  it('loads once when it opens', async () => {
    const app = installApp([]);
    const ui = await mountLoaded(app);
    await waitFor(() => expect(ui.queryByText('Loading metrics...')).toBeNull());
    expect(app.ComputeDORA).toHaveBeenCalledExactlyOnceWith(30);
  });

  it('keeps the newest window when an older answer or failure arrives late', async () => {
    const app = installApp([]);
    const replies = holdReplies(app);
    const ui = render(DORADashboard);
    const choose = (days: string) => fireEvent.change(ui.getByLabelText('Window:'), { target: { value: days } });
    await waitFor(() => expect(replies.has(30)).toBe(true));
    await choose('7');
    await waitFor(() => expect(replies.has(7)).toBe(true));
    await choose('180');
    await waitFor(() => expect(replies.has(180)).toBe(true));

    replies.get(180)!.resolve(result(180));
    await ui.findByText('180');
    replies.get(30)!.resolve(result(30));
    replies.get(7)!.reject(new Error('late failure'));
    await new Promise((resolve) => setTimeout(resolve)); // both late replies have been handled

    expect(ui.getByText('180')).toBeTruthy();
    expect(ui.queryByText('30')).toBeNull();
    expect(ui.queryByRole('alert')).toBeNull();
  });

  it('keeps showing that it is loading until the newest answer arrives', async () => {
    const app = installApp([]);
    const replies = holdReplies(app);
    const ui = render(DORADashboard);
    await waitFor(() => expect(replies.has(30)).toBe(true));
    await fireEvent.change(ui.getByLabelText('Window:'), { target: { value: '7' } });
    await waitFor(() => expect(replies.has(7)).toBe(true));
    replies.get(30)!.resolve(result(30));
    await new Promise((resolve) => setTimeout(resolve));
    expect(ui.getByText('Loading metrics...')).toBeTruthy();
    replies.get(7)!.reject(new Error('locked'));
    expect((await ui.findByRole('alert')).textContent).toBe('Could not load DORA: Error: locked');
    expect(ui.queryByText('Loading metrics...')).toBeNull();
  });

  it('shows no figures for a window that failed to load, and no error once one loads', async () => {
    const app = installApp([]);
    app.ComputeDORA.mockImplementation(async (days: number) => {
      if (days === 7) throw new Error('locked');
      return result(days);
    });
    const ui = render(DORADashboard);
    await ui.findByText('30');
    await fireEvent.change(ui.getByLabelText('Window:'), { target: { value: '7' } });
    expect((await ui.findByRole('alert')).textContent).toBe('Could not load DORA: Error: locked');
    expect(ui.queryByText('30')).toBeNull();
    await fireEvent.change(ui.getByLabelText('Window:'), { target: { value: '90' } });
    await ui.findByText('90');
    expect(ui.queryByRole('alert')).toBeNull();
  });
});
