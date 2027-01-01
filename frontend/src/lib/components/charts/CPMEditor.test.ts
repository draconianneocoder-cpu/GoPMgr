// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';

// The real auto-save module starts a timer. This stub keeps its rule:
// a dirty document is saved, and an unchanged document is not.
const autosaveMock = vi.hoisted(() => {
  let persist: () => Promise<boolean> = async () => true;
  let read: () => string = () => '';
  let last = '';
  return {
    register: (snapshot: () => string, save: () => Promise<boolean>) => {
      read = snapshot;
      persist = save;
      last = snapshot();
      return () => {};
    },
    saveRegisteredIfDirty: async () => {
      if (read() === last) return true;
      const ok = await persist();
      if (ok) last = read();
      return ok;
    },
    saveRegisteredNow: async () => {
      const ok = await persist();
      if (ok) last = read();
      return ok;
    },
    lastError: '',
  };
});
vi.mock('../../autosave.svelte', () => ({ autosave: autosaveMock }));

import CPMEditor from './CPMEditor.svelte';
import { expectExactText } from '../__test_harness__/exact-text';
import { heavyWork } from '../../heavy-work.svelte';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Narrow, targeted coverage added alongside the 2026-08-19 Button migration
// (see TEST_COVERAGE_LEDGER.md): this file previously had zero test
// coverage. Pins the exact rendered class string of the toolbarExtra
// buttons (all `Button variant="secondary" size="sm"`) migrated from raw
// <button> elements.
//
// 2026-08-25: the "Remove assignment" button (variant="remove", class=
// "px-1 text-xs") now has its own reachability test below — see that
// describe block for why it was previously excluded (disproportionate
// canvas-selection setup) and how the shell's own `+ Node` button turned
// out to be a much shorter path in than the LayeredDiagram canvas.

type AppMock = Record<string, ReturnType<typeof vi.fn>>;

function installApp(overrides: Partial<AppMock> = {}): AppMock {
  const chart = {
    id: 'chart-1',
    project_id: 'p1',
    kind: 'cpm',
    title: 'C',
    data: JSON.stringify({ nodes: [], edges: [] }),
  };
  const app: AppMock = {
    GetChart: vi.fn(async () => chart),
    SaveChart: vi.fn(async (c: unknown) => c),
    LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: [], edges: [], width: 0, height: 0 } } })),
    CountScheduleBaselines: vi.fn(async () => 0),
    CompareScheduleBaseline: vi.fn(async () => ({})),
    ListStakeholders: vi.fn(async () => []),
    StopWaitingWork: vi.fn(async () => {}),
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

