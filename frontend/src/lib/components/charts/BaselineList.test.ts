// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import BaselineList from './BaselineList.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const newer = { id: 'b2', project_id: 'p', chart_id: 'c1', name: 'Replan', data: '{}', created_at: '2026-09-02T10:00:00Z' };
const older = { id: 'b1', project_id: 'p', chart_id: 'c1', name: '', data: '{}', created_at: '2026-08-01T10:00:00Z' };

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  app = {
    ListScheduleBaselineSummaries: vi.fn(async () => [newer, older]),
    DeleteScheduleBaseline: vi.fn(async () => undefined),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

async function openList(onchange = vi.fn()) {
  const utils = render(BaselineList, { props: { chartId: 'c1', onchange } });
  await fireEvent.click(utils.getByRole('button', { name: 'Baselines' }));
  await utils.findByRole('button', { name: /Delete baseline Replan/ });
  return { utils, onchange };
}

describe('BaselineList', () => {
  it('lists the chart baselines newest first and marks the compared one', async () => {
    const { utils } = await openList();
    expect(app.ListScheduleBaselineSummaries).toHaveBeenCalledWith('c1');
    const items = utils.getAllByRole('listitem');
    expect(items[0]).toHaveTextContent(/Replan.*\(compared\)/);
    expect(items[1]).not.toHaveTextContent('(compared)');
  });

  it('reloads the list each time it opens', async () => {
    const { utils } = await openList();
    await fireEvent.click(utils.getByRole('button', { name: 'Baselines' }));
    await fireEvent.click(utils.getByRole('button', { name: 'Baselines' }));
    await waitFor(() => expect(app.ListScheduleBaselineSummaries).toHaveBeenCalledTimes(2));
  });

  // A baseline set while the list was open was missing from it, and an older one
  // was still marked as compared (REL-115).
  it('reloads an open list when the number of baselines changes', async () => {
    app.ListScheduleBaselineSummaries.mockResolvedValueOnce([older]);
    const utils = render(BaselineList, { props: { chartId: 'c1', count: 1 } });
    await fireEvent.click(utils.getByRole('button', { name: 'Baselines' }));
    await utils.findByText('(compared)');
    await utils.rerender({ count: 2 });
    await waitFor(() => expect(utils.getAllByRole('listitem')[0]).toHaveTextContent(/Replan.*\(compared\)/));
  });

  it('does not say that there are no baselines when they could not be read', async () => {
    app.ListScheduleBaselineSummaries.mockRejectedValue(new Error('locked'));
    const utils = render(BaselineList, { props: { chartId: 'c1', count: 1 } });
    await fireEvent.click(utils.getByRole('button', { name: 'Baselines' }));
    expect(await utils.findByRole('alert')).toHaveTextContent('locked');
    expect(utils.queryByText(/No baselines yet/)).toBeNull();
  });

  it('deletes only after confirmation, then reloads and tells the editor', async () => {
    const { utils, onchange } = await openList();
    await fireEvent.click(utils.getByRole('button', { name: /Delete baseline Replan/ }));
    expect(app.DeleteScheduleBaseline).not.toHaveBeenCalled();
    app.ListScheduleBaselineSummaries.mockResolvedValueOnce([older]);
    await fireEvent.click(utils.getByRole('button', { name: 'Delete baseline' }));
    await waitFor(() => expect(onchange).toHaveBeenCalledOnce());
    expect(app.DeleteScheduleBaseline).toHaveBeenCalledWith('b2');
    expect(utils.queryByRole('button', { name: /Delete baseline Replan/ })).not.toBeInTheDocument();
  });

  it('keeps the baseline when the user cancels', async () => {
    const { utils, onchange } = await openList();
    await fireEvent.click(utils.getByRole('button', { name: /Delete baseline Replan/ }));
    await fireEvent.click(utils.getByRole('button', { name: 'Keep baseline' }));
    expect(app.DeleteScheduleBaseline).not.toHaveBeenCalled();
    expect(onchange).not.toHaveBeenCalled();
  });

  it('shows why a baseline a scenario depends on was not deleted', async () => {
    app.DeleteScheduleBaseline.mockRejectedValueOnce(
      'The scenario "Late vendor" is based on this baseline. Change its source baseline in Project Settings › Scenarios before deleting it.',
    );
    const { utils, onchange } = await openList();
    await fireEvent.click(utils.getByRole('button', { name: /Delete baseline Replan/ }));
    await fireEvent.click(utils.getByRole('button', { name: 'Delete baseline' }));
    expect(await utils.findByRole('alert')).toHaveTextContent('The scenario "Late vendor" is based on this baseline.');
    expect(onchange).not.toHaveBeenCalled();
  });
});
