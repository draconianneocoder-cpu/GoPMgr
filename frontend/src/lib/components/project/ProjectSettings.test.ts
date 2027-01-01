// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor, within } from '@testing-library/svelte';

import { autosave } from '../../autosave.svelte';
import { cancelNavigation, discardAndContinueNavigation, navigation, requestNavigation, saveAndContinueNavigation, session } from '../../session.svelte';
import ProjectSettings from './ProjectSettings.svelte';
import { expectExactText } from '../__test_harness__/exact-text';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

async function switchTab(
  container: HTMLElement,
  name: RegExp,
): Promise<void> {
  const tab = within(container).getByRole('tab', { name });
  await fireEvent.click(tab);
}

const timestampSettings = {
  default_password: '',
  export_theme: 'modern',
  auto_repair: true,
  cert_path: '/tmp/signer.p12',
  signature_enabled: true,
  signature_method: 'pades',
  gpg_key_id: '',
  timestamp_enabled: true,
  tsa_endpoint: 'https://tsa.example.test/timestamp',
  tsa_policy_oid: '1.3.6.1.4.1.55555.7',
  tsa_root_cert_path: '/tmp/tsa-root.pem',
  default_font: '',
  agile_enabled: false,
  compliance_mode: false,
};

let app: Record<string, ReturnType<typeof vi.fn>>;

function projectMeta(overrides: Partial<ProjectMeta> = {}): ProjectMeta {
  return {
    id: 'project-1', name: 'Convergence Project', owner: 'Original owner',
    description: 'Original description', industry: 'software', sub_category: '',
    methodology: 'scrum', country_code: 'US', time_zone: 'America/Chicago',
    status: 'planning', phase: 'planning', start_date: '', end_date: '',
    budget: '0.00', currency_code: 'USD', created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z', ...overrides,
  };
}

function pendingProjectSave() {
  let resolve!: (value: ProjectMeta) => void;
  let reject!: (reason: Error) => void;
  const promise = new Promise<ProjectMeta>((resolveSave, rejectSave) => {
    resolve = resolveSave;
    reject = rejectSave;
  });
  return { promise, resolve, reject };
}

beforeEach(() => {
  app = {
    ListCalendarPolicies: vi.fn(async () => []),
    GetProjectMeta: vi.fn(async () => ({
      id: 'project-1',
      name: 'Timestamped Project',
      description: '',
      industry: '',
      sub_category: '',
      methodology: '',
      country_code: 'US',
      time_zone: 'America/Chicago',
      status: 'planning',
      phase: 'planning',
    })),
    GetSettings: vi.fn(async () => ({ ...timestampSettings })),
    ListFonts: vi.fn(async () => []),
    GetDefaultFont: vi.fn(async () => ''),
    ListResourceCalendars: vi.fn(async () => []),
    ListChartSummaries: vi.fn(async () => []),
    ListScheduleBaselineSummaries: vi.fn(async () => []),
    ListScenarios: vi.fn(async () => []),
    SaveSettings: vi.fn(async (next: object) => next),
  };
  desktopApiMock.current = app;
  session.projectPath = null;
  session.project = null;
  session.view = 'login';
  cancelNavigation();
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  autosave.discardAll();
  cancelNavigation();
});

describe('project PAdES timestamp settings', () => {
  it('loads the opt-in endpoint, policy, and trust-root configuration', async () => {
    const { container, findByRole, getByLabelText } = render(ProjectSettings);
    await findByRole('tablist');
    await switchTab(container, /exports & signing/i);

    expect(
      await findByRole('checkbox', { name: /add an RFC 3161 timestamp/i }),
    ).toBeChecked();
    expect(getByLabelText(/timestamp authority HTTPS endpoint/i)).toHaveValue(
      'https://tsa.example.test/timestamp',
    );
    expect(getByLabelText(/TSA policy OID/i)).toHaveValue('1.3.6.1.4.1.55555.7');
  });

  it('never saves timestamping as enabled for a non-PAdES method', async () => {
    const { container, findByLabelText, findByRole, getByRole } = render(ProjectSettings);
    await findByRole('tablist');
    await switchTab(container, /exports & signing/i);
    const method = await findByLabelText(/document signing method/i);

    await fireEvent.change(method, { target: { value: 'gpg' } });
    await fireEvent.click(getByRole('button', { name: /save export settings/i }));

    await waitFor(() => expect(app.SaveSettings).toHaveBeenCalledOnce());
    expect(app.SaveSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        signature_method: 'gpg',
        timestamp_enabled: false,
        tsa_endpoint: 'https://tsa.example.test/timestamp',
      }),
      timestampSettings,
    );
  });
});

// SET-01: when the stored export and signing settings could not be read,
// the form showed defaults and Save wrote them over the real settings,
// clearing the certificate, timestamping and compliance mode. Saving now
// waits until the settings have loaded.
describe('export settings that failed to load', () => {
  it('does not save defaults over them, and saves normally after a retry', async () => {
    const stored = { ...timestampSettings, cert_path: '/keys/signer.p12', compliance_mode: true };
    app.GetSettings = vi.fn()
      .mockRejectedValueOnce(new Error('database is locked'))
      .mockImplementation(async () => ({ ...stored }));
    const { container, findByRole, findByText, getByRole } = render(ProjectSettings);
    await findByRole('tablist');
    await switchTab(container, /exports & signing/i);

    const message = await findByText(/Could not load the export and signing settings: database is locked/);
    expect(message.closest('[role="alert"]')).not.toBeNull();
    const save = getByRole('button', { name: /save export settings/i });
    expect(save).toBeDisabled();
    await fireEvent.click(save);
    expect(app.SaveSettings).not.toHaveBeenCalled();

    await fireEvent.click(getByRole('button', { name: /retry/i }));
    await waitFor(() => expect(save).toBeEnabled());
    await fireEvent.click(save);
    await waitFor(() => expect(app.SaveSettings).toHaveBeenCalledOnce());
    expect(app.SaveSettings).toHaveBeenCalledWith(
      expect.objectContaining({ cert_path: '/keys/signer.p12', compliance_mode: true, timestamp_enabled: true }),
      stored,
    );
  });
});

describe('values that must stay exactly as typed', () => {
  it('leaves paths, addresses and IDs for signing alone', async () => {
    const { container, findByRole, getByLabelText } = render(ProjectSettings);
    await findByRole('tablist');
    await switchTab(container, /exports & signing/i);
    await findByRole('checkbox', { name: /add an RFC 3161 timestamp/i });

    expectExactText(
      getByLabelText('Certificate path'),
      getByLabelText(/timestamp authority HTTPS endpoint/i),
      getByLabelText(/TSA policy OID/i),
      getByLabelText(/TSA trust root certificate/i),
    );
    await fireEvent.change(getByLabelText(/document signing method/i), { target: { value: 'gpg' } });
    expectExactText(getByLabelText(/GnuPG key ID/));
  });

  // The scheduler matches these letter for letter: "ana" and "Ana" are two people.
  it('leaves resource names and skill tags alone', async () => {
    const { container, findByLabelText, getByLabelText } = render(ProjectSettings);
    await findByLabelText(/project name/i);
    await switchTab(container, /^resources$/i);
    expectExactText(await findByLabelText('Resource'), getByLabelText('Skill tags'));
  });
});

describe('certificate file picker', () => {
  it('shows a picker failure instead of treating it as a cancel', async () => {
    app.ChooseCertFile = vi.fn(async () => {
      throw new Error('native file dialog is not ready');
    });
    const { container, findByRole, findByText, getAllByRole } = render(ProjectSettings);
    await findByRole('tablist');
    await switchTab(container, /exports & signing/i);
    await fireEvent.click(getAllByRole('button', { name: 'Browse…' })[0]);

    expect(await findByText('Could not open the file picker: native file dialog is not ready')).toBeInTheDocument();
  });
});

describe('schedule export', () => {
  it('announces why the schedule was not exported', async () => {
    app.ExportScheduleReportODT = vi.fn(async () => { throw new Error('the schedule was not exported: too large'); });
    const { container, findByRole, findByText, getByRole } = render(ProjectSettings);
    await findByRole('tablist');
    await switchTab(container, /exports/i);
    await fireEvent.click(getByRole('button', { name: 'Export ODT' }));
    expect(await findByText(/the schedule was not exported: too large/)).toHaveAttribute('role', 'alert');
  });
});

describe('tab wiring', () => {
  it('defaults to the General tab and hides the other tabs’ content', async () => {
    const { findByRole, queryByText } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });

    expect(await findByRole('textbox', { name: /project name/i })).toBeInTheDocument();
    expect(queryByText(/what-if scenarios/i)).not.toBeInTheDocument();
    expect(queryByText(/resource capacity/i)).not.toBeInTheDocument();
    expect(queryByText(/schedule reports/i)).not.toBeInTheDocument();
    expect(queryByText(/project backup/i)).not.toBeInTheDocument();
  });

  it('reveals each tab’s own content on switch and hides General’s', async () => {
    const { container, findByRole, findByText, queryByLabelText } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });

    await switchTab(container, /^scenarios$/i);
    expect(await findByText('What-if Scenarios')).toBeInTheDocument();
    expect(queryByLabelText(/project name/i)).not.toBeInTheDocument();

    await switchTab(container, /^resources$/i);
    expect(await findByText('Resource Capacity')).toBeInTheDocument();

    await switchTab(container, /exports & signing/i);
    expect(await findByText('Schedule Reports (CPM)')).toBeInTheDocument();
    expect(await findByText('Export & Signature Settings')).toBeInTheDocument();
    expect(await findByText('Document Font')).toBeInTheDocument();

    await switchTab(container, /data protection/i);
    expect(await findByText('Project Backup')).toBeInTheDocument();
    expect(await findByText('Database Encryption')).toBeInTheDocument();
  });

  it('preserves a Scenarios-tab draft across a tab switch away and back', async () => {
    const { container, findByLabelText, findByRole } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });

    await switchTab(container, /^scenarios$/i);
    const scenarioName = await findByLabelText(/scenario name/i);
    await fireEvent.input(scenarioName, { target: { value: 'Aggressive timeline' } });

    await switchTab(container, /^resources$/i);
    await switchTab(container, /^scenarios$/i);

    expect(await findByLabelText(/scenario name/i)).toHaveValue('Aggressive timeline');
  });
});