describe('CPMEditor toolbarExtra migrated buttons', () => {
  it('renders "Level"/"Preview splitting"/"Histogram"/"Set baseline" as Button variant="secondary" size="sm"', async () => {
    const app = installApp();
    const { getByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await waitFor(() => expect(app.CountScheduleBaselines).toHaveBeenCalled());

    const expected = 'rounded text-xs disabled:opacity-50 px-3 py-1 bg-slate-800 hover:bg-slate-700'
      .split(/\s+/)
      .sort();
    for (const label of ['Level', 'Preview splitting', 'Histogram', 'Set baseline']) {
      expect(getByText(label).className.split(/\s+/).filter(Boolean).sort()).toEqual(expected);
    }
  });

  // Added 2026-08-19: these two were previously excluded from the initial
  // migration pass ("py-1.5" had no matching Button size), now closed by
  // adding the `compact` size bucket (px-3 py-1.5, confirmed by grep as a
  // real, app-wide-reused 4th padding bucket, not invented for this pair).
  // "Export PDF/A" (the third py-1.5 button in this file) was left
  // unmigrated at the time — its original padding is px-2.5, not px-3, and
  // relying on a `class="px-2.5"` override to win over the `compact`
  // variant's own `px-3` is not safely assumable (Tailwind resolves
  // same-property utility conflicts by the utilities' fixed position in
  // the generated stylesheet, not by source/class-list order — documented
  // precedent elsewhere in this ledger's Input/Select entries). Migrated
  // in a later pass instead of overridden — see the describe block below.
  it('renders "Compute" and "Run" as Button variant="secondary" size="compact"', async () => {
    const app = installApp();
    const { getByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    const expected = 'rounded text-xs disabled:opacity-50 px-3 py-1.5 bg-slate-800 hover:bg-slate-700'
      .split(/\s+/)
      .sort();
    for (const label of ['Compute', 'Run']) {
      expect(getByText(label).className.split(/\s+/).filter(Boolean).sort()).toEqual(expected);
    }
  });
});

// A refusal is several lines long, says what to do, and once went after four
// seconds. The preview's was not announced and looked like a result.
describe('CPMEditor refused large tasks', () => {
  afterEach(() => vi.useRealTimers());

  it.each([
    ['Level', 'LevelChartResources', 'the schedule was not levelled'],
    ['Preview splitting', 'PreviewSplitLeveling', 'splitting was not previewed'],
    ['Histogram', 'GenerateResourceHistogram', 'the resource histogram was not made'],
  ])('announces why %s was refused and keeps saying so until the next task', async (button, method, outcome) => {
    const app = installApp({ [method]: vi.fn(async () => { throw new Error(outcome); }) });
    const { getByRole, findByRole, findByText, queryByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    vi.useFakeTimers({ shouldAdvanceTime: true });
    await fireEvent.click(getByRole('button', { name: button }));
    expect(await findByRole('alert')).toHaveTextContent(outcome);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(getByRole('alert')).toHaveTextContent(outcome);

    const refused = app[method];
    app.GenerateResourceHistogram = vi.fn(async () => ({ id: 'h', title: 'Usage' }));
    await fireEvent.click(getByRole('button', { name: 'Histogram' }));
    await waitFor(() => expect(queryByText(outcome)).toBeNull());

    // A refusal right after a success does not stand beside "saved".
    expect(await findByText('Histogram saved: Usage')).toBeInTheDocument();
    app[method] = refused;
    await fireEvent.click(getByRole('button', { name: button }));
    await waitFor(() => expect(getByRole('alert')).toBeInTheDocument());
    expect(queryByText('Histogram saved: Usage')).toBeNull();
  });
});

const simResult: SimResult = {
  valid: true,
  iterations: 1000,
  workers: 1,
  p50: 10,
  p80: 12,
  p90: 14,
  finish_cdf: [],
  critical_path_frequency: {},
  duration_percentiles: {},
  tornado_drivers: [],
};

// Added 2026-08-19 (design-critique Priority #2, Option B from the
// system-design consult on this button's padding mismatch — see
// docs/beta-release-backlog.md): "Export PDF/A" migrated from a raw
// <button class="rounded bg-slate-800 px-2.5 py-1.5 ...">, whose px-2.5
// padding had no matching Button size, to `variant="secondary"
// size="compact"` (px-3 py-1.5 — 2px wider). A real, small, deliberate
// visual change, not a pure refactor — accepted explicitly as the
// trade-off of closing this file's last raw-button exclusion, per the
// decision made in that consult. The button is gated behind a completed
// Monte Carlo run (`{#if monteCarlo}`), so reaching it requires clicking
// "Run" first and letting RunChartMonteCarlo resolve.
describe('CPMEditor migrated "Export PDF/A" button', () => {
  it('Button variant="secondary" size="compact"', async () => {
    const app = installApp({ RunChartMonteCarlo: vi.fn(async () => simResult) });
    const { getByText, findByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByText('Run'));
    const btn = await findByText('Export PDF/A');

    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'rounded text-xs disabled:opacity-50 px-3 py-1.5 bg-slate-800 hover:bg-slate-700'.split(/\s+/).sort(),
    );
  });
});

describe('CPMEditor tornado drivers', () => {
  it('names each driver by title, and an untitled one by ID', async () => {
    const driver = { critical_frequency: 1, p50_duration: 5, p80_duration: 7, p90_duration: 9, duration_spread: 4, score: 4 };
    installApp({
      RunChartMonteCarlo: vi.fn(async () => ({
        ...simResult,
        tornado_drivers: [
          { ...driver, task_id: 'n_1', task_title: 'Pour slab' },
          { ...driver, task_id: 'n_2' },
        ],
      })),
    });
    const { getByText, findByText, queryByText } = render(CPMEditor);
    await waitFor(() => expect(getByText('Run')).toBeEnabled());
    await fireEvent.click(getByText('Run'));
    await findByText('Pour slab');
    expect(queryByText('n_1')).toBeNull();
    expect(getByText('n_2')).toBeInTheDocument();
  });
});

// A simulation can take many seconds and holds memory while it runs, so the
// panel can stop it (resource resilience MEM-07), says what became of it, and
// never shows one chart's result beside another chart.
describe('CPMEditor stopping a simulation', () => {
  type Call = { resolve: (value: unknown) => void; reject: (reason: Error) => void };

  // pending is a bound method whose calls the test settles.
  function pending() {
    const calls: Call[] = [];
    const method = vi.fn(() => new Promise<unknown>((resolve, reject) => { calls.push({ resolve, reject }); }));
    return { calls, method };
  }

  async function open(overrides: Partial<AppMock>) {
    const app = installApp({ StopSimulations: vi.fn(async () => undefined), ...overrides });
    const view = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    return { app, ...view };
  }

  it('asks the backend to stop a run and reports it as stopped, not failed', async () => {
    const run = pending();
    const { app, getByRole, findByRole, findByText, queryByRole } = await open({ RunChartMonteCarlo: run.method });
    expect(queryByRole('button', { name: 'Stop' })).toBeNull();
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    const stop = await findByRole('button', { name: 'Stop' });
    await waitFor(() => expect(run.calls).toHaveLength(1));

    stop.focus();
    await fireEvent.click(stop);
    expect(app.StopSimulations).toHaveBeenCalledTimes(1);
    // A stop can reach the backend before the run does, so it can be repeated.
    await fireEvent.click(stop);
    expect(app.StopSimulations).toHaveBeenCalledTimes(2);
    expect(await findByText('Stopping…')).toBeInTheDocument();

    run.calls[0].reject(new Error('simulation stopped'));
    expect(await findByText('Simulation stopped. There are no results.')).toBeInTheDocument();
    expect(queryByRole('alert')).toBeNull();
    expect(queryByRole('button', { name: 'Stop' })).toBeNull();
    // Keyboard focus was on Stop, which has gone.
    expect(getByRole('button', { name: 'Run' })).toHaveFocus();
  });

  it('says that a run or an export waits for another task until it starts', async () => {
    const { getByRole, findByRole } = await open({
      RunChartMonteCarlo: vi.fn(async () => simResult),
      ExportChartMonteCarloRiskReport: pending().method,
    });
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    await fireEvent.click(await findByRole('button', { name: 'Export PDF/A' }));
    try {
      heavyWork.receive({ revision: 1, running: 'report', waiting: ['risk_report'] });
      expect(await findByRole('button', { name: 'Waiting…' })).toHaveAttribute('id', 'monte-carlo-export');
      heavyWork.receive({ revision: 2, running: 'risk_report', waiting: [] });
      expect(await findByRole('button', { name: 'Exporting…' })).toBeDisabled();
    } finally {
      heavyWork.reset();
    }
  });

  it('says that a run waits for another task', async () => {
    const { getByRole, findByRole } = await open({ RunChartMonteCarlo: pending().method });
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    try {
      heavyWork.receive({ revision: 1, running: '', waiting: ['simulation'] });
      expect(await findByRole('button', { name: 'Waiting…' })).toHaveAttribute('id', 'monte-carlo-run');
    } finally {
      heavyWork.reset();
    }
  });

  it('shows the result when the run finished before the stop reached it', async () => {
    const run = pending();
    const { getByRole, findByRole, findByText, queryByText } = await open({ RunChartMonteCarlo: run.method });
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    await waitFor(() => expect(run.calls).toHaveLength(1));
    await fireEvent.click(await findByRole('button', { name: 'Stop' }));
    run.calls[0].resolve(simResult);
    expect(await findByText('Export PDF/A')).toBeInTheDocument();
    expect(queryByText(/stopp/i)).toBeNull();
  });

  it('stops a report export and says that no report was saved', async () => {
    const report = pending();
    const { app, getByRole, findByRole, findByText, queryByRole } = await open({
      RunChartMonteCarlo: vi.fn(async () => simResult),
      ExportChartMonteCarloRiskReport: report.method,
    });
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    await fireEvent.click(await findByRole('button', { name: 'Export PDF/A' }));
    await waitFor(() => expect(report.calls).toHaveLength(1));
    expect(getByRole('button', { name: 'Run' })).toBeDisabled();
    await fireEvent.click(await findByRole('button', { name: 'Stop' }));
    expect(app.StopSimulations).toHaveBeenCalledTimes(1);
    report.calls[0].reject(new Error('simulation stopped'));
    expect(await findByText('Export stopped. No report was saved.')).toBeInTheDocument();
    expect(queryByRole('alert')).toBeNull();
    // The result shown before the export is still valid.
    expect(getByRole('button', { name: 'Export PDF/A' })).toBeEnabled();
  });

  it('does not start a run that was stopped while the chart was being saved', async () => {
    let finishSaving = () => {};
    const saving = new Promise<void>((resolve) => { finishSaving = resolve; });
    const run = vi.fn(async () => simResult);
    const { app, getByRole, findByRole, findByText } = await open({ RunChartMonteCarlo: run });
    app.SaveChart.mockImplementation(async (chart: unknown) => {
      await saving;
      return chart;
    });
    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    await fireEvent.click(await findByRole('button', { name: 'Stop' }));
    finishSaving();
    expect(await findByText('Simulation stopped. There are no results.')).toBeInTheDocument();
    expect(run).not.toHaveBeenCalled();
  });

  it('does not simulate an older version of the chart when saving fails', async () => {
    const run = vi.fn(async () => simResult);
    const { app, getByRole, findByText } = await open({ RunChartMonteCarlo: run });
    app.SaveChart.mockRejectedValue(new Error('disk full'));
    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    expect(await findByText(/^Your latest edits could not be saved, so the simulation did not run/)).toBeInTheDocument();
    expect(run).not.toHaveBeenCalled();
  });

  it('stops when the editor closes or shows another chart, and drops a late result', async () => {
    const run = pending();
    const { app, getByRole, queryByRole, unmount } = await open({ RunChartMonteCarlo: run.method });
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    await waitFor(() => expect(run.calls).toHaveLength(1));

    session.editingId = 'chart-2';
    await waitFor(() => expect(app.StopSimulations).toHaveBeenCalledTimes(1));
    run.calls[0].resolve(simResult);
    await waitFor(() => expect(getByRole('button', { name: 'Run' })).toBeEnabled());
    expect(queryByRole('button', { name: 'Export PDF/A' })).toBeNull();

    // Nothing is running, so closing the editor stops nothing.
    unmount();
    expect(app.StopSimulations).toHaveBeenCalledTimes(1);
  });
});

// Added 2026-08-25: closes the reachability gap the file header above used
// to disclose. The shell's `+ Node` button (`_layered_editor_shell.svelte`)
// sets `selectedId` directly on click — no LayeredDiagram canvas
// interaction needed — which renders CPMEditor's own `nodeDetailPanel`
// snippet immediately, including this button. Also regression-covers the
// 2026-08-25 accessibility fix: this button previously had `title` but no
// `aria-label`, so its computed accessible name came from its own "✕" text
// content rather than the title (title is not used as the accessible name
// when the element has non-empty text content) — a real gap, unlike its
// "Delete edge" siblings in ActivityEditor/WorkflowEditor which always had
// both. `getByRole(..., { name: 'Remove assignment' })` below is
// load-bearing: it fails against the pre-fix markup.
describe('CPMEditor "Remove assignment" button (variant="remove")', () => {
  it('reachable via + Node -> + Assign resource; correct accessible name, class, and removes its row on click', async () => {
    const app = installApp();
    const { getByRole, findByText, queryByRole } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    const assignBtn = await findByText('+ Assign resource');
    await fireEvent.click(assignBtn);

    const removeBtn = await findByText('✕');
    expect(removeBtn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-slate-500 hover:text-red-400 disabled:opacity-50 px-1 text-xs'.split(/\s+/).sort(),
    );
    // Accessible name comes from aria-label, not the "✕" text content.
    expect(getByRole('button', { name: 'Remove assignment' })).toBe(removeBtn);

    // The scheduler matches these letter for letter: "ana" and "Ana" are two people.
    expectExactText(
      getByRole('combobox', { name: 'Resource' }),
      getByRole('textbox', { name: 'Calendar' }),
      getByRole('textbox', { name: 'Skills' }),
    );

    await fireEvent.click(removeBtn);
    expect(queryByRole('button', { name: 'Remove assignment' })).toBeNull();
  });
});

// KRN-01 (2026-11-18): the editor offers all eight constraint types, shows
// the date field for the six dated ones, and reads a lower-case stored
// value ("mso" from hand-edited data) without rewriting it.
describe('CPMEditor scheduling constraints', () => {
  it('shows a stored lower-case MSO as Must start on, keeps the stored value, and shows the date only for dated types', async () => {
    const node = { id: 'n1', label: 'Pour', duration: 2, constraint: 'mso', constraint_date: '2026-06-04' };
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', data: JSON.stringify({ nodes: [node], edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: [{ id: 'n1', title: 'Pour', depth: 0, x: 0, y: 0, width: 120, height: 40 }], edges: [], width: 200, height: 80 } } })),
    });
    vi.useFakeTimers();
    const { getByRole, getByLabelText, queryByLabelText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Pour' }));

    const select = (await waitFor(() => getByLabelText('Constraint'))) as HTMLSelectElement;
    expect(select.selectedOptions[0].textContent).toBe('Must start on');
    expect(Array.from(select.options, (o) => o.textContent)).toEqual([
      'ASAP (default)', 'As late as possible', 'Start no earlier than', 'Start no later than',
      'Finish no earlier than', 'Finish no later than', 'Must start on', 'Must finish on',
    ]);
    expect(queryByLabelText('Constraint date')).not.toBeNull();
    await vi.advanceTimersByTimeAsync(400);
    expect(app.SaveChart).not.toHaveBeenCalled();

    await fireEvent.change(select, { target: { value: 'FNET' } });
    await fireEvent.change(select, { target: { value: 'SNLT' } });
    expect(queryByLabelText('Constraint date')).not.toBeNull();
    await fireEvent.change(select, { target: { value: 'ALAP' } });
    await waitFor(() => expect(queryByLabelText('Constraint date')).toBeNull());
    await fireEvent.click(getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    const saved = app.SaveChart.mock.calls.map(([chart]) => String((chart as { data: string }).data));
    expect(saved.every((data) => data.includes('"constraint":"ALAP"'))).toBe(true);
    expect(saved.every((data) => !data.includes('"constraint":"mso"'))).toBe(true);
  });

  // Selecting a task must not write the chart. The detail panel's milestone
  // checkbox used bind:checked, which writes `false` into a task stored
  // without `milestone`, so one click saved the chart twice (adding the field,
  // then removing it when layout returned the task without it).
  it('selects a task stored without `milestone` without writing the chart', async () => {
    vi.useFakeTimers();
    const node = { id: 'n1', label: 'Pour', duration: 2 };
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', data: JSON.stringify({ nodes: [node], edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: [{ id: 'n1', title: 'Pour', depth: 0, x: 0, y: 0, width: 120, height: 40 }], edges: [], width: 200, height: 80 } } })),
    });
    const { getByRole, getByLabelText } = render(CPMEditor);
    await vi.advanceTimersByTimeAsync(0);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Pour' }));
    await waitFor(() => getByLabelText('Constraint'));
    await vi.advanceTimersByTimeAsync(400);
    expect(app.SaveChart).not.toHaveBeenCalled();
  });

  it('opens a task stored as "ASAP" without rewriting it', async () => {
    const node = { id: 'n1', label: 'Pour', duration: 2, constraint: 'ASAP' };
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', data: JSON.stringify({ nodes: [node], edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: [{ id: 'n1', title: 'Pour', depth: 0, x: 0, y: 0, width: 120, height: 40 }], edges: [], width: 200, height: 80 } } })),
    });
    vi.useFakeTimers();
    const { getByRole, getByLabelText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Pour' }));
    const select = (await waitFor(() => getByLabelText('Constraint'))) as HTMLSelectElement;
    expect(select.selectedOptions[0].textContent).toBe('ASAP (default)');
    await vi.advanceTimersByTimeAsync(400);
    expect(app.SaveChart).not.toHaveBeenCalled();

    await fireEvent.change(select, { target: { value: 'MSO' } });
    await fireEvent.click(getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    const saved = app.SaveChart.mock.calls.map(([chart]) => String((chart as { data: string }).data));
    expect(saved.every((data) => data.includes('"constraint":"MSO"'))).toBe(true);
    expect(saved.every((data) => !data.includes('"constraint":"ASAP"'))).toBe(true);
  });

  // KRN-01 b: a date constraint the scheduler could not apply is shown with
  // its reason (from the backend's annotated document), not left silent.
  it('says why a constraint is not applied', async () => {
    const node = { id: 'n1', label: 'Pour', duration: 2, constraint: 'SNLT' };
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', data: JSON.stringify({ nodes: [node], edges: [] }) })),
      LayoutChart: vi.fn(async () => ({
        body: {
          layout: { nodes: [{ id: 'n1', title: 'Pour', depth: 0, x: 0, y: 0, width: 120, height: 40 }], edges: [], width: 200, height: 80 },
          doc: { nodes: [{ ...node, constraint_unapplied: 'invalid_date' }], edges: [] },
        },
      })),
    });
    const { getByRole, findByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Pour' }));
    const note = await findByText(
      'Constraint not applied: the constraint date is missing or is not a valid date. Until you correct it, the task is scheduled as if it had no constraint.',
    );
    expect(note.getAttribute('role')).toBe('status');
  });
});

