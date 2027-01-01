// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Every form that saves a whole record follows one rule when another window
// saved that record first (PROJ-10): nothing is overwritten unasked, what was
// typed stays, and the person chooses. StaleSave itself is tested in
// ../stale-save.test.ts, and the backend in internal/desktop/stale_save_test.go.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import type { Component } from 'svelte';

import { autosave } from '../autosave.svelte';
import { t } from '../i18n/i18n.svelte';
import { cancelNavigation, session } from '../session.svelte';
import ColumnManager from './agile/ColumnManager.svelte';
import SprintList from './agile/SprintList.svelte';
import WorkItemEditor from './agile/WorkItemEditor.svelte';
import CharterEditor from './documents/CharterEditor.svelte';
import ProjectSettings from './project/ProjectSettings.svelte';
import ScenarioChartEditor from './project/ScenarioChartEditor.svelte';
import StakeholderManager from './project/StakeholderManager.svelte';
import SigmaControlPlan from './sigma/SigmaControlPlan.svelte';
import SigmaProjectView from './sigma/SigmaProjectView.svelte';
import SigmaSIPOC from './sigma/SigmaSIPOC.svelte';
import SigmaSolutionMatrix from './sigma/SigmaSolutionMatrix.svelte';
import SigmaVoCCTQ from './sigma/SigmaVoCCTQ.svelte';

const desktopApiMock = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

type Json = Record<string, unknown>;
// A stored record: an object, or a list of them.
type Stored = Json | Json[];
type UI = ReturnType<typeof render>;

const day = (n: number) => `2026-12-01T00:00:${String(n).padStart(2, '0')}Z`;

// Store is the stored record, with the backend's check: a save has to start
// from the record as it is stored, known by its marker or by its content.
class Store {
  record: Stored | null;
  failNext = '';
  #changes = 1;
  constructor(record: Stored, readonly marker?: 'version' | 'updated_at', readonly notFound = '') {
    this.record = this.#mark(structuredClone(record));
  }
  #mark(record: Stored): Stored {
    if (!this.marker) return record;
    this.#changes += 1;
    return { ...record, [this.marker]: this.marker === 'version' ? this.#changes : day(this.#changes) };
  }
  get = async () => {
    if (!this.record) throw this.notFound;
    return structuredClone(this.record);
  };
  list = async () => (this.record ? [structuredClone(this.record)] : []);
  save = async (next: Stored, base?: unknown) => {
    const failure = this.failNext;
    this.failNext = '';
    if (failure) throw new Error(failure);
    if (!this.record) throw new Error(`this record was deleted in another window since you opened it, so your changes were not saved: ${this.notFound}`);
    const current = this.marker
      ? (next as Json)[this.marker] === (this.record as Json)[this.marker]
      : JSON.stringify(base) === JSON.stringify(this.record);
    if (!current) throw new Error('this record was changed in another window since you opened it, so your changes were not saved');
    this.record = this.#mark(structuredClone(next));
    return structuredClone(this.record);
  };
  // Another window's save.
  change(edit: (record: Stored) => void) {
    const next = structuredClone(this.record!);
    edit(next);
    this.record = this.#mark(next);
  }
}

interface Form {
  name: string;
  store: () => Store;
  api: (store: Store) => Json;
  component: unknown;
  props?: (store: Store) => Json;
  // Steps from the screen to the open form.
  open?: (ui: UI) => Promise<unknown>;
  field: string | RegExp;
  save: string | RegExp;
  set: (record: Stored, text: string) => void;
  get: (record: Stored | null) => string;
  // The form is not part of the unsaved-changes prompt.
  unguarded?: true;
  // Saving closes the form.
  closes?: true;
  deletable?: true;
}