describe('methodology field', () => {
  it('renders an out-of-list current value as its own selectable option', async () => {
    app.GetProjectMeta = vi.fn(async () => ({
      id: 'project-1',
      name: 'Legacy Project',
      description: '',
      industry: 'software',
      sub_category: '',
      methodology: 'xp',
      country_code: 'US',
      time_zone: 'America/Chicago',
      status: 'planning',
      phase: 'planning',
    }));
    const { findByLabelText } = render(ProjectSettings);

    const methodology = (await findByLabelText(/methodology/i)) as HTMLSelectElement;
    expect(methodology).toHaveValue('xp');
    expect(within(methodology).getByText('xp (current)')).toBeInTheDocument();
  });

  it('clears methodology when Industry changes', async () => {
    app.GetProjectMeta = vi.fn(async () => ({
      id: 'project-1',
      name: 'Software Project',
      description: '',
      industry: 'software',
      sub_category: '',
      methodology: 'scrum',
      country_code: 'US',
      time_zone: 'America/Chicago',
      status: 'planning',
      phase: 'planning',
    }));
    const { findByLabelText } = render(ProjectSettings);

    const industry = await findByLabelText(/^industry$/i);
    const methodology = (await findByLabelText(/methodology/i)) as HTMLSelectElement;
    expect(methodology).toHaveValue('scrum');

    await fireEvent.change(industry, { target: { value: 'construction' } });

    expect(methodology).toHaveValue('');
  });

  it('reverting after an Industry change restores both industry and methodology as a selectable value', async () => {
    app.GetProjectMeta = vi.fn(async () => ({
      id: 'project-1',
      name: 'Software Project',
      description: '',
      industry: 'software',
      sub_category: '',
      methodology: 'scrum',
      country_code: 'US',
      time_zone: 'America/Chicago',
      status: 'planning',
      phase: 'planning',
    }));
    const { findByLabelText, findByRole } = render(ProjectSettings);

    const industry = (await findByLabelText(/^industry$/i)) as HTMLSelectElement;
    const methodology = (await findByLabelText(/methodology/i)) as HTMLSelectElement;
    await fireEvent.change(industry, { target: { value: 'construction' } });
    expect(methodology).toHaveValue('');

    const revertButton = await findByRole('button', { name: /revert details/i });
    await fireEvent.click(revertButton);

    expect(industry).toHaveValue('software');
    expect(methodology).toHaveValue('scrum');
    expect(within(methodology).getByRole('option', { name: 'Scrum' }).selected).toBe(true);
  });

  it('does not read as dirty on load when methodology is missing from the loaded project', async () => {
    app.GetProjectMeta = vi.fn(async () => ({
      id: 'project-1',
      name: 'Untagged Project',
      description: '',
      industry: 'software',
      sub_category: '',
      // methodology intentionally omitted, unlike a real db.Project JSON
      // payload (internal/db/project.go has no `omitempty` on this field)
      // -- this proves ProjectSettings.svelte's own onMount coercion
      // guards it regardless of what the caller sends.
      country_code: 'US',
      time_zone: 'America/Chicago',
      status: 'planning',
      phase: 'planning',
    }));
    const { findByRole } = render(ProjectSettings);

    await findByRole('tab', { name: /general/i });
    expect(await findByRole('button', { name: /^revert details$/i })).toBeDisabled();
    expect(await findByRole('button', { name: /^save details$/i })).toBeDisabled();
  });
});

describe('reporting currency', () => {
  it('defaults a legacy or stale response to USD and saves a supported selection', async () => {
    app.GetProjectMeta = vi.fn(async () => ({
      id: 'project-1',
      name: 'Currency Project',
      description: '',
      industry: '',
      sub_category: '',
      methodology: '',
      country_code: 'US',
      time_zone: 'America/Chicago',
      status: 'planning',
      phase: 'planning',
    }));
    app.UpdateProjectMeta = vi.fn(async (p: unknown) => p);
    const { findByLabelText, findByRole, findByText } = render(ProjectSettings);

    const currency = (await findByLabelText(/reporting currency/i)) as HTMLSelectElement;
    expect(currency).toHaveValue('USD');
    await fireEvent.change(currency, { target: { value: 'EUR' } });
    await fireEvent.click(await findByRole('button', { name: /^save details$/i }));

    await waitFor(() => expect(app.UpdateProjectMeta).toHaveBeenCalledOnce());
    expect(app.UpdateProjectMeta).toHaveBeenCalledWith(expect.objectContaining({ currency_code: 'EUR' }));
    expect(await findByLabelText(/reporting currency/i)).toHaveValue('EUR');
    expect(await findByText(/can change only while this project has no budget value, cost control entry, non-zero reserve balance, or approved cost control baseline/i)).toBeInTheDocument();
  });

	it('offers Japanese yen as an ordinary reporting currency (ADR-009)', async () => {
		app.GetProjectMeta = vi.fn(async () => ({
			id: 'project-1', name: 'Tokyo Project', description: '', industry: '', sub_category: '', methodology: '',
			country_code: 'JP', time_zone: 'Asia/Tokyo', status: 'planning', phase: 'planning', currency_code: 'USD',
		}));
		app.UpdateProjectMeta = vi.fn(async (p: unknown) => p);
		const { findByLabelText, findByRole, queryByText } = render(ProjectSettings);
		const currency = (await findByLabelText(/reporting currency/i)) as HTMLSelectElement;
		expect(within(currency).getByRole('option', { name: 'Japanese yen (JPY)' })).toBeInTheDocument();
		expect(within(currency).queryByRole('option', { name: /legacy|read-only/i })).toBeNull();
		await fireEvent.change(currency, { target: { value: 'JPY' } });
		await fireEvent.click(await findByRole('button', { name: /^save details$/i }));
		await waitFor(() => expect(app.UpdateProjectMeta).toHaveBeenCalledWith(expect.objectContaining({ currency_code: 'JPY' })));
		expect(queryByText(/cost control changes are disabled/i)).toBeNull();
	});

  it('restores a locked JPY currency after a rejected change', async () => {
    app.GetProjectMeta = vi.fn(async () => ({
      id: 'project-1', name: 'Locked JPY Project', description: '', industry: '', sub_category: '', methodology: '',
      country_code: 'JP', time_zone: 'Asia/Tokyo', status: 'planning', phase: 'planning', currency_code: 'JPY',
    }));
    app.UpdateProjectMeta = vi.fn(async () => {
      throw new Error('reporting currency cannot change after a Cost Control ledger entry');
    });
    const { findByLabelText, findByRole, findByText } = render(ProjectSettings);
    const currency = (await findByLabelText(/reporting currency/i)) as HTMLSelectElement;

    await fireEvent.change(currency, { target: { value: 'USD' } });
    await fireEvent.click(await findByRole('button', { name: /^save details$/i }));

    await findByText(/save failed:.*reporting currency cannot change/i);
    expect(currency).toHaveValue('JPY');
    expect(within(currency).getByRole('option', { name: 'Japanese yen (JPY)' })).toBeInTheDocument();
  });
});

describe('legacy Budget decimal transport', () => {
  it('submits an exact decimal string without a stale minor-unit field', async () => {
    app.GetProjectMeta = vi.fn(async () => ({
      id: 'project-1', name: 'Exact Budget Project', description: '', industry: '', sub_category: '', methodology: '',
      country_code: 'US', time_zone: 'America/Chicago', status: 'planning', phase: 'planning',
      budget: '90071992547409.91', currency_code: 'USD',
    }));
    app.UpdateProjectMeta = vi.fn(async (p: unknown) => p);
    const { container, findByRole } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });
    const budget = container.querySelector('input[inputmode="decimal"]');
    expect(budget).not.toBeNull();

    await fireEvent.input(budget!, { target: { value: '92233720368547758.07' } });
    await fireEvent.click(await findByRole('button', { name: /^save details$/i }));

    await waitFor(() => expect(app.UpdateProjectMeta).toHaveBeenCalledOnce());
    expect(app.UpdateProjectMeta).toHaveBeenCalledWith(expect.objectContaining({
      budget: '92233720368547758.07',
    }));
    expect((app.UpdateProjectMeta.mock.calls[0][0] as Record<string, unknown>).budget_minor_units).toBeUndefined();
  });
});

