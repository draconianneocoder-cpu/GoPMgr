// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import ScenarioChartEditor from './ScenarioChartEditor.svelte';
import { autosave } from '../../autosave.svelte';
import {
  cancelNavigation,
  navigation,
  requestNavigation,
  saveAndContinueNavigation,
  session,
} from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  session.editingId = 'sc-1';
  app = {
    GetScenarioChart: vi.fn(async () => ({
      id: 'sc-1',
      scenario_id: 'scn-1',
      project_id: 'p1',
      kind: 'what_if',
      source_chart_id: 'chart-1',
      source_baseline_id: '',
      title: 'Scenario A',
      data: '{}',
      config: '{}',
      baseline_data: '',
      created_at: '',
      updated_at: '',
    })),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  autosave.discardAll();
  cancelNavigation();
  navigation.saving = false;
  navigation.error = '';
  session.editingId = null;
});

// Added 2026-08-19 alongside migrating the header "&larr; Project Settings"
// nav link (previously a raw <button>) to the `nav` Button variant — see
// Button.svelte's `nav` branch comment (tier-3 deferred file, closed this
// cycle). Not independently fault-seeded on this file — relies on
// Button.test.ts's single shared seed; this file's own query resolving is
// proven by the assertion passing rather than throwing.
describe('ScenarioChartEditor migrated header "&larr; Project Settings" button', () => {
  it('Button variant="nav"', async () => {
    const { getByText } = render(ScenarioChartEditor);
    await waitFor(() => expect(app.GetScenarioChart).toHaveBeenCalled());

    const btn = getByText('← Project Settings');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('ScenarioChartEditor scenario context', () => {
  it('shows the scenario the chart belongs to', async () => {
    app.GetScenario = vi.fn(async () => ({
      id: 'scn-1', project_id: 'p1', name: 'Late vendor', source_baseline_id: '',
      description: 'Supplier slips two weeks', is_active: false, created_at: '', updated_at: '',
    }));
    const utils = render(ScenarioChartEditor);
    expect(await utils.findByText('Late vendor')).toBeInTheDocument();
    expect(utils.getByText('Supplier slips two weeks')).toBeInTheDocument();
    expect(app.GetScenario).toHaveBeenCalledWith('scn-1');
  });

  it('names the kind, the source chart and the source baseline', async () => {
    const stored = await app.GetScenarioChart();
    app.GetScenarioChart = vi.fn(async () => ({ ...stored, kind: 'cpm', source_baseline_id: 'base-1' }));
    app.ListChartKinds = vi.fn(async () => [{ kind: 'cpm', name: 'Critical Path Method' }]);
    app.ListChartSummaries = vi.fn(async () => [{ id: 'chart-1', title: 'Master schedule', kind: 'cpm' }]);
    app.ListScheduleBaselineSummaries = vi.fn(async () => [{ id: 'base-1', name: 'Approved plan', created_at: '2026-09-02T10:00:00Z' }]);
    const utils = render(ScenarioChartEditor);
    expect(await utils.findByText('Critical Path Method')).toBeInTheDocument();
    expect(await utils.findByText('Master schedule')).toBeInTheDocument();
    expect(await utils.findByText(/^Approved plan · .*2026/)).toBeInTheDocument();
  });

  it('says that a copy without a baseline cannot be compared', async () => {
    app.CompareScenarioChart = vi.fn(async () => ({}));
    const utils = render(ScenarioChartEditor);
    expect(await utils.findByText('Source baseline')).toBeInTheDocument();
    expect(utils.getByText('None')).toBeInTheDocument();
    await fireEvent.click(utils.getAllByRole('button', { name: 'Compare to baseline' })[0]);
    expect(await utils.findByText('This copy has no baseline to compare with.')).toBeInTheDocument();
  });

  it('still opens the chart when the scenario cannot be read', async () => {
    app.GetScenario = vi.fn(async () => {
      throw 'db: scenario not found';
    });
    const utils = render(ScenarioChartEditor);
    await waitFor(() => expect(app.GetScenario).toHaveBeenCalled());
    expect(await utils.findByText('Unavailable')).toBeInTheDocument();
    for (const save of utils.getAllByRole('button', { name: /Save scenario edits/i })) expect(save).toBeEnabled();
  });
});

// The editor's edits are protected by the shared unsaved-changes guard
// (P0 "Prevent silent editor data loss"): leaving asks first, and a save
// clears it even though the editor pretty-prints what was saved.
describe('ScenarioChartEditor unsaved changes', () => {
  async function openEditor() {
    app.SaveScenarioChart = vi.fn(async (chart: ScenarioChart) => chart);
    const utils = render(ScenarioChartEditor);
    const dataBox = (await utils.findByLabelText(/Scenario chart data JSON/i)) as HTMLTextAreaElement;
    session.view = 'scenario_chart';
    return { utils, dataBox };
  }

  it('asks before leaving with an unsaved edit, then saves it', async () => {
    const { dataBox } = await openEditor();
    await fireEvent.input(dataBox, { target: { value: '{"tasks":[1]}' } });

    requestNavigation('project_settings');
    expect(navigation.pending?.view).toBe('project_settings');
    expect(session.view).toBe('scenario_chart');

    await saveAndContinueNavigation();
    expect(app.SaveScenarioChart).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ id: 'sc-1', data: '{"tasks":[1]}' }),
    );
    expect(session.view).toBe('project_settings');
  });

  // The box shows the data with indentation, and the copy keeps the baseline
  // it was made with. Sending either would make a large copy impossible to
  // save (MI-4).
  it('sends the data without indentation and without the baseline', async () => {
    const stored = await app.GetScenarioChart();
    const data = '{"nodes":[{"id":"a","cost":9007199254740993}],"edges":[]}';
    app.GetScenarioChart = vi.fn(async () => ({ ...stored, data, baseline_data: '{"a":{"id":"a"}}' }));
    const { utils, dataBox } = await openEditor();
    expect(dataBox.value).toContain('\n      "cost": 9007199254740993\n');
    await fireEvent.input(dataBox, { target: { value: dataBox.value.replace('"id": "a"', '"id": "b"') } });
    await fireEvent.click(utils.getAllByRole('button', { name: /Save scenario edits/i })[0]);
    await utils.findByText('Saved.');
    const sent = app.SaveScenarioChart.mock.calls[0][0] as ScenarioChart;
    expect(sent.data).toBe(data.replace('"id":"a"', '"id":"b"'));
    expect(sent.baseline_data).toBe('');
  });

  it('says what to do when the copy is too large to save', async () => {
    const { utils, dataBox } = await openEditor();
    app.SaveScenarioChart = vi.fn(async () => { throw new Error('runtime request body exceeds 64 MiB'); });
    await fireEvent.input(dataBox, { target: { value: '{"tasks":[1]}' } });
    await fireEvent.click(utils.getAllByRole('button', { name: /Save scenario edits/i })[0]);
    expect(await utils.findByText(/This chart is too large to save/)).toHaveAttribute('role', 'alert');
    expect(dataBox.value).toBe('{"tasks":[1]}');
  });

  it('has nothing unsaved after a manual save that reformats the JSON and trims the title', async () => {
    const { utils, dataBox } = await openEditor();
    await fireEvent.input(dataBox, { target: { value: '{"tasks":[1]}' } });
    await fireEvent.input(utils.getByLabelText(/Scenario chart title/i), { target: { value: '  Scenario B  ' } });
    expect(autosave.hasDirty()).toBe(true);

    await fireEvent.click(utils.getAllByRole('button', { name: /Save scenario edits/i })[0]);
    await utils.findByText('Saved.');
    expect(app.SaveScenarioChart).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ title: 'Scenario B', data: '{"tasks":[1]}' }),
    );
    expect(dataBox.value).toBe('{\n  "tasks": [\n    1\n  ]\n}');
    expect(autosave.hasDirty()).toBe(false);

    requestNavigation('project_settings');
    expect(navigation.pending).toBeNull();
    await waitFor(() => expect(session.view).toBe('project_settings'));
  });

  // A save replaces the title, data and config with what was stored and
  // marks the editor clean, so text typed while it is in flight would be
  // lost without notice. The inputs are locked for that time instead.
  it('locks the inputs while a save is in flight', async () => {
    const { utils, dataBox } = await openEditor();
    let release!: (chart: ScenarioChart) => void;
    app.SaveScenarioChart = vi.fn((chart: ScenarioChart) => new Promise<ScenarioChart>((resolve) => {
      release = () => resolve(chart);
    }));
    await fireEvent.input(dataBox, { target: { value: '{"tasks":[1]}' } });
    const inputs = [
      utils.getByLabelText(/Scenario chart title/i),
      dataBox,
      utils.getByLabelText(/Scenario chart config JSON/i),
    ];

    await fireEvent.click(utils.getAllByRole('button', { name: /Save scenario edits/i })[0]);
    await waitFor(() => expect(app.SaveScenarioChart).toHaveBeenCalledTimes(1));
    for (const input of inputs) expect(input).toBeDisabled();

    release(app.SaveScenarioChart.mock.calls[0][0] as ScenarioChart);
    await utils.findByText('Saved.');
    for (const input of inputs) expect(input).toBeEnabled();
  });

  it('keeps the draft and says why when leaving with invalid JSON', async () => {
    const { dataBox } = await openEditor();
    await fireEvent.input(dataBox, { target: { value: '{"tasks":' } });

    requestNavigation('project_settings');
    await saveAndContinueNavigation();
    expect(navigation.error).toMatch(/^Scenario chart data is not valid JSON/);
    expect(navigation.pending?.view).toBe('project_settings');
    expect(session.view).toBe('scenario_chart');
    expect(app.SaveScenarioChart).not.toHaveBeenCalled();
    expect(dataBox.value).toBe('{"tasks":');
    expect(autosave.hasDirty()).toBe(true);
  });
});

