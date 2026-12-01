// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import ChartConflictDialog from './ChartConflictDialog.svelte';
import ChartConflictRoute from './ChartConflictRoute.svelte';
import SWOTEditor from './charts/SWOTEditor.svelte';
import CPMEditor from './charts/CPMEditor.svelte';
import ChartSaveProbe from './__test_harness__/ChartSaveProbe.svelte';
import { autosave } from '../autosave.svelte';
import { chartConflict, leaveChartConflict } from '../chart-conflict.svelte';
import { discardAndContinueNavigation, navigation, requestNavigation, session } from '../session.svelte';

const desktopApiMock = vi.hoisted(() => ({ current: {} as Record<string, ReturnType<typeof vi.fn>> }));
vi.mock('../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const REFUSED = 'this chart was changed in another window since you opened it, so your changes were not saved; reopen the chart to see the other changes';

type Stored = ChartRecord;

const QUADRANTS = [
  { key: 'S', title: 'Strengths', items: [], row: 0, col: 0, tone: 'positive' },
  { key: 'W', title: 'Weaknesses', items: [], row: 0, col: 1, tone: 'negative' },
  { key: 'O', title: 'Opportunities', items: [], row: 1, col: 0, tone: 'external_positive' },
  { key: 'T', title: 'Threats', items: [], row: 1, col: 1, tone: 'external_negative' },
];

// backend is one chart as App.SaveChart stores it. otherWindow saves a
// change to it the way a second window would.
function backend(kind: string, data: unknown, extra: Record<string, ReturnType<typeof vi.fn>> = {}) {
  let stored: Stored = {
    id: 'chart-1', project_id: 'p1', kind, title: 'Chart', data: JSON.stringify(data), config: '{}',
    template_id: '', created_at: '', updated_at: '', version: 1,
  };
  let hold: Promise<void> | null = null;
  const api = {
    GetChart: vi.fn(async () => ({ ...stored })),
    SaveChart: vi.fn(async (next: Stored) => {
      if (hold) await hold;
      if (next.version !== stored.version) throw new Error(REFUSED);
      stored = { ...next, version: stored.version + 1 };
      return { ...stored };
    }),
    LayoutChart: vi.fn(async () => ({ body: { quadrants: QUADRANTS, layout: { nodes: [], edges: [], width: 0, height: 0 }, doc: JSON.parse(stored.data) } })),
    ListScheduleBaselines: vi.fn(async () => []),
    CompareScheduleBaseline: vi.fn(async () => []),
    GetProject: vi.fn(async () => ({ id: 'p1' })),
    ListResources: vi.fn(async () => []),
    ...extra,
  };
  desktopApiMock.current = api;
  return {
    api,
    stored: () => stored,
    otherWindow(next: unknown) {
      stored = { ...stored, data: JSON.stringify(next), version: stored.version + 1 };
    },
    holdSaves() {
      let release!: () => void;
      hold = new Promise((r) => { release = r; });
      return () => { hold = null; release(); };
    },
  };
}

function mount(editor: typeof SWOTEditor | typeof CPMEditor) {
  const route = render(ChartConflictRoute, { props: { component: editor } });
  const dialog = render(ChartConflictDialog);
  return { route, dialog };
}

beforeEach(() => {
  session.view = 'swot';
  session.editingId = 'chart-1';
  leaveChartConflict();
});
afterEach(() => {
  cleanup();
  autosave.discardAll();
  navigation.pending = null;
});

const swot = (title: string) => ({ title, strengths: [], weaknesses: [], opportunities: [], threats: [] });

describe('chart conflict prompt in an editor', () => {
  it('opens when a save is refused and overwrites with the editor\'s content', async () => {
    const b = backend('swot', swot('Mine'));
    const { route, dialog } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    b.otherWindow(swot('From the other window'));
    const title = route.getByDisplayValue('Mine');
    title.focus();

    await fireEvent.click(route.getAllByText('+ Add')[0]);
    const prompt = await dialog.findByRole('alertdialog');
    expect(prompt).toHaveTextContent('This chart was changed elsewhere');
    // Neither action takes focus: both lose something.
    expect(document.activeElement).toBe(prompt);
    // The editor does not repeat the refusal under the prompt, once its
    // refresh has finished with it.
    await new Promise((r) => setTimeout(r, 20));
    expect(route.queryByText(/Layout failed|Save failed|changed in another window/)).toBeNull();

    await fireEvent.click(dialog.getByRole('button', { name: 'Overwrite' }));
    await waitFor(() => expect(dialog.queryByRole('alertdialog')).toBeNull());
    // Focus returns to the control the user was in.
    expect(document.activeElement).toBe(title);
    const saved = JSON.parse(b.stored().data);
    expect(saved.title).toBe('Mine');
    expect(saved.strengths).toEqual(['']);
  });

  it('reloads the stored chart and drops the edits here', async () => {
    const b = backend('swot', swot('Mine'));
    const { route, dialog } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    b.otherWindow(swot('From the other window'));
    await fireEvent.click(route.getAllByText('+ Add')[0]);
    await dialog.findByRole('alertdialog');
    const saves = b.api.SaveChart.mock.calls.length;

    await fireEvent.click(dialog.getByRole('button', { name: 'Reload' }));
    await waitFor(() => expect(route.getByDisplayValue('From the other window')).toBeInTheDocument());
    expect(dialog.queryByRole('alertdialog')).toBeNull();
    expect(autosave.hasDirty()).toBe(false);
    expect(b.api.SaveChart.mock.calls.length).toBe(saves);
    expect(JSON.parse(b.stored().data).title).toBe('From the other window');
  });

  // A save the old editor had queued runs after Reload replaced it; it must
  // not reach the backend or reopen the prompt over the reloaded editor.
  it('drops a save the reloaded editor had queued', async () => {
    const b = backend('swot', swot('Mine'));
    const { route, dialog } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    b.otherWindow(swot('From the other window'));
    const release = b.holdSaves();
    await fireEvent.click(route.getAllByText('+ Add')[0]); // in flight, held
    await fireEvent.click(route.getAllByText('+ Add')[1]); // queued behind it
    await waitFor(() => expect(b.api.SaveChart).toHaveBeenCalledTimes(1));
    release();
    await dialog.findByRole('alertdialog');

    const releaseAgain = b.holdSaves();
    await fireEvent.click(dialog.getByRole('button', { name: 'Reload' }));
    releaseAgain();
    await waitFor(() => expect(route.getByDisplayValue('From the other window')).toBeInTheDocument());
    await new Promise((r) => setTimeout(r, 20));
    expect(dialog.queryByRole('alertdialog')).toBeNull();
    expect(b.api.SaveChart).toHaveBeenCalledTimes(1);
  });

  // Leaving through the unsaved-changes prompt replaces the editor: the
  // conflict does not follow the user to the next view.
  it('gives way to the unsaved-changes prompt and is gone after leaving', async () => {
    const b = backend('swot', swot('Mine'));
    const { route, dialog } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    b.otherWindow(swot('From the other window'));
    await fireEvent.click(route.getAllByText('+ Add')[0]);
    await dialog.findByRole('alertdialog');

    requestNavigation('dashboard');
    expect(navigation.pending).not.toBeNull();
    await waitFor(() => expect(dialog.queryByRole('alertdialog')).toBeNull());

    await discardAndContinueNavigation();
    expect(session.view).toBe('dashboard');
    await waitFor(() => expect(chartConflict.chartId).toBeNull());
    expect(dialog.queryByRole('alertdialog')).toBeNull();
  });

  // Leaving with Discard destroys the editor while a write it queued is
  // still waiting; that write is dropped, so the discarded edit is not
  // stored after all.
  it('does not store a queued edit after the user discards and leaves', async () => {
    const b = backend('swot', swot('Mine'));
    const { route } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    const release = b.holdSaves();
    await fireEvent.click(route.getAllByText('+ Add')[0]); // in flight, held
    await fireEvent.click(route.getAllByText('+ Add')[1]); // queued behind it
    await waitFor(() => expect(b.api.SaveChart).toHaveBeenCalledTimes(1));

    requestNavigation('dashboard');
    await discardAndContinueNavigation();
    route.unmount(); // App unmounts the route for the next view
    release();
    await new Promise((r) => setTimeout(r, 20));
    expect(b.api.SaveChart).toHaveBeenCalledTimes(1);
    expect(JSON.parse(b.stored().data).weaknesses).toEqual([]);
  });

  // App swaps the view component when the user opens another view. The
  // swap drops the old editor's queued write, and the new editor's saves
  // still go out: it was created after the swap changed the epoch.
  it('drops the old editor\'s queued write when the view changes, not the new editor\'s', async () => {
    const b = backend('swot', swot('Mine'));
    const { route } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    const release = b.holdSaves();
    await fireEvent.click(route.getAllByText('+ Add')[0]); // in flight, held
    await fireEvent.click(route.getAllByText('+ Add')[1]); // queued behind it
    await waitFor(() => expect(b.api.SaveChart).toHaveBeenCalledTimes(1));

    autosave.discardAll();
    // rerender takes the route's own props under `props`.
    await route.rerender({ props: { component: ChartSaveProbe, props: { read: () => ({ ...b.stored() }), label: 'Probe save' } } });
    release();
    await new Promise((r) => setTimeout(r, 20));
    expect(b.api.SaveChart).toHaveBeenCalledTimes(1);

    await fireEvent.click(route.getByRole('button', { name: 'Probe save' }));
    await waitFor(() => expect(route.getByText('saved')).toBeInTheDocument());
    expect(JSON.parse(b.stored().data)).toEqual({ probe: true });
  });

  // A chart deleted elsewhere with no save involved is not the prompt's to
  // explain: the editor still reports the failed layout.
  it('leaves a layout failure on a deleted chart to the editor', async () => {
    const b = backend('swot', swot('Mine'));
    const { route, dialog } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    b.api.LayoutChart.mockRejectedValue(new Error('db: chart not found'));

    await fireEvent.blur(route.getByDisplayValue('Mine')); // refresh, nothing to save
    expect(await route.findByText(/Layout failed: .*chart not found/)).toBeInTheDocument();
    expect(dialog.queryByRole('alertdialog')).toBeNull();
    expect(b.api.SaveChart).not.toHaveBeenCalled();
  });

  // A save of a chart deleted elsewhere opens the prompt's deleted form,
  // whose only action leaves without asking about the edits again.
  it('offers only to leave when the chart was deleted', async () => {
    const b = backend('swot', swot('Mine'));
    const { route, dialog } = mount(SWOTEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    b.api.SaveChart.mockRejectedValue(new Error('db: chart not found'));

    await fireEvent.click(route.getAllByText('+ Add')[0]);
    const prompt = await dialog.findByRole('alertdialog');
    expect(prompt).toHaveTextContent('deleted elsewhere');
    expect(dialog.queryByRole('button', { name: 'Reload' })).toBeNull();
    expect(dialog.queryByRole('button', { name: 'Overwrite' })).toBeNull();
    const saves = b.api.SaveChart.mock.calls.length;

    await fireEvent.click(dialog.getByRole('button', { name: 'Back to dashboard' }));
    expect(navigation.pending).toBeNull();
    expect(session.view).toBe('dashboard');
    expect(b.api.SaveChart).toHaveBeenCalledTimes(saves);
  });

  // The layered shell (CPM, PERT, network) saves through auto-save before
  // each layout; its refusal opens the same prompt, and Overwrite stores
  // the editor's document.
  it('works the same in the layered editors', async () => {
    session.view = 'cpm';
    const b = backend('cpm', { nodes: [], edges: [] });
    const { route, dialog } = mount(CPMEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    b.otherWindow({ nodes: [{ id: 'theirs', label: 'Theirs', duration: 1 }], edges: [] });

    await fireEvent.click(route.getByRole('button', { name: '+ Node' }));
    await dialog.findByRole('alertdialog');
    await new Promise((r) => setTimeout(r, 20));
    expect(route.queryByText(/changed in another window/)).toBeNull();

    await fireEvent.click(dialog.getByRole('button', { name: 'Overwrite' }));
    await waitFor(() => expect(dialog.queryByRole('alertdialog')).toBeNull());
    const nodes = JSON.parse(b.stored().data).nodes as { id: string }[];
    expect(nodes).toHaveLength(1);
    expect(nodes[0].id).not.toBe('theirs');
  });
});