// Regression coverage for a defect found via packaged-GUI testing on
// 2026-08-18: saving metadata returns a fresh server-stamped
// `updated_at` (internal/db/project.go's UpsertProject). The shared
// navigation/native-close guard's "Save and continue" button routes through
// session.svelte's saveAndContinueNavigation -> autosave.saveAll(), which is
// a different path from this component's own "Save details" button (that
// one calls save() directly and never touches autosave's bookkeeping). A
// registered snapshot that included updated_at never converged on the
// guarded path, so "Save and continue" looped forever reporting "Changes
// were made while saving" even though nothing further was edited. See
// docs/beta-release-backlog.md's "Prevent silent editor data loss" row for
// the live reproduction (dirty ProjectSettings -> "<- Dashboard" -> Save and
// continue, twice, same error both times).
describe('guarded-navigation save convergence (updated_at exclusion)', () => {
  it('reports clean and completes the pending navigation after "Save and continue", despite a fresh updated_at', async () => {
    app.GetProjectMeta = vi.fn(async () => projectMeta());
    app.UpdateProjectMeta = vi.fn(async () =>
      projectMeta({ description: 'Edited description', updated_at: '2026-01-01T00:00:05Z' }),
    );

    const { findByLabelText, findByRole } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });
    // register() runs at the tail of onMount's async chain (after the
    // calendar/font/scenario/encryption loads) -- later than the fields
    // themselves render. Editing before it captures its baseline snapshot
    // would bake the edit into the "clean" baseline instead of testing it.
    await waitFor(() => expect(app.ListScenarios).toHaveBeenCalledOnce());

    const description = await findByLabelText(/description/i);
    await fireEvent.input(description, { target: { value: 'Edited description' } });
    expect(autosave.hasDirty()).toBe(true);

    session.view = 'project_settings';
    requestNavigation('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');

    await saveAndContinueNavigation();

    expect(app.UpdateProjectMeta).toHaveBeenCalledOnce();
    expect(autosave.hasDirty()).toBe(false);
    expect(navigation.pending).toBeNull();
    expect(navigation.error).toBe('');
    expect(session.view).toBe('dashboard');
  });

  it('stays dirty, and leaves navigation pending, if the user edits again while a slow save is in flight', async () => {
    app.GetProjectMeta = vi.fn(async () => projectMeta());
    const pending = pendingProjectSave();
    app.UpdateProjectMeta = vi.fn(() => pending.promise);
    session.project = projectMeta();

    const { findByLabelText, findByRole } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });
    await waitFor(() => expect(app.ListScenarios).toHaveBeenCalledOnce());

    const description = await findByLabelText(/description/i);
    await fireEvent.input(description, { target: { value: 'First edit' } });
    const budget = await findByLabelText(/^budget/i);
    await fireEvent.input(budget, { target: { value: '1' } });
    expect(autosave.hasDirty()).toBe(true);

    session.view = 'project_settings';
    requestNavigation('dashboard');
    const continuing = saveAndContinueNavigation();

    // A further edit lands while the save is still awaiting its response.
    await fireEvent.input(description, { target: { value: 'Second edit, made mid-save' } });
    pending.resolve(projectMeta({ description: 'First edit', budget: '1.00', updated_at: '2026-01-01T00:00:05Z' }));
    await continuing;

    expect(autosave.hasDirty()).toBe(true);
    expect(navigation.pending).not.toBeNull();
    expect(session.view).toBe('project_settings');
    expect(navigation.error).toMatch(/save again/i);
    // The data-loss assertion proper: the mid-save edit must survive, not
    // be silently overwritten by the first save's (now-stale) response.
    expect(description).toHaveValue('Second edit, made mid-save');
    expect(budget).toHaveValue('1.00');
    expect(session.project?.budget).toBe('1.00');
  });
});

describe('General Save recovery', () => {
  beforeEach(() => {
    app.GetProjectMeta = vi.fn(async () => projectMeta());
    app.ListCalendarPolicies = vi.fn(async () => [
      { country_code: 'US', name: 'United States', time_zones: ['America/Chicago'] },
      { country_code: 'CA', name: 'Canada', time_zones: ['America/Toronto'] },
    ]);
    session.project = projectMeta();
    session.view = 'project_settings';
  });

  async function readySettings() {
    const view = render(ProjectSettings);
    await waitFor(() => expect(app.ListScenarios).toHaveBeenCalledOnce());
    return view;
  }

  it('saves all General fields once and adopts the canonical response without a classification write', async () => {
    app.UpdateProjectMeta = vi.fn(async (submitted: ProjectMeta) => ({
      ...submitted, updated_at: '2026-01-02T00:00:00Z',
    }));
    const view = await readySettings();
    await fireEvent.input(view.getByLabelText(/project name/i), { target: { value: 'Revised project' } });
    await fireEvent.input(view.getByLabelText(/^owner$/i), { target: { value: 'Revised owner' } });
    await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Revised description' } });
    await fireEvent.change(view.getByLabelText(/^industry$/i), { target: { value: 'construction' } });
    await fireEvent.input(view.getByLabelText(/sub-category/i), { target: { value: 'Bridge' } });
    await fireEvent.change(view.getByLabelText(/business calendar policy/i), { target: { value: 'CA' } });
    await fireEvent.change(view.getByLabelText(/^status$/i), { target: { value: 'active' } });
    await fireEvent.input(view.getByLabelText(/^budget/i), { target: { value: '92233720368547758.07' } });
    await fireEvent.change(view.getByLabelText(/reporting currency/i), { target: { value: 'EUR' } });
    await fireEvent.click(view.getByRole('button', { name: /^save details$/i }));

    await view.findByText('Saved.');
    expect(app.UpdateProjectMeta).toHaveBeenCalledOnce();
    expect(app.UpdateProjectMeta).toHaveBeenCalledWith(projectMeta({
      name: 'Revised project', owner: 'Revised owner', description: 'Revised description',
      industry: 'construction', sub_category: 'Bridge', methodology: '', country_code: 'CA',
      time_zone: 'America/Toronto', status: 'active', budget: '92233720368547758.07', currency_code: 'EUR',
    }));
    expect(view.getByLabelText(/project name/i)).toHaveValue('Revised project');
    expect(view.getByRole('button', { name: /^revert details$/i })).toBeDisabled();
    expect(session.project).toEqual(projectMeta({
      name: 'Revised project', owner: 'Revised owner', description: 'Revised description',
      industry: 'construction', sub_category: 'Bridge', methodology: '', country_code: 'CA',
      time_zone: 'America/Toronto', status: 'active', budget: '92233720368547758.07', currency_code: 'EUR',
      updated_at: '2026-01-02T00:00:00Z',
    }));
  });

  it.each(['storage unavailable', 'project budget: amount is out of range'])(
    'retains submitted edits and the saved baseline after %s', async (message) => {
      app.UpdateProjectMeta = vi.fn().mockRejectedValue(new Error(message));
      const view = await readySettings();
      await fireEvent.input(view.getByLabelText(/project name/i), { target: { value: 'Keep my project name' } });
      await fireEvent.input(view.getByLabelText(/^budget/i), { target: { value: '92233720368547758.08' } });
      await fireEvent.click(view.getByRole('button', { name: /^save details$/i }));

      await view.findByText(`Save failed: Error: ${message}`);
      expect(view.getByLabelText(/project name/i)).toHaveValue('Keep my project name');
      expect(view.getByLabelText(/^budget/i)).toHaveValue('92233720368547758.08');
      expect(view.getByRole('button', { name: /^save details$/i })).toBeEnabled();
      expect(session.project).toEqual(projectMeta());
      expect(autosave.hasDirty()).toBe(true);
      await fireEvent.click(view.getByRole('button', { name: /^revert details$/i }));
      expect(view.getByLabelText(/project name/i)).toHaveValue('Convergence Project');
      expect(view.getByLabelText(/^budget/i)).toHaveValue('0.00');
      expect(autosave.hasDirty()).toBe(false);
    },
  );

  it('retains newer edits, including cleared fields, when an in-flight write fails', async () => {
    const pending = pendingProjectSave();
    app.UpdateProjectMeta = vi.fn(() => pending.promise);
    const view = await readySettings();
    await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Submitted description' } });
    await fireEvent.click(view.getByRole('button', { name: /^save details$/i }));
    try {
      await fireEvent.input(view.getByLabelText(/project name/i), { target: { value: '' } });
      await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Newer description' } });
      await fireEvent.input(view.getByLabelText(/^owner$/i), { target: { value: '' } });
      await fireEvent.input(view.getByLabelText(/^budget/i), { target: { value: '90071992547409.91' } });
      pending.reject(new Error('disk full'));
      await view.findByText(/save failed:.*disk full/i);

      expect(view.getByLabelText(/project name/i)).toHaveValue('');
      expect(view.getByLabelText(/^owner$/i)).toHaveValue('');
      expect(view.getByLabelText(/^description$/i)).toHaveValue('Newer description');
      expect(view.getByLabelText(/^budget/i)).toHaveValue('90071992547409.91');
      expect(session.project).toEqual(projectMeta());
      expect(autosave.hasDirty()).toBe(true);
    } finally {
      pending.resolve(projectMeta());
    }
  });

  it.each(['USD', 'JPY'])('restores confirmed %s but keeps other edits after a rejected currency change', async (currency) => {
    app.GetProjectMeta = vi.fn(async () => projectMeta({ currency_code: currency }));
    session.project = projectMeta({ currency_code: currency });
    const pending = pendingProjectSave();
    app.UpdateProjectMeta = vi.fn(() => pending.promise);
    const view = await readySettings();
    await fireEvent.change(view.getByLabelText(/reporting currency/i), { target: { value: 'EUR' } });
    await fireEvent.click(view.getByRole('button', { name: /^save details$/i }));
    try {
      await fireEvent.change(view.getByLabelText(/reporting currency/i), { target: { value: 'GBP' } });
      await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Keep this newer edit' } });
      pending.reject(new Error('currency is locked'));
      await view.findByText(/save failed:.*currency is locked/i);

      expect(view.getByLabelText(/reporting currency/i)).toHaveValue(currency);
      expect(view.getByLabelText(/^description$/i)).toHaveValue('Keep this newer edit');
      expect(session.project).toEqual(projectMeta({ currency_code: currency }));
      expect(autosave.hasDirty()).toBe(true);
    } finally {
      pending.resolve(projectMeta());
    }
  });

  it('blocks failed navigation, then retries the retained draft and leaves only after success', async () => {
    app.UpdateProjectMeta = vi.fn()
      .mockRejectedValueOnce(new Error('database busy'))
      .mockImplementation(async (submitted: ProjectMeta) => ({ ...submitted, updated_at: '2026-01-02T00:00:00Z' }));
    const view = await readySettings();
    await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Retry this draft' } });
    requestNavigation('dashboard');
    await saveAndContinueNavigation();

    expect(view.getByLabelText(/^description$/i)).toHaveValue('Retry this draft');
    expect(session.project).toEqual(projectMeta());
    expect(session.view).toBe('project_settings');
    expect(navigation.pending?.view).toBe('dashboard');
    expect(navigation.error).not.toBe('');
    expect(autosave.hasDirty()).toBe(true);

    await saveAndContinueNavigation();

    expect(app.UpdateProjectMeta).toHaveBeenCalledTimes(2);
    expect(app.UpdateProjectMeta.mock.calls[1][0]).toEqual(projectMeta({ description: 'Retry this draft' }));
    expect(session.project?.description).toBe('Retry this draft');
    expect(session.view).toBe('dashboard');
    expect(navigation.pending).toBeNull();
    expect(navigation.error).toBe('');
    expect(autosave.hasDirty()).toBe(false);
  });

  it('restores the most recently confirmed currency rather than the initial currency after a later failure', async () => {
    const confirmed = projectMeta({ currency_code: 'EUR', description: 'Confirmed edit', updated_at: '2026-01-02T00:00:00Z' });
    app.UpdateProjectMeta = vi.fn().mockResolvedValueOnce(confirmed).mockRejectedValueOnce(new Error('later failure'));
    const view = await readySettings();
    await fireEvent.change(view.getByLabelText(/reporting currency/i), { target: { value: 'EUR' } });
    await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Confirmed edit' } });
    await fireEvent.click(view.getByRole('button', { name: /^save details$/i }));
    await view.findByText('Saved.');

    await fireEvent.change(view.getByLabelText(/reporting currency/i), { target: { value: 'GBP' } });
    await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Keep the later edit' } });
    await fireEvent.click(view.getByRole('button', { name: /^save details$/i }));
    await view.findByText(/save failed:.*later failure/i);

    expect(view.getByLabelText(/reporting currency/i)).toHaveValue('EUR');
    expect(view.getByLabelText(/^description$/i)).toHaveValue('Keep the later edit');
    expect(session.project).toEqual(confirmed);
    await fireEvent.click(view.getByRole('button', { name: /^revert details$/i }));
    expect(view.getByLabelText(/^description$/i)).toHaveValue('Confirmed edit');
  });

  // "Save details" does not go through the guard, which used to go on
  // comparing with the text from before that save: typing the old text back
  // looked saved, and leaving dropped it without asking.
  it('asks about text typed back after "Save details", and not right after saving', async () => {
    app.UpdateProjectMeta = vi.fn(async (p: unknown) => ({
      ...(p as Record<string, unknown>), updated_at: '2026-01-01T00:00:05Z',
    }));
    const { findByLabelText, findByRole, findByText } = await readySettings();
    const description = (await findByLabelText(/description/i)) as HTMLTextAreaElement;
    const before = description.value;

    await fireEvent.input(description, { target: { value: 'Changed' } });
    await fireEvent.click(await findByRole('button', { name: /^save details$/i }));
    await findByText('Saved.');
    expect(autosave.hasDirty()).toBe(false);

    await fireEvent.input(description, { target: { value: before } });
    requestNavigation('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');
    expect(session.view).toBe('project_settings');
  });

  it('refuses a guarded save while a manual write is in flight', async () => {
    const pending = pendingProjectSave();
    app.UpdateProjectMeta = vi.fn(() => pending.promise);
    const view = await readySettings();
    await fireEvent.input(view.getByLabelText(/^description$/i), { target: { value: 'Single in-flight write' } });
    await fireEvent.click(view.getByRole('button', { name: /^save details$/i }));
    let continuing: Promise<void> | undefined;
    try {
      requestNavigation('dashboard');
      continuing = saveAndContinueNavigation();
      expect(app.UpdateProjectMeta).toHaveBeenCalledOnce();
      await continuing;
      expect(session.view).toBe('project_settings');
      expect(navigation.pending?.view).toBe('dashboard');
      expect(navigation.error).toMatch(/still being saved/i);
      expect(view.getByRole('button', { name: /saving details/i })).toBeDisabled();
      pending.resolve(projectMeta({ description: 'Single in-flight write' }));
      await view.findByText('Saved.');
    } finally {
      pending.resolve(projectMeta());
      await continuing;
    }
  });
});