describe('ScenarioChartEditor baseline comparison', () => {
  it('lists each task by title, and an untitled task by ID', async () => {
    app.CompareScenarioChart = vi.fn(async () => ({
      n_1: { task_id: 'n_1', task_title: 'Pour slab', start_var_days: 2, finish_var_days: 3 },
      n_2: { task_id: 'n_2', start_var_days: 0, finish_var_days: 1 },
    }));
    const utils = render(ScenarioChartEditor);
    await utils.findByLabelText(/Scenario chart data JSON/i);
    await fireEvent.click(utils.getAllByRole('button', { name: 'Compare to baseline' })[0]);
    await utils.findByText('Pour slab');
    expect(utils.queryByText('n_1')).toBeNull();
    expect(utils.getByText('n_2')).toBeInTheDocument();
  });
});

// Compare and Promote read the stored chart, so they wait while the editor
// shows unsaved edits (owner decision 2026-11-24, "Disable until saved").
describe('ScenarioChartEditor comparison that ends after a save', () => {
  it('is dropped, because it describes the chart as it was before', async () => {
    let answer!: (variances: unknown) => void;
    app.CompareScenarioChart = vi.fn(() => new Promise((resolve) => { answer = resolve; }));
    app.SaveScenarioChart = vi.fn(async (chart: ScenarioChart) => chart);
    const utils = render(ScenarioChartEditor);
    const box = await utils.findByLabelText('Scenario chart data JSON');
    await fireEvent.click(utils.getAllByRole('button', { name: 'Compare to baseline' })[0]);
    await fireEvent.input(box, { target: { value: '{"tasks":[1]}' } });
    await fireEvent.click(utils.getAllByRole('button', { name: /Save scenario edits/i })[0]);
    await utils.findByText('Saved.');
    answer({ n_1: { task_id: 'n_1', task_title: 'Pour slab', start_var_days: 2, finish_var_days: 3 } });
    await waitFor(() => expect(utils.getAllByRole('button', { name: 'Compare to baseline' })[0]).toBeEnabled());
    expect(utils.queryByText('Pour slab')).toBeNull();
    expect(utils.getByText('Saved.')).toBeInTheDocument();
  });
});