// REL-04: levelling saves the chart on the server, which moves it to a new
// version. The shell reloads it, so the next edit is saved from that version
// and is not refused as a change from another window.
describe('CPMEditor after levelling', () => {
  it('saves the next edit from the version levelling stored', async () => {
    let stored = { id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', version: 1, data: JSON.stringify({ nodes: [], edges: [] }) };
    const app = installApp({
      GetChart: vi.fn(async () => stored),
      SaveChart: vi.fn(async (c: typeof stored) => {
        if (c.version !== stored.version) throw new Error('this chart was changed in another window');
        stored = { ...c, version: stored.version + 1 };
        return stored;
      }),
      LevelChartResources: vi.fn(async () => {
        stored = { ...stored, version: stored.version + 1 };
        return { pinned: 0 };
      }),
    });
    const { getByRole, getByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByText('Level'));
    await waitFor(() => expect(app.GetChart).toHaveBeenCalledTimes(2));
    // The reload has finished once it has laid the reloaded chart out and
    // the Level button is enabled again.
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalledTimes(2));
    await waitFor(() => expect((getByText('Level') as HTMLButtonElement).disabled).toBe(false));
    expect(stored.version).toBe(2);

    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(stored.version).toBe(3));
    expect(app.SaveChart.mock.calls.at(-1)![0].version).toBe(2);
  });
});