const named = (key: string) => ({
  set: (record: Stored, text: string) => { (record as Json)[key] = text; },
  get: (record: Stored | null) => (record as Json)[key] as string,
});
const firstNamed = (key: string) => ({
  set: (record: Stored, text: string) => { (record as Json[])[0][key] = text; },
  get: (record: Stored | null) => (record as Json[])[0][key] as string,
});
const entriesOf = (record: Stored | null) => (record as { entries: Json[] }).entries;
const click = async (ui: UI, name: string | RegExp) => fireEvent.click(await ui.findByRole('button', { name }));
const tab = (name: string) => async (ui: UI) => fireEvent.click(await ui.findByRole('tab', { name }));

const project = { id: 'p1', name: 'First', owner: '', description: '', status: 'planning', phase: 'planning', methodology: '', country_code: 'US', time_zone: 'UTC', currency_code: 'USD' };
const sigmaProject = (phase: string) => async () => ({ id: 'sig-1', gopmgr_project_id: 'p1', title: 'T', belt_level: 'green', phase });
const sigmaApi = (phase: string): Json => ({
  SigmaGetProject: sigmaProject(phase),
  SigmaGetCharter: async () => ({ id: 'ch-1', project_id: 'sig-1', goal_statement: '', scope_in: [], scope_out: [], ctqs: [] }),
  SigmaGetFishbone: async () => ({ problem_statement: '', branches: [] }),
  SigmaGetToolStatus: async () => ({ phase, tools: [] }),
  SigmaGetSIPOC: async () => ({ project_id: 'sig-1', process_name: '', elements: [] }),
  SigmaGetVoC: async () => ({ project_id: 'sig-1', entries: [] }),
});
// Sigma saves name the project first.
const sigmaSave = (store: Store) => (_project: string, next: Stored, base: unknown) => store.save(next, base);
const settingsApi = (): Json => ({
  ListCalendarPolicies: async () => [], GetProjectMeta: async () => ({ ...project }), GetSettings: async () => ({ export_theme: 'modern' }),
  ListFonts: async () => [], GetDefaultFont: async () => '', ListResourceCalendars: async () => [], ListChartSummaries: async () => [],
  ListScheduleBaselineSummaries: async () => [], ListScenarios: async () => [], ListScenarioCharts: async () => [],
});
const scenario = { id: 'sc-1', project_id: 'p1', name: 'First', source_baseline_id: '', description: '', is_active: false, created_at: day(0) };
const scenarioChart = {
  id: 'scc-1', scenario_id: 'sc-1', project_id: 'p1', kind: 'cpm', source_chart_id: 'c1', source_baseline_id: '',
  title: 'First', data: '{}', config: '{}', baseline_data: '', created_at: day(0),
};

