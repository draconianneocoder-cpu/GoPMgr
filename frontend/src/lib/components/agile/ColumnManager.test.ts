// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import ColumnManager from './ColumnManager.svelte';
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

const col = (id: string, name: string, order_idx: number, wip_limit = 0): AgileColumn => ({
  id,
  board_id: 'board-1',
  name,
  order_idx,
  wip_limit,
});
const initial = [col('todo', 'To Do', 0), col('doing', 'In Progress', 1, 3), col('blocked', 'Blocked', 2), col('done', 'Done', 3)];

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  app = {
    SaveColumn: vi.fn(async (c: AgileColumn) => ({ ...c, id: c.id || 'col-new', name: c.name.trim() })),
    DeleteColumn: vi.fn(async () => undefined),
    EnsureDefaultBoard: vi.fn(async () => ({ board: { id: 'board-1' }, columns: initial })),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function setup(itemCounts: Record<string, number> = {}) {
  const onchange = vi.fn();
  const utils = render(ColumnManager, {
    props: { boardId: 'board-1', columns: initial, itemCounts, onchange, onclose: vi.fn() },
  });
  return { utils, onchange };
}

describe('ColumnManager', () => {
  it('saves every column with its new position after a move, then reloads', async () => {
    const { utils, onchange } = setup();
    await fireEvent.click(utils.getByRole('button', { name: 'Move column 3 left' }));
    await fireEvent.input(utils.getByLabelText('Column 2 WIP limit'), { target: { value: '5' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Save columns' }));
    await waitFor(() => expect(onchange).toHaveBeenCalledOnce());
    expect(app.SaveColumn.mock.calls.map(([c]) => [c.id, c.order_idx, c.wip_limit])).toEqual([
      ['todo', 0, 0],
      ['blocked', 1, 5],
      ['doing', 2, 3],
      ['done', 3, 0],
    ]);
    expect(app.SaveColumn.mock.calls.every(([c]) => c.board_id === 'board-1')).toBe(true);
  });

  it('adds a column with no ID so the backend assigns one', async () => {
    const { utils } = setup();
    await fireEvent.click(utils.getByRole('button', { name: '+ Column' }));
    await fireEvent.input(utils.getByLabelText('Column 5 name'), { target: { value: '  QA  ' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Save columns' }));
    await waitFor(() => expect(app.SaveColumn).toHaveBeenCalledTimes(5));
    expect(app.SaveColumn.mock.calls[4][0]).toMatchObject({ id: '', name: 'QA', order_idx: 4 });
  });

  it('refuses a blank name before saving anything', async () => {
    const { utils } = setup();
    await fireEvent.input(utils.getByLabelText('Column 1 name'), { target: { value: '   ' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Save columns' }));
    expect(await utils.findByRole('alert')).toHaveTextContent('Give every column a name.');
    expect(app.SaveColumn).not.toHaveBeenCalled();
  });

  it('offers no delete for built-in columns and blocks deleting a column with work items', () => {
    const { utils } = setup({ blocked: 2 });
    expect(utils.queryByRole('button', { name: 'Delete column To Do' })).not.toBeInTheDocument();
    expect(utils.queryByRole('button', { name: 'Delete column Done' })).not.toBeInTheDocument();
    const del = utils.getByRole('button', { name: 'Delete column Blocked' });
    expect(del).toBeDisabled();
    expect(del).toHaveAttribute('title', 'Move its 2 work items out first.');
  });

  it('deletes an empty added column only after confirmation, then reloads', async () => {
    const { utils, onchange } = setup();
    await fireEvent.click(utils.getByRole('button', { name: 'Delete column Blocked' }));
    expect(app.DeleteColumn).not.toHaveBeenCalled();
    await fireEvent.click(utils.getByRole('button', { name: 'Delete column' }));
    await waitFor(() => expect(onchange).toHaveBeenCalledOnce());
    expect(app.DeleteColumn).toHaveBeenCalledWith('blocked');
  });

  it('holds deletes while there are unsaved changes', async () => {
    const { utils } = setup();
    await fireEvent.input(utils.getByLabelText('Column 1 name'), { target: { value: 'Ready' } });
    expect(utils.getByRole('button', { name: 'Delete column Blocked' })).toBeDisabled();
  });

  it('shows the backend refusal when a card arrived in the column meanwhile', async () => {
    app.DeleteColumn.mockRejectedValueOnce('Move the 1 work item out of this column before deleting it.');
    const { utils, onchange } = setup();
    await fireEvent.click(utils.getByRole('button', { name: 'Delete column Blocked' }));
    await fireEvent.click(utils.getByRole('button', { name: 'Delete column' }));
    expect(await utils.findByRole('alert')).toHaveTextContent('Move the 1 work item out of this column before deleting it.');
    expect(onchange).not.toHaveBeenCalled();
  });
});


// Owner decision 2026-11-24 ("All five forms"): unsaved column edits ask
// before they are discarded by leaving the view.
describe('ColumnManager unsaved edits', () => {
  afterEach(() => {
    autosave.discardAll();
    cancelNavigation();
    navigation.saving = false;
    navigation.error = '';
  });

  it('asks before leaving with a renamed column, then saves it', async () => {
    const { utils } = setup();
    const [first] = utils.getAllByPlaceholderText('Column name') as HTMLInputElement[];
    await fireEvent.input(first, { target: { value: 'Backlog' } });
    requestNavigation('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');

    await saveAndContinueNavigation();
    expect(app.SaveColumn).toHaveBeenCalledWith(expect.objectContaining({ id: 'todo', name: 'Backlog', order_idx: 0 }), initial[0]);
    expect(navigation.pending).toBeNull();
    expect(navSession.view).toBe('dashboard');
  });
});

describe('ColumnManager while its columns are being saved', () => {
  // The save reloads the columns, so an edit made meanwhile would be lost.
  // jsdom does not enforce `inert`, so this checks the property.
  it('is locked until the save ends', async () => {
    let finish!: () => void;
    app.SaveColumn.mockImplementationOnce((c: AgileColumn) => new Promise((resolve) => { finish = () => resolve(c); }));
    const { utils } = setup();
    const panel = utils.getByRole('region', { name: 'Columns' });
    await fireEvent.input(utils.getAllByPlaceholderText('Column name')[0], { target: { value: 'Backlog' } });
    expect(panel.inert).toBeFalsy();
    await fireEvent.click(utils.getByRole('button', { name: /save columns/i }));
    expect(panel.inert).toBe(true);
    requestNavigation('portfolio');
    await saveAndContinueNavigation();
    expect(navigation.error).toMatch(/still being saved/i);
    cancelNavigation();
    expect(app.SaveColumn).toHaveBeenCalledOnce();
    finish();
    await waitFor(() => expect(panel.inert).toBe(false));
  });

  // A chart's Overwrite saves every registered draft, so one left behind
  // would write these columns over later changes to the board.
  it('leaves no draft behind when the panel is closed', async () => {
    let finish!: () => void;
    app.SaveColumn.mockImplementationOnce((c: AgileColumn) => new Promise((resolve) => { finish = () => resolve(c); }));
    const { utils } = setup();
    await fireEvent.input(utils.getAllByPlaceholderText('Column name')[0], { target: { value: 'Backlog' } });
    await fireEvent.click(utils.getByRole('button', { name: /save columns/i }));
    utils.unmount();
    finish();
    await waitFor(() => expect(app.EnsureDefaultBoard).toHaveBeenCalled());
    await new Promise((resolve) => setTimeout(resolve));
    app.SaveColumn.mockClear();
    await autosave.saveAllNow();
    expect(app.SaveColumn).not.toHaveBeenCalled();
  });
});

// A save that fails part-way keeps the user's columns, with the IDs of any
// created before the failure, so a retry updates them instead of creating
// them again (backlog known limit, fixed 2026-11-24).
describe('ColumnManager save that fails part-way', () => {
  afterEach(() => {
    autosave.discardAll();
  });

  it('keeps the draft and retries without duplicating a column it already created', async () => {
    app.SaveColumn.mockImplementation(async (c: AgileColumn) => {
      if (c.name === 'Done') throw new Error('disk full');
      return { ...c, id: c.id || 'col-new' };
    });
    const { utils } = setup();
    await fireEvent.click(utils.getByRole('button', { name: '+ Column' }));
    const names = () => (utils.getAllByPlaceholderText('Column name') as HTMLInputElement[]).map((i) => i.value);
    const inputs = utils.getAllByPlaceholderText('Column name') as HTMLInputElement[];
    await fireEvent.input(inputs[4], { target: { value: 'QA' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Move column 5 left' }));
    expect(names()).toEqual(['To Do', 'In Progress', 'Blocked', 'QA', 'Done']);

    await fireEvent.click(utils.getByRole('button', { name: /save columns/i }));
    await utils.findByText(/disk full/);
    expect(names()).toEqual(['To Do', 'In Progress', 'Blocked', 'QA', 'Done']);
    expect(autosave.hasDirty()).toBe(true);
    expect(app.SaveColumn).toHaveBeenCalledWith(expect.objectContaining({ id: '', name: 'QA', order_idx: 3 }), null);

    app.SaveColumn.mockClear();
    app.SaveColumn.mockImplementation(async (c: AgileColumn) => ({ ...c, id: c.id || 'col-duplicate' }));
    await fireEvent.click(utils.getByRole('button', { name: /save columns/i }));
    await waitFor(() => expect(app.SaveColumn).toHaveBeenCalledTimes(5));
    expect(app.SaveColumn).toHaveBeenCalledWith(expect.objectContaining({ id: 'col-new', name: 'QA', order_idx: 3 }), col('col-new', 'QA', 3));
    expect(app.SaveColumn).not.toHaveBeenCalledWith(expect.objectContaining({ id: '' }), null);
  });
});

// The columns are one draft: one deleted in another window is still in it.
describe('ColumnManager with a column that another window deleted', () => {
  afterEach(() => {
    autosave.discardAll();
  });

  it('adds it again on Overwrite only', async () => {
    const gone = 'this board column was deleted in another window since you opened it, so your changes were not saved';
    app.SaveColumn.mockImplementation(async (c: AgileColumn) => {
      if (c.id === 'blocked') throw new Error(gone);
      return { ...c, id: c.id || 'col-new' };
    });
    app.EnsureDefaultBoard.mockResolvedValue({ board: { id: 'board-1' }, columns: initial.filter((c) => c.id !== 'blocked') });
    const { utils } = setup();
    await fireEvent.input(utils.getByLabelText('Column 1 name'), { target: { value: 'Ready' } });
    await fireEvent.click(utils.getByRole('button', { name: /save columns/i }));
    const overwrite = await utils.findByRole('button', { name: 'Overwrite' });
    expect(app.SaveColumn.mock.calls.filter(([c]) => c.id === '')).toEqual([]);

    await fireEvent.click(overwrite);
    await waitFor(() => expect(app.SaveColumn).toHaveBeenCalledWith(expect.objectContaining({ id: '', name: 'Blocked', order_idx: 2 }), null));
  });
});
