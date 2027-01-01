// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';

import { autosave } from '../../autosave.svelte';
import GanttEditor from './GanttEditor.svelte';
import { cancelNavigation, navigation, requestNavigation, saveAndContinueNavigation, session } from '../../session.svelte';
import { chartConflict, leaveChartConflict } from '../../chart-conflict.svelte';
import { getToasts } from '../../toast.svelte';
import { t } from '../../i18n/i18n.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

// installApp wires a mock desktop API module and returns it
// for assertions. Overrides replace individual methods (e.g. to reject).
function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'gantt',
    title: 'G',
    data: JSON.stringify({ nodes: [{ id: 'A', label: 'A', duration: 2 }], edges: [] }),
  };
  const emptyLayout = { body: { layout: { rows: [], deps: [], horizon: 0, anchored: false } } };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => emptyLayout),
    CountScheduleBaselines: vi.fn(async () => 0),
    CompareScheduleBaseline: vi.fn(async () => ({})),
    LevelChartResources: vi.fn(async () => ({ pinned: 0, split_labels: ['A'] })),
    StopWaitingWork: vi.fn(async () => {}),
    PreviewSplitLeveling: vi.fn(async () => ({ split_task_labels: ['A'], resolves_overallocation: true })),
    SetScheduleBaseline: vi.fn(async () => undefined),
    ...overrides,
  };
  desktopApiMock.current = app;
  return app;
}

async function mountLoaded(app: AppMock) {
  const utils = render(GanttEditor);
  // onMount -> loadChart hits the bridge; wait until that settles so the
  // action we trigger next isn't racing the initial layout load.
  await waitFor(() => expect(app.GetChart).toHaveBeenCalled());
  await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
  return utils;
}

beforeEach(() => {
  session.editingId = 'chart-1';
});

// The success handlers schedule a 4s status-clear; drop any pending timer so
// it can't fire against an unmounted component in a later test.
afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
});

it('keeps oversized save guidance in the navigation prompt until retry succeeds', async () => {
  const app = installApp();
  const refusal = new Error('Invalid runtime call: assembled body too large');
  app.SaveChart.mockRejectedValueOnce(refusal).mockRejectedValueOnce(refusal);
  const { getByRole, findByRole, unmount } = await mountLoaded(app);
  const originalView = session.view;
  try {
    await fireEvent.click(getByRole('button', { name: '+ Task' }));
    expect((await findByRole('alert')).textContent).toContain('too large to save');
    requestNavigation('dashboard');
    await saveAndContinueNavigation();
    expect(navigation.pending?.view).toBe('dashboard');
    expect(navigation.error).toBe(t('chartConflict.tooLarge'));
    expect(autosave.hasDirty()).toBe(true);

    await saveAndContinueNavigation();
    expect(navigation.pending).toBeNull();
    expect(session.view).toBe('dashboard');
    expect(JSON.parse(app.SaveChart.mock.calls.at(-1)![0].data).nodes).toHaveLength(2);
    expect(autosave.hasDirty()).toBe(false);
  } finally {
    cancelNavigation();
    unmount();
    session.view = originalView;
  }
});

describe('GanttEditor open', () => {
  it('lays out the stored chart and does not write it', async () => {
    const app = installApp();
    render(GanttEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledWith('chart-1'));
    expect(app.SaveChart).not.toHaveBeenCalled();
  });
});

// Owner decision 2026-11-21: the Gantt editor shows the stale-levelling
// note when the layout's annotated document reports it, without adopting
// that document as its own.
describe('GanttEditor stale-levelling note', () => {
  it('shows the note from the layout document and can dismiss it', async () => {
    const app = installApp({
      LayoutChart: vi.fn(async () => ({
        body: { layout: { rows: [], deps: [], horizon: 0, anchored: false }, doc: { nodes: [], edges: [], levelling_stale: true } },
      })),
    });
    const { findByText, getByRole, queryByText } = render(GanttEditor);
    const note = 'The schedule changed since levelling. Level again to update the levelled starts.';
    expect(await findByText(note)).toBeTruthy();
    expect(app.SaveChart).not.toHaveBeenCalled();
    await fireEvent.click(getByRole('button', { name: 'Dismiss' }));
    await waitFor(() => expect(queryByText(note)).toBeNull());
  });
});

// REL-90. The bars are drawn without the project's own capacity, so the
// editor says which marks cannot be relied on.
describe('GanttEditor unread capacity', () => {
  it('says so while the layout reports it', async () => {
    installApp({
      LayoutChart: vi.fn(async () => ({
        capacity_unread: true,
        body: { layout: { rows: [], deps: [], horizon: 0, anchored: true }, doc: { nodes: [], edges: [] } },
      })),
    });
    const { findByText } = render(GanttEditor);
    expect(await findByText(/^Resource capacity could not be read/)).toBeTruthy();
  });
});

