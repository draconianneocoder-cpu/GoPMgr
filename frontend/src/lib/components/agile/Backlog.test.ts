// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

import Backlog from './Backlog.svelte';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  session.project = { id: 'p1' } as unknown as typeof session.project;
  app = {
    EnsureDefaultBoard: vi.fn(async () => ({
      board: { id: 'b1', project_id: 'p1', name: 'Default', is_default: true, created_at: '', updated_at: '' },
      columns: [{ id: 'col-1', board_id: 'b1', name: 'To Do', order_idx: 0, wip_limit: 0 }],
    })),
    ListWorkItems: vi.fn(async () => []),
    ListSprints: vi.fn(async () => []),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  vi.restoreAllMocks();
  session.project = null;
});

// Added 2026-08-19 alongside migrating the header "&larr; Dashboard" nav
// link (previously a raw <button>) to the `nav` Button variant — see
// Button.svelte's `nav` branch comment (tier-3 deferred file, closed
// this cycle).
describe('Backlog migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const { getByText } = render(Backlog);
    await waitFor(() => expect(app.EnsureDefaultBoard).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('Backlog opening an item', () => {
  const stored: AgileWorkItem = {
    id: 'wi-9', project_id: 'p1', type: 'story', title: 'Listed title', description: '', state: 'backlog',
    points: 0, assignee: '', sprint_id: '', priority: 'medium', order_idx: 0, created_at: '', updated_at: '',
  };

  it('opens the stored copy, not the one the list loaded', async () => {
    app.ListWorkItems = vi.fn(async () => [stored]);
    app.GetWorkItem = vi.fn(async () => ({ ...stored, title: 'Stored title' }));
    const utils = render(Backlog);
    await fireEvent.click(await utils.findByText('Listed title'));
    await waitFor(() => expect(utils.getByDisplayValue('Stored title')).toBeInTheDocument());
    expect(app.GetWorkItem).toHaveBeenCalledWith('wi-9');
  });

  it('reports an item deleted elsewhere', async () => {
    app.ListWorkItems = vi.fn(async () => [stored]);
    app.GetWorkItem = vi.fn(async () => {
      throw 'agile: work item not found';
    });
    const utils = render(Backlog);
    await fireEvent.click(await utils.findByText('Listed title'));
    expect(await utils.findByRole('alert')).toHaveTextContent('That work item no longer exists. The list has been refreshed.');
    expect(app.ListWorkItems).toHaveBeenCalledTimes(2);
  });

  it('reports any other failure as it is and leaves the list alone', async () => {
    app.ListWorkItems = vi.fn(async () => [stored]);
    app.GetWorkItem = vi.fn(async () => { throw new Error('database is locked'); });
    const utils = render(Backlog);
    await fireEvent.click(await utils.findByText('Listed title'));
    expect(await utils.findByRole('alert')).toHaveTextContent(/^Could not open the work item: Error: database is locked$/);
    expect(app.ListWorkItems).toHaveBeenCalledTimes(1);
  });

  it('does not claim a refresh that failed', async () => {
    app.ListWorkItems = vi.fn().mockResolvedValueOnce([stored]).mockRejectedValueOnce(new Error('disk I/O error'));
    app.GetWorkItem = vi.fn(async () => { throw 'agile: work item not found'; });
    const utils = render(Backlog);
    await fireEvent.click(await utils.findByText('Listed title'));
    expect(await utils.findByRole('alert')).toHaveTextContent(
      /^That work item no longer exists\. The list could not be refreshed: Error: disk I\/O error$/);
  });
});
