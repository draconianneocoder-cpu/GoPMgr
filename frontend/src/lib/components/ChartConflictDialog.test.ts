// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import ChartConflictDialog from './ChartConflictDialog.svelte';
import ChartConflictRoute from './ChartConflictRoute.svelte';
import SWOTEditor from './charts/SWOTEditor.svelte';
import CPMEditor from './charts/CPMEditor.svelte';
import GanttEditor from './charts/GanttEditor.svelte';
import ChartSaveProbe from './__test_harness__/ChartSaveProbe.svelte';
import { autosave } from '../autosave.svelte';
import { chartConflict, leaveChartConflict } from '../chart-conflict.svelte';
import { getToasts } from '../toast.svelte';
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
    CountScheduleBaselines: vi.fn(async () => 0),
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

function mount(editor: typeof SWOTEditor | typeof CPMEditor | typeof GanttEditor) {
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
  it('leaves a chart clean when the initial layout normalizes stored fields', async () => {
    session.view = 'cpm';
    const stored = { nodes: [{ duration: 2, label: 'Pour', id: 'a' }], edges: [] };
    const LayoutChart = vi.fn(async () => ({
      body: {
        doc: { nodes: [{ id: 'a', label: 'Pour', duration: 2, es: 0, ef: 2 }], edges: [] },
        layout: { nodes: [], edges: [], width: 0, height: 0 },
      },
    }));
    const b = backend('cpm', stored, { LayoutChart });
    mount(CPMEditor);
    await waitFor(() => expect(b.api.CountScheduleBaselines).toHaveBeenCalled());

    expect(autosave.hasDirty()).toBe(false);
    expect(await autosave.saveAll()).toBe(true);
    expect(b.api.SaveChart).not.toHaveBeenCalled();
    expect(JSON.parse(b.stored().data)).toEqual(stored);
  });

  it('does not restore the autosave entry if initial layout returns after unmount', async () => {
    session.view = 'cpm';
    const response = { body: { layout: { nodes: [], edges: [], width: 0, height: 0 } } };
    let finishLayout!: (value: typeof response) => void;
    const pending = new Promise<typeof response>((resolve) => { finishLayout = resolve; });
    const LayoutChart = vi.fn(() => pending);
    const b = backend('cpm', { nodes: [], edges: [] }, { LayoutChart });
    const { route } = mount(CPMEditor);
    await waitFor(() => expect(LayoutChart).toHaveBeenCalled());
    route.unmount();
    finishLayout(response);
    await pending;
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(b.api.CountScheduleBaselines).not.toHaveBeenCalled();
    expect(await autosave.saveAllNow()).toBe(true);
    expect(b.api.SaveChart).not.toHaveBeenCalled();
  });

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

// REL-07: levelling rewrites the chart on the server, and the editor then
// loads the result. An edit made while levelling ran was discarded by that
// load and, when its save landed after levelling, refused with the
// "another window" prompt.
describe('an edit made while levelling runs', () => {
  // levellingBackend levels the way App.LevelChartResources does: it reads
  // the stored chart when called and stores the levelled one when it
  // finishes, unless a save came in between.
  function levellingBackend() {
    let finish!: () => void;
    let fail!: (err: Error) => void;
    const level = vi.fn();
    const b = backend('cpm', { nodes: [], edges: [] }, { LevelChartResources: level, StopWaitingWork: vi.fn(async () => {}) });
    level.mockImplementation(() => {
      const read = b.stored();
      return new Promise((resolve, reject) => {
        fail = reject;
        finish = () => {
          if (b.stored().version !== read.version) return reject(new Error('this chart was saved while it was being updated, so nothing was changed; try again'));
          const doc = JSON.parse(read.data) as { nodes: Record<string, unknown>[]; edges: unknown[] };
          doc.nodes = doc.nodes.map((n) => ({ ...n, level_start: '2026-01-05' }));
          b.otherWindow(doc);
          resolve({ pinned: doc.nodes.length });
        };
      });
    });
    return { b, level, finish: () => finish(), fail: (err: Error) => fail(err) };
  }

  it('is not saved over the levelled chart and does not open the prompt', async () => {
    session.view = 'cpm';
    const { b, level, finish } = levellingBackend();
    const { route, dialog } = mount(CPMEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(route.getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(JSON.parse(b.stored().data).nodes).toHaveLength(1));

    await fireEvent.click(route.getByText('Level'));
    await waitFor(() => expect(level).toHaveBeenCalled());
    const savesBefore = b.api.SaveChart.mock.calls.length;
    // The aside is inert while levelling runs; jsdom does not enforce inert,
    // so this edit reaches the editor as a leak past the freeze would.
    await fireEvent.input(route.getByRole('textbox', { name: 'Label' }), { target: { value: 'Typed while levelling' } });
    // Auto-save's timer fires while levelling runs, and its save would land
    // after levelling stored its result.
    const release = b.holdSaves();
    void autosave.saveAll();
    await new Promise((r) => setTimeout(r, 20));
    expect(b.api.SaveChart.mock.calls.length).toBe(savesBefore);

    finish();
    await new Promise((r) => setTimeout(r, 20));
    release();
    // Announced in the status flash, and kept in the warning until dismissed.
    await waitFor(() => expect(route.getAllByText(/Changes made while levelling ran were not kept\./)).toHaveLength(2));
    expect(route.getAllByText(/Changes made while levelling ran were not kept\./).some((el) => el.getAttribute('role') === 'status')).toBe(true);
    await new Promise((r) => setTimeout(r, 50));
    expect(dialog.queryByRole('alertdialog')).toBeNull();
    expect(chartConflict.chartId).toBeNull();
    const nodes = JSON.parse(b.stored().data).nodes as { level_start?: string; label?: string }[];
    expect(nodes).toHaveLength(1);
    expect(nodes[0].level_start).toBe('2026-01-05');
    expect(nodes[0].label).not.toBe('Typed while levelling');
    expect(autosave.hasDirty()).toBe(false);
  });

  // levelOnce opens a CPM chart with one task, starts levelling, and returns
  // the parts each test drives.
  async function levelOnce() {
    session.view = 'cpm';
    const lb = levellingBackend();
    const m = mount(CPMEditor);
    await waitFor(() => expect(lb.b.api.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(m.route.getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(JSON.parse(lb.b.stored().data).nodes).toHaveLength(1));
    await fireEvent.click(m.route.getByText('Level'));
    await waitFor(() => expect(lb.level).toHaveBeenCalled());
    return { ...lb, ...m };
  }

  function frozen(route: ReturnType<typeof render>) {
    const add = route.getByRole('button', { name: '+ Node' }) as HTMLButtonElement;
    const main = route.container.querySelector('main')!;
    const aside = route.container.querySelector('aside')!;
    // Svelte sets the inert property, which browsers reflect to the attribute
    // and enforce; jsdom does neither, so the property is what can be read.
    const inert = (el: Element) => (el as HTMLElement & { inert?: boolean }).inert === true;
    return add.disabled && inert(main) && inert(aside);
  }

  it('freezes the editing controls while levelling runs, and only then', async () => {
    const { route, finish } = await levelOnce();
    expect(frozen(route)).toBe(true);
    finish();
    await waitFor(() => expect(frozen(route)).toBe(false));
    expect((route.container.querySelector('main') as HTMLElement & { inert?: boolean }).inert).toBe(false);
  });

  it('unfreezes the editor when levelling fails', async () => {
    const { route, fail } = await levelOnce();
    fail(new Error('levelling failed'));
    expect(await route.findByText('levelling failed')).toBeInTheDocument();
    expect(frozen(route)).toBe(false);
    expect((route.getByRole('button', { name: '+ Node' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('says so when the levelled chart cannot be loaded', async () => {
    const { b, route, finish } = await levelOnce();
    b.api.GetChart.mockRejectedValueOnce(new Error('disk error'));
    finish();
    // Flashed, and kept in the warning while the editor stays frozen.
    await waitFor(() => expect(route.getAllByText(/Levelling was saved, but the levelled chart could not be loaded \(disk error\)/)).toHaveLength(2));
    expect(route.getAllByText(/could not be loaded \(disk error\)/).some((el) => el.closest('button'))).toBe(true);
    // It holds the chart from before levelling, so it stays frozen rather
    // than save that over the levelling.
    expect(frozen(route)).toBe(true);
    // Neither Save nor Ctrl+S may force that older chart out.
    const saves = b.api.SaveChart.mock.calls.length;
    expect((route.getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true);
    await fireEvent.keyDown(window, { key: 's', ctrlKey: true });
    await new Promise((r) => setTimeout(r, 20));
    expect(b.api.SaveChart.mock.calls.length).toBe(saves);
    expect(chartConflict.chartId).toBeNull();
  });

  // App replaces the editor when the user leaves; the levelled chart must
  // not be applied to, or saved from, an editor that is gone.
  it('does nothing more once the editor is gone', async () => {
    const { b, route, finish } = await levelOnce();
    const saves = b.api.SaveChart.mock.calls.length;
    const layouts = b.api.LayoutChart.mock.calls.length;
    route.unmount();
    finish();
    await new Promise((r) => setTimeout(r, 50));
    expect(b.api.SaveChart.mock.calls.length).toBe(saves);
    expect(b.api.LayoutChart.mock.calls.length).toBe(layouts);
    expect(JSON.parse(b.stored().data).nodes[0].level_start).toBe('2026-01-05');
  });

  // Clearing a levelled start stores the change and lays the chart out; it
  // no longer reloads the chart, which replaced an edit made in between.
  it('clears a levelled start without a refusal', async () => {
    const { b, route, dialog, finish } = await levelOnce();
    finish();
    // CPM ignores Clear until its levelling has finished.
    await waitFor(() => expect((route.getByText('Level') as HTMLButtonElement).disabled).toBe(false));
    await fireEvent.click(await route.findByRole('button', { name: /Clear the levelled start/ }));
    await waitFor(() => expect(JSON.parse(b.stored().data).nodes[0].level_start).toBeUndefined());
    expect(dialog.queryByRole('alertdialog')).toBeNull();
    expect(chartConflict.chartId).toBeNull();
  });

  // REL-09: Undo for a delete made before levelling puts back only the
  // deleted task, so the remaining tasks keep their levelled starts.
  async function twoTasksThenDeleteSecond() {
    session.view = 'cpm';
    const lb = levellingBackend();
    const m = mount(CPMEditor);
    await waitFor(() => expect(lb.b.api.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(m.route.getByRole('button', { name: '+ Node' }));
    await fireEvent.click(m.route.getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(JSON.parse(lb.b.stored().data).nodes).toHaveLength(2));
    const [kept, deleted] = JSON.parse(lb.b.stored().data).nodes as { id: string }[];
    // + Node selects the node it adds, so Delete node removes the second.
    await fireEvent.click(m.route.getByText('Delete node'));
    await waitFor(() => expect(JSON.parse(lb.b.stored().data).nodes).toHaveLength(1));
    return { ...lb, ...m, kept: kept.id, deleted: deleted.id, toast: getToasts().at(-1)! };
  }

  it('Undo after levelling restores the deleted task and keeps the levelled starts', async () => {
    const { b, route, level, finish, toast, kept, deleted } = await twoTasksThenDeleteSecond();
    await fireEvent.click(route.getByText('Level'));
    await waitFor(() => expect(level).toHaveBeenCalled());
    finish();
    await waitFor(() => expect((route.getByText('Level') as HTMLButtonElement).disabled).toBe(false));

    toast.undo!();
    await waitFor(() => expect(JSON.parse(b.stored().data).nodes).toHaveLength(2));
    const nodes = JSON.parse(b.stored().data).nodes as { id: string; level_start?: string }[];
    expect(nodes.map((n) => n.id)).toEqual([kept, deleted]);
    expect(nodes[0].level_start).toBe('2026-01-05');
    expect(nodes[1].level_start).toBeUndefined();
  });

  it('Undo pressed while levelling runs is reported as not kept, not lost silently', async () => {
    const { b, route, level, finish, toast } = await twoTasksThenDeleteSecond();
    await fireEvent.click(route.getByText('Level'));
    await waitFor(() => expect(level).toHaveBeenCalled());
    // The toast sits outside the frozen editor, so Undo can be pressed now.
    toast.undo!();
    finish();
    await waitFor(() => expect(route.getAllByText(/Changes made while levelling ran were not kept\./).length).toBeGreaterThan(0));
    const nodes = JSON.parse(b.stored().data).nodes as { level_start?: string }[];
    expect(nodes).toHaveLength(1);
    expect(nodes[0].level_start).toBe('2026-01-05');
  });

  // REL-09 in Gantt, whose edits go through its writer: Undo for a delete
  // made before levelling keeps the other tasks' levelled split days.
  async function ganttTwoTasksThenDeleteSecond() {
    session.view = 'gantt';
    let finish!: () => void;
    const level = vi.fn();
    const rows = ['A', 'B'].map((id, i) => ({ id, label: id === 'A' ? 'Pour' : 'Cure', es: i, ef: i + 1, float: 0, is_critical: true, milestone: false, percent_complete: 0 }));
    const b = backend('gantt', { nodes: [{ id: 'A', label: 'Pour', duration: 1 }, { id: 'B', label: 'Cure', duration: 1 }], edges: [{ from: 'A', to: 'B' }] }, {
      LevelChartResources: level,
      LayoutChart: vi.fn(async () => ({ body: { layout: { rows, deps: [], horizon: 2, anchored: false } } })),
    });
    level.mockImplementation(() => new Promise((resolve) => {
      finish = () => {
        const doc = JSON.parse(b.stored().data);
        for (const n of doc.nodes) n.work_segments = [[0, 1], [2, 3]];
        b.otherWindow(doc);
        resolve({ pinned: doc.nodes.length, split: doc.nodes.length });
      };
    }));
    const m = mount(GanttEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    await m.route.findByDisplayValue('Cure');
    await fireEvent.click(m.route.getAllByRole('button', { name: 'Delete task' })[1]);
    await waitFor(() => expect(JSON.parse(b.stored().data).nodes).toHaveLength(1));
    const toast = getToasts().at(-1)!;
    await fireEvent.click(m.route.getByText('Level (split)'));
    await waitFor(() => expect(level).toHaveBeenCalled());
    return { b, ...m, finish: () => finish(), toast };
  }

  it('Gantt: Undo after levelling restores the deleted task and keeps the levelled split days', async () => {
    const { b, route, dialog, finish, toast } = await ganttTwoTasksThenDeleteSecond();
    finish();
    await waitFor(() => expect((route.getByText('Level (split)') as HTMLButtonElement).disabled).toBe(false));

    toast.undo!();
    await waitFor(() => expect(JSON.parse(b.stored().data).nodes).toHaveLength(2));
    const doc = JSON.parse(b.stored().data) as { nodes: { id: string; work_segments?: number[][] }[]; edges: unknown[] };
    expect(doc.nodes.map((n) => n.id)).toEqual(['A', 'B']);
    expect(doc.nodes[0].work_segments).toEqual([[0, 1], [2, 3]]);
    expect(doc.nodes[1].work_segments).toBeUndefined();
    expect(doc.edges).toEqual([{ from: 'A', to: 'B' }]);
    expect(dialog.queryByRole('alertdialog')).toBeNull();
  });

  it('Gantt: Undo pressed while levelling runs is reported as not kept, not lost silently', async () => {
    const { b, route, dialog, finish, toast } = await ganttTwoTasksThenDeleteSecond();
    toast.undo!();
    finish();
    expect(await route.findByText(/Changes made while levelling ran were not kept\./)).toBeInTheDocument();
    await waitFor(() => expect((route.getByText('Level (split)') as HTMLButtonElement).disabled).toBe(false));
    await new Promise((r) => setTimeout(r, 30));
    const nodes = JSON.parse(b.stored().data).nodes as { id: string; work_segments?: number[][] }[];
    expect(nodes.map((n) => n.id)).toEqual(['A']);
    expect(nodes[0].work_segments).toEqual([[0, 1], [2, 3]]);
    expect(dialog.queryByRole('alertdialog')).toBeNull();
    expect(chartConflict.chartId).toBeNull();
  });

  // Gantt saves its edits through its writer, not auto-save, so auto-save
  // still holds the document from before levelling and saves the levelled
  // one on its next run. The note that an edit was not kept must survive it.
  it('keeps the Gantt note through the next auto-save', async () => {
    session.view = 'gantt';
    let finish!: () => void;
    const level = vi.fn();
    const rows = [{ id: 'A', label: 'Pour', es: 0, ef: 2, float: 0, is_critical: true, milestone: false, percent_complete: 0 }];
    const b = backend('gantt', { nodes: [{ id: 'A', label: 'Pour', duration: 2, milestone: false }], edges: [] }, {
      LevelChartResources: level,
      LayoutChart: vi.fn(async () => ({ body: { layout: { rows, deps: [], horizon: 2, anchored: false } } })),
    });
    level.mockImplementation(() => new Promise((resolve) => {
      finish = () => {
        const doc = JSON.parse(b.stored().data);
        doc.nodes[0].work_segments = [[0, 1], [2, 3]];
        b.otherWindow(doc);
        resolve({ pinned: 1, split: 1 });
      };
    }));
    const { route, dialog } = mount(GanttEditor);
    await waitFor(() => expect(b.api.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(route.getByText('Level (split)'));
    await waitFor(() => expect(level).toHaveBeenCalled());
    const name = await route.findByDisplayValue('Pour');
    await fireEvent.input(name, { target: { value: 'Pour slab' } });
    await fireEvent.change(name);

    finish();
    expect(await route.findByText(/Changes made while levelling ran were not kept\./)).toBeInTheDocument();
    await waitFor(() => expect((route.getByText('Level (split)') as HTMLButtonElement).disabled).toBe(false));
    await autosave.saveAll();
    await new Promise((r) => setTimeout(r, 20));
    expect(route.getByText(/Changes made while levelling ran were not kept\./)).toBeInTheDocument();
    expect(autosave.hasDirty()).toBe(false);
    expect(dialog.queryByRole('alertdialog')).toBeNull();
    expect(JSON.parse(b.stored().data).nodes[0].work_segments).toEqual([[0, 1], [2, 3]]);
  });
});