const forms: Form[] = [
  {
    name: 'document', component: CharterEditor, field: 'Title', save: 'Save', ...named('title'), deletable: true,
    store: () => new Store({ id: 'd1', project_id: 'p1', kind: 'charter', title: 'First', content: '{}', template_id: '', status: 'draft', created_at: '', updated_at: '' }, 'version', 'db: document not found'),
    api: (s) => ({
      GetDocument: s.get, SaveDocument: s.save, GetProjectMeta: async () => ({ ...project }),
      ListDocumentKinds: async () => [{ kind: 'charter', name: 'Charter', phase: 'initiate', description: '', fields: [] }],
    }),
  },
  {
    name: 'stakeholder', component: StakeholderManager, field: 'Name', save: 'Save', ...named('name'), closes: true, deletable: true,
    store: () => new Store({ id: 'sh-1', project_id: 'p1', name: 'First', role: '', organisation: '', email: '', phone: '', category: 'team', availability: 1, hourly_rate: 1, hourly_rate_minor_units: 100, contract_value: 0, contract_value_minor_units: 0, notes: '', created_at: day(0) }, 'updated_at'),
    api: (s) => ({ ListStakeholders: s.list, SaveStakeholder: s.save }),
    open: (ui) => click(ui, /First/),
  },
  {
    name: 'work item', component: WorkItemEditor, field: 'Title', save: 'Save', ...named('title'), closes: true, deletable: true,
    store: () => new Store({ id: 'wi-1', project_id: 'p1', type: 'story', title: 'First', description: '', state: 'todo', points: 0, assignee: '', sprint_id: '', priority: 'medium', order_idx: 0, created_at: day(0) }, 'updated_at', 'agile: work item not found'),
    api: (s) => ({ GetWorkItem: s.get, SaveWorkItem: s.save }),
    props: (s) => ({ item: structuredClone(s.record), onSaved: () => undefined, onClose: () => undefined, onDeleted: () => undefined }),
  },
  {
    name: 'sprint', component: SprintList, field: /name/i, save: 'Save', ...named('name'), closes: true, deletable: true,
    store: () => new Store({ id: 'sp-1', project_id: 'p1', name: 'First', goal: '', status: 'planning', start_date: '2026-12-01', end_date: '2026-12-14', capacity: 5, created_at: day(0) }),
    api: (s) => ({ ListSprints: s.list, SaveSprint: s.save, ListWorkItems: async () => [] }),
    open: (ui) => click(ui, /First/),
  },
  {
    name: 'board column', component: ColumnManager, field: 'Column 1 name', save: /save columns/i, ...named('name'),
    store: () => new Store({ id: 'todo', board_id: 'b1', name: 'First', order_idx: 0, wip_limit: 0 }),
    api: (s) => ({ EnsureDefaultBoard: async () => ({ board: { id: 'b1' }, columns: await s.list() }), SaveColumn: s.save }),
    props: (s) => ({ boardId: 'b1', columns: [structuredClone(s.record)], itemCounts: {}, onchange: () => undefined, onclose: () => undefined }),
  },
  {
    name: 'project', component: ProjectSettings, field: 'Project name', save: 'Save details', ...named('name'),
    store: () => new Store(project, 'updated_at'),
    api: (s) => ({ ...settingsApi(), GetProjectMeta: s.get, UpdateProjectMeta: s.save }),
  },
  {
    name: 'export settings', component: ProjectSettings, field: /GnuPG key ID/, save: 'Save export settings', ...named('gpg_key_id'), unguarded: true,
    store: () => new Store({ default_password: '', export_theme: 'modern', auto_repair: true, cert_path: '', signature_enabled: true, signature_method: 'gpg', gpg_key_id: 'First', default_font: '', agile_enabled: false, timestamp_enabled: false, tsa_endpoint: '', tsa_policy_oid: '', tsa_root_cert_path: '', compliance_mode: false }),
    api: (s) => ({ ...settingsApi(), GetSettings: s.get, SaveSettings: s.save }),
    open: tab('Exports & Signing'),
  },
  {
    name: 'resource calendar', component: ProjectSettings, field: 'Calendar name', save: 'Update calendar', ...named('name'), unguarded: true, closes: true, deletable: true,
    store: () => new Store({ id: 'rc-1', project_id: 'p1', name: 'First', resource: 'Ann', default_capacity: 1, weekly_capacity: {}, overrides: [], skill_tags: [], notes: {}, created_at: day(0) }, 'updated_at'),
    api: (s) => ({ ...settingsApi(), ListResourceCalendars: s.list, SaveResourceCalendar: s.save }),
    open: async (ui) => { await tab('Resources')(ui); await click(ui, 'Edit'); },
  },
  {
    name: 'scenario', component: ProjectSettings, field: 'Scenario name', save: 'Update scenario', ...named('name'), unguarded: true, closes: true, deletable: true,
    store: () => new Store(scenario, 'updated_at'),
    api: (s) => ({ ...settingsApi(), ListScenarios: s.list, SaveScenario: s.save }),
    open: async (ui) => { await tab('Scenarios')(ui); await click(ui, 'Edit'); },
  },
  {
    name: 'scenario chart in the settings', component: ProjectSettings, field: 'Scenario chart title', save: 'Save scenario edits', ...named('title'), unguarded: true, closes: true, deletable: true,
    store: () => new Store(scenarioChart, 'updated_at', 'db: scenario chart not found'),
    api: (s) => ({
      ...settingsApi(), ListScenarios: async () => [{ ...scenario, name: 'What if', updated_at: day(0) }], ListScenarioCharts: s.list,
      GetScenarioChart: s.get, SaveScenarioChart: s.save,
    }),
    open: async (ui) => { await tab('Scenarios')(ui); await ui.findByText('First'); await fireEvent.click((await ui.findAllByRole('button', { name: 'Edit' })).at(-1)!); },
  },
  {
    name: 'scenario chart', component: ScenarioChartEditor, field: 'Scenario chart title', save: 'Save scenario edits', ...named('title'), deletable: true,
    store: () => new Store(scenarioChart, 'updated_at', 'db: scenario chart not found'),
    api: (s) => ({ GetScenarioChart: s.get, SaveScenarioChart: s.save }),
  },
  {
    name: 'charter', component: SigmaProjectView, field: 'Goal Statement', save: /save charter/i, ...named('goal_statement'),
    store: () => new Store({ id: 'ch-1', project_id: 'sig-1', problem_statement: '', business_case: '', goal_statement: 'First', scope_in: [], scope_out: [], ctqs: [], sponsor: '', updated_at: '' }),
    api: (s) => ({ ...sigmaApi('define'), SigmaGetCharter: s.get, SigmaSaveCharter: s.save }),
  },
  {
    name: 'fishbone diagram', component: SigmaProjectView, field: 'Problem statement', save: 'Save Diagram', ...named('problem_statement'),
    // Never saved: the screen fills in the usual branches, the store has none.
    store: () => new Store({ problem_statement: 'First', branches: null }),
    api: (s) => ({ ...sigmaApi('analyze'), SigmaGetFishbone: s.get, SigmaSaveFishbone: sigmaSave(s) }),
  },
  {
    name: 'solutions', component: SigmaSolutionMatrix, field: 'Description for Fixture', save: 'Save', ...firstNamed('description'),
    store: () => new Store([{ id: 'sol-1', title: 'Fixture', description: 'First', impact: 8, effort: 3, risk: 2, cost: 0, selected: false, status: 'pilot' }]),
    api: (s) => ({ GetProjectMeta: async () => ({ ...project }), SigmaGetSolutions: s.get, SigmaSaveSolutions: sigmaSave(s) }),
    props: () => ({ projectID: 's1' }),
  },
  {
    name: 'control plan', component: SigmaControlPlan, field: /process step/i, save: 'Save', ...firstNamed('process_step'),
    store: () => new Store([{ id: 'cp-1', process_step: 'First', metric: '', specification: '', measurement_method: '', frequency: '', owner: '', response_plan: '' }]),
    api: (s) => ({ SigmaGetControlPlan: s.get, SigmaSaveControlPlan: sigmaSave(s) }),
    props: () => ({ projectID: 's1' }),
  },
  {
    name: 'SIPOC', component: SigmaSIPOC, field: 'Process Name', save: 'Save', ...named('process_name'),
    store: () => new Store({ project_id: 's1', process_name: 'First', process_scope: '', start_trigger: '', end_trigger: '', elements: null }),
    api: (s) => ({ SigmaGetSIPOC: s.get, SigmaSaveSIPOC: sigmaSave(s) }),
    props: () => ({ projectID: 's1' }),
  },
  {
    name: 'voice of the customer', component: SigmaVoCCTQ, field: /customer need/i, save: 'Save',
    set: (r, text) => { entriesOf(r)[0].customer_need = text; }, get: (r) => entriesOf(r)[0].customer_need as string,
    store: () => new Store({ project_id: 's1', entries: [{ id: 'v1', customer_need: 'First', ctq: '', lower_spec: 0, upper_spec: 0, measurement: '', data_collection: '', priority: 3, source: '' }] }),
    api: (s) => ({ SigmaGetVoC: s.get, SigmaSaveVoC: sigmaSave(s) }),
    props: () => ({ projectID: 's1' }),
  },
];