// PR #278 review: levelling read the chart while this editor's own save was
// still in flight, so whichever stored second was refused. Levelling now
// stores the editor's edits first.
describe('CPMEditor levelling during a save', () => {
  function chartApp(save: () => Promise<unknown>) {
    let stored = { id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', version: 1, data: JSON.stringify({ nodes: [], edges: [] }) };
    const app = installApp({
      GetChart: vi.fn(async () => stored),
      SaveChart: vi.fn(async (c: typeof stored) => {
        await save();
        if (c.version !== stored.version) throw new Error('this chart was changed in another window');
        stored = { ...c, version: stored.version + 1 };
        return stored;
      }),
      LevelChartResources: vi.fn(async () => {
        stored = { ...stored, version: stored.version + 1 };
        return { pinned: 0 };
      }),
    });
    return { app, stored: () => stored };
  }

  it('waits for the save in flight before levelling', async () => {
    let release!: () => void;
    const held = new Promise<void>((r) => { release = r; });
    const { app, stored } = chartApp(() => held);
    const { getByRole, getByText, queryByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalledTimes(1));
    await fireEvent.click(getByText('Level'));
    await new Promise((r) => setTimeout(r, 20));
    expect(app.LevelChartResources).not.toHaveBeenCalled();

    release();
    await waitFor(() => expect(app.LevelChartResources).toHaveBeenCalledTimes(1));
    // Every save was accepted: none was overtaken by levelling.
    for (const r of app.SaveChart.mock.results) await expect(r.value).resolves.toBeTruthy();
    expect(JSON.parse(stored().data).nodes).toHaveLength(1);
    expect(queryByText(/changed in another window/)).not.toBeInTheDocument();
  });

  it('does not level when the edits could not be saved', async () => {
    const { app } = chartApp(async () => { throw new Error('disk full'); });
    const { getByRole, getByText, findByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());

    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    await fireEvent.click(getByText('Level'));
    expect(await findByText('Your latest changes could not be saved, so levelling did not run.')).toBeInTheDocument();
    expect(app.LevelChartResources).not.toHaveBeenCalled();
  });
});

describe('CPMEditor closed while levelling waits', () => {
  it('ends the wait, so that the chart is not levelled later', async () => {
    const app = installApp({ LevelChartResources: vi.fn(() => new Promise(() => {})) });
    const { getByText, unmount } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByText('Level'));
    await waitFor(() => expect(app.LevelChartResources).toHaveBeenCalled());
    expect(app.StopWaitingWork).not.toHaveBeenCalled();
    unmount();
    expect(app.StopWaitingWork).toHaveBeenCalledWith('levelling');
  });

  // The backend may handle both stops at once. Levelling that waits for the
  // simulation would start if the simulation were stopped first.
  it('ends the wait before it stops the simulation that levelling waits for', async () => {
    const ended: (() => void)[] = [];
    const app = installApp({
      LevelChartResources: vi.fn(() => new Promise(() => {})),
      RunChartMonteCarlo: vi.fn(() => new Promise(() => {})),
      StopSimulations: vi.fn(async () => {}),
      StopWaitingWork: vi.fn(() => new Promise<void>((resolve) => { ended.push(resolve); })),
    });
    const { getByRole, getByText, unmount } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    await waitFor(() => expect(app.RunChartMonteCarlo).toHaveBeenCalled());
    await fireEvent.click(getByText('Level'));
    await waitFor(() => expect(app.LevelChartResources).toHaveBeenCalled());

    unmount();
    await waitFor(() => expect(app.StopWaitingWork).toHaveBeenCalledWith('levelling'));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(app.StopSimulations).not.toHaveBeenCalled();
    ended.forEach((end) => end());
    await waitFor(() => expect(app.StopSimulations).toHaveBeenCalledTimes(1));
  });

  // Nothing waits yet while the edits are saved first, so there is nothing
  // for the stop to end; the editor must not ask for levelling afterwards.
  it('does not ask for levelling when it closes during the save before it', async () => {
    // The added node is saved once with the new layout and once for levelling.
    let stored!: () => void;
    const storage = new Promise<void>((resolve) => { stored = resolve; });
    const app = installApp({
      LevelChartResources: vi.fn(async () => ({ pinned: 0 })),
      SaveChart: vi.fn(async (c: unknown) => { await storage; return c; }),
    });
    const { getByRole, getByText, unmount } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: '+ Node' }));
    await fireEvent.click(getByText('Level'));
    await waitFor(() => expect(app.SaveChart).toHaveBeenCalled());
    unmount();
    stored();
    await new Promise((r) => setTimeout(r, 20));
    expect(app.LevelChartResources).not.toHaveBeenCalled();
  });
});

