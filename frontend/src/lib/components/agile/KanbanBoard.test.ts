// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor, within } from '@testing-library/svelte';

import KanbanBoard from './KanbanBoard.svelte';
import { autosave } from '../../autosave.svelte';
import { cancelNavigation, discardAndContinueNavigation, goto, navigation, session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

const board = { id: 'b1', project_id: 'p1', name: 'Default', is_default: true, created_at: '', updated_at: '' };
const columns = [
  { id: 'col-1', board_id: 'b1', name: 'To Do', order_idx: 0, wip_limit: 0 },
  { id: 'col-2', board_id: 'b1', name: 'Done', order_idx: 1, wip_limit: 0 },
];
const items: AgileWorkItem[] = [
  {
    id: 'wi-1',
    project_id: 'p1',
    type: 'story',
    title: 'First card',
    description: '',
    state: 'col-1',
    points: 0,
    assignee: '',
    sprint_id: '',
    priority: 'medium',
    order_idx: 0,
    created_at: '',
    updated_at: '',
  },
  {
    id: 'wi-2',
    project_id: 'p1',
    type: 'story',
    title: 'Second card',
    description: '',
    state: 'col-1',
    points: 0,
    assignee: '',
    sprint_id: '',
    priority: 'medium',
    order_idx: 1,
    created_at: '',
    updated_at: '',
  },
];

beforeEach(() => {
  session.project = { id: 'p1' } as unknown as typeof session.project;
  app = {
    EnsureDefaultBoard: vi.fn(async () => ({ board, columns })),
    ListWorkItems: vi.fn(async () => items),
    ListSprints: vi.fn(async () => []),
    WIPCounts: vi.fn(async () => ({})),
    SaveWorkItem: vi.fn(async (wi: AgileWorkItem) => wi),
    DeleteWorkItem: vi.fn(async () => undefined),
    GetWorkItem: vi.fn(async (id: string) => items.find((i) => i.id === id)),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  vi.restoreAllMocks();
  session.project = null;
});

describe('KanbanBoard modal backdrop', () => {
  // jsdom does not implement paint-order hit-testing, so `fireEvent.click`
  // on an obscured element still dispatches directly to it — it cannot
  // prove a real click is blocked. That claim (a real click on a card
  // behind the open editor's backdrop does not reach the card, so
  // switching cards mid-edit cannot silently discard a draft) was instead
  // verified manually in a real browser: a `position:fixed; inset:0;
  // z-index:40` backdrop identical to this component's over a plain
  // unstyled button beneath it, clicked at the button's coordinates via
  // the OS input path, left the button's own click listener unfired. This
  // test guards the CSS contract that verification depends on: the
  // backdrop must keep covering the full viewport above the board.
  it('opens the editor behind a full-viewport backdrop over the board', async () => {
    const utils = render(KanbanBoard);
    await waitFor(() => expect(app.ListWorkItems).toHaveBeenCalled());

    const cardButtons = () =>
      Array.from(utils.container.querySelectorAll('button')).filter((b) =>
        b.textContent?.includes('First card'),
      );
    await waitFor(() => expect(cardButtons().length).toBe(1));
    await fireEvent.click(cardButtons()[0]);

    const backdrop = await waitFor(() => {
      const el = document.querySelector('[data-role="backdrop"]');
      expect(el).not.toBeNull();
      return el as HTMLElement;
    });
    expect(backdrop.className).toMatch(/\bfixed\b/);
    expect(backdrop.className).toMatch(/\binset-0\b/);
    expect(backdrop.className).toMatch(/\bz-40\b/);
  });
});

// Added 2026-08-19 alongside migrating the header "&larr; Dashboard" nav
// link (previously a raw <button>) to the new `nav` Button variant — see
// Button.svelte's `nav` branch comment.
describe('KanbanBoard migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const utils = render(KanbanBoard);
    await waitFor(() => expect(app.ListWorkItems).toHaveBeenCalled());

    const btn = Array.from(utils.container.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === '← Dashboard',
    ) as HTMLButtonElement;
    expect(btn).toBeDefined();
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('KanbanBoard columns', () => {
  it('shows renamed columns on the board after the column manager saves', async () => {
    app.SaveColumn = vi.fn(async (c: unknown) => c); // the stored column, as the real call returns
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    await fireEvent.click(utils.getByRole('button', { name: 'Columns' }));
    await fireEvent.input(utils.getByLabelText('Column 1 name'), { target: { value: 'Ready' } });
    app.EnsureDefaultBoard.mockResolvedValueOnce({ board, columns: [{ ...columns[0], name: 'Ready' }, columns[1]] });
    await fireEvent.click(utils.getByRole('button', { name: 'Save columns' }));
    await waitFor(() => expect(utils.getByRole('region', { name: 'Ready work items' })).toBeInTheDocument());
  });
});

describe('KanbanBoard closing the column manager', () => {
  afterEach(() => { cancelNavigation(); autosave.discardAll(); });

  it.each(['Columns', 'Close'])('asks about unsaved column edits when %s closes it', async (button) => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    await fireEvent.click(utils.getByRole('button', { name: 'Columns' }));
    await fireEvent.input(utils.getByLabelText('Column 1 name'), { target: { value: 'Ready' } });

    await fireEvent.click(utils.getByRole('button', { name: button }));
    expect(navigation.pending).not.toBeNull();
    cancelNavigation();
    expect(utils.getByLabelText('Column 1 name')).toHaveValue('Ready');

    await fireEvent.click(utils.getByRole('button', { name: button }));
    await discardAndContinueNavigation();
    await waitFor(() => expect(utils.queryByLabelText('Column 1 name')).toBeNull());
  });

  it('still asks about column edits after a card is discarded', async () => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    await fireEvent.click(utils.getByRole('button', { name: 'Columns' }));
    await fireEvent.input(utils.getByLabelText('Column 1 name'), { target: { value: 'Ready' } });
    await fireEvent.click(utils.getByText('First card'));
    await fireEvent.input(await utils.findByDisplayValue('First card'), { target: { value: 'Changed' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Cancel' }));
    await discardAndContinueNavigation();
    await waitFor(() => expect(utils.queryByRole('dialog')).toBeNull());
    expect(utils.getByLabelText('Column 1 name')).toHaveValue('Ready');

    goto('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');
  });

  it('closes at once when nothing was edited', async () => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    await fireEvent.click(utils.getByRole('button', { name: 'Columns' }));
    await fireEvent.click(utils.getByRole('button', { name: 'Close' }));
    await waitFor(() => expect(utils.queryByLabelText('Column 1 name')).toBeNull());
    expect(navigation.pending).toBeNull();
  });
});

describe('KanbanBoard opening a card', () => {
  it('opens the stored copy, not the one the board loaded', async () => {
    app.GetWorkItem.mockResolvedValueOnce({ ...items[0], title: 'Renamed elsewhere' });
    const utils = render(KanbanBoard);
    await fireEvent.click(await utils.findByText('First card'));
    expect(app.GetWorkItem).toHaveBeenCalledWith('wi-1');
    await waitFor(() => expect(utils.getByDisplayValue('Renamed elsewhere')).toBeInTheDocument());
  });

  it('says so and refreshes when the card was deleted elsewhere', async () => {
    app.GetWorkItem.mockRejectedValueOnce('agile: work item not found');
    const utils = render(KanbanBoard);
    await fireEvent.click(await utils.findByText('First card'));
    expect(await utils.findByRole('alert')).toHaveTextContent('That work item no longer exists. The list has been refreshed.');
    expect(app.ListWorkItems).toHaveBeenCalledTimes(2);
    expect(utils.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('reports any other failure as it is and leaves the board alone', async () => {
    app.GetWorkItem.mockRejectedValueOnce(new Error('database is locked'));
    const utils = render(KanbanBoard);
    await fireEvent.click(await utils.findByText('First card'));
    expect(await utils.findByRole('alert')).toHaveTextContent(/^Could not open the work item: Error: database is locked$/);
    expect(app.ListWorkItems).toHaveBeenCalledTimes(1);
  });

  it('does not claim a refresh that failed', async () => {
    app.GetWorkItem.mockRejectedValueOnce('agile: work item not found');
    app.ListWorkItems.mockResolvedValueOnce(items).mockRejectedValueOnce(new Error('disk I/O error'));
    const utils = render(KanbanBoard);
    await fireEvent.click(await utils.findByText('First card'));
    expect(await utils.findByRole('alert')).toHaveTextContent(
      /^That work item no longer exists\. The list could not be refreshed: Error: disk I\/O error$/);
  });

  it('ignores a second click while the card loads', async () => {
    let finish!: (v: AgileWorkItem) => void;
    app.GetWorkItem.mockReturnValueOnce(new Promise((r) => (finish = r)));
    const utils = render(KanbanBoard);
    const card = await utils.findByText('First card');
    await fireEvent.click(card);
    await fireEvent.click(card);
    expect(app.GetWorkItem).toHaveBeenCalledOnce();
    finish(items[0]);
  });
});

// The change is stored by the time the board is fetched again, so a failed
// fetch must be shown as an out-of-date board, not lost and not as a failed change.
describe('KanbanBoard refresh after a change', () => {
  const stale = /^The board may be out of date: Error: database is locked$/;
  async function drag(utils: ReturnType<typeof render>, title: string, column: string) {
    await fireEvent.dragStart(utils.getByText(title).closest('button')!);
    await fireEvent.drop(utils.getByRole('region', { name: `${column} work items` }));
  }
  const inColumn = (utils: ReturnType<typeof render>, column: string) =>
    utils.getByRole('region', { name: `${column} work items` }).textContent;

  beforeEach(() => {
    app.MoveWorkItem = vi.fn(async () => undefined);
    app.ListWorkItems.mockImplementation(async () => items.map((i) => ({ ...i })));
  });

  it('removes an earlier move failure when a later move is stored', async () => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    app.MoveWorkItem.mockRejectedValueOnce(new Error('database is locked'));
    await drag(utils, 'First card', 'Done');
    expect(await utils.findByRole('alert')).toHaveTextContent('Move failed: Error: database is locked');
    app.ListWorkItems.mockResolvedValueOnce([{ ...items[0], state: 'col-2' }, items[1]]);
    await drag(utils, 'First card', 'Done');
    await waitFor(() => expect(inColumn(utils, 'Done')).toContain('First card'));
    expect(utils.queryByRole('alert')).toBeNull();
  });

  it('shows a failed refresh after a move, keeps the card where it went, and clears the message once a refresh works', async () => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    app.ListWorkItems.mockRejectedValueOnce(new Error('database is locked'));
    await drag(utils, 'First card', 'Done');
    expect(await utils.findByRole('alert')).toHaveTextContent(stale);
    expect(inColumn(utils, 'Done')).toContain('First card');

    await drag(utils, 'Second card', 'Done');
    await waitFor(() => expect(utils.queryByRole('alert')).toBeNull());
  });

  it.each([
    { change: 'an item is saved', act: async (utils: ReturnType<typeof render>) => {
      await fireEvent.click(utils.getByText('First card'));
      await fireEvent.input(await utils.findByDisplayValue('First card'), { target: { value: 'Renamed' } });
      await fireEvent.click(utils.getByRole('button', { name: 'Save' }));
    } },
    { change: 'an item is deleted', act: async (utils: ReturnType<typeof render>) => {
      await fireEvent.click(utils.getByText('First card'));
      await fireEvent.click(await utils.findByRole('button', { name: 'Delete' }));
      const confirm = await utils.findByRole('alertdialog');
      await fireEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
    } },
    { change: 'the columns change', act: async (utils: ReturnType<typeof render>) => {
      app.SaveColumn = vi.fn(async (c: unknown) => c); // the stored column, as the real call returns
      await fireEvent.click(utils.getByRole('button', { name: 'Columns' }));
      await fireEvent.input(utils.getByLabelText('Column 1 name'), { target: { value: 'Ready' } });
      await fireEvent.click(utils.getByRole('button', { name: 'Save columns' }));
    } },
  ])('shows a failed refresh after $change', async ({ act }) => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    app.ListWorkItems.mockRejectedValueOnce(new Error('database is locked'));
    await act(utils);
    expect(await utils.findByRole('alert')).toHaveTextContent(stale);
  });

  it('keeps the newest refresh when an older one answers or fails late', async () => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    const replies: { resolve: (v: AgileWorkItem[]) => void; reject: (e: Error) => void }[] = [];
    app.ListWorkItems.mockImplementation(() => new Promise((resolve, reject) => { replies.push({ resolve, reject }); }));
    await drag(utils, 'First card', 'Done');
    await waitFor(() => expect(replies.length).toBe(1));
    await drag(utils, 'Second card', 'Done');
    await waitFor(() => expect(replies.length).toBe(2));
    await drag(utils, 'First card', 'To Do');
    await waitFor(() => expect(replies.length).toBe(3));

    replies[2].resolve([{ ...items[0] }, { ...items[1], state: 'col-2', title: 'Second, newest' }]);
    await utils.findByText('Second, newest');
    replies[0].resolve(items);
    replies[1].reject(new Error('late failure'));
    await new Promise((resolve) => setTimeout(resolve));
    expect(inColumn(utils, 'Done')).toContain('Second, newest');
    expect(utils.queryByRole('alert')).toBeNull();
  });

  it('moves a card that a refresh replaced while its move was being stored', async () => {
    const utils = render(KanbanBoard);
    await utils.findByText('First card');
    const lists: ((v: AgileWorkItem[]) => void)[] = [];
    app.ListWorkItems.mockImplementation(() => new Promise((resolve) => { lists.push(resolve); }));
    await drag(utils, 'First card', 'Done');
    await waitFor(() => expect(lists.length).toBe(1));
    let stored!: () => void;
    app.MoveWorkItem.mockReturnValueOnce(new Promise<undefined>((resolve) => { stored = () => resolve(undefined); }));
    await drag(utils, 'Second card', 'Done');
    lists[0]([{ ...items[0], state: 'col-2' }, { ...items[1] }]);
    await new Promise((resolve) => setTimeout(resolve));
    stored();
    await waitFor(() => expect(inColumn(utils, 'Done')).toContain('Second card'));
  });
});
