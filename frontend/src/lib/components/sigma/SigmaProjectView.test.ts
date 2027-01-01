// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

import SigmaProjectView from './SigmaProjectView.svelte';
import { autosave } from '../../autosave.svelte';
import {
  cancelNavigation, discardAndContinueNavigation, goto, navigation, saveAndContinueNavigation, session,
} from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
const excel = vi.hoisted(() => ({ rows: [] as unknown[][] }));
vi.mock('read-excel-file/browser', () => ({ readSheet: async () => excel.rows }));
const toasts = vi.hoisted(() => [] as string[]);
vi.mock('../../toast.svelte', () => ({ showToast: (message: string) => toasts.push(message) }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  toasts.length = 0;
  session.editingId = 'sig-1';
  app = {
    SigmaGetProject: vi.fn(async () => ({
      id: 'sig-1',
      gopmgr_project_id: 'p1',
      title: 'Reduce Defect Rate',
      description: '',
      belt_level: 'green',
      phase: 'define',
      status: 'active',
      sponsor: '',
      process_owner: '',
      belt_lead: '',
      created_at: '',
      updated_at: '',
    })),
    SigmaGetCharter: vi.fn(async () => ({
      id: 'ch-1',
      project_id: 'sig-1',
      problem_statement: '',
      business_case: '',
      goal_statement: '',
      scope_in: [],
      scope_out: [],
      ctqs: [],
      sponsor: '',
      updated_at: '',
    })),
    SigmaGetFishbone: vi.fn(async () => ({ problem_statement: '', branches: [] })),
    SigmaGetToolStatus: vi.fn(async () => ({ phase: 'define', tools: [] })),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  vi.restoreAllMocks();
  session.editingId = null;
  cancelNavigation();
});

// Added 2026-08-19 alongside migrating the header "&larr; Sigma Home" nav
// link (previously a raw <button>) to the `nav` Button variant — see
// Button.svelte's `nav` branch comment (tier-3 deferred file, closed this
// cycle). Independently fault-seeded (see TEST_COVERAGE_LEDGER.md) — this
// is the heaviest mount of this cycle's 7 files (4 sequential Wails calls
// in loadProject/loadToolStatus). The 4 load mocks are all asserted called
// so a silently-swallowed load failure (caught internally and routed to
// showToast, not thrown) would surface as a timeout here rather than a
// false pass. Note: this file also has an unrelated "Cancel" button
// (`bg-slate-800 hover:bg-slate-700 px-4 py-2 rounded`, no
// text-slate-400/hover:cyan) inside the charter form — confirmed by grep
// not to match the nav pattern, correctly out of scope for this migration.
describe('SigmaProjectView migrated header "&larr; Sigma Home" button', () => {
  it('Button variant="nav"', async () => {
    const { getByText } = render(SigmaProjectView);
    await waitFor(() => expect(app.SigmaGetProject).toHaveBeenCalled());
    await waitFor(() => expect(app.SigmaGetCharter).toHaveBeenCalled());
    await waitFor(() => expect(app.SigmaGetFishbone).toHaveBeenCalled());
    await waitFor(() => expect(app.SigmaGetToolStatus).toHaveBeenCalled());

    const btn = getByText('← Sigma Home');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('SigmaProjectView spreadsheet import', () => {
  const day = new Date('2026-01-02T00:00:00Z');
  it.each([
    { name: 'mixed cells', rows: [[1.5, day], [2.5, day]], want: 'Imported 2 values from data.xlsx; skipped 2 date or time cells' },
    { name: 'only dates', rows: [[day], [day], [day]], want: 'No valid numeric data found in file; skipped 3 date or time cells' },
    { name: 'only numbers', rows: [[1.5], [2.5]], want: 'Imported 2 values from data.xlsx' },
  ])('reports date and time cells it leaves out: $name', async ({ rows, want }) => {
    excel.rows = rows;
    app.SigmaGetProject.mockResolvedValue({ id: 'sig-1', gopmgr_project_id: 'p1', title: 'T', belt_level: 'green', phase: 'measure' });
    const { container } = render(SigmaProjectView);
    const input = await waitFor(() => {
      const found = container.querySelector<HTMLInputElement>('input[type="file"]');
      if (!found) throw new Error('file input not rendered');
      return found;
    });
    await fireEvent.change(input, { target: { files: [new File([''], 'data.xlsx')] } });
    await waitFor(() => expect(toasts).toContain(want));
  });
});

// The statistics must use exactly the numbers entered. A dropped, invented or
// half-read value changes Cp and Cpk without any sign on the screen.
describe('SigmaProjectView number entry', () => {
  async function open(phase: 'measure' | 'analyze') {
    app.SigmaGetProject.mockResolvedValue({ id: 'sig-1', gopmgr_project_id: 'p1', title: 'T', belt_level: 'green', phase });
    app.SigmaCalculateDescriptive = vi.fn(async () => ({ mean: 0, std_dev: 0, count: 0 }));
    app.SigmaCalculatePareto = vi.fn(async () => []);
    const ui = render(SigmaProjectView);
    await ui.findByRole('button', { name: phase === 'measure' ? 'Calculate' : 'Generate Pareto' });
    return ui;
  }

  it.each([
    { typed: '10, 11, 9, 10,', sent: [10, 11, 9, 10] },
    { typed: ' 1.5 2.5\n-3 ', sent: [1.5, 2.5, -3] },
    { typed: '0, 5', sent: [0, 5] },
  ])('sends only the numbers typed in "$typed"', async ({ typed, sent }) => {
    const ui = await open('measure');
    await fireEvent.input(ui.getByLabelText(/^Dataset/), { target: { value: typed } });
    await fireEvent.click(ui.getByRole('button', { name: 'Calculate' }));
    await waitFor(() => expect(app.SigmaCalculateDescriptive).toHaveBeenCalledExactlyOnceWith(sent));
  });

  it.each([
    { typed: '1, 2, Infinity', want: '"Infinity" is not a number' },
    { typed: '1, 2, 3x', want: '"3x" is not a number' },
    { typed: '5,', want: 'Enter at least 2 numeric values' },
  ])('refuses "$typed" and calculates nothing', async ({ typed, want }) => {
    const ui = await open('measure');
    await fireEvent.input(ui.getByLabelText(/^Dataset/), { target: { value: typed } });
    await fireEvent.click(ui.getByRole('button', { name: 'Calculate' }));
    await waitFor(() => expect(toasts).toContain(want));
    expect(app.SigmaCalculateDescriptive).not.toHaveBeenCalled();
  });

  it('pairs each Pareto count with its own category', async () => {
    const ui = await open('analyze');
    await fireEvent.input(ui.getByLabelText(/^Categories/), { target: { value: 'A, B, C,' } });
    await fireEvent.input(ui.getByLabelText(/^Counts/), { target: { value: '5, 0, 4,' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Generate Pareto' }));
    await waitFor(() => expect(app.SigmaCalculatePareto).toHaveBeenCalledExactlyOnceWith(['A', 'B', 'C'], [5, 0, 4]));
  });

  it.each([
    { counts: '5, x, 3, 4', want: 'Categories and counts must match and not be empty' },
    { counts: '5, x, 3', want: 'Count 2 is not a whole number' },
    { counts: '5, , 3', want: 'Count 2 is not a whole number' },
    { counts: '5, 2.7, 3', want: 'Count 2 is not a whole number' },
    { counts: '5, -2, 3', want: 'Count 2 is not a whole number' },
  ])('refuses the Pareto counts "$counts" for three categories', async ({ counts, want }) => {
    const ui = await open('analyze');
    await fireEvent.input(ui.getByLabelText(/^Categories/), { target: { value: 'A, B, C' } });
    await fireEvent.input(ui.getByLabelText(/^Counts/), { target: { value: counts } });
    await fireEvent.click(ui.getByRole('button', { name: 'Generate Pareto' }));
    await waitFor(() => expect(toasts).toContain(want));
    expect(app.SigmaCalculatePareto).not.toHaveBeenCalled();
  });

  it.each([
    { name: 'dates', text: '2026-12-23,1.5\n2026-12-24,2.5\n', data: '1.5, 2.5', skipped: 2 },
    { name: 'decimal commas', text: '1,5;10\n2,5;20\n', data: '10, 20', skipped: 2 },
    { name: 'a header and blanks', text: 'Width,Height\n1,\n2,\n', data: '1, 2', skipped: 2 },
  ])('imports no part of a text cell from a file with $name', async ({ text, data, skipped }) => {
    const ui = await open('measure');
    const input = ui.container.querySelector<HTMLInputElement>('input[type="file"]')!;
    await fireEvent.change(input, { target: { files: [new File([text], 'data.csv')] } });
    await waitFor(() => expect(toasts).toContain(
      `Imported 2 values from data.csv; skipped ${skipped} cells that are not numbers`));
    expect(ui.getByLabelText<HTMLTextAreaElement>(/^Dataset/).value).toBe(data);
  });

  it('never shows the results of an earlier dataset beside or after a new one', async () => {
    const ui = await open('measure');
    app.SigmaCalculateDescriptive.mockResolvedValueOnce({ mean: 10.111, std_dev: 0.5, count: 3 })
      .mockResolvedValueOnce({ mean: 5.222, std_dev: 0, count: 3 });
    app.SigmaCalculateCapability = vi.fn().mockResolvedValueOnce({ cp: 1.33, cpk: 1.22, sigma_level: 4, dpmo: 100 })
      .mockRejectedValueOnce(new Error('no variation'));
    const calculate = async (dataset: string) => {
      await fireEvent.input(ui.getByLabelText(/^Dataset/), { target: { value: dataset } });
      await fireEvent.click(ui.getByRole('button', { name: 'Calculate' }));
    };
    await fireEvent.input(ui.getByLabelText(/USL/), { target: { value: '12' } });
    await fireEvent.input(ui.getByLabelText(/LSL/), { target: { value: '8' } });
    await calculate('9, 10, 11');
    await ui.findByText('1.22');

    await calculate('5, 5, 5'); // the capability call fails
    await ui.findByText('5.222');
    await waitFor(() => expect(toasts).toContain('Calculation failed: Error: no variation'));
    expect(ui.queryByText('1.22')).toBeNull();

    await calculate('5, x');
    await waitFor(() => expect(toasts).toContain('"x" is not a number'));
    expect(ui.queryByText('5.222')).toBeNull();
  });

  it('removes the earlier Pareto chart when the new entry is refused', async () => {
    const ui = await open('analyze');
    app.SigmaCalculatePareto.mockResolvedValueOnce([{ category: 'Scratch', count: 5, percentage: 100, cumulative_percentage: 100 }]);
    await fireEvent.input(ui.getByLabelText(/^Categories/), { target: { value: 'Scratch' } });
    await fireEvent.input(ui.getByLabelText(/^Counts/), { target: { value: '5' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Generate Pareto' }));
    await ui.findByText(/^Top cause:/);
    await fireEvent.input(ui.getByLabelText(/^Counts/), { target: { value: 'five' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Generate Pareto' }));
    await waitFor(() => expect(toasts).toContain('Count 1 is not a whole number'));
    expect(ui.queryByText(/^Top cause:/)).toBeNull();
  });

  it('draws a Pareto chart when a category name is entered twice', async () => {
    const ui = await open('analyze');
    app.SigmaCalculatePareto.mockResolvedValueOnce([
      { category: 'Dent', count: 5, percentage: 62.5, cumulative_percentage: 62.5 },
      { category: 'Dent', count: 3, percentage: 37.5, cumulative_percentage: 100 },
    ]);
    await fireEvent.input(ui.getByLabelText(/^Categories/), { target: { value: 'Dent, Dent' } });
    await fireEvent.input(ui.getByLabelText(/^Counts/), { target: { value: '5, 3' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Generate Pareto' }));
    expect(await ui.findByText(/Dent: 5 \(62\.5%\)/)).toBeInTheDocument();
    expect(ui.getByText(/Dent: 3 \(37\.5%\)/)).toBeInTheDocument();
  });

  it('says why there is no capability when the upper limit is not above the lower one', async () => {
    const ui = await open('measure');
    app.SigmaCalculateDescriptive.mockResolvedValueOnce({ mean: 10.111, std_dev: 0.5, count: 3 });
    app.SigmaCalculateCapability = vi.fn();
    await fireEvent.input(ui.getByLabelText(/^Dataset/), { target: { value: '9, 10, 11' } });
    await fireEvent.input(ui.getByLabelText(/USL/), { target: { value: '8' } });
    await fireEvent.input(ui.getByLabelText(/LSL/), { target: { value: '12' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Calculate' }));
    await waitFor(() => expect(toasts).toContain('No capability: the upper limit must be above the lower limit'));
    expect(ui.getByText('10.111')).toBeInTheDocument();
    expect(app.SigmaCalculateCapability).not.toHaveBeenCalled();
  });
});

// The charter and the Fishbone are saved whole. A blank form after a failed
// load would replace what is stored.
describe('SigmaProjectView parts that could not be loaded', () => {
  const inPhase = (phase: string) => {
    const project = app.SigmaGetProject;
    app.SigmaGetProject = vi.fn(async () => ({ ...(await project()), phase }));
  };

  it('offers no Fishbone to save until a retry loads it', async () => {
    inPhase('analyze');
    app.SigmaGetFishbone = vi.fn()
      .mockRejectedValueOnce(new Error('fishbone is damaged'))
      .mockResolvedValueOnce({ problem_statement: 'Late orders', branches: [] });
    const ui = render(SigmaProjectView);

    expect(await ui.findByRole('alert')).toHaveTextContent('fishbone is damaged');
    expect(ui.queryByRole('button', { name: /save/i })).toBeNull();

    await fireEvent.click(ui.getByRole('button', { name: 'Retry' }));
    expect(await ui.findByDisplayValue('Late orders')).toBeInTheDocument();
    expect(ui.queryByRole('alert')).toBeNull();
  });

  it('offers no Fishbone to save while the retry is still reading it', async () => {
    inPhase('analyze');
    let finish!: (value: unknown) => void;
    app.SigmaGetFishbone = vi.fn()
      .mockRejectedValueOnce(new Error('disk is busy'))
      .mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const ui = render(SigmaProjectView);
    await fireEvent.click(await ui.findByRole('button', { name: 'Retry' }));

    await waitFor(() => expect(ui.queryByRole('alert')).toBeNull());
    expect(ui.queryByRole('button', { name: /save/i })).toBeNull();

    finish({ problem_statement: '', branches: [] });
    // An empty diagram starts with the usual categories.
    expect((await ui.findAllByText('Machine')).length).toBeGreaterThan(0);
  });

  it('still loads the Fishbone when the charter cannot be loaded', async () => {
    inPhase('analyze');
    app.SigmaGetCharter = vi.fn(async () => { throw new Error('charter is damaged'); });
    app.SigmaGetFishbone = vi.fn(async () => ({ problem_statement: 'Late orders', branches: [] }));
    const ui = render(SigmaProjectView);

    expect(await ui.findByDisplayValue('Late orders')).toBeInTheDocument();
  });

  it('says why there is no charter and keeps the other Define tools', async () => {
    app.SigmaGetCharter.mockRejectedValueOnce(new Error('charter is damaged'));
    app.SigmaGetSIPOC = vi.fn(async () => ({ project_id: 'sig-1', process_name: 'Order fulfilment', process_scope: '', start_trigger: '', end_trigger: '', elements: [] }));
    app.SigmaGetVoC = vi.fn(async () => ({ project_id: 'sig-1', entries: [] }));
    const ui = render(SigmaProjectView);

    expect(await ui.findByRole('alert')).toHaveTextContent('charter is damaged');
    expect(await ui.findByDisplayValue('Order fulfilment')).toBeInTheDocument();
    await fireEvent.click(ui.getByRole('button', { name: 'Retry' }));
    expect(await ui.findByRole('button', { name: 'Save Charter' })).toBeInTheDocument();
  });

  it('says why no project is shown and loads it on retry', async () => {
    app.SigmaGetProject.mockRejectedValueOnce(new Error('no project open'));
    const ui = render(SigmaProjectView);

    expect(await ui.findByRole('alert')).toHaveTextContent('no project open');
    await fireEvent.click(ui.getByRole('button', { name: 'Retry' }));
    expect(await ui.findByRole('heading', { name: 'Reduce Defect Rate' })).toBeInTheDocument();
  });

  it('keeps unsaved charter text when the customer needs are saved', async () => {
    app.SigmaGetSIPOC = vi.fn(async () => ({ project_id: 'sig-1', process_name: '', process_scope: '', start_trigger: '', end_trigger: '', elements: [] }));
    app.SigmaGetVoC = vi.fn(async () => ({ project_id: 'sig-1', entries: [] }));
    app.SigmaSaveVoC = vi.fn(async () => undefined);
    const ui = render(SigmaProjectView);
    const goal = await ui.findByLabelText('Goal Statement');
    await fireEvent.input(goal, { target: { value: 'Halve late orders' } });

    await waitFor(() => expect(ui.getAllByRole('button', { name: 'Save' })).toHaveLength(2));
    const statusReads = app.SigmaGetToolStatus.mock.calls.length;
    await fireEvent.click(ui.getAllByRole('button', { name: 'Save' })[1]);

    await waitFor(() => expect(app.SigmaGetToolStatus.mock.calls.length).toBe(statusReads + 1));
    expect(app.SigmaSaveVoC).toHaveBeenCalledTimes(1);
    expect(ui.getByLabelText('Goal Statement')).toHaveValue('Halve late orders');
  });
});

// Define passes with 6 of its 7 checks, and two of them need a sponsor and
// an "In Scope" item. The form had neither field, so no project could leave
// Define.
describe('SigmaProjectView charter sponsor and scope', () => {
  it('shows the stored values and saves what is typed, one scope item per line', async () => {
    const stored = await app.SigmaGetCharter();
    app.SigmaGetCharter = vi.fn(async () => ({ ...stored, sponsor: 'Ann', scope_in: ['Orders', 'Returns'], scope_out: ['Billing'] }));
    app.SigmaGetSIPOC = vi.fn(async () => ({ project_id: 'sig-1', process_name: '', process_scope: '', start_trigger: '', end_trigger: '', elements: [] }));
    app.SigmaGetVoC = vi.fn(async () => ({ project_id: 'sig-1', entries: [] }));
    app.SigmaSaveCharter = vi.fn(async () => undefined);
    const ui = render(SigmaProjectView);

    const sponsor = await ui.findByLabelText('Sponsor');
    const inScope = ui.getByLabelText('In Scope (one item per line)');
    const outOfScope = ui.getByLabelText('Out of Scope (one item per line)');
    expect(sponsor).toHaveValue('Ann');
    expect(inScope).toHaveValue('Orders\nReturns');
    expect(outOfScope).toHaveValue('Billing');

    await fireEvent.input(sponsor, { target: { value: 'Bea Jones' } });
    await fireEvent.input(inScope, { target: { value: ' Orders \n\nDelivery\n' } });
    await fireEvent.input(outOfScope, { target: { value: '' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Save Charter' }));

    await waitFor(() => expect(app.SigmaSaveCharter).toHaveBeenCalledTimes(1));
    expect(app.SigmaSaveCharter.mock.calls[0][0]).toMatchObject({
      sponsor: 'Bea Jones', scope_in: ['Orders', 'Delivery'], scope_out: [],
    });
  });
});

// Leaving the project or advancing its phase dropped unsaved text without
// asking, and advancing checked the stored text, not what was on screen.
describe('SigmaProjectView unsaved text', () => {
  let storedCharter: Record<string, unknown>;
  let phase: string;
  let ready: boolean;
  beforeEach(async () => {
    storedCharter = { ...(await app.SigmaGetCharter()), goal_statement: 'Stored goal' };
    phase = 'define';
    ready = true;
    session.view = 'sigma_project';
    const project = await app.SigmaGetProject();
    app.SigmaGetProject = vi.fn(async () => ({ ...project, phase }));
    app.SigmaGetCharter = vi.fn(async () => structuredClone(storedCharter));
    app.SigmaSaveCharter = vi.fn(async (next: Record<string, unknown>) => { storedCharter = structuredClone(next); });
    app.SigmaGetSIPOC = vi.fn(async () => ({ project_id: 'sig-1', process_name: '', process_scope: '', start_trigger: '', end_trigger: '', elements: [] }));
    app.SigmaSaveSIPOC = vi.fn(async () => undefined);
    app.SigmaGetVoC = vi.fn(async () => ({ project_id: 'sig-1', entries: [] }));
    app.SigmaCheckReadiness = vi.fn(async () => ({ score: 0, can_advance: ready, checks: [], missing_list: 'SIPOC Diagram' }));
    app.SigmaAdvancePhase = vi.fn(async (_id: string, _from: string, next: string) => { phase = next; });
  });

  async function typeGoal() {
    const ui = render(SigmaProjectView);
    const goal = await ui.findByLabelText('Goal Statement');
    expect(autosave.hasDirty()).toBe(false);
    await fireEvent.input(goal, { target: { value: 'Typed goal' } });
    return ui;
  }

  it('asks before leaving, and saves the charter with its scope', async () => {
    const ui = await typeGoal();
    await fireEvent.input(ui.getByLabelText('In Scope (one item per line)'), { target: { value: ' Orders \n\n' } });
    goto('sigma_dashboard');
    expect(session.view).toBe('sigma_project');
    app.SigmaSaveCharter.mockRejectedValueOnce(new Error('disk is full'));
    await saveAndContinueNavigation();
    expect(navigation.error).toBe('disk is full');

    await saveAndContinueNavigation();
    expect(storedCharter).toMatchObject({ project_id: 'sig-1', goal_statement: 'Typed goal', scope_in: ['Orders'] });
    expect(session.view).toBe('sigma_dashboard');
  });

  it('is saved before the phase is checked and advanced', async () => {
    const ui = await typeGoal();
    let checked: unknown;
    app.SigmaCheckReadiness.mockImplementationOnce(async () => {
      checked = storedCharter.goal_statement;
      return { score: 100, can_advance: true, checks: [], missing_list: '' };
    });
    await fireEvent.click(ui.getByRole('button', { name: 'Advance Phase →' }));
    expect(navigation.pending).not.toBeNull();
    expect(app.SigmaCheckReadiness).not.toHaveBeenCalled();

    await saveAndContinueNavigation();
    expect(checked).toBe('Typed goal');
    expect(app.SigmaAdvancePhase).toHaveBeenCalledWith('sig-1', 'define', 'measure');
    expect(await ui.findByText('Descriptive Statistics & Capability')).toBeInTheDocument();
    expect(session.view).toBe('sigma_project');
    expect(session.editingId).toBe('sig-1');
    expect(autosave.hasDirty()).toBe(false);
  });

  it.each([
    ['is refused', () => { ready = false; }],
    ['fails', () => { app.SigmaCheckReadiness.mockRejectedValueOnce(new Error('disk is busy')); }],
  ])('leaves the screen once discarded, also when the advance %s', async (_why, arrange) => {
    const ui = await typeGoal();
    arrange();
    await fireEvent.click(ui.getByRole('button', { name: 'Advance Phase →' }));
    await discardAndContinueNavigation();

    expect(app.SigmaSaveCharter).not.toHaveBeenCalled();
    expect(await ui.findByLabelText('Goal Statement')).toHaveValue('Stored goal');
    expect(autosave.hasDirty()).toBe(false);
  });

  // The report is made from what is stored, so it left typed text out
  // without a word (REL-88).
  it.each([
    ['saved', saveAndContinueNavigation, 'Typed goal'],
    ['discarded', discardAndContinueNavigation, 'Stored goal'],
  ])('is asked about before the report is exported, and %s first', async (_how, answer, goal) => {
    let exported: unknown;
    app.SigmaExportProjectReport = vi.fn(async () => { exported = storedCharter.goal_statement; return '/tmp/report.pdf'; });
    const ui = await typeGoal();
    await fireEvent.click(ui.getByRole('button', { name: 'Export Report' }));
    expect(navigation.pending).not.toBeNull();
    expect(app.SigmaExportProjectReport).not.toHaveBeenCalled();

    await answer();
    expect(app.SigmaExportProjectReport).toHaveBeenCalledTimes(1);
    expect(exported).toBe(goal);
    expect(await ui.findByLabelText('Goal Statement')).toHaveValue(goal);
    expect(autosave.hasDirty()).toBe(false);
    expect(session.view).toBe('sigma_project');
  });

  // The reload could read the charter before the save, and then show text
  // that is no longer the stored text.
  it('that is still being saved is stored before the phase is checked', async () => {
    ready = false;
    let store!: () => void;
    app.SigmaSaveCharter.mockImplementationOnce((next: Record<string, unknown>) => new Promise<void>((resolve) => {
      store = () => { storedCharter = structuredClone(next); resolve(); };
    }));
    const ui = await typeGoal();
    await fireEvent.click(ui.getByRole('button', { name: 'Save Charter' }));
    await fireEvent.click(ui.getByRole('button', { name: 'Advance Phase →' }));
    const advanced = discardAndContinueNavigation();
    await new Promise((resolve) => setTimeout(resolve));
    expect(app.SigmaCheckReadiness).not.toHaveBeenCalled();
    store();
    await advanced;
    expect(app.SigmaCheckReadiness).toHaveBeenCalledTimes(1);
    expect(await ui.findByLabelText('Goal Statement')).toHaveValue('Typed goal');
  });

  it('cannot be typed while the phase advances', async () => {
    let finish!: (value: unknown) => void;
    app.SigmaCheckReadiness.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const ui = render(SigmaProjectView);
    const goal = await ui.findByLabelText('Goal Statement');
    await fireEvent.click(ui.getByRole('button', { name: 'Advance Phase →' }));
    const main = goal.closest('main') as HTMLElement;
    expect(main.inert).toBe(true);
    finish({ score: 0, can_advance: false, checks: [], missing_list: 'SIPOC Diagram' });
    await waitFor(() => expect(main.inert).toBe(false));
  });

  it('does not bring back a user who left while the phase was being checked', async () => {
    let finish!: (value: unknown) => void;
    app.SigmaCheckReadiness.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const ui = render(SigmaProjectView);
    await ui.findByLabelText('Goal Statement');
    await fireEvent.click(ui.getByRole('button', { name: 'Advance Phase →' }));
    goto('sigma_dashboard');
    finish({ score: 0, can_advance: false, checks: [], missing_list: 'SIPOC Diagram' });
    await waitFor(() => expect((ui.container.querySelector('main') as HTMLElement).inert).toBe(false));
    await new Promise((resolve) => setTimeout(resolve));
    expect(session.view).toBe('sigma_dashboard');
  });

  it.each([
    { phase: 'analyze', button: 'Save Diagram', saves: 'SigmaSaveFishbone' },
    { phase: 'improve', button: 'Save', saves: 'SigmaSaveSolutions' },
    { phase: 'control', button: 'Save', saves: 'SigmaSaveControlPlan' },
  ])('shows the new tool status once the $phase tool is saved', async ({ phase, button, saves }) => {
    app.SigmaGetProject.mockResolvedValue({ id: 'sig-1', gopmgr_project_id: 'p1', title: 'T', belt_level: 'green', phase });
    app.SigmaGetSolutions = vi.fn(async () => []);
    app.SigmaGetControlPlan = vi.fn(async () => []);
    app[saves] = vi.fn(async () => undefined);
    app.SigmaGetToolStatus.mockImplementation(async () => ({
      phase,
      tools: [{ name: 'Tool', icon: '', status: app[saves].mock.calls.length ? 'completed' : 'not_started' }],
    }));
    const ui = render(SigmaProjectView);
    const save = await ui.findByRole('button', { name: button });
    expect(ui.queryByText(/Completed/)).toBeNull();

    await fireEvent.click(save);

    expect(await ui.findByText(/Completed/)).toBeInTheDocument();
  });

  it('shows the new tool status once the charter or the SIPOC is saved', async () => {
    const ui = await typeGoal();
    const reads = app.SigmaGetToolStatus.mock.calls.length;
    await fireEvent.click(ui.getByRole('button', { name: 'Save Charter' }));
    await waitFor(() => expect(app.SigmaGetToolStatus.mock.calls.length).toBe(reads + 1));
    await fireEvent.click((await ui.findAllByRole('button', { name: 'Save' }))[0]);
    await waitFor(() => expect(app.SigmaGetToolStatus.mock.calls.length).toBe(reads + 2));
    expect(app.SigmaSaveSIPOC).toHaveBeenCalledTimes(1);
  });
});

// The phase bar marked every phase before the one clicked as finished, while
// the page and the project stayed where they were.
describe('SigmaProjectView phases', () => {
  let phase: string;
  let fishbone: FishboneData;
  beforeEach(() => {
    session.view = 'sigma_project';
    phase = 'improve';
    fishbone = {
      problem_statement: 'Stored problem',
      branches: [{ category: 'Man', causes: [] }],
    };
    app.SigmaGetProject = vi.fn(async () => ({ id: 'sig-1', gopmgr_project_id: 'p1', title: 'T', belt_level: 'green', phase }));
    app.SigmaGetFishbone = vi.fn(async () => structuredClone(fishbone));
    app.SigmaSaveFishbone = vi.fn(async (_id: string, next: FishboneData) => { fishbone = structuredClone(next); });
    app.SigmaGetSolutions = vi.fn(async () => []);
    app.SigmaGetControlPlan = vi.fn(async () => []);
    app.SigmaCheckReadiness = vi.fn(async () => ({ score: 100, can_advance: true, checks: [], missing_list: '' }));
    app.SigmaAdvancePhase = vi.fn(async (_id: string, _from: string, next: string) => { phase = next; });
  });

  it('opens a finished phase, but none the project has not reached', async () => {
    const ui = render(SigmaProjectView);
    expect(await ui.findByRole('button', { name: 'Advance Phase →' })).toBeInTheDocument();
    expect(ui.getByRole('button', { name: /Control/ })).toBeDisabled();
    expect(ui.queryByRole('button', { name: /Improve.*finished/ })).toBeNull();

    await fireEvent.click(ui.getByRole('button', { name: /Define.*finished/ }));
    expect(await ui.findByLabelText('Goal Statement')).toBeInTheDocument();
    expect(app.SigmaGetToolStatus).toHaveBeenLastCalledWith('sig-1', 'define');
    // The gate is about the project's phase, not about the one looked at.
    expect(ui.queryByRole('button', { name: 'Advance Phase →' })).toBeNull();
    expect(ui.queryByRole('button', { name: /Improve.*finished/ })).toBeNull();

    await fireEvent.click(ui.getByRole('button', { name: 'Back to Improve' }));
    expect(await ui.findByRole('button', { name: 'Advance Phase →' })).toBeInTheDocument();
    expect(app.SigmaAdvancePhase).not.toHaveBeenCalled();
  });

  // The diagram's text is held by the project view, so what was discarded
  // came back with the phase, taken for the stored text.
  it('asks about unsaved text, and does not bring discarded text back', async () => {
    const ui = render(SigmaProjectView);
    await ui.findByRole('button', { name: 'Advance Phase →' });
    await fireEvent.click(ui.getByRole('button', { name: /Analyze/ }));
    await fireEvent.input(await ui.findByLabelText('Problem statement'), { target: { value: 'Typed problem' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Back to Improve' }));
    expect(navigation.pending).not.toBeNull();
    await discardAndContinueNavigation();
    expect(await ui.findByRole('button', { name: 'Advance Phase →' })).toBeInTheDocument();
    expect(app.SigmaSaveFishbone).not.toHaveBeenCalled();

    await fireEvent.click(ui.getByRole('button', { name: /Analyze/ }));
    expect(await ui.findByLabelText('Problem statement')).toHaveValue('Stored problem');
  });

  it('shows the phase it advanced to, without the checks of the one before', async () => {
    app.SigmaCheckReadiness.mockResolvedValue({
      score: 100, can_advance: true, checks: [{ name: 'Solution Selected', passed: true, message: '' }], missing_list: '',
    });
    const ui = render(SigmaProjectView);
    await fireEvent.click(await ui.findByRole('button', { name: 'Check Readiness' }));
    expect(await ui.findByText('Solution Selected')).toBeInTheDocument();
    await fireEvent.click(ui.getByRole('button', { name: 'Advance Phase →' }));
    expect(await ui.findByRole('button', { name: '+ Add Item' })).toBeInTheDocument();
    expect(ui.queryByText('Solution Selected')).toBeNull();
  });

  it('offers no next phase in the last one', async () => {
    phase = 'control';
    const ui = render(SigmaProjectView);
    await fireEvent.click(await ui.findByRole('button', { name: 'Check Readiness' }));
    expect(await ui.findByText(/last phase/)).toBeInTheDocument();
    expect(ui.queryByRole('button', { name: 'Advance Phase →' })).toBeNull();
    expect(ui.queryByText(/next phase/)).toBeNull();
  });
});