describe('CPMEditor levelled chart that cannot be read back', () => {
  it.each([
    ['disk error', () => { throw new Error('disk error'); }],
    ['its stored data is damaged; restore a backup of the project to get it back', () => ({ id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', version: 2, data: '{' })],
  ])('says so and does not save its older chart over the levelling (%s)', async (why, read) => {
    const app = installApp({
      LevelChartResources: vi.fn(async () => ({ pinned: 0 })),
      RunChartMonteCarlo: vi.fn(async () => simResult),
      AuditSchedule: vi.fn(async () => ({})),
    });
    const { getByRole, getByText, findAllByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    app.GetChart.mockImplementationOnce(async () => read());
    await fireEvent.click(getByText('Level'));

    // Shown both beside the Level button and in the header.
    expect(await findAllByText(`Levelling was saved, but the levelled chart could not be loaded (${why}). Reopen the chart before editing it.`)).not.toEqual([]);
    expect(getByRole('button', { name: '+ Node' })).toBeDisabled();
    const saves = app.SaveChart.mock.calls.length;
    await fireEvent.keyDown(window, { key: 's', ctrlKey: true });
    // Nor may they describe the levelled chart beside the older one shown.
    await fireEvent.click(getByRole('button', { name: 'Run' }));
    await fireEvent.click(getByRole('button', { name: 'Run audit' }));
    await new Promise((r) => setTimeout(r, 20));
    expect(app.SaveChart.mock.calls.length).toBe(saves);
    expect(app.RunChartMonteCarlo).not.toHaveBeenCalled();
    expect(app.AuditSchedule).not.toHaveBeenCalled();
  });
});

describe('CPMEditor earned value indexes', () => {
  it('shows a zero SPI as 0.00 and an undefined CPI as n/a', async () => {
    const app = installApp({
      ComputeScheduleEVM: vi.fn(async () => ({
        spi: 0,
        spi_defined: true,
        cpi: 0,
        cpi_defined: false,
        bac: 100,
        pv: 100,
        ev: 0,
        ac: 0,
        sv: -100,
        cv: 0,
        eac: 100,
        etc: 100,
        vac: 0,
        tasks: [],
      })),
    });
    const { getByRole, getByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Compute' }));
    await waitFor(() => expect(app.ComputeScheduleEVM).toHaveBeenCalled());
    // Nothing earned against planned work is the worst schedule result,
    // so it is marked as behind; an index with no denominator is neutral.
    expect(getByText('0.00')).toHaveClass('text-red-400');
    expect(getByText('n/a')).toHaveClass('text-slate-300');
    expect(getByText('n/a')).not.toHaveClass('text-red-400');
  });
});

// Owner decision 2026-12-24: a task with an empty duration is still
// calculated, as 0 days, and marked. An entered 0 and a milestone are not.
describe('CPMEditor task without a duration', () => {
  const nodes = [
    { id: 'empty', label: 'Dig' },
    { id: 'zero', label: 'Sign', duration: 0 },
    { id: 'ms', label: 'Open', milestone: true },
  ];
  const place = (n: { id: string; label: string }, i: number) => ({ id: n.id, title: n.label, depth: 0, x: 0, y: i * 108, width: 160, height: 80 });

  async function open(task: string) {
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', data: JSON.stringify({ nodes, edges: [] }) })),
      LayoutChart: vi.fn(async () => ({ body: { layout: { nodes: nodes.map(place), edges: [], width: 160, height: 296 }, doc: { nodes: structuredClone(nodes), edges: [] } } })),
    });
    const utils = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await fireEvent.click(await utils.findByRole('button', { name: task }));
    return utils;
  }

  it('is marked on the chart, counted above it and explained beside the box', async () => {
    const { getByRole, getByLabelText, getByText, queryByText } = await open('Dig');
    const box = getByLabelText('Duration (days)');
    expect(getByRole('button', { name: 'Dig' })).toHaveTextContent('No duration entered');
    expect(getByRole('button', { name: 'Sign' })).not.toHaveTextContent('No duration entered');
    expect(getByRole('button', { name: 'Open' })).not.toHaveTextContent('No duration entered');
    // The backend leaves a calculated 0 out of its reply; it was shown as a dash.
    expect(getByRole('button', { name: 'Sign' })).toHaveTextContent('Dur: 0.0 · Float: 0.00');
    expect(getByText('No duration entered for 1 task. An empty box counts as 0 days.')).toBeInTheDocument();
    expect(box).toHaveAccessibleDescription('No duration entered, so this task counts as 0 days. Enter 0 if that is right, or mark it as a milestone.');

    await fireEvent.input(box, { target: { value: '0' } });
    expect(queryByText(/No duration entered/)).toBeNull();
    await fireEvent.input(box, { target: { value: '' } });
    expect(getByRole('button', { name: 'Dig' })).toHaveTextContent('No duration entered');
  });

  it('starts the three-point estimate empty, not at 0, and says what an empty box does', async () => {
    const { getByLabelText, getByText, queryByText } = await open('Dig');
    await fireEvent.click(getByText('Use estimate'));
    const boxes = ['Optimistic', 'Likely', 'Pessimistic'].map((name) => getByLabelText(name) as HTMLInputElement);
    expect(boxes.map((b) => b.value)).toEqual(['', '', '']);
    const note = 'An empty box counts as 0 in the simulation. Enter 0 if that is right.';
    expect(getByText(note)).toBeInTheDocument();
    for (const box of boxes) await fireEvent.input(box, { target: { value: '0' } });
    expect(queryByText(note)).toBeNull();
  });
});

// As in the Gantt editor: the schedule counts "FS+2d" as FS with no lag.
describe('CPMEditor link label that cannot be read', () => {
  it('is named above the chart and marked beside its task', async () => {
    const nodes = [{ id: 'A', label: 'Dig', duration: 1 }, { id: 'B', label: 'Sign', duration: 1 }];
    const edges = [{ from: 'A', to: 'B', label: 'FS+2d' }];
    const app = installApp({
      GetChart: vi.fn(async () => ({ id: 'chart-1', project_id: 'p1', kind: 'cpm', title: 'C', data: JSON.stringify({ nodes, edges }) })),
      LayoutChart: vi.fn(async () => ({
        body: {
          layout: { nodes: nodes.map((n, i) => ({ id: n.id, title: n.label, depth: i, x: i * 216, y: 0, width: 160, height: 80 })), edges: [{ from: 'A', to: 'B', unread_label: 'FS+2d' }], width: 376, height: 80 },
          doc: { nodes: structuredClone(nodes), edges: structuredClone(edges) },
        },
      })),
    });
    const { findByRole, findByText, getByLabelText, queryByText } = render(CPMEditor);
    await waitFor(() => expect(app.LayoutChart).toHaveBeenCalled());
    await findByText(/^1 link label could not be read and counts as FS: Dig → Sign \(FS\+2d\)\./);
    await fireEvent.click(await findByRole('button', { name: 'Sign' }));
    const label = getByLabelText('Link type and lag for Dig');
    expect(label).toBeInvalid();

    await fireEvent.input(label, { target: { value: 'FS+2' } });
    expect(label).toBeValid();
    expect(queryByText(/could not be read/)).toBeNull();
  });
});
