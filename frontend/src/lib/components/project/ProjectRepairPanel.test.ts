// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render } from '@testing-library/svelte';

import { requestNavigation, session } from '../../session.svelte';
import ProjectRepairPanel from './ProjectRepairPanel.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  session.view = 'project_settings';
  session.project = null;
  session.projectPath = null;
  app = { RepairAndSwap: vi.fn() };
  desktopApiMock.current = app;
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

async function run() {
  const utils = render(ProjectRepairPanel);
  await fireEvent.click(utils.getByRole('button', { name: 'Check and repair' }));
  return utils;
}

describe('ProjectRepairPanel', () => {
  it('says a healthy project has no problems and offers no reload', async () => {
    app.RepairAndSwap.mockResolvedValue({ success: true, swapped: false, log: ['Starting diagnostic check...', 'No corruption found.'] });
    const utils = await run();
    expect(await utils.findByRole('status')).toHaveTextContent('No problems found.');
    expect(utils.queryByRole('button', { name: 'Reload the project' })).not.toBeInTheDocument();
  });

  it('names where the damaged copy was kept and sends the user back to reload the project', async () => {
    app.RepairAndSwap.mockResolvedValue({
      success: true,
      swapped: true,
      damaged_copy: '/data/alice/projects/Plan/Plan.gopmgr.corrupt',
      log: ['Corruption found.'],
    });
    const utils = await run();
    expect(await utils.findByRole('status')).toHaveTextContent(
      'Repaired. The damaged copy was kept at /data/alice/projects/Plan/Plan.gopmgr.corrupt.',
    );
    await fireEvent.click(utils.getByRole('button', { name: 'Reload the project' }));
    expect(session.view).toBe('dashboard');
  });

  it('says when records may be missing after the repair', async () => {
    app.RepairAndSwap.mockResolvedValue({
      success: true,
      swapped: true,
      damaged_copy: '/p/Plan.gopmgr.corrupt',
      records_missing: ['cost_entries', 'stakeholders'],
      log: [],
    });
    const utils = await run();
    expect(await utils.findByRole('alert')).toHaveTextContent(
      'Repaired, but some records may be missing from: cost entries, stakeholders. Compare the project with a backup. The damaged copy was kept at /p/Plan.gopmgr.corrupt.',
    );
    expect(utils.getByRole('button', { name: 'Reload the project' })).toBeInTheDocument();
  });

  it('points to a backup when the repair fails', async () => {
    app.RepairAndSwap.mockRejectedValue('file is not a database');
    const utils = await run();
    expect(await utils.findByRole('alert')).toHaveTextContent(
      'This project could not be repaired: file is not a database. Restore it from a backup.',
    );
  });

  it('ignores a second click while the check runs', async () => {
    let finish!: (v: unknown) => void;
    app.RepairAndSwap.mockReturnValue(new Promise((r) => (finish = r)));
    const utils = render(ProjectRepairPanel);
    const button = utils.getByRole('button', { name: 'Check and repair' });
    await fireEvent.click(button);
    await fireEvent.click(utils.getByRole('button', { name: 'Checking…' }));
    expect(app.RepairAndSwap).toHaveBeenCalledOnce();
    finish({ success: true, swapped: false, log: [] });
  });
});

describe('ProjectRepairPanel when the repair closed the project', () => {
  it('forgets the project and sends the user back to the project list', async () => {
    app.RepairAndSwap.mockRejectedValue(
      'The repair could not finish, so the project was closed. Reopen it from the project list. (swap: rename snapshot → live: disk full)',
    );
    session.project = { id: 'p1', name: 'Plan' } as unknown as typeof session.project;
    session.projectPath = '/p/Plan.gopmgr';
    const utils = await run();
    expect(await utils.findByRole('alert')).toHaveTextContent(
      'The repair could not finish, so the project was closed. Reopen it from the project list, or restore it from a backup.',
    );
    expect(session.project).toBeNull();
    expect(session.projectPath).toBeNull();
    expect(utils.getByRole('button', { name: 'Check and repair' })).toBeDisabled();
    await fireEvent.click(utils.getByRole('button', { name: 'Back to projects' }));
    expect(session.view).toBe('portfolio');
  });
});

// The result names the damaged copy and any missing records, and it is shown
// only here. A failed swap closes the project, which no other view expects.
describe('ProjectRepairPanel while the repair runs', () => {
  it('keeps the user on the page until the result is there', async () => {
    let finish!: (v: unknown) => void;
    app.RepairAndSwap.mockReturnValue(new Promise((r) => (finish = r)));
    const utils = await run();
    requestNavigation('dashboard');
    expect(session.view).toBe('project_settings');
    finish({ success: true, swapped: false, log: [] });
    expect(await utils.findByRole('status')).toHaveTextContent('No problems found.');
    await vi.waitFor(() => expect(document.body.inert).toBe(false));
    requestNavigation('dashboard');
    expect(session.view).toBe('dashboard');
  });
});