describe('ScenarioChartEditor compare and promote with unsaved edits', () => {
  it('disables both until the edits are saved, then promotes the saved chart', async () => {
    app.SaveScenarioChart = vi.fn(async (chart: ScenarioChart) => chart);
    app.PromoteScenarioChartToBaseline = vi.fn(async (_id: string, name: string) => ({ name }));
    const utils = render(ScenarioChartEditor);
    const dataBox = await utils.findByLabelText(/Scenario chart data JSON/i);
    await fireEvent.input(utils.getByLabelText(/Promoted baseline name/i), { target: { value: 'Plan B' } });
    const promote = utils.getByRole('button', { name: 'Promote to baseline' });
    const compares = utils.getAllByRole('button', { name: 'Compare to baseline' });
    expect(promote).toBeEnabled();

    await fireEvent.input(dataBox, { target: { value: '{"tasks":[1]}' } });
    for (const button of [promote, ...compares]) {
      expect(button).toBeDisabled();
      expect(button).toHaveAccessibleDescription('Save your edits first. Compare and Promote use the saved chart.');
    }

    await fireEvent.click(utils.getAllByRole('button', { name: /Save scenario edits/i })[0]);
    await utils.findByText('Saved.');
    for (const button of [promote, ...compares]) expect(button).toBeEnabled();
    expect(utils.queryByText(/Save your edits first/)).toBeNull();

    await fireEvent.click(promote);
    await utils.findByText('Promoted Plan B.');
    expect(app.PromoteScenarioChartToBaseline).toHaveBeenCalledExactlyOnceWith('sc-1', 'Plan B');
    expect(app.SaveScenarioChart).toHaveBeenCalledBefore(app.PromoteScenarioChartToBaseline);
  });
});