beforeEach(() => {
  session.project = { ...project } as unknown as typeof session.project;
  session.editingId = 'x1';
});
afterEach(() => {
  cleanup();
  autosave.discardAll();
  cancelNavigation();
  session.project = null;
  session.editingId = null;
});

async function openForm(form: Form) {
  const store = form.store();
  desktopApiMock.current = form.api(store);
  const ui = render(form.component as Component<Json>, { props: form.props?.(store) ?? {} });
  await form.open?.(ui);
  const field = () => ui.findByLabelText(form.field);
  await waitFor(async () => expect(await field()).toHaveValue('First'));
  const type = async (text: string) => fireEvent.input(await field(), { target: { value: text } });
  const save = async () => fireEvent.click((await ui.findAllByRole('button', { name: form.save }))[0]);
  return { store, ui, field, type, save };
}

describe.each(forms)('a $name that another window saved first', (form) => {
  async function refusedForm() {
    const opened = await openForm(form);
    opened.store.change((record) => form.set(record, 'Theirs'));
    await opened.type('Mine');
    await opened.save();
    expect(await opened.ui.findByText(t('staleSave.changed'))).toBeVisible();
    expect(await opened.field()).toHaveValue('Mine');
    expect(form.get(opened.store.record)).toBe('Theirs');
    return opened;
  }

  it('is not overwritten, and shows the stored one on Reload', async () => {
    const { store, ui, field, type, save } = await refusedForm();
    if (!form.unguarded) {
      expect(await autosave.saveAll()).toBe(false);
      expect(autosave.lastError).toBe(t('staleSave.held'));
      expect(form.get(store.record)).toBe('Theirs');
    }

    await click(ui, t('chartConflict.reload'));
    await waitFor(async () => expect(await field()).toHaveValue('Theirs'));
    await waitFor(() => expect(ui.queryByText(t('staleSave.changed'))).toBeNull());
    expect(autosave.hasDirty()).toBe(false);

    await type('Mine after all');
    await save();
    await waitFor(() => expect(form.get(store.record)).toBe('Mine after all'));
  });

  it('is replaced on Overwrite', async () => {
    const { store, ui } = await refusedForm();
    await click(ui, t('chartConflict.overwrite'));
    await waitFor(() => expect(form.get(store.record)).toBe('Mine'));
    await waitFor(() => expect(ui.queryByText(t('staleSave.changed'))).toBeNull());
    if (!form.closes) await waitFor(() => expect(autosave.hasDirty()).toBe(false));
  });

  it('says why an Overwrite failed, and keeps what was typed', async () => {
    const { store, ui, field } = await refusedForm();
    store.failNext = 'disk is full';
    await click(ui, t('chartConflict.overwrite'));
    expect(await ui.findByText(/disk is full/)).toBeVisible();
    expect(await field()).toHaveValue('Mine');
    expect(form.get(store.record)).toBe('Theirs');
  });
});