describe('GanttEditor split actions (handler glue)', () => {
  it('previewSplit: bridge result flows to the status line', async () => {
    const app = installApp();
    const { getByText, findByText } = await mountLoaded(app);

    await fireEvent.click(getByText('Preview splitting'));

    expect(await findByText(/Splitting 1 task would clear overallocation: A/)).toBeInTheDocument();
    expect(app.PreviewSplitLeveling).toHaveBeenCalledWith('chart-1');
  });

  it('levelSplit: calls the bridge with allowSplitting=true and reports the split', async () => {
    const app = installApp();
    const { getByText, findByText } = await mountLoaded(app);

    await fireEvent.click(getByText('Level (split)'));

    expect(await findByText(/Levelled; split 1 task: A/)).toBeInTheDocument();
    // The 4th argument (allowSplitting) must be true for the Gantt action.
    expect(app.LevelChartResources).toHaveBeenCalledWith('chart-1', 'ltf', false, true);
  });

  it('surfaces a bridge error on the status line instead of throwing', async () => {
    const app = installApp({
      PreviewSplitLeveling: vi.fn(async () => {
        throw new Error('needs a project start date');
      }),
    });
    const { getByText, findByText } = await mountLoaded(app);

    await fireEvent.click(getByText('Preview splitting'));

    expect(await findByText(/needs a project start date/)).toBeInTheDocument();
  });

  it('cancels the split-status timeout when the editor is unmounted', async () => {
    const app = installApp();
    const { getByText, unmount } = await mountLoaded(app);
    vi.useFakeTimers();

    await fireEvent.click(getByText('Preview splitting'));

    expect(app.PreviewSplitLeveling).toHaveBeenCalledWith('chart-1');
    // Svelte queues a zero-delay delegated-event cleanup. Drain due framework
    // work before counting the editor's still-pending 4000 ms status timeout.
    await vi.advanceTimersByTimeAsync(0);
    expect(vi.getTimerCount()).toBe(1);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('assigns distinct task IDs when additions share a clock tick', async () => {
    const app = installApp();
    const { getByRole } = await mountLoaded(app);
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-07-21T00:00:00Z'));

    const addTask = getByRole('button', { name: '+ Task' });
    await fireEvent.click(addTask);
    await fireEvent.click(addTask);

    const savedDocs = app.SaveChart.mock.calls.slice(-2).map(([record]) =>
      JSON.parse((record as { data: string }).data) as { nodes: Array<{ id: string }> },
    );
    const addedIDs = savedDocs.map((saved) => saved.nodes.at(-1)?.id);
    expect(addedIDs[0]).toBeDefined();
    expect(addedIDs[0]).not.toBe(addedIDs[1]);
  });
});

// Added 2026-08-19 alongside migrating the header "&larr; Dashboard" nav
// link (previously a raw <button>) to the new `nav` Button variant.
// Levelling's split plan is the schedule while it fits the task
// (2026-11-24): editing a task, even renaming it, must not drop the
// work_segments levelling saved. The editor used to clear them on every
// edit, so the task then ran over the days its resource was away.
describe('GanttEditor keeps levelled split segments', () => {
  it('saves the segments unchanged after a rename', async () => {
    const segments = [{ start: 0, end: 1 }, { start: 2, end: 3 }];
    const app = installApp({
      GetChart: vi.fn(async () => ({
        id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G',
        data: JSON.stringify({ nodes: [{ id: 'A', label: 'Pour', duration: 2, work_segments: segments }], edges: [] }),
      })),
      LayoutChart: vi.fn(async () => ({
        body: { layout: { rows: [{ id: 'A', label: 'Pour', es: 0, ef: 3, float: 0, is_critical: true, milestone: false, percent_complete: 0 }], deps: [], horizon: 3, anchored: false } },
      })),
    });
    const { findByDisplayValue } = await mountLoaded(app);
    const name = await findByDisplayValue('Pour');
    await fireEvent.input(name, { target: { value: 'Pour slab' } });
    await fireEvent.change(name);

    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    const saved = JSON.parse((app.SaveChart.mock.calls.at(-1)![0] as { data: string }).data);
    expect(saved.nodes[0].label).toBe('Pour slab');
    expect(saved.nodes[0].work_segments).toEqual(segments);
  });
});

describe('GanttEditor with two links between two tasks', () => {
  it('draws the chart and changes the lag of the second link only', async () => {
    const row = (id: string, es: number) => ({ id, label: id, es, ef: es + 2, float: 0, is_critical: true, milestone: false, percent_complete: 0 });
    const app = installApp({
      GetChart: vi.fn(async () => ({
        id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G',
        data: JSON.stringify({ nodes: [{ id: 'A', label: 'A', duration: 2 }, { id: 'B', label: 'B', duration: 2 }], edges: [{ from: 'A', to: 'B', label: 'SS' }, { from: 'A', to: 'B', label: 'FF' }] }),
      })),
      LayoutChart: vi.fn(async () => ({
        body: { layout: { rows: [row('A', 0), row('B', 0)], deps: [{ from: 'A', to: 'B', type: 'SS' }, { from: 'A', to: 'B', type: 'FF' }], horizon: 2, anchored: false } },
      })),
    });
    const { findAllByTestId, findAllByLabelText } = await mountLoaded(app);
    expect(await findAllByTestId('dep-A-B')).toHaveLength(2);
    const lags = (await findAllByLabelText(/A → B/)) as HTMLInputElement[];
    expect(lags.map((input) => input.value)).toEqual(['SS', 'FF']);

    await fireEvent.input(lags[1], { target: { value: 'FF+1' } });
    await fireEvent.change(lags[1]);
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    const saved = JSON.parse((app.SaveChart.mock.calls.at(-1)![0] as { data: string }).data);
    expect(saved.edges.map((e: { label: string }) => e.label)).toEqual(['SS', 'FF+1']);
  });
});

// REL-04: levelling saves the chart on the server, which moves it to a new
// version. The editor reloads it, so its next edit is saved from that version
// and is not refused as a change from another window.
describe('GanttEditor after levelling', () => {
  it('saves the next edit from the version levelling stored', async () => {
    let stored = {
      id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', version: 1,
      data: JSON.stringify({ nodes: [{ id: 'A', label: 'Pour', duration: 2 }], edges: [] }),
    };
    const app = installApp({
      GetChart: vi.fn(async () => stored),
      SaveChart: vi.fn(async (c: typeof stored) => {
        // As db.SaveChart: the same content is not a new revision.
        if (c.data === stored.data) return stored;
        if (c.version !== stored.version) throw new Error('this chart was changed in another window');
        stored = { ...c, version: stored.version + 1 };
        return stored;
      }),
      LevelChartResources: vi.fn(async () => {
        stored = { ...stored, version: stored.version + 1 };
        return { pinned: 1 };
      }),
      LayoutChart: vi.fn(async () => ({
        body: { layout: { rows: [{ id: 'A', label: 'Pour', es: 0, ef: 2, float: 0, is_critical: true, milestone: false, percent_complete: 0 }], deps: [], horizon: 2, anchored: false } },
      })),
    });
    const { getByText, findByDisplayValue, queryByText } = await mountLoaded(app);
    await fireEvent.click(getByText('Level (split)'));
    await waitFor(() => expect(app.GetChart).toHaveBeenCalledTimes(2));
    // Only levelling stored something: opening the chart changed nothing.
    expect(stored.version).toBe(2);

    const name = await findByDisplayValue('Pour');
    await fireEvent.input(name, { target: { value: 'Pour slab' } });
    await fireEvent.change(name);

    await waitFor(() => expect(stored.version).toBe(3));
    expect(app.SaveChart.mock.calls.at(-1)![0].version).toBe(2);
    expect(queryByText(/changed in another window/)).not.toBeInTheDocument();
  });
});

// PR #278 review: levelling read the chart while this editor's own save was
// still in flight, so whichever stored second was refused. Levelling now
// waits for the editor's saves.
describe('GanttEditor levelling during a save', () => {
  it('waits for the save in flight before levelling', async () => {
    let release!: () => void;
    const held = new Promise<void>((r) => { release = r; });
    let stored = {
      id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', version: 1,
      data: JSON.stringify({ nodes: [{ id: 'A', label: 'Pour', duration: 2 }], edges: [] }),
    };
    const app = installApp({
      GetChart: vi.fn(async () => stored),
      SaveChart: vi.fn(async (c: typeof stored) => {
        await held;
        // As db.SaveChart: the same content is not a new revision.
        if (c.data === stored.data) return stored;
        if (c.version !== stored.version) throw new Error('this chart was changed in another window');
        stored = { ...c, version: stored.version + 1 };
        return stored;
      }),
      LevelChartResources: vi.fn(async () => {
        stored = { ...stored, version: stored.version + 1 };
        return { pinned: 1 };
      }),
      LayoutChart: vi.fn(async () => ({
        body: { layout: { rows: [{ id: 'A', label: 'Pour', es: 0, ef: 2, float: 0, is_critical: true, milestone: false, percent_complete: 0 }], deps: [], horizon: 2, anchored: false } },
      })),
    });
    const { getByText, findByDisplayValue, queryByText } = await mountLoaded(app);
    const name = await findByDisplayValue('Pour');
    await fireEvent.input(name, { target: { value: 'Pour slab' } });
    await fireEvent.change(name);
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalledTimes(1));

    await fireEvent.click(getByText('Level (split)'));
    await new Promise((r) => setTimeout(r, 20));
    expect(app.LevelChartResources).not.toHaveBeenCalled();

    release();
    await waitFor(() => expect(app.LevelChartResources).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(stored.version).toBe(3));
    expect(JSON.parse(stored.data).nodes[0].label).toBe('Pour slab');
    expect(queryByText(/changed in another window|try again/)).not.toBeInTheDocument();
  });
});

describe('GanttEditor migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const app = installApp();
    const { getByText } = await mountLoaded(app);

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

// Added 2026-08-19 (second pass, same date): the load-error "Back to
// dashboard" button also migrated (variant="primary" size="md"), found in
// passing via a completeness grep after the second pass above.
describe('GanttEditor migrated load-error "Back to dashboard" button', () => {
  it('Button variant="primary" size="md"', async () => {
    installApp({ GetChart: vi.fn(async () => { throw new Error('boom'); }) });
    const { findByText } = render(GanttEditor);

    const btn = await findByText('Back to dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-2 bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase'
        .split(/\s+/)
        .sort(),
    );
  });
});

// REL-07: an edit made while split levelling ran was saved after levelling,
// from the chart before it, and refused as a change from another window; the
// levelled chart then replaced it.
describe('GanttEditor edit made while levelling runs', () => {
  it('is not saved over the levelled chart, and the editor says it was not kept', async () => {
    leaveChartConflict();
    let stored = {
      id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', version: 1,
      data: JSON.stringify({ nodes: [{ id: 'A', label: 'Pour', duration: 2, milestone: false }], edges: [] }),
    };
    let finish!: () => void;
    const app = installApp({
      GetChart: vi.fn(async () => stored),
      SaveChart: vi.fn(async (c: typeof stored) => {
        if (c.data === stored.data) return stored;
        if (c.version !== stored.version) throw new Error('this chart was changed in another window');
        stored = { ...c, version: stored.version + 1 };
        return stored;
      }),
      // Reads the chart when called and stores the levelled one when it
      // finishes, as App.LevelChartResources does.
      LevelChartResources: vi.fn(() => new Promise((resolve) => {
        const read = stored;
        finish = () => {
          const doc = JSON.parse(read.data);
          doc.nodes[0].work_segments = [[0, 1], [2, 3]];
          stored = { ...read, data: JSON.stringify(doc), version: read.version + 1 };
          resolve({ pinned: 1, split: 1 });
        };
      })),
      LayoutChart: vi.fn(async () => ({
        body: { layout: { rows: [{ id: 'A', label: 'Pour', es: 0, ef: 2, float: 0, is_critical: true, milestone: false, percent_complete: 0 }], deps: [], horizon: 2, anchored: false } },
      })),
    });
    const { getByText, findByText, findByDisplayValue, queryByText, container } = await mountLoaded(app);
    await fireEvent.click(getByText('Level (split)'));
    await waitFor(() => expect(app.LevelChartResources).toHaveBeenCalled());

    const inert = (el: Element | null) => (el as HTMLElement & { inert?: boolean } | null)?.inert === true;
    expect((getByText('+ Task') as HTMLButtonElement).disabled).toBe(true);
    expect(inert(container.querySelector('aside'))).toBe(true);
    expect(inert(container.querySelector('main'))).toBe(true);

    // jsdom does not enforce inert, so this edit gets through as a leak
    // past the freeze would.
    const saves = app.SaveChart.mock.calls.length;
    const name = await findByDisplayValue('Pour');
    await fireEvent.input(name, { target: { value: 'Pour slab' } });
    await fireEvent.change(name);
    await new Promise((r) => setTimeout(r, 20));
    expect(app.SaveChart.mock.calls.length).toBe(saves);

    finish();
    expect(await findByText(/Changes made while levelling ran were not kept\./)).toBeInTheDocument();
    await new Promise((r) => setTimeout(r, 20));
    // The reload-or-overwrite prompt is not mounted here; its state shows
    // whether a save was refused.
    expect(chartConflict.chartId).toBeNull();
    for (const r of app.SaveChart.mock.results) await expect(r.value).resolves.toBeTruthy();
    expect(queryByText(/changed in another window/)).not.toBeInTheDocument();
    expect(JSON.parse(stored.data).nodes[0].work_segments).toEqual([[0, 1], [2, 3]]);
    expect(JSON.parse(stored.data).nodes[0].label).toBe('Pour');
    expect((getByText('+ Task') as HTMLButtonElement).disabled).toBe(false);
    expect(inert(container.querySelector('aside'))).toBe(false);
  });
});

// A refresh whose save went out before levelling can be answered after it.
// The editor then holds the chart that refresh saved, older than levelling's;
// the next edit must still be saved from the levelled version.
describe('GanttEditor refresh answered after levelling', () => {
  it('saves the next edit from the levelled version', async () => {
    let stored = {
      id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', version: 1,
      data: JSON.stringify({ nodes: [{ id: 'A', label: 'Pour', duration: 2, milestone: false }], edges: [] }),
    };
    const layoutBody = {
      body: { layout: { rows: [{ id: 'A', label: 'Pour', es: 0, ef: 2, float: 0, is_critical: true, milestone: false, percent_complete: 0 }], deps: [], horizon: 2, anchored: false } },
    };
    let releaseLayout: (() => void) | null = null;
    let holdNextLayout = false;
    const app = installApp({
      GetChart: vi.fn(async () => stored),
      SaveChart: vi.fn(async (c: typeof stored) => {
        if (c.data === stored.data) return stored;
        if (c.version !== stored.version) throw new Error('this chart was changed in another window');
        stored = { ...c, version: stored.version + 1 };
        return stored;
      }),
      LevelChartResources: vi.fn(async () => {
        const doc = JSON.parse(stored.data);
        doc.nodes[0].work_segments = [[0, 1], [2, 3]];
        stored = { ...stored, data: JSON.stringify(doc), version: stored.version + 1 };
        return { pinned: 1, split: 1 };
      }),
      LayoutChart: vi.fn(() => {
        if (!holdNextLayout) return Promise.resolve(layoutBody);
        holdNextLayout = false;
        return new Promise((r) => { releaseLayout = () => r(layoutBody); });
      }),
    });
    const { getByText, findByDisplayValue, queryByText } = await mountLoaded(app);

    holdNextLayout = true;
    const name = await findByDisplayValue('Pour');
    await fireEvent.input(name, { target: { value: 'Pour slab' } });
    await fireEvent.change(name);
    await waitFor(() => expect(releaseLayout).not.toBeNull());
    expect(stored.version).toBe(2);

    await fireEvent.click(getByText('Level (split)'));
    await waitFor(() => expect(stored.version).toBe(3));
    await waitFor(() => expect((getByText('Level (split)') as HTMLButtonElement).disabled).toBe(false));
    releaseLayout!();
    await new Promise((r) => setTimeout(r, 20));

    const next = await findByDisplayValue('Pour slab');
    await fireEvent.input(next, { target: { value: 'Pour slab 2' } });
    await fireEvent.change(next);
    await waitFor(() => expect(JSON.parse(stored.data).nodes[0].label).toBe('Pour slab 2'));
    expect(stored.version).toBe(4);
    expect(JSON.parse(stored.data).nodes[0].work_segments).toEqual([[0, 1], [2, 3]]);
    expect(queryByText(/changed in another window/)).not.toBeInTheDocument();
  });
});

describe('GanttEditor replaced while levelling runs', () => {
  it('neither shows nor lays out the levelled chart', async () => {
    let finish!: () => void;
    const app = installApp({
      LevelChartResources: vi.fn(() => new Promise((resolve) => { finish = () => resolve({ pinned: 0 }); })),
    });
    const { getByText, unmount } = await mountLoaded(app);
    await fireEvent.click(getByText('Level (split)'));
    await waitFor(() => expect(app.LevelChartResources).toHaveBeenCalled());
    const layouts = app.LayoutChart.mock.calls.length;
    expect(app.StopWaitingWork).not.toHaveBeenCalled();
    unmount();
    // Levelling that still waits for its turn would change the chart later.
    expect(app.StopWaitingWork).toHaveBeenCalledWith('levelling');
    finish();
    await new Promise((r) => setTimeout(r, 20));
    expect(app.LayoutChart.mock.calls.length).toBe(layouts);
  });

  it('does not ask for levelling when it is replaced during the refresh before it', async () => {
    const app = installApp({ LevelChartResources: vi.fn(async () => ({ pinned: 0 })) });
    const { getByText, unmount } = await mountLoaded(app);
    let laidOut!: () => void;
    const answer = await app.LayoutChart();
    app.LayoutChart.mockImplementationOnce(() => new Promise((resolve) => { laidOut = () => resolve(answer); }));
    await fireEvent.click(getByText('Level (split)'));
    await waitFor(() => expect(laidOut).toBeTypeOf('function'));
    unmount();
    laidOut();
    await new Promise((r) => setTimeout(r, 20));
    expect(app.LevelChartResources).not.toHaveBeenCalled();
  });
});

describe('GanttEditor levelled chart that cannot be read back', () => {
  it.each([
    ['disk error', () => { throw new Error('disk error'); }],
    ['its stored data is damaged; restore a backup of the project to get it back', () => ({ id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', version: 2, data: '{' })],
  ])('says so and stays frozen rather than save its older chart (%s)', async (why, read) => {
    const app = installApp({ LevelChartResources: vi.fn(async () => ({ pinned: 0 })) });
    const { getByText, getByRole, findByText } = await mountLoaded(app);
    app.GetChart.mockImplementationOnce(async () => read());
    await fireEvent.click(getByText('Level (split)'));
    const message = `Levelling was saved, but the levelled chart could not be loaded (${why}). Reopen the chart before editing it.`;
    expect(await findByText(message)).toBeInTheDocument();
    expect((getByRole('button', { name: '+ Task' }) as HTMLButtonElement).disabled).toBe(true);
    expect((getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true);
    // Ctrl+S neither saves nor clears the explanation.
    const saves = app.SaveChart.mock.calls.length;
    await fireEvent.keyDown(window, { key: 's', ctrlKey: true });
    await new Promise((r) => setTimeout(r, 20));
    expect(app.SaveChart.mock.calls.length).toBe(saves);
    expect(getByText(message)).toBeInTheDocument();
  });
});

// REL-09: Undo after "Delete task" puts back only that task and its links,
// merged into the chart as it is now.
describe('GanttEditor undo keeps a later edit (REL-09)', () => {
  // A backend whose layout follows the stored chart, so rows come and go
  // with the tasks.
  function liveBackend(nodes: Record<string, unknown>[], edges: Record<string, string>[]) {
    const stored = { id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', version: 1, data: JSON.stringify({ nodes, edges }) };
    const app = installApp({
      GetChart: vi.fn(async () => ({ ...stored })),
      SaveChart: vi.fn(async (c: { data: string }) => {
        Object.assign(stored, c, { version: stored.version + 1 });
        return { ...stored };
      }),
      LayoutChart: vi.fn(async () => {
        const doc = JSON.parse(stored.data);
        const rows = doc.nodes.map((n: Record<string, string>, i: number) => ({ id: n.id, label: n.label, es: i, ef: i + 1, float: 0, is_critical: false, milestone: false, percent_complete: 0 }));
        return { body: { layout: { rows, deps: [], horizon: rows.length + 1, anchored: false } } };
      }),
    });
    return { app, stored };
  }
  const tasks = (stored: { data: string }) => JSON.parse(stored.data).nodes.map((n: Record<string, string>) => `${n.id}:${n.label}`);

  it('restores the deleted task and its links without reverting a rename made after the delete', async () => {
    const { app, stored } = liveBackend(
      [{ id: 'A', label: 'Dig', duration: 1 }, { id: 'B', label: 'Pour', duration: 1 }, { id: 'C', label: 'Cure', duration: 1 }],
      [{ from: 'A', to: 'B' }, { from: 'B', to: 'C' }],
    );
    const { getAllByRole, getByDisplayValue } = await mountLoaded(app);
    await waitFor(() => expect(getByDisplayValue('Pour')).toBeTruthy());

    await fireEvent.click(getAllByRole('button', { name: t('chart.deleteTask') })[1]);
    await waitFor(() => expect(tasks(stored)).toEqual(['A:Dig', 'C:Cure']));
    const toast = getToasts().at(-1)!;

    const dig = getByDisplayValue('Dig');
    await fireEvent.input(dig, { target: { value: 'Excavate' } });
    await fireEvent.change(dig);
    await waitFor(() => expect(tasks(stored)).toEqual(['A:Excavate', 'C:Cure']));

    toast.undo!();
    await waitFor(() => expect(tasks(stored)).toEqual(['A:Excavate', 'B:Pour', 'C:Cure']));
    expect(JSON.parse(stored.data).edges).toEqual([{ from: 'A', to: 'B' }, { from: 'B', to: 'C' }]);
  });

  it('refuses, visibly, to restore a task whose ID a newer task now has', async () => {
    // With the clock and the random bytes fixed, the new task is given the ID
    // the deleted one had.
    vi.spyOn(Date, 'now').mockReturnValue(946684800000);
    vi.spyOn(crypto, 'getRandomValues').mockImplementation((array) => array);
    const taken = 'n_00dc6acfac0070008000000000000000';
    const { app, stored } = liveBackend(
      [{ id: 'task-1', label: 'One', duration: 1 }, { id: 'task-2', label: 'Two', duration: 1 }, { id: taken, label: 'Three', duration: 1 }],
      [{ from: 'task-2', to: taken }],
    );
    const { getAllByRole, getByRole, getByDisplayValue } = await mountLoaded(app);
    await waitFor(() => expect(getByDisplayValue('Three')).toBeTruthy());

    await fireEvent.click(getAllByRole('button', { name: t('chart.deleteTask') })[2]);
    await waitFor(() => expect(tasks(stored)).toEqual(['task-1:One', 'task-2:Two']));
    const toast = getToasts().at(-1)!;
    await fireEvent.click(getByRole('button', { name: t('chart.addTask') }));
    await waitFor(() => expect(tasks(stored)).toEqual(['task-1:One', 'task-2:Two', `${taken}:${t('chart.newTask')}`]));

    toast.undo!();
    await waitFor(() => expect(getToasts().at(-1)!.message).toBe(t('chart.undo.conflict')));
    expect(tasks(stored)).toEqual(['task-1:One', 'task-2:Two', `${taken}:${t('chart.newTask')}`]);
    expect(JSON.parse(stored.data).edges).toEqual([]);
  });
});

// Owner decision 2026-12-24: a task with an empty duration is still
// scheduled, as 0 days, and marked where it is listed and drawn.
describe('GanttEditor task without a duration', () => {
  it('is counted, named in the grid and marked beside its bar', async () => {
    const rows = [
      { id: 'A', label: 'Dig', es: 0, ef: 0, percent_complete: 0, milestone: true, no_duration: true },
      { id: 'B', label: 'Sign', es: 0, ef: 0, percent_complete: 0, milestone: true },
    ];
    const nodes = [{ id: 'A', label: 'Dig', duration: null }, { id: 'B', label: 'Sign', duration: 0 }];
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', data: JSON.stringify({ nodes, edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { rows, deps: [], horizon: 0, anchored: false } } })),
    });
    const { findByLabelText, getByLabelText, getByText, container } = await mountLoaded(app);
    expect(await findByLabelText('Days for Dig')).toHaveAccessibleDescription('No duration entered');
    expect(getByLabelText('Days for Sign')).not.toHaveAccessibleDescription('No duration entered');
    expect(getByText('No duration entered for 1 task. An empty box counts as 0 days.')).toBeInTheDocument();
    const texts = [...container.querySelectorAll('svg g')].map((g) => [g.querySelector('title')?.textContent, g.querySelector('text')?.textContent]);
    expect(texts).toEqual([
      ['Dig, no duration entered, at day 0.', 'No duration entered'],
      ['Sign, milestone at day 0.', undefined],
    ]);
  });
});

// Building every row, link and bar took over 2 GB for 10,000 tasks (MI-10).
it('says that a chart is loading, and that it is empty only when it is', async () => {
  let load: (value: unknown) => void;
  let lay: (value: unknown) => void;
  const app = installApp({
    GetChart: vi.fn(() => new Promise((r) => (load = r))),
    LayoutChart: vi.fn(() => new Promise((r) => (lay = r))),
  });
  const ui = render(GanttEditor);
  await waitFor(() => expect(app.GetChart).toHaveBeenCalled());
  expect(ui.getByText('Loading…')).toBeInTheDocument();
  expect(ui.queryByText(/No tasks yet/)).toBeNull();

  load({ id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', data: '{"nodes":[{"id":"A","label":"A","duration":2}],"edges":[]}' });
  await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
  expect(ui.getByText('Loading…')).toBeInTheDocument();
  expect(ui.queryByText(/No tasks yet/)).toBeNull();

  lay({ body: { layout: { rows: [{ id: 'A', label: 'A', es: 0, ef: 2 }], deps: [], horizon: 2 } } });
  await waitFor(() => expect(ui.queryByText('Loading…')).toBeNull());
  await fireEvent.click(ui.getByLabelText(t('chart.deleteTask')));
  await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledTimes(2));
  lay({ body: { layout: { rows: [], deps: [], horizon: 0 } } });
  await waitFor(() => expect(ui.getByText(/No tasks yet/)).toBeInTheDocument());
});

it('does not say that a chart is loading, or empty, after its layout failed', async () => {
  const app = installApp({ LayoutChart: vi.fn(async () => { throw new Error('the links form a loop'); }) });
  const ui = render(GanttEditor);
  await waitFor(() => expect(ui.getByText(/the links form a loop/)).toBeInTheDocument());
  // Another action clears the message.
  await fireEvent.click(ui.getByText('Preview splitting'));
  await waitFor(() => expect(app.PreviewSplitLeveling).toHaveBeenCalled());
  await waitFor(() => expect(ui.queryByText(/the links form a loop/)).toBeNull());
  expect(ui.queryByText('Loading…')).toBeNull();
  expect(ui.queryByText(/No tasks yet/)).toBeNull();
});

describe('GanttEditor with a large schedule', () => {
  const count = 1000;
  function largeApp(count = 1000) {
    const nodes = Array.from({ length: count }, (_, i) => ({ id: `T${i}`, label: `Task ${i}`, duration: 1 }));
    const edges = nodes.slice(1).map((n, i) => ({ from: `T${i}`, to: n.id, label: 'FS' }));
    const rows = nodes.map((n, i) => ({ id: n.id, label: n.label, es: i, ef: i + 1, percent_complete: 0 }));
    return installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', data: JSON.stringify({ nodes, edges }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { rows, deps: [], horizon: count, anchored: false } } })),
    });
  }
  // jsdom does no layout: this stands for a user who scrolled that far.
  async function scrollTo(top: number) {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, -top, 420, 30 * count));
    await fireEvent(document.body, new Event('scroll', { bubbles: false }));
  }
  afterEach(() => vi.restoreAllMocks());
  const names = (container: HTMLElement) => [...container.querySelectorAll<HTMLInputElement>('tbody input[aria-label="Task"]')].map((box) => box.value);
  const links = (container: HTMLElement) => [...container.querySelectorAll('[data-link] span')].map((s) => s.textContent);

  it('builds the table rows and links near the window, and others when they are scrolled to', async () => {
    const { container, findByDisplayValue } = await mountLoaded(largeApp());
    await findByDisplayValue('Task 0');
    expect(names(container)).toContain('Task 25');
    expect(names(container).at(-1)).toBe('Task 999');
    expect(names(container).length).toBeLessThan(80);
    expect(links(container)).toContain('Task 0 → Task 1');
    expect(links(container).length).toBeLessThan(80);

    await scrollTo(15_000);
    expect(names(container)).toEqual(expect.arrayContaining(['Task 0', 'Task 500', 'Task 525', 'Task 999']));
    expect(names(container)).not.toContain('Task 25');
    expect(names(container).length).toBeLessThan(110);
    expect(links(container)).toContain('Task 500 → Task 501');
    // The rows that are not built still take their place, so that nothing
    // jumps, and a screen reader is told how many there are.
    const rows = [...container.querySelectorAll<HTMLElement>('tbody tr')];
    expect(rows.reduce((sum, r) => sum + parseInt(r.style.height), 0)).toBe(30 * count);
    expect(container.querySelector('table')).toHaveAttribute('aria-rowcount', String(count + 1));
    expect(container.querySelector('tbody tr:has(input)')).toHaveAttribute('aria-rowindex', '2');
    expect(rows.at(-1)).toHaveAttribute('aria-rowindex', String(count + 1));
  });

  it('edits and deletes the row that is shown, also after scrolling', async () => {
    const app = largeApp();
    const { container, findByDisplayValue, getByDisplayValue } = await mountLoaded(app);
    await findByDisplayValue('Task 0');
    await scrollTo(15_000);
    const box = getByDisplayValue('Task 510');
    await fireEvent.input(box, { target: { value: 'Renamed' } });
    await fireEvent.change(box);
    const saved = () => JSON.parse((app.SaveChart.mock.calls.at(-1)![0] as { data: string }).data);
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    expect(saved().nodes.filter((n: { label: string }) => !n.label.startsWith('Task '))).toMatchObject([{ id: 'T510', label: 'Renamed' }]);

    const link = [...container.querySelectorAll('[data-link]')].find((l) => l.textContent!.includes('Task 520 → Task 521'))!;
    await fireEvent.click(link.querySelector('button')!);
    await waitFor(() => expect(saved().edges).toHaveLength(count - 2));
    expect(saved().edges.some((e: { from: string }) => e.from === 'T520')).toBe(false);

    // The last link stands after a gap.
    await fireEvent.click([...container.querySelectorAll('[data-link] button')].at(-1)!);
    await waitFor(() => expect(saved().edges).toHaveLength(count - 3));
    expect(saved().edges.at(-1)).toMatchObject({ from: 'T997', to: 'T998' });
  });

  it('keeps every row and link in the Tab order, both ways', async () => {
    const count = 120; // about 50 are near the window
    const { container, findByDisplayValue } = await mountLoaded(largeApp(count));
    await findByDisplayValue('Task 0');
    // No scrolling, so that only what is kept for the keyboard is there.
    for (const list of ['tbody tr:has(input)', '[data-link]']) {
      const items = () => [...container.querySelectorAll<HTMLElement>(list)];
      for (const [from, step] of [[0, 1], [-1, -1]] as const) {
        let at: HTMLElement | undefined = items().at(from), walked = 0;
        for (; at && walked <= count; walked++) {
          await fireEvent.focusIn(at.querySelector('input')!);
          at = items()[items().indexOf(at) + step];
        }
        expect(walked).toBe(list === '[data-link]' ? count - 1 : count);
      }
    }
  });

  it('keeps the focused box while its row is scrolled out of view', async () => {
    const { findByDisplayValue, getByDisplayValue } = await mountLoaded(largeApp());
    const box = await findByDisplayValue('Task 20');
    box.focus();
    await scrollTo(24_000);
    expect(getByDisplayValue('Task 800')).toBeInTheDocument();
    expect(document.activeElement).toBe(box);
  });
});

// "FS+2d" counts as FS with no lag, so Sign starts two days early. Nothing
// said so.
describe('GanttEditor link label that cannot be read', () => {
  it('is named above the chart and marked in the list until it is changed', async () => {
    const nodes = [{ id: 'A', label: 'Dig', duration: 1 }, { id: 'B', label: 'Sign', duration: 1 }, { id: 'C', label: 'Open', duration: 1 }];
    const edges = [{ from: 'A', to: 'B', label: 'FS+2d' }, { from: 'B', to: 'C', label: 'FS+2' }];
    const deps = [{ ...edges[0], unread_label: 'FS+2d' }, edges[1]];
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'gantt', title: 'G', data: JSON.stringify({ nodes, edges }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { rows: nodes.map((n, i) => ({ id: n.id, label: n.label, es: i, ef: i + 1 })), deps, horizon: 3, anchored: false } } })),
    });
    const { findByText, findByLabelText, getByLabelText, queryByText } = await mountLoaded(app);
    await findByText('1 link label could not be read and counts as FS: Dig → Sign (FS+2d). Use FS, SS, FF or SF with +n or -n days, such as FS+2.');
    const label = await findByLabelText('Link type and lag for Dig → Sign');
    expect(label).toBeInvalid();
    expect(getByLabelText('Link type and lag for Sign → Open')).toBeValid();

    await fireEvent.input(label, { target: { value: 'FS+2' } });
    expect(label).toBeValid();
    expect(queryByText(/could not be read/)).toBeNull();
  });
});