// Added 2026-08-19 alongside migrating the header "&larr; Dashboard" nav
// link (previously a raw <button>) to the new `nav` Button variant.
describe('ProjectSettings migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const { getByText, findByRole } = render(ProjectSettings);
    await findByRole('tablist');

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

const COPY = '/tmp/gopmgr/plan.gopmgr.pre-encryption.bak';

describe('ProjectSettings opening tab', () => {
  it('opens a tab another screen asked for once, then General on later visits', async () => {
    session.settingsTab = 'protection';
    const first = render(ProjectSettings);
    expect(await within(first.container).findByRole('tab', { name: /Data Protection/i, selected: true })).toBeInTheDocument();
    expect(session.settingsTab).toBeNull();
    first.unmount();

    const second = render(ProjectSettings);
    expect(await within(second.container).findByRole('tab', { name: /General/i, selected: true })).toBeInTheDocument();
  });
});

describe('document font picker', () => {
  const plexSans = {
    name: 'IBM Plex Sans', category: 'sans', description: "IBM's open sans-serif.", license: 'OFL-1.1', origin: 'bundled', styles: [],
  };
  const plexJP = {
    name: 'IBM Plex Sans JP', category: 'sans',
    description: 'IBM Plex Sans for Japanese, with matching Latin text. Choose it for documents in Japanese.',
    license: 'OFL-1.1', origin: 'bundled', styles: [],
  };
  const imported = { name: 'Acme', category: 'user', description: 'User-imported font', license: 'user-supplied', origin: 'user', styles: [] };

  async function openExports() {
    app.ListFonts = vi.fn(async () => [plexSans, plexJP, imported]);
    app.GetDefaultFont = vi.fn(async () => 'IBM Plex Sans JP');
    const view = render(ProjectSettings);
    await view.findByRole('tablist');
    await switchTab(view.container, /exports & signing/i);
    const select = (await view.findByLabelText(/font family/i)) as HTMLSelectElement;
    await waitFor(() => expect(select.value).toBe('IBM Plex Sans JP'));
    return { ...view, select };
  }

  it('groups the fonts, marks the default, and describes the selected font', async () => {
    const { select, getByText } = await openExports();
    const groups = [...select.querySelectorAll('optgroup')].map((g) => [g.label, [...g.querySelectorAll('option')].map((o) => o.textContent)]);
    expect(groups).toEqual([
      ['Included with GoPMgr', ['IBM Plex Sans (default)', 'IBM Plex Sans JP']],
      ['Imported', ['Acme']],
    ]);
    const description = getByText(/Choose it for documents in Japanese/);
    expect(select.getAttribute('aria-describedby')).toBe(description.id);
  });

  // Reset clears the saved font; the backend then uses IBM Plex Sans, so the
  // picker shows it rather than a blank choice with no description.
  it('shows IBM Plex Sans after Reset defaults', async () => {
    const { select, getByRole, findByText } = await openExports();
    app.ResetProjectSettings = vi.fn(async () => ({ ...timestampSettings, default_font: '' }));

    await fireEvent.click(getByRole('button', { name: /reset defaults/i }));
    expect(app.ResetProjectSettings).not.toHaveBeenCalled();
    await fireEvent.click(within(getByRole('alertdialog')).getByRole('button', { name: 'Reset defaults' }));

    await findByText('Defaults restored.');
    expect(select.value).toBe('IBM Plex Sans');
    expect(select).toHaveAccessibleDescription("IBM's open sans-serif.");
    expect(getByRole('button', { name: /apply font/i })).toBeEnabled();
  });

  it('announces an import failure as an alert, and a success as a status', async () => {
    const { findByText, getByRole, queryByText } = await openExports();
    app.ImportFont = vi.fn(async () => {
      throw 'fonts: "Locked.ttf" can\'t be used in documents: its license doesn\'t allow embedding it in PDFs';
    });
    await fireEvent.click(getByRole('button', { name: /import font/i }));
    const failure = await findByText(/Import failed: fonts: "Locked\.ttf" can't be used in documents/);
    expect(failure.getAttribute('role')).toBe('alert');
    expect(failure.className).toContain('text-red-400');

    app.SetDefaultFont = vi.fn(async () => undefined);
    await fireEvent.click(getByRole('button', { name: /apply font/i }));
    const success = await findByText("This project's documents now use IBM Plex Sans JP.");
    expect(success.getAttribute('role')).toBe('status');
    expect(queryByText(/Import failed/)).toBeNull();
  });
});

describe('project backup and the signing certificate', () => {
  async function openProtection() {
    session.projectPath = '/projects/p/project.gopmgr';
    app.SecureArchive = vi.fn(async () => '/projects/p/GoPMgr_Archive.pmba');
    const utils = render(ProjectSettings);
    await waitFor(() => expect(app.GetSettings).toHaveBeenCalled());
    await switchTab(utils.container, /data protection/i);
    return utils;
  }

  it('leaves the certificate out unless the box is ticked, and asks again for the next backup', async () => {
    const { findByRole, getByRole } = await openProtection();
    const include = (await findByRole('checkbox', { name: /include my signing certificate file/i })) as HTMLInputElement;
    expect(include.checked).toBe(false);
    expect(include.getAttribute('aria-describedby')).toBe('backup-include-cert-help');
    expect(document.getElementById('backup-include-cert-help')?.textContent).toMatch(/private signing key/i);

    await fireEvent.click(getByRole('button', { name: /create backup/i }));
    await waitFor(() => expect(app.SecureArchive).toHaveBeenLastCalledWith('/projects/p/project.gopmgr', false));

    await fireEvent.click(include);
    await fireEvent.click(getByRole('button', { name: /create backup/i }));
    await waitFor(() => expect(app.SecureArchive).toHaveBeenLastCalledWith('/projects/p/project.gopmgr', true));
    await waitFor(() => expect(include.checked).toBe(false));

    await fireEvent.click(getByRole('button', { name: /create backup/i }));
    await waitFor(() => expect(app.SecureArchive).toHaveBeenCalledTimes(3));
    expect(app.SecureArchive).toHaveBeenLastCalledWith('/projects/p/project.gopmgr', false);
  });

  it('offers no certificate option when the project has no signing certificate', async () => {
    app.GetSettings = vi.fn(async () => ({ ...timestampSettings, cert_path: '' }));
    const { queryByRole, getByRole } = await openProtection();
    expect(queryByRole('checkbox', { name: /include my signing certificate file/i })).toBeNull();
    await fireEvent.click(getByRole('button', { name: /create backup/i }));
    await waitFor(() => expect(app.SecureArchive).toHaveBeenCalledWith('/projects/p/project.gopmgr', false));
  });
});

describe('deleting the unencrypted copy', () => {
  async function encryptedWithCopy(extra: Record<string, unknown> = {}) {
    Object.assign(app, {
      IsProjectEncrypted: vi.fn(async () => true),
      PlaintextCopyPath: vi.fn(async () => COPY),
      DeletePlaintextCopy: vi.fn(async () => COPY),
      ...extra,
    });
    session.projectPath = '/tmp/gopmgr/plan.gopmgr';
    const utils = render(ProjectSettings);
    await utils.findByRole('tab', { name: /data protection/i });
    await switchTab(utils.container, /data protection/i);
    return utils;
  }

  it('offers it for an open encrypted project that still has one, and not otherwise', async () => {
    let utils = await encryptedWithCopy();
    expect(await utils.findByRole('button', { name: 'Delete the unencrypted copy…' })).toBeInTheDocument();
    utils.unmount();
    utils = await encryptedWithCopy({ PlaintextCopyPath: vi.fn(async () => '') });
    await utils.findByText('Encrypted');
    expect(utils.queryByRole('button', { name: 'Delete the unencrypted copy…' })).not.toBeInTheDocument();
  });

  it('deletes it after confirmation and says so', async () => {
    const utils = await encryptedWithCopy();
    await fireEvent.click(await utils.findByRole('button', { name: 'Delete the unencrypted copy…' }));
    const dialog = await utils.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(COPY);
    expect(dialog).toHaveTextContent(/Secure Archive/);
    (app.PlaintextCopyPath as ReturnType<typeof vi.fn>).mockResolvedValue('');
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete the copy' }));

    expect(app.DeletePlaintextCopy).toHaveBeenCalledWith('/tmp/gopmgr/plan.gopmgr');
    const status = await utils.findByText('The unencrypted copy was deleted.');
    expect(status).toHaveFocus();
    expect(utils.queryByRole('button', { name: 'Delete the unencrypted copy…' })).not.toBeInTheDocument();
    expect(utils.queryByText(/The unencrypted copy was kept/)).not.toBeInTheDocument();
  });

  it('keeps the offer and says why when the copy could not be deleted', async () => {
    const utils = await encryptedWithCopy({
      DeletePlaintextCopy: vi.fn(async () => { throw new Error('the encrypted project failed its integrity check'); }),
    });
    await fireEvent.click(await utils.findByRole('button', { name: 'Delete the unencrypted copy…' }));
    await fireEvent.click(within(await utils.findByRole('alertdialog')).getByRole('button', { name: 'Delete the copy' }));

    expect(await utils.findByText('The unencrypted copy was kept: the encrypted project failed its integrity check')).toHaveAttribute('role', 'alert');
    expect(utils.getByRole('button', { name: 'Delete the unencrypted copy…' })).toBeInTheDocument();
  });

  it('never reports a refused deletion as done, even when the follow-up finds no copy', async () => {
    // The backend refuses when the project is no longer open, and then also
    // answers "no copy to offer": that must not read as "deleted".
    const utils = await encryptedWithCopy({
      DeletePlaintextCopy: vi.fn(async () => { throw new Error('open the encrypted project first'); }),
    });
    await fireEvent.click(await utils.findByRole('button', { name: 'Delete the unencrypted copy…' }));
    (app.PlaintextCopyPath as ReturnType<typeof vi.fn>).mockResolvedValue('');
    await fireEvent.click(within(await utils.findByRole('alertdialog')).getByRole('button', { name: 'Delete the copy' }));

    expect(await utils.findByText('The unencrypted copy was kept: open the encrypted project first')).toHaveAttribute('role', 'alert');
    expect(utils.queryByText('The unencrypted copy was deleted.')).not.toBeInTheDocument();
  });

  it('does nothing when the confirmation is cancelled', async () => {
    const utils = await encryptedWithCopy();
    await fireEvent.click(await utils.findByRole('button', { name: 'Delete the unencrypted copy…' }));
    await fireEvent.click(within(await utils.findByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect(app.DeletePlaintextCopy).not.toHaveBeenCalled();
    expect(utils.getByRole('button', { name: 'Delete the unencrypted copy…' })).toBeInTheDocument();
  });
});

describe('what-if scenarios', () => {
  it('adds a scenario, copies a chart into it, compares the copy and promotes it', async () => {
    const chart = { id: 'chart-1', kind: 'cpm', title: 'Plan', updated_at: '' };
    const copy = { ...chart, project_id: 'project-1', data: '{}', id: 'copy-1', scenario_id: 'scenario-1', source_chart_id: 'chart-1', source_baseline_id: 'base-1' };
    const scenarios: Record<string, unknown>[] = [];
    Object.assign(app, {
      ListChartKinds: vi.fn(async () => [{ kind: 'cpm', name: 'Critical Path Method' }]),
      ListChartSummaries: vi.fn(async () => [chart]),
      ListScheduleBaselineSummaries: vi.fn(async () => [{ id: 'base-1', name: 'Approved', created_at: '2026-09-02T10:00:00Z' }]),
      // The page may read the stored scenarios after the first one is saved.
      ListScenarios: vi.fn(async () => scenarios),
      ListScenarioCharts: vi.fn(async () => []),
      SaveScenario: vi.fn(async (s: Record<string, unknown>) => {
        scenarios.push({ ...s, id: 'scenario-1' });
        return scenarios[0];
      }),
      BranchScenarioChart: vi.fn(async () => copy),
      CompareScenarioChart: vi.fn(async () => ({ n_1: { task_id: 'n_1', task_title: 'Pour slab', start_var_days: 2, finish_var_days: 3 } })),
      PromoteScenarioChartToBaseline: vi.fn(async () => ({ id: 'base-2', chart_id: 'chart-1', name: 'Recovery plan' })),
    });
    const { container, findByLabelText, findByText, findByRole, getByLabelText, getByRole } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });
    await switchTab(container, /^scenarios$/i);

    await fireEvent.input(await findByLabelText('Scenario name'), { target: { value: ' Aggressive ' } });
    await fireEvent.click(getByRole('button', { name: 'Add scenario' }));
    await waitFor(() => expect(app.SaveScenario).toHaveBeenCalledWith(expect.objectContaining({ id: '', name: 'Aggressive' })));
    await findByText('Saved.');

    await waitFor(() => expect(getByLabelText('Baseline')).toHaveTextContent('Approved'));
    await fireEvent.change(getByLabelText('Baseline'), { target: { value: 'base-1' } });
    await fireEvent.click(getByRole('button', { name: 'Copy chart into scenario' }));
    await findByText('Copied chart into scenario.');
    expect(app.BranchScenarioChart).toHaveBeenCalledWith('scenario-1', 'chart-1', 'base-1');
    expect(getByRole('button', { name: 'Compare to baseline' }).closest('div')!.parentElement).toHaveTextContent('Critical Path Method · baseline: Approved');

    await fireEvent.click(getByRole('button', { name: 'Compare to baseline' }));
    expect(await findByText('Pour slab')).toBeInTheDocument();
    expect(app.CompareScenarioChart).toHaveBeenCalledWith('copy-1');

    await fireEvent.input(getByLabelText('Promoted baseline name'), { target: { value: 'Recovery plan' } });
    await fireEvent.click(getByRole('button', { name: 'Promote to baseline' }));
    await findByText('Promoted Recovery plan.');
    expect(app.PromoteScenarioChartToBaseline).toHaveBeenCalledWith('copy-1', 'Recovery plan');
  });

  // The list holds no contents, so a project with large copies opens lightly.
  it('loads a copy only when it is edited, and saves what was typed', async () => {
    const summary = { id: 'copy-1', scenario_id: 'scenario-1', source_baseline_id: '', kind: 'cpm', title: 'Plan' };
    const stored = { ...summary, project_id: 'project-1', source_chart_id: 'chart-1', data: '{\n  "nodes": []\n}', config: '{}', baseline_data: '{"a":{}}', created_at: '', updated_at: '' };
    Object.assign(app, {
      ListScenarios: vi.fn(async () => [{ id: 'scenario-1', name: 'Late vendor', is_active: false }]),
      ListScenarioCharts: vi.fn(async () => [summary]),
      GetScenarioChart: vi.fn().mockRejectedValueOnce(new Error('disk')).mockResolvedValue(stored),
      SaveScenarioChart: vi.fn(async (c: Record<string, unknown>) => ({ ...stored, title: c.title, data: c.data })),
    });
    const { container, findByLabelText, findByText, findByRole, getByLabelText, getByRole, queryByLabelText } = render(ProjectSettings);
    await findByRole('tab', { name: /general/i });
    await switchTab(container, /^scenarios$/i);
    const copy = within((await findByRole('button', { name: 'Compare to baseline' })).parentElement!);
    expect(app.GetScenarioChart).not.toHaveBeenCalled();

    await fireEvent.click(copy.getByRole('button', { name: 'Edit' }));
    expect(await findByText('Could not open the copy: disk')).toHaveAttribute('role', 'alert');
    expect(queryByLabelText('Scenario chart data JSON')).not.toBeInTheDocument();

    await fireEvent.click(copy.getByRole('button', { name: 'Edit' }));
    expect(await findByLabelText('Scenario chart data JSON')).toHaveValue('{\n  "nodes": []\n}');
    await fireEvent.input(getByLabelText('Scenario chart title'), { target: { value: ' Faster ' } });
    await fireEvent.input(getByLabelText('Scenario chart data JSON'), { target: { value: '{\n  "nodes": [1]\n}\n' } });
    await fireEvent.click(getByRole('button', { name: 'Save scenario edits' }));
    await findByText('Scenario edits saved.');
    expect(app.SaveScenarioChart).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ id: 'copy-1', title: 'Faster', data: '{"nodes":[1]}', config: '{}', baseline_data: '' }),
    );
    expect(await findByText('Faster')).toBeInTheDocument();
  });

  it('drops a comparison that ends after the copy was changed', async () => {
    const summary = { id: 'copy-1', scenario_id: 'scenario-1', source_baseline_id: 'base-1', kind: 'cpm', title: 'Plan' };
    const stored = { ...summary, project_id: 'project-1', source_chart_id: 'chart-1', data: '{}', config: '{}', baseline_data: '', created_at: '', updated_at: '' };
    let answer!: (variances: unknown) => void;
    Object.assign(app, {
      ListScenarios: vi.fn(async () => [{ id: 'scenario-1', name: 'Late vendor', is_active: false }]),
      ListScenarioCharts: vi.fn(async () => [summary]),
      GetScenarioChart: vi.fn(async () => stored),
      CompareScenarioChart: vi.fn(() => new Promise((resolve) => { answer = resolve; })),
      SaveScenarioChart: vi.fn(async (c: Record<string, unknown>) => ({ ...stored, title: c.title })),
    });
    const ui = render(ProjectSettings);
    await ui.findByRole('tab', { name: /general/i });
    await switchTab(ui.container, /^scenarios$/i);
    await fireEvent.click(await ui.findByRole('button', { name: 'Compare to baseline' }));
    await fireEvent.click(within(ui.getByRole('button', { name: 'Comparing…' }).parentElement!).getByRole('button', { name: 'Edit' }));
    await fireEvent.input(await ui.findByLabelText('Scenario chart title'), { target: { value: 'Faster' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Save scenario edits' }));
    await ui.findByText('Scenario edits saved.');
    answer({ n_1: { task_id: 'n_1', task_title: 'Pour slab', start_var_days: 2, finish_var_days: 3 } });
    await waitFor(() => expect(ui.getByRole('button', { name: 'Compare to baseline' })).toBeEnabled());
    expect(ui.queryByText('Pour slab')).toBeNull();
  });

  describe('source baseline', () => {
    const charts = [
      { id: 'chart-1', kind: 'cpm', title: 'Plan', updated_at: '' },
      { id: 'chart-2', kind: 'gantt', title: 'Fit-out', updated_at: '' },
      { id: 'chart-3', kind: 'wbs', title: 'Breakdown', updated_at: '' },
    ];
    const baselines: Record<string, { id: string; name: string; created_at: string }[] | null> = {
      'chart-1': [{ id: 'base-1', name: 'Approved', created_at: '2026-09-02T10:00:00Z' }],
      'chart-2': [
        { id: 'base-2', name: 'Approved', created_at: '2026-08-01T10:00:00Z' },
        { id: 'base-3', name: '', created_at: '2026-07-01T10:00:00Z' },
      ],
      'chart-3': null,
    };
    const scenario = (over = {}) => ({
      id: 'scenario-1', project_id: 'project-1', name: 'Late vendor', source_baseline_id: '', description: '',
      is_active: false, created_at: '', updated_at: '', ...over,
    });

    async function openScenarios(stored: ReturnType<typeof scenario>[], over = {}) {
      Object.assign(app, {
        ListChartKinds: vi.fn(async () => [{ kind: 'cpm', name: 'Critical Path Method' }, { kind: 'gantt', name: 'Gantt Chart' }]),
        ListChartSummaries: vi.fn(async () => charts),
        ListScheduleBaselineSummaries: vi.fn(async (id: string) => baselines[id]),
        ListScenarios: vi.fn(async () => stored),
        ListScenarioCharts: vi.fn(async () => []),
        SaveScenario: vi.fn(async (s: Record<string, unknown>) => ({ ...s, id: s.id || 'scenario-9' })),
        ...over,
      });
      const utils = render(ProjectSettings);
      await utils.findByRole('tab', { name: /general/i });
      await switchTab(utils.container, /^scenarios$/i);
      const source = (await utils.findByLabelText('Source baseline')) as HTMLSelectElement;
      return { ...utils, source };
    }

    const options = (select: HTMLElement) => within(select).getAllByRole('option').map((o) => o.textContent?.trim());

    it('is chosen by name from the baselines of every schedule chart', async () => {
      const { source, getByLabelText, getByRole } = await openScenarios([]);
      await waitFor(() => expect(within(source).getAllByRole('group').map((g) => g.getAttribute('label'))).toEqual([
        'Plan (Critical Path Method)', 'Fit-out (Gantt Chart)',
      ]));
      const [none, first, second, unnamed] = options(source);
      expect(none).toBe('None');
      expect(first).toMatch(/^Approved · .*2026/);
      expect(second).toMatch(/^Approved · .*2026/);
      expect(unnamed).toMatch(/2026/); // A baseline without a name is known by its time.
      expect(second).not.toBe(first);

      await fireEvent.input(getByLabelText('Scenario name'), { target: { value: 'Second crew' } });
      await fireEvent.change(source, { target: { value: 'base-2' } });
      await fireEvent.click(getByRole('button', { name: 'Add scenario' }));
      await waitFor(() => expect(app.SaveScenario).toHaveBeenCalledWith(expect.objectContaining({ source_baseline_id: 'base-2' })));
    });

    // A failure to list copies was once reported as a failed save, and the form
    // kept its text, so a second try added the scenario twice.
    it('reports a stored scenario as saved even if its copies cannot be read', async () => {
      const { findByText, getByLabelText, getByRole } = await openScenarios([], {
        ListScenarioCharts: vi.fn(async () => { throw new Error('disk'); }),
      });
      await fireEvent.input(getByLabelText('Scenario name'), { target: { value: 'Second crew' } });
      await fireEvent.click(getByRole('button', { name: 'Add scenario' }));
      expect(await findByText('Saved.')).toBeInTheDocument();
      expect(getByLabelText('Scenario name')).toHaveValue('');
    });

    it('is named in the list of scenarios, with its chart', async () => {
      const { findByText, queryByText } = await openScenarios([scenario({ source_baseline_id: 'base-2' })]);
      expect(await findByText(/^Source baseline: Approved · .*2026.* · Fit-out$/)).toBeInTheDocument();
      expect(queryByText(/base-2/)).not.toBeInTheDocument();
    });

    // Older versions stored whatever was typed. A list also fails to load now
    // and then. Editing the name must not take the stored baseline away.
    it('keeps a stored baseline that is not in the list', async () => {
      const { source, findByRole, getByLabelText, getByRole } = await openScenarios([scenario({ source_baseline_id: 'BL-Old 7' })]);
      await fireEvent.click(await findByRole('button', { name: 'Edit' }));
      expect(source).toHaveValue('BL-Old 7');
      expect(source.selectedOptions[0]).toHaveTextContent('Not found (BL-Old 7)');
      await fireEvent.input(getByLabelText('Scenario name'), { target: { value: 'Late supplier' } });
      await fireEvent.click(getByRole('button', { name: 'Update scenario' }));
      await waitFor(() => expect(app.SaveScenario).toHaveBeenCalledWith(
        expect.objectContaining({ id: 'scenario-1', name: 'Late supplier', source_baseline_id: 'BL-Old 7' }),
      ));
    });

    it('loads the other lists when one of them fails', async () => {
      const { source, findByText } = await openScenarios([], {
        ListScheduleBaselineSummaries: vi.fn(async (id: string) => {
          if (id === 'chart-1') throw new Error('disk');
          return baselines[id];
        }),
      });
      await waitFor(() => expect(options(source)).toHaveLength(3));
      expect(await findByText('Could not load baselines: disk')).toHaveAttribute('role', 'alert');
    });

    // An empty choice means the scenario's own baseline, which counts only for
    // its own chart (db.BranchScenarioChart).
    it('says which baseline a copy gets when none is chosen', async () => {
      const { findByLabelText, getByLabelText } = await openScenarios([
        scenario({ source_baseline_id: 'base-1' }), scenario({ id: 'scenario-2', name: 'Plain' }),
      ]);
      const baseline = await findByLabelText('Baseline');
      await waitFor(() => expect(options(baseline)[0]).toMatch(/^From the scenario: Approved · .*2026/));
      await fireEvent.change(getByLabelText('Source chart'), { target: { value: 'chart-2' } });
      await waitFor(() => expect(options(baseline)[0]).toBe('None'));
      expect(options(baseline)).toHaveLength(3);
      await fireEvent.change(getByLabelText('Source chart'), { target: { value: 'chart-1' } });
      await fireEvent.change(getByLabelText('Scenario'), { target: { value: 'scenario-2' } });
      await waitFor(() => expect(options(baseline)[0]).toBe('None'));
    });

    it('says that a copy without a baseline cannot be compared', async () => {
      const { findByRole, findByText, queryByText } = await openScenarios([scenario()], {
        ListScenarioCharts: vi.fn(async () => [{ id: 'copy-1', scenario_id: 'scenario-1', source_baseline_id: '', kind: 'cpm', title: 'Plan' }]),
        CompareScenarioChart: vi.fn(async () => ({})),
      });
      await fireEvent.click(await findByRole('button', { name: 'Compare to baseline' }));
      expect(await findByText('This copy has no baseline to compare with.')).toBeInTheDocument();
      expect(queryByText('No baseline variance')).not.toBeInTheDocument();
    });

    it('offers a baseline that was just promoted', async () => {
      const lists = structuredClone(baselines);
      const { source, findByRole, getByLabelText, getByRole } = await openScenarios([scenario()], {
        ListScheduleBaselineSummaries: vi.fn(async (id: string) => lists[id]),
        ListScenarioCharts: vi.fn(async () => [{ id: 'copy-1', scenario_id: 'scenario-1', source_baseline_id: '', kind: 'gantt', title: 'Fit-out' }]),
        PromoteScenarioChartToBaseline: vi.fn(async (_id: string, name: string) => {
          lists['chart-2'] = [{ id: 'base-4', name, created_at: '2026-10-01T10:00:00Z' }, ...lists['chart-2']!];
          return { id: 'base-4', chart_id: 'chart-2', name };
        }),
      });
      await findByRole('button', { name: 'Promote to baseline' });
      await fireEvent.input(getByLabelText('Promoted baseline name'), { target: { value: 'Recovery' } });
      await fireEvent.click(getByRole('button', { name: 'Promote to baseline' }));
      await waitFor(() => expect(options(source).some((o) => o?.startsWith('Recovery · '))).toBe(true));
    });
  });
});

// Go reads '' as no time at all and refuses the whole save, so no calendar
// could be stored from this screen.
describe('a new resource calendar', () => {
  it('is sent with times Go can read', async () => {
    app.SaveResourceCalendar = vi.fn(async (c: object) => ({ ...c, id: 'rc-1' }));
    const { container, findByLabelText, findByRole, getByRole } = render(ProjectSettings);
    await findByRole('tablist');
    await switchTab(container, /^resources$/i);
    await fireEvent.input(await findByLabelText('Calendar name'), { target: { value: 'Ann' } });
    await fireEvent.input(await findByLabelText('Resource'), { target: { value: 'Ann' } });
    await fireEvent.click(getByRole('button', { name: 'Add calendar' }));
    await waitFor(() => expect(app.SaveResourceCalendar).toHaveBeenCalledWith(expect.objectContaining({
      id: '', name: 'Ann', created_at: '0001-01-01T00:00:00Z', updated_at: '0001-01-01T00:00:00Z',
    })));
  });
});

// Making a scenario active changes the one that was active, so an edit of
// that one has to start from its new state.
describe('a scenario that another one replaced as the active one', () => {
  it('can be saved without reopening the settings', async () => {
    const scenario = (id: string, name: string, is_active: boolean, updated_at: string) => ({
      id, name, is_active, updated_at, project_id: 'project-1', source_baseline_id: '', description: '', created_at: '',
    });
    const stored = [scenario('s1', 'Early', true, 'a'), scenario('s2', 'Late', false, 'b')];
    app.ListScenarios = vi.fn(async () => structuredClone(stored));
    app.ListScenarioCharts = vi.fn(async () => []);
    app.SaveScenario = vi.fn(async (next: (typeof stored)[number]) => {
      stored[0] = { ...stored[0], is_active: false, updated_at: 'c' };
      stored[1] = { ...next, updated_at: 'd' };
      return stored[1];
    });
    const ui = render(ProjectSettings);
    await ui.findByRole('tablist');
    await switchTab(ui.container, /^scenarios$/i);
    await fireEvent.click((await ui.findAllByRole('button', { name: 'Edit' }))[1]);
    await fireEvent.click(ui.getByRole('checkbox', { name: 'Set as active scenario' }));
    await fireEvent.click(ui.getByRole('button', { name: 'Update scenario' }));
    await ui.findByText('Saved.');
    await waitFor(() => expect(app.ListScenarios.mock.calls.length).toBeGreaterThan(1));

    await waitFor(() => expect(ui.getAllByRole('button', { name: 'Edit' })[0]).toBeEnabled());
    await fireEvent.click(ui.getAllByRole('button', { name: 'Edit' })[0]);
    await fireEvent.click(ui.getByRole('button', { name: 'Update scenario' }));
    await waitFor(() => expect(app.SaveScenario).toHaveBeenLastCalledWith(expect.objectContaining({ id: 's1', updated_at: 'c' })));
  });
});

// Leaving drops what was typed in a form, so each asks first (REL-36).
describe('leaving the settings with unsaved text', () => {
  const scenario = (id: string, name: string) => ({
    id, name, is_active: false, updated_at: 'a', project_id: 'project-1', source_baseline_id: '', description: '', created_at: '',
  });
  const calendar = (id: string, name: string) => ({
    id, name, resource: name, default_capacity: 1, project_id: 'project-1', weekly_capacity: {}, overrides: {}, skill_tags: [], notes: {}, created_at: '', updated_at: 'a',
  });
  const copy = (id: string, title: string) => ({ id, scenario_id: 's1', source_baseline_id: '', kind: 'cpm', title });

  async function open(tab: RegExp) {
    Object.assign(app, {
      ListScenarios: vi.fn(async () => [scenario('s1', 'Early'), scenario('s2', 'Late')]),
      ListScenarioCharts: vi.fn(async (id: string) => (id === 's1' ? [copy('c1', 'Plan A'), copy('c2', 'Plan B')] : [])),
      GetScenarioChart: vi.fn(async (id: string) => ({
        ...copy(id, id === 'c1' ? 'Plan A' : 'Plan B'), project_id: 'project-1', source_chart_id: '', data: '{}', config: '{}', baseline_data: '', created_at: '', updated_at: 'a',
      })),
      SaveScenario: vi.fn(async (s: object) => ({ ...s, id: 's3' })),
      SaveScenarioChart: vi.fn(async (c: object) => c),
      DeleteScenario: vi.fn(async () => undefined),
      ListResourceCalendars: vi.fn(async () => [calendar('r1', 'Ann'), calendar('r2', 'Bob')]),
      SaveResourceCalendar: vi.fn(async (c: object) => ({ ...c, id: 'r3' })),
      DeleteResourceCalendar: vi.fn(async () => undefined),
    });
    session.view = 'project_settings';
    const ui = render(ProjectSettings);
    await ui.findByRole('tablist');
    await switchTab(ui.container, tab);
    return ui;
  }
  const type = (box: HTMLElement, value: string) => fireEvent.input(box, { target: { value } });

  const forms: [string, RegExp, (ui: Awaited<ReturnType<typeof open>>) => Promise<unknown>, string][] = [
    ['export settings', /exports & signing/i, async (ui) => type(await ui.findByLabelText(/TSA policy OID/i), '1.2.3'), 'SaveSettings'],
    ['resource calendar', /^resources$/i, async (ui) => type(await ui.findByLabelText('Calendar name'), 'Night shift'), 'SaveResourceCalendar'],
    ['scenario', /^scenarios$/i, async (ui) => type(await ui.findByLabelText('Scenario name'), 'Fallback'), 'SaveScenario'],
    ['copied chart', /^scenarios$/i, async (ui) => {
      const row = (await ui.findByText('Plan A')).closest('.px-3') as HTMLElement;
      await fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
      await type(await ui.findByLabelText('Scenario chart title'), 'Plan C');
    }, 'SaveScenarioChart'],
  ];

  it.each(forms)('asks for the %s, and Save stores it', async (_name, tab, edit, call) => {
    const ui = await open(tab);
    await waitFor(() => expect(autosave.hasDirty()).toBe(false));
    await edit(ui);
    requestNavigation('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');
    await saveAndContinueNavigation();
    expect(app[call]).toHaveBeenCalledOnce();
    expect(session.view).toBe('dashboard');
  });

  it('says in the prompt why the form could not be saved', async () => {
    const ui = await open(/^resources$/i);
    await type(await ui.findByLabelText('Weekly capacity'), 'Monday');
    requestNavigation('dashboard');
    await saveAndContinueNavigation();
    expect(navigation.error).toContain('Weekly capacity entry "Monday" must be day:capacity');
    expect(session.view).toBe('project_settings');
  });

  // Saving from the prompt changes the record that the form then shows.
  it.each(['Early', 'Late'])('shows the scenario as just stored after Edit on %s and "Save and continue"', async (next) => {
    const ui = await open(/^scenarios$/i);
    let version = 'a';
    const stored = [{ ...scenario('s1', 'Early'), is_active: true }, scenario('s2', 'Late')];
    app.ListScenarios = vi.fn(async () => structuredClone(stored));
    app.SaveScenario = vi.fn(async (s: (typeof stored)[number]) => {
      version += 'x';
      const at = stored.findIndex((known) => known.id === s.id);
      // An active scenario replaces the one that was active.
      if (s.is_active) for (const other of stored) if (other.id !== s.id && other.is_active) Object.assign(other, { is_active: false, updated_at: version });
      stored[at] = { ...s, updated_at: version };
      return structuredClone(stored[at]);
    });
    const edit = async (id: string) => {
      const row = (await ui.findByText(id, { selector: 'p' })).closest('.grid') as HTMLElement;
      await fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
    };
    await edit('Late');
    await type(ui.getByLabelText('Description'), 'Two crews');
    await fireEvent.click(ui.getByRole('checkbox', { name: 'Set as active scenario' }));
    await edit(next);
    await saveAndContinueNavigation();
    const now = stored.find((s) => s.name === next)!;
    await waitFor(() => expect(ui.getByLabelText('Scenario name')).toHaveValue(next));
    expect(ui.getByLabelText('Description')).toHaveValue(now.description);
    await fireEvent.click(ui.getByRole('button', { name: 'Update scenario' }));
    await waitFor(() => expect(app.SaveScenario).toHaveBeenCalledTimes(2));
    expect(app.SaveScenario).toHaveBeenLastCalledWith(expect.objectContaining({ id: now.id, is_active: now.is_active, updated_at: 'ax' }));
  });

  it('shows the resource calendar as just stored after Edit on it again and "Save and continue"', async () => {
    const ui = await open(/^resources$/i);
    app.SaveResourceCalendar = vi.fn(async (c: object) => ({ ...c, updated_at: 'b' }));
    const row = (await ui.findByText('Ann', { selector: 'p' })).closest('.grid') as HTMLElement;
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
    await type(ui.getByLabelText('Calendar name'), 'Ann, nights');
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
    await saveAndContinueNavigation();
    await waitFor(() => expect(ui.getByLabelText('Calendar name')).toHaveValue('Ann, nights'));
    await fireEvent.click(ui.getByRole('button', { name: /update calendar/i }));
    await waitFor(() => expect(app.SaveResourceCalendar).toHaveBeenLastCalledWith(expect.objectContaining({ id: 'r1', updated_at: 'b' })));
    expect(app.SaveResourceCalendar).toHaveBeenCalledTimes(2);
  });

  it('asks before another scenario replaces the typed one, and only for that form', async () => {
    const ui = await open(/^scenarios$/i);
    const edit = async (name: string) => {
      const row = (await ui.findByText(name, { selector: 'p' })).closest('.grid') as HTMLElement;
      await fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
    };
    await edit('Early');
    expect(navigation.pending).toBeNull();
    const name = ui.getByLabelText('Scenario name');
    await type(name, 'Early, two crews');
    await edit('Late');
    expect(name).toHaveValue('Early, two crews');
    expect(navigation.pending).not.toBeNull();
    await discardAndContinueNavigation();
    expect(session.view).toBe('project_settings');
    await waitFor(() => expect(name).toHaveValue('Late'));
    expect(autosave.hasDirty()).toBe(false);

    await switchTab(ui.container, /general/i);
    await type(ui.getByLabelText('Owner'), 'Ann');
    await switchTab(ui.container, /^scenarios$/i);
    await edit('Early');
    expect(navigation.pending).toBeNull();
    expect(ui.getByLabelText('Scenario name')).toHaveValue('Early');
  });

  it('asks before Clear empties a typed resource calendar', async () => {
    const ui = await open(/^resources$/i);
    const name = await ui.findByLabelText('Calendar name');
    await type(name, 'Night shift');
    await fireEvent.click(ui.getByRole('button', { name: 'Clear' }));
    expect(name).toHaveValue('Night shift');
    await discardAndContinueNavigation();
    await waitFor(() => expect(name).toHaveValue(''));
  });

  // jsdom does not enforce `inert`, so this checks the property.
  it('locks a form while it is saved, because text typed then would be cleared', async () => {
    const ui = await open(/^resources$/i);
    let saved!: (c: object) => void;
    app.SaveResourceCalendar = vi.fn(() => new Promise((resolve) => { saved = resolve; }));
    const name = await ui.findByLabelText('Calendar name');
    const locked = () => name.closest<HTMLElement>('.grid')!.inert;
    await type(name, 'Night shift');
    await fireEvent.click(ui.getByRole('button', { name: 'Add calendar' }));
    expect(locked()).toBe(true);
    saved(calendar('r3', 'Night shift'));
    await ui.findByText('Saved.');
    expect(locked()).toBe(false);
  });

  it('asks also for details typed before the page has loaded everything', async () => {
    let settled!: (s: object) => void;
    app.GetSettings = vi.fn(() => new Promise((resolve) => { settled = resolve; }));
    session.view = 'project_settings';
    const ui = render(ProjectSettings);
    await type(await ui.findByLabelText('Owner'), 'Ann');
    requestNavigation('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');

    // Nothing asks again once the page is gone.
    await discardAndContinueNavigation();
    expect(session.view).toBe('dashboard');
    ui.unmount();
    settled(timestampSettings);
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(autosave.hasDirty()).toBe(false);
  });

  it('does not show the export settings as editable before they have loaded', async () => {
    app.GetSettings = vi.fn(() => new Promise(() => {}));
    const ui = render(ProjectSettings);
    await ui.findByRole('tablist');
    await switchTab(ui.container, /exports & signing/i);
    expect(ui.getByLabelText('Export Theme').closest<HTMLElement>('.space-y-3')!.inert).toBe(true);
    expect(ui.getByRole('button', { name: 'Save export settings' })).toBeDisabled();
  });

  it('asks before deleting a scenario, and says that its copies go too', async () => {
    const ui = await open(/^scenarios$/i);
    const row = (await ui.findByText('Plan A')).closest('.px-3') as HTMLElement;
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
    await type(await ui.findByLabelText('Scenario chart title'), 'Plan C');
    await fireEvent.click(ui.getAllByRole('button', { name: 'Delete' })[0]);
    expect(app.DeleteScenario).not.toHaveBeenCalled();
    const dialog = ui.getByRole('alertdialog');
    expect(dialog).toHaveTextContent('Early');
    expect(dialog).toHaveTextContent('2 copied charts');
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
    await ui.findByText('Deleted.');
    expect(app.DeleteScenario).toHaveBeenCalledExactlyOnceWith('s1');
    // Its copy was being edited; nothing of it is left to save.
    expect(autosave.hasDirty()).toBe(false);
  });

  it('asks before deleting a resource calendar', async () => {
    const ui = await open(/^resources$/i);
    await fireEvent.click((await ui.findAllByRole('button', { name: 'Delete' }))[0]);
    expect(app.DeleteResourceCalendar).not.toHaveBeenCalled();
    const dialog = ui.getByRole('alertdialog');
    expect(dialog).toHaveTextContent('Ann');
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
    await ui.findByText('Deleted.');
    expect(app.DeleteResourceCalendar).toHaveBeenCalledExactlyOnceWith('r1');
  });
});

describe('an answer that arrives after another project was opened', () => {
  it('does not put the saved project in its place', async () => {
    const pending = pendingProjectSave();
    app.UpdateProjectMeta = vi.fn(() => pending.promise);
    session.project = projectMeta();
    const ui = render(ProjectSettings);
    await fireEvent.input(await ui.findByLabelText('Owner'), { target: { value: 'Ann' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Save details' }));
    ui.unmount();
    const other = projectMeta({ id: 'project-2', name: 'Other' });
    session.project = other;
    pending.resolve(projectMeta({ owner: 'Ann' }));
    await new Promise((resolve) => setTimeout(resolve));
    expect(session.project).toEqual(other);
  });
});

describe('lists that could not be read', () => {
  it('does not say that there are no scenarios', async () => {
    app.ListScenarios = vi.fn(async () => { throw new Error('disk'); });
    const ui = render(ProjectSettings);
    await ui.findByRole('tablist');
    await switchTab(ui.container, /^scenarios$/i);
    expect(await ui.findByText(/Could not load scenarios: Error: disk/)).toHaveAttribute('role', 'alert');
    expect(ui.queryByText('No what-if scenarios yet.')).toBeNull();
  });

  it('says that the fonts could not be read', async () => {
    app.ListFonts = vi.fn(async () => { throw new Error('disk'); });
    const ui = render(ProjectSettings);
    await ui.findByRole('tablist');
    await switchTab(ui.container, /exports & signing/i);
    expect(await ui.findByText('Could not load the document fonts: disk')).toHaveAttribute('role', 'alert');
  });

  it('shows nothing when the user closes the font picker', async () => {
    app.ImportFont = vi.fn(async () => { throw new Error('no file selected'); });
    const ui = render(ProjectSettings);
    await ui.findByRole('tablist');
    await switchTab(ui.container, /exports & signing/i);
    const button = ui.getByRole('button', { name: /import font/i });
    await fireEvent.click(button);
    await waitFor(() => expect(button).toBeEnabled());
    expect(ui.queryByText(/Import failed/)).toBeNull();
  });
});