// A second save starts from the first one's result.
describe.each(forms.filter((form) => !form.closes))('a $name saved twice here', (form) => {
  it('is not refused', async () => {
    const { store, ui, type, save } = await openForm(form);
    for (const text of ['Once', 'Twice']) {
      await type(text);
      await save();
      await waitFor(() => expect(form.get(store.record)).toBe(text));
      await autosave.settle();
      await waitFor(async () => expect((await ui.findAllByRole('button', { name: form.save }))[0]).toBeInTheDocument());
    }
    expect(ui.queryByText(t('staleSave.changed'))).toBeNull();
  });
});

describe.each(forms.filter((form) => form.deletable))('a $name that another window deleted', (form) => {
  it('is not created again, and what was typed stays', async () => {
    const { store, ui, field, type, save } = await openForm(form);
    store.change((record) => form.set(record, 'Theirs'));
    await type('Mine');
    await save();
    expect(await ui.findByText(t('staleSave.changed'))).toBeVisible();
    store.record = null;
    await click(ui, t('chartConflict.reload'));
    expect(await ui.findByText(t('staleSave.deleted'))).toBeVisible();
    expect(ui.queryByRole('button', { name: t('chartConflict.overwrite') })).toBeNull();
    expect(await field()).toHaveValue('Mine');

    await save();
    expect(ui.getByText(t('staleSave.deleted'))).toBeVisible();
    expect(store.record).toBeNull();
  });
});
