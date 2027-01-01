<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { normaliseResourceCalendar, signatureMethodValue, exportThemeValue, definedEntries, normaliseFont } from '../../desktop-dtos';
  import { desktopApi, type BaselineSummary, type ChartSummary, type ScenarioChartSummary } from '../../desktop-api';
  // ProjectSettings lets the user edit project-level metadata after
  // creation: name, description, industry, sub-category, methodology,
  // country, budget, owner, dates, status, phase.
  //
  // The Launchpad sets these at creation time; this panel is the
  // canonical "go back and reclassify" entry point. Reuses existing
  // App.UpdateProjectMeta. Calendar choices come
  // from the same Go catalogue used by the Launchpad so both surfaces stay in
  // lockstep as jurisdictions are added.

  import { onDestroy, onMount } from 'svelte';
  import { session, goto } from '../../session.svelte';
  import { t, tParts } from '../../i18n/i18n.svelte';
  import { autosave, STILL_SAVING } from '../../autosave.svelte';
  import { baselineLabel } from '../../baseline-label';
  import { explainTooLarge } from '../../chart-conflict.svelte';
  import { compactJSON } from '../../json-text';
  import { createDraftGuard } from '../../draft-guard';
  import { METHODOLOGIES } from '../../methodologies';
  import { rebaseEditableChanges } from '../../rebase-editable-changes';
  import Tabs from '../Tabs.svelte';
  import Button from '../Button.svelte';
  import StaleSaveNotice from '../StaleSaveNotice.svelte';
  import { StaleSave, withStoredFields } from '../../stale-save.svelte';
  import ConfirmDialog from '../ConfirmDialog.svelte';
  import ProjectRepairPanel from './ProjectRepairPanel.svelte';

  // Tab grouping (docs/design/project-settings-tab-restructuring.md §3):
  // General binds to `draft`/save()/revert() below; the other four tabs
  // are each fully self-contained state declared at this component's own
  // top level, so switching tabs (an {#if activeTab === 'x'} remount of
  // markup only, not of this component) never resets them -- see §4.2.
  // Another screen can ask for a tab once (session.settingsTab); later
  // visits open on General.
  let activeTab = $state<'general' | 'scenarios' | 'resources' | 'exports' | 'protection'>(
    session.settingsTab ?? 'general',
  );
  session.settingsTab = null;
  const settingsTabs = [
    { id: 'general', label: 'General' },
    { id: 'scenarios', label: 'Scenarios' },
    { id: 'resources', label: 'Resources' },
    { id: 'exports', label: 'Exports & Signing' },
    { id: 'protection', label: 'Data Protection' },
  ];

  // Phase 1 financial reporting is single-currency per project. Yen amounts
  // read as whole numbers; every currency is stored in hundredths, so older
  // JPY projects keep their values (ADR-009).
  const projectCurrencies = [
    ['USD', 'US dollar (USD)'],
    ['EUR', 'Euro (EUR)'],
    ['GBP', 'Pound sterling (GBP)'],
    ['CAD', 'Canadian dollar (CAD)'],
    ['AUD', 'Australian dollar (AUD)'],
    ['CHF', 'Swiss franc (CHF)'],
    ['JPY', 'Japanese yen (JPY)'],
  ] as const;

  let draft = $state<ProjectMeta | null>(null);
  let original = $state<ProjectMeta | null>(null);
  let busy = $state(false);
  let status = $state('');
  let error = $state('');
  let calendarPolicies = $state<CalendarPolicy[]>([]);
  let calendarPolicyError = $state('');
  let stopDirtyGuard: (() => void) | null = null;
  // One for each form that saves a record of its own.
  const staleProject = new StaleSave();
  const staleSettings = new StaleSave();
  const staleCalendar = new StaleSave();
  const staleScenario = new StaleSave();
  const staleScenarioChart = new StaleSave();
  // A new record has no times yet, and Go's time.Time does not read ''.
  const ZERO_TIME = '0001-01-01T00:00:00Z';

  function timeZonesFor(countryCode: string) {
    return calendarPolicies.find((policy) => policy.country_code === countryCode)?.time_zones ?? ['UTC'];
  }

  function resetTimeZoneForCountry() {
    if (!draft) return;
    const allowed = timeZonesFor(draft.country_code);
    if (!allowed.includes(draft.time_zone)) draft.time_zone = allowed[0];
  }

  // Methodology field (design doc §5): options are scoped to the current
  // industry, same as ProjectLaunchpad's wizard. `methodology` has no
  // server-side whitelist (UpdateProjectMeta stores it as a free
  // string), so an out-of-list current value is
  // prepended as its own selectable option rather than silently dropped.
  let methodologyOptions = $derived.by(() => {
    if (!draft) return [];
    const currentIndustry = draft.industry;
    const currentMethodology = draft.methodology;
    const opts = METHODOLOGIES[currentIndustry] ?? [];
    if (currentMethodology && !opts.some((m) => m.id === currentMethodology)) {
      return [{ id: currentMethodology, label: `${currentMethodology} (current)`, blurb: '' }, ...opts];
    }
    return opts;
  });

  // Mirrors ProjectLaunchpad's selectIndustry(), which clears methodology
  // on industry change since the recommended set is industry-scoped
  // (design doc §4.3). Only fires on a real user edit -- bind:value does
  // not invoke onchange on initial mount, so loading an existing project
  // never clears its methodology.
  function clearMethodologyOnIndustryChange() {
    if (draft) draft.methodology = '';
  }

  function normaliseProjectMeta(p: ProjectMeta): ProjectMeta {
    // Current database responses always include these fields. Normalising also
    // keeps old Wails mocks and legacy responses from creating a false dirty
    // state when a save response is rebased into the form.
    return {
      ...p,
      industry: p.industry ?? '',
      methodology: p.methodology ?? '',
      currency_code: p.currency_code ?? 'USD',
      budget: p.budget ?? '0.00',
    };
  }

  // Schedule report export state
  let exporting = $state(false);
  let exportFormat = $state<'pdf' | 'docx' | 'odt' | 'csv' | 'html' | 'mspdi' | null>(null);
  let exportStatus = $state('');
  let exportError = $state(false);

  // Export / signature settings
  let exportTheme = $state<'modern' | 'classic' | 'archival'>('modern');
  let autoRepair = $state(true);
  let certPath = $state('');
  let signatureMethod = $state<SignatureMethod>('none');
  let gpgKeyID = $state('');
  let timestampEnabled = $state(false);
  let tsaEndpoint = $state('');
  let tsaPolicyOID = $state('');
  let tsaRootCertPath = $state('');
  let complianceMode = $state(false);
  let settingsBusy = $state(false);
  let settingsResetting = $state(false);
  let settingsStatus = $state('');
  let settingsError = $state('');
  let auditReportBusy = $state(false);
  let auditReportStatus = $state('');
  let auditReportError = $state('');
  let auditRepairBusy = $state(false);
  let auditRepairStatus = $state('');
  let auditRepairError = $state('');

  // Database encryption state
  let encryptionState = $state<'unknown' | 'plaintext' | 'encrypted'>('unknown');
  let encryptionError = $state('');
  // SEC-04 item 2: the unencrypted copy encryption keeps, offered for
  // deletion only while the encrypted project is open (the backend checks).
  let plaintextCopyPath = $state('');
  let copyDeleteConfirming = $state(false);
  let copyDeleteBusy = $state(false);
  let copyDeleteStatus = $state('');
  let copyDeleteError = $state('');
  let copyStatusEl = $state<HTMLElement>();
  let archiveBusy = $state(false);
  // Asked for again on every backup: the certificate file holds the private
  // signing key, so including it is never a remembered default.
  let archiveIncludeCert = $state(false);
  let archiveStatus = $state('');
  let archiveError = $state('');

  // Font settings
  let fonts = $state<FontFamilyInfo[]>([]);
  let defaultFont = $state('');
  let fontBusy = $state(false);
  let fontStatus = $state('');
  let fontError = $state('');
  // The family GoPMgr uses when a project names none (fonts.DefaultFamily).
  const DEFAULT_DOCUMENT_FONT = 'IBM Plex Sans';
  const bundledFonts = $derived(fonts.filter((f) => f.origin !== 'user'));
  const importedFonts = $derived(fonts.filter((f) => f.origin === 'user'));
  const selectedFont = $derived(fonts.find((f) => f.name === defaultFont));

  type ResourceCalendarDraft = {
    id: string;
    name: string;
    resource: string;
    default_capacity: number;
    weekly_capacity: string;
    overrides: string;
    skill_tags: string;
    notes: string;
    // As stored when the calendar was opened: says what the edit is based on.
    created_at: string;
    updated_at: string;
  };

  const emptyResourceCalendarDraft = (): ResourceCalendarDraft => ({
    id: '',
    name: '',
    resource: '',
    default_capacity: 1,
    weekly_capacity: '',
    overrides: '',
    skill_tags: '',
    notes: '',
    created_at: ZERO_TIME,
    updated_at: ZERO_TIME,
  });

  let resourceCalendars = $state<ResourceCalendar[]>([]);
  let resourceCalendarDraft = $state<ResourceCalendarDraft>(emptyResourceCalendarDraft());
  let resourceCalendarBusy = $state(false);
  let resourceCalendarStatus = $state('');
  let resourceCalendarError = $state('');
  // The calendar whose deletion is being confirmed.
  let calendarToDelete = $state<ResourceCalendar | null>(null);
  const calendarGuard = createDraftGuard(
    () => JSON.stringify({ ...resourceCalendarDraft, updated_at: '' }),
    saveResourceCalendar,
    () => staleCalendar.reason || resourceCalendarError,
    () => resourceCalendarBusy,
  );

  type ScenarioDraft = {
    id: string;
    name: string;
    source_baseline_id: string;
    description: string;
    is_active: boolean;
    // As stored when the scenario was opened: says what the edit is based on.
    updated_at: string;
  };

  const emptyScenarioDraft = (): ScenarioDraft => ({
    id: '',
    name: '',
    source_baseline_id: '',
    description: '',
    is_active: false,
    updated_at: '',
  });

  type ScenarioCopyDraft = {
    scenario_id: string;
    chart_id: string;
    baseline_id: string;
  };

  const emptyScenarioCopyDraft = (): ScenarioCopyDraft => ({
    scenario_id: '',
    chart_id: '',
    baseline_id: '',
  });

  const emptyScenarioChartDraft = (): ScenarioChart => ({
    id: '', scenario_id: '', project_id: '', source_chart_id: '', source_baseline_id: '', kind: '',
    title: '', data: '', config: '', baseline_data: '', created_at: '', updated_at: '',
  });

  // What the list of copies shows. A copy's contents are loaded when it is
  // edited: a large chart takes several MB.
  function scenarioChartSummary(copy: ScenarioChart): ScenarioChartSummary {
    const { id, scenario_id, source_baseline_id, kind, title } = copy;
    return { id, scenario_id, source_baseline_id, kind, title };
  }

  let scenarios = $state<Scenario[]>([]);
  let scenarioDraft = $state<ScenarioDraft>(emptyScenarioDraft());
  let scenarioSourceCharts = $state<ChartSummary[]>([]);
  // The baselines of each schedule chart, newest first, by the chart's ID.
  let baselinesByChart = $state.raw<Record<string, BaselineSummary[]>>({});
  // The names of chart kinds. Without them the stored kind is shown.
  let chartKindNames = $state.raw(new Map<string, string>());
  let scenarioChartCopies = $state<Record<string, ScenarioChartSummary[]>>({});
  let scenarioCopyDraft = $state<ScenarioCopyDraft>(emptyScenarioCopyDraft());
  let scenarioChartDraft = $state<ScenarioChart>(emptyScenarioChartDraft());
  let scenarioBusy = $state(false);
  let scenarioStatus = $state('');
  let scenarioError = $state('');
  // False until the list was read, so that the page does not say there are
  // none before that, or when reading it failed.
  let scenariosListed = $state(false);
  // The scenario whose deletion is being confirmed.
  let scenarioToDelete = $state<Scenario | null>(null);
  const scenarioGuard = createDraftGuard(
    () => JSON.stringify({ ...scenarioDraft, updated_at: '' }),
    saveScenario,
    () => staleScenario.reason || scenarioError,
    () => scenarioBusy,
  );
  let scenarioCopyBusy = $state(false);
  let scenarioCopyStatus = $state('');
  let scenarioCopyError = $state('');
  let scenarioChartEditBusy = $state(false);
  let scenarioChartEditStatus = $state('');
  let scenarioChartEditError = $state('');
  const scenarioChartGuard = createDraftGuard(
    () => JSON.stringify({ ...scenarioChartDraft, updated_at: '' }),
    saveScenarioChart,
    () => staleScenarioChart.reason || scenarioChartEditError,
    () => scenarioChartEditBusy,
  );
  let scenarioPromotionBusy = $state('');
  let scenarioPromotionName = $state('');
  let scenarioPromotionStatus = $state('');
  let scenarioPromotionError = $state('');
  let scenarioCompareBusy = $state('');
  let scenarioComparisons = $state<Record<string, Record<string, ScheduleVariance>>>({});
  let scenarioCompareError = $state('');

  onMount(async () => {
    // Before the first answer, because text can be typed as soon as the
    // details show, and the user can leave before the rest has loaded.
    stopDirtyGuard = registerDetails();
    for (const guard of [calendarGuard, scenarioGuard, scenarioChartGuard]) guard.arm();
    try {
      calendarPolicies = ((await desktopApi.ListCalendarPolicies()) ?? []).map((policy) => ({ ...policy, time_zones: policy.time_zones ?? [] }));
      if (calendarPolicies.length === 0) {
        calendarPolicyError = 'No business-calendar policies are available.';
      }
    } catch (err: any) {
      calendarPolicyError = `Could not load business-calendar policies: ${err}`;
    }
    try {
      const p = await desktopApi.GetProjectMeta();
      // db.Project's industry/methodology fields have no `omitempty`
      // (internal/db/project.go), so a real GetProjectMeta response always
      // includes them even when empty -- this coercion is defensive
      // insurance against an undefined value (e.g. a stale mock or future
      // field removal) making the Methodology <select> bind to no matching
      // option and read as dirty on load with no user edit, not a fix for
      // an observed defect.
      const normalized = normaliseProjectMeta(p);
      draft = { ...normalized };
      original = { ...normalized };
    } catch (err: any) {
      error = `Could not load project: ${err}`;
    }
    await loadExportSettings();
    try {
      fonts = ((await desktopApi.ListFonts()) ?? []).map(normaliseFont);
      defaultFont = (await desktopApi.GetDefaultFont()) ?? '';
    } catch (err: any) {
      fontError = t('projectSettings.fonts.loadFailed', { error: String(err?.message ?? err) });
    }
    await loadResourceCalendars();
    void loadChartKindNames();
    await loadScenarioSources();
    await loadScenarios();
    await loadEncryptionState();
  });

  function registerDetails() {
    // `updated_at` is server-stamped fresh on every UpdateProjectMeta
    // call (internal/db/project.go's UpsertProject), so a snapshot that
    // includes it never matches after even a fully successful save with no
    // further user edits — the shared guard's post-save hasDirty() recheck
    // would see a permanent, spurious diff and "Save and continue" would
    // never converge. Excluded here, not compared elsewhere.
    return autosave.register(
      () => JSON.stringify(draft && { ...draft, updated_at: '' }),
      () => {
        if (busy) throw new Error(STILL_SAVING);
        return saveOrExplain();
      },
      false,
      () => JSON.stringify(original && { ...original, updated_at: '' }),
    );
  }

  async function saveOrExplain() {
    if (await save()) return true;
    if (staleProject.kind) throw new Error(staleProject.reason);
    return false;
  }

  onDestroy(() => {
    stopDirtyGuard?.();
    for (const guard of [settingsGuard, calendarGuard, scenarioGuard, scenarioChartGuard]) guard.close();
  });

  // The answer can arrive after the user left and opened another project.
  function showInSession(stored: ProjectMeta) {
    if (session.project?.id === stored.id) session.project = stored;
  }

  let dirty = $derived(
    draft !== null && original !== null && JSON.stringify(draft) !== JSON.stringify(original),
  );

  // Fields the backend owns/mutates independently of this form -- always
  // taken from the server response, never diffed against a stale draft
  // copy. Derived from ProjectMeta's full key set minus the fields this
  // form actually edits (see rebase-editable-changes.ts for why a
  // blocklist, not an allowlist).
  const PROJECT_META_BACKEND_OWNED_KEYS: readonly (keyof ProjectMeta)[] = [
    'id',
    'created_at',
    'updated_at',
  ];

  async function save() {
    if (!draft || busy) return false;
    // Preserve edits made while this snapshot is being saved.
    const savingDraft = { ...draft };
    busy = true;
    error = '';
    status = '';
    try {
      const merged = normaliseProjectMeta(await desktopApi.UpdateProjectMeta(savingDraft));
      const latestDraft = draft;
      original = merged;
      showInSession(merged);
      staleProject.clear();
      if (latestDraft && JSON.stringify(latestDraft) !== JSON.stringify(savingDraft)) {
        draft = rebaseEditableChanges(merged, savingDraft, latestDraft, PROJECT_META_BACKEND_OWNED_KEYS);
        return true;
      }
      draft = { ...merged };
      status = 'Saved.';
      return true;
    } catch (err: any) {
      if (staleProject.note(err)) return false;
      // Keep the latest draft for correction/retry, but never display an
      // unconfirmed reporting currency as the project's persisted currency.
      if (original) draft.currency_code = original.currency_code;
      error = `Save failed: ${err}`;
      return false;
    } finally {
      busy = false;
    }
  }

  async function readStoredProject() {
    const stored = normaliseProjectMeta(await desktopApi.GetProjectMeta());
    original = stored;
    showInSession(stored);
    return stored;
  }

  async function showStoredProject() {
    draft = { ...(await readStoredProject()) };
  }

  async function rebaseProject() {
    const stored = await readStoredProject();
    if (draft) draft = withStoredFields(draft, stored, PROJECT_META_BACKEND_OWNED_KEYS);
  }

  function revert() {
    if (original) draft = { ...original };
    staleProject.clear();
  }

  // Set when the stored export and signing settings could not be read. The
  // form then shows defaults, and saving them would overwrite the stored
  // certificate, timestamping and compliance mode (SET-01), so saving waits
  // until a load succeeds.
  let settingsLoadError = $state('');

  type StoredSettings = Awaited<ReturnType<typeof desktopApi.GetSettings>>;
  // The settings as stored when the form was filled or last saved.
  let settingsBase: StoredSettings;
  // Until then the form shows defaults that are not the project's.
  let settingsLoaded = $state(false);
  const settingsGuard = createDraftGuard(
    () => JSON.stringify([
      exportTheme, autoRepair, certPath, signatureMethod, gpgKeyID, timestampEnabled,
      tsaEndpoint, tsaPolicyOID, tsaRootCertPath, complianceMode,
    ]),
    saveExportSettings,
    () => staleSettings.reason || settingsError,
    () => settingsBusy || settingsResetting,
  );

  const settingsLocked = $derived(!settingsLoaded || settingsBusy || settingsResetting);

  async function readSettingsBase() {
    settingsBase = await desktopApi.GetSettings();
  }

  function showSettings(s: StoredSettings) {
    settingsBase = s;
    exportTheme = exportThemeValue(s.export_theme);
    autoRepair = s.auto_repair;
    certPath = s.cert_path ?? '';
    signatureMethod = signatureMethodValue(s.signature_method, s.signature_enabled);
    gpgKeyID = s.gpg_key_id ?? '';
    timestampEnabled = s.timestamp_enabled ?? false;
    tsaEndpoint = s.tsa_endpoint ?? '';
    tsaPolicyOID = s.tsa_policy_oid ?? '';
    tsaRootCertPath = s.tsa_root_cert_path ?? '';
    complianceMode = s.compliance_mode ?? false;
    settingsLoaded = true;
    settingsGuard.arm();
  }

  async function showStoredSettings() {
    showSettings(await desktopApi.GetSettings());
  }

  async function loadExportSettings() {
    try {
      await showStoredSettings();
      settingsLoadError = '';
    } catch (err: any) {
      settingsLoadError = t('projectSettings.exportSettings.loadFailed', { error: String(err?.message ?? err) });
    }
  }

  async function saveExportSettings(): Promise<boolean> {
    if (!settingsLoaded) return false;
    settingsBusy = true;
    settingsStatus = '';
    settingsError = '';
    try {
      settingsBase = await desktopApi.SaveSettings({
        ...settingsBase,
        export_theme: exportTheme,
        auto_repair: autoRepair,
        cert_path: certPath,
        signature_enabled: signatureMethod !== 'none',
        signature_method: signatureMethod,
        gpg_key_id: gpgKeyID,
        // A hidden PAdES option must never remain active after the user
        // switches to another signing method.
        timestamp_enabled: signatureMethod === 'pades' && timestampEnabled,
        tsa_endpoint: tsaEndpoint,
        tsa_policy_oid: tsaPolicyOID,
        tsa_root_cert_path: tsaRootCertPath,
        compliance_mode: complianceMode,
      }, settingsBase);
      staleSettings.clear();
      settingsGuard.arm();
      settingsStatus = 'Saved.';
      return true;
    } catch (err: any) {
      if (!staleSettings.note(err)) settingsError = `Save failed: ${err}`;
      return false;
    } finally {
      settingsBusy = false;
    }
  }

  let resetConfirming = $state(false);

  async function resetProjectSettings() {
    settingsResetting = true;
    settingsStatus = '';
    settingsError = '';
    try {
      const defaults = await desktopApi.ResetProjectSettings();
      showSettings(defaults);
      staleSettings.clear();
      // An empty saved font means IBM Plex Sans, as GetDefaultFont reports.
      defaultFont = defaults.default_font || DEFAULT_DOCUMENT_FONT;
      fontStatus = '';
      fontError = '';
      settingsLoadError = '';
      settingsStatus = 'Defaults restored.';
    } catch (err: any) {
      settingsError = `Reset failed: ${err}`;
    } finally {
      settingsResetting = false;
      resetConfirming = false;
    }
  }

  async function exportAuditVerificationReport() {
    auditReportBusy = true;
    auditReportStatus = '';
    auditReportError = '';
    try {
      const path = await desktopApi.ExportAuditVerificationReport();
      auditReportStatus = `Audit verification report exported to: ${path}`;
    } catch (err: any) {
      if (!String(err).includes('export cancelled')) auditReportError = `Audit verification report failed: ${err}`;
    } finally {
      auditReportBusy = false;
    }
  }

  async function exportAuditRepairEvidence() {
    auditRepairBusy = true;
    auditRepairStatus = '';
    auditRepairError = '';
    try {
      const path = await desktopApi.ExportAuditRepairEvidence();
      auditRepairStatus = `Audit repair evidence exported to: ${path}`;
    } catch (err: any) {
      if (!String(err).includes('export cancelled')) auditRepairError = `Audit repair evidence failed: ${err}`;
    } finally {
      auditRepairBusy = false;
    }
  }

  // Asks the backend whether an unencrypted copy is still there to offer.
  // Only the open encrypted project can answer yes.
  async function refreshPlaintextCopy() {
    if (!session.projectPath || encryptionState !== 'encrypted') {
      plaintextCopyPath = '';
      return;
    }
    try {
      plaintextCopyPath = await desktopApi.PlaintextCopyPath(session.projectPath);
    } catch {
      plaintextCopyPath = '';
    }
  }

  async function deletePlaintextCopy() {
    if (!session.projectPath || copyDeleteBusy) return;
    copyDeleteBusy = true;
    copyDeleteError = '';
    copyDeleteStatus = '';
    // Only the backend's success says the copy is gone (it reports a copy
    // already gone as deleted); a refusal stays an alert whatever the
    // follow-up query finds, since an empty answer can also mean the project
    // is not open or the check failed.
    let deleted = false;
    try {
      await desktopApi.DeletePlaintextCopy(session.projectPath);
      deleted = true;
      copyDeleteStatus = t('projectSettings.encryption.copyDeleted');
    } catch (err: any) {
      copyDeleteError = t('projectSettings.encryption.copyDeleteFailed', { error: String(err?.message ?? err) });
    } finally {
      copyDeleteBusy = false;
      copyDeleteConfirming = false;
    }
    await refreshPlaintextCopy();
    if (deleted) {
      // The Delete button is gone; keep focus somewhere meaningful.
      copyStatusEl?.focus();
    }
  }

  async function loadEncryptionState() {
    encryptionError = '';
    copyDeleteStatus = '';
    copyDeleteError = '';
    if (!session.projectPath) {
      encryptionState = 'unknown';
      encryptionError = 'Open this project from the project list before checking database encryption.';
      return;
    }
    try {
      const encrypted = await desktopApi.IsProjectEncrypted(session.projectPath);
      encryptionState = encrypted ? 'encrypted' : 'plaintext';
    } catch (err: any) {
      encryptionState = 'unknown';
      encryptionError = `Could not check encryption: ${err}`;
    }
    await refreshPlaintextCopy();
  }

  async function createBackup() {
    if (!session.projectPath) return;
    archiveBusy = true;
    archiveStatus = '';
    archiveError = '';
    try {
      archiveStatus = await desktopApi.SecureArchive(session.projectPath, archiveIncludeCert);
      archiveIncludeCert = false;
    } catch (err: any) {
      archiveError = `Backup failed: ${err?.message ?? err}`;
    } finally {
      archiveBusy = false;
    }
  }

  // A cancelled picker returns an empty path, so an error here is a real
  // failure (for example the window is not ready) and is shown.
  async function chooseCert() {
    try {
      const p = await desktopApi.ChooseCertFile();
      if (p) certPath = p;
    } catch (err: any) {
      settingsError = t('projectSettings.exportSettings.pickFailed', { error: String(err?.message ?? err) });
    }
  }

  async function chooseTSARootCert() {
    try {
      const path = await desktopApi.ChooseTSARootCertFile();
      if (path) tsaRootCertPath = path;
    } catch (err: any) {
      settingsError = t('projectSettings.exportSettings.pickFailed', { error: String(err?.message ?? err) });
    }
  }

  async function applyFont() {
    if (!defaultFont) return;
    fontBusy = true;
    fontStatus = '';
    fontError = '';
    try {
      await desktopApi.SetDefaultFont(defaultFont);
      fontStatus = `This project's documents now use ${defaultFont}.`;
    } catch (err: any) {
      fontError = `Couldn't change the document font: ${err}`;
    } finally {
      fontBusy = false;
    }
  }

  async function importFont() {
    fontBusy = true;
    fontStatus = '';
    fontError = '';
    try {
      const fi = normaliseFont(await desktopApi.ImportFont());
      fonts = [...fonts.filter((f) => f.name !== fi.name), fi];
      defaultFont = fi.name;
      fontStatus = `Imported "${fi.name}" and selected it. Choose Apply font to use it.`;
    } catch (err: any) {
      // Closing the picker is not a failure.
      if (String(err?.message ?? err) !== 'no file selected') fontError = `Import failed: ${err}`;
    } finally {
      fontBusy = false;
    }
  }

  type ScheduleExportFormat = 'pdf' | 'docx' | 'odt' | 'csv' | 'html' | 'mspdi';

  async function exportScheduleReport(format: ScheduleExportFormat) {
    exporting = true;
    exportFormat = format;
    exportStatus = '';
    exportError = false;

    const exporters: Record<ScheduleExportFormat, () => Promise<string>> = {
      pdf: () => desktopApi.ExportScheduleReportPDF(),
      docx: () => desktopApi.ExportScheduleReportDOCX(),
      odt: () => desktopApi.ExportScheduleReportODT(),
      csv: () => desktopApi.ExportScheduleReportCSV(),
      html: () => desktopApi.ExportScheduleReportHTML(),
      mspdi: () => desktopApi.ExportScheduleReportMSPDI(),
    };

    try {
      const path = await exporters[format]();
      exportStatus = `Exported to: ${path}`;
    } catch (err: any) {
      if (String(err).includes('export cancelled')) return;
      exportError = true;
      exportStatus = `Export failed: ${err}`;
    } finally {
      exporting = false;
      exportFormat = null;
    }
  }

  function parseCapacityPairs(raw: string, field: string, weekly = false): Record<number, number> {
    const out: Record<number, number> = {};
    const trimmed = raw.trim();
    if (!trimmed) return out;
    for (const token of trimmed.split(/[,\n]+/)) {
      const part = token.trim();
      if (!part) continue;
      const match = part.match(/^(-?\d+)\s*[:=]\s*(-?\d+(?:\.\d+)?)$/);
      if (!match) throw new Error(`${field} entry "${part}" must be day:capacity`);
      const day = Number(match[1]);
      const capacity = Number(match[2]);
      if (!Number.isInteger(day) || day < 0 || (weekly && day > 6)) {
        throw new Error(`${field} day ${day} is out of range`);
      }
      if (!Number.isFinite(capacity) || capacity < 0) {
        throw new Error(`${field} capacity for day ${day} must be zero or greater`);
      }
      out[day] = capacity;
    }
    return out;
  }

  function parseNotePairs(raw: string): Record<number, string> {
    const out: Record<number, string> = {};
    const trimmed = raw.trim();
    if (!trimmed) return out;
    for (const token of trimmed.split(/\n+/)) {
      const part = token.trim();
      if (!part) continue;
      const match = part.match(/^(-?\d+)\s*[:=]\s*(.+)$/);
      if (!match) throw new Error(`Note entry "${part}" must be day:note`);
      const day = Number(match[1]);
      if (!Number.isInteger(day) || day < 0) throw new Error(`Note day ${day} is out of range`);
      out[day] = match[2].trim();
    }
    return out;
  }

  function formatCapacityPairs(values: Record<number, number> | undefined): string {
    if (!values) return '';
    return Object.entries(values)
      .sort(([a], [b]) => Number(a) - Number(b))
      .map(([day, capacity]) => `${day}:${capacity}`)
      .join(', ');
  }

  function formatNotePairs(values: Record<number, string> | undefined): string {
    if (!values) return '';
    return Object.entries(values)
      .sort(([a], [b]) => Number(a) - Number(b))
      .map(([day, note]) => `${day}: ${note}`)
      .join('\n');
  }

  async function loadResourceCalendars() {
    resourceCalendarError = '';
    try {
      resourceCalendars = ((await desktopApi.ListResourceCalendars() ?? []).map(normaliseResourceCalendar)) ?? [];
    } catch (err: any) {
      resourceCalendarError = `Could not load resource calendars: ${err}`;
    }
  }

  function editResourceCalendar(c: ResourceCalendar) {
    resourceCalendarDraft = {
      id: c.id,
      name: c.name,
      resource: c.resource,
      default_capacity: c.default_capacity || 1,
      weekly_capacity: formatCapacityPairs(c.weekly_capacity),
      overrides: formatCapacityPairs(c.overrides),
      skill_tags: (c.skill_tags ?? []).join(', '),
      notes: formatNotePairs(c.notes),
      created_at: c.created_at,
      updated_at: c.updated_at,
    };
    calendarGuard.arm();
    staleCalendar.clear();
    resourceCalendarStatus = '';
    resourceCalendarError = '';
  }

  function resetResourceCalendarDraft() {
    resourceCalendarDraft = emptyResourceCalendarDraft();
    calendarGuard.arm();
    staleCalendar.clear();
    resourceCalendarStatus = '';
    resourceCalendarError = '';
  }

  async function saveResourceCalendar(): Promise<boolean> {
    resourceCalendarBusy = true;
    resourceCalendarStatus = '';
    resourceCalendarError = '';
    try {
      const defaultCapacity = Number(resourceCalendarDraft.default_capacity);
      if (!Number.isFinite(defaultCapacity) || defaultCapacity <= 0) {
        throw new Error('Default capacity must be greater than zero');
      }
      const saved = normaliseResourceCalendar(await desktopApi.SaveResourceCalendar({
        id: resourceCalendarDraft.id,
        project_id: '',
        name: resourceCalendarDraft.name.trim(),
        resource: resourceCalendarDraft.resource.trim(),
        default_capacity: defaultCapacity,
        weekly_capacity: parseCapacityPairs(
          resourceCalendarDraft.weekly_capacity,
          'Weekly capacity',
          true,
        ),
        overrides: parseCapacityPairs(resourceCalendarDraft.overrides, 'Override capacity'),
        skill_tags: resourceCalendarDraft.skill_tags
          .split(',')
          .map((tag) => tag.trim())
          .filter(Boolean),
        notes: parseNotePairs(resourceCalendarDraft.notes),
        created_at: resourceCalendarDraft.created_at,
        updated_at: resourceCalendarDraft.updated_at,
      }));
      staleCalendar.clear();
      resourceCalendars = [
        ...resourceCalendars.filter((c) => c.id !== saved.id),
        saved,
      ].sort((a, b) => `${a.resource}${a.name}`.localeCompare(`${b.resource}${b.name}`));
      resourceCalendarDraft = emptyResourceCalendarDraft();
      calendarGuard.arm();
      resourceCalendarStatus = 'Saved.';
      return true;
    } catch (err: any) {
      if (!staleCalendar.note(err)) resourceCalendarError = `Save failed: ${err?.message ?? err}`;
      return false;
    } finally {
      resourceCalendarBusy = false;
    }
  }

  async function storedCalendar(): Promise<ResourceCalendar | undefined> {
    const id = resourceCalendarDraft.id;
    resourceCalendars = ((await desktopApi.ListResourceCalendars()) ?? []).map(normaliseResourceCalendar);
    return resourceCalendars.find((c) => c.id === id);
  }

  async function showStoredCalendar(): Promise<boolean> {
    const stored = await storedCalendar();
    if (stored) editResourceCalendar(stored);
    return stored !== undefined;
  }

  async function rebaseCalendar() {
    const stored = await storedCalendar();
    if (stored) resourceCalendarDraft.updated_at = stored.updated_at; // else saving says it is deleted
  }

  async function deleteResourceCalendar(id: string) {
    resourceCalendarBusy = true;
    resourceCalendarStatus = '';
    resourceCalendarError = '';
    try {
      await desktopApi.DeleteResourceCalendar(id);
      resourceCalendars = resourceCalendars.filter((c) => c.id !== id);
      if (resourceCalendarDraft.id === id) resetResourceCalendarDraft();
      resourceCalendarStatus = 'Deleted.';
    } catch (err: any) {
      resourceCalendarError = `Delete failed: ${err}`;
    } finally {
      resourceCalendarBusy = false;
      calendarToDelete = null;
    }
  }

  async function loadScenarios() {
    scenarioError = '';
    try {
      const loaded = (await desktopApi.ListScenarios()) ?? [];
      scenarios = loaded;
      scenariosListed = true;
      normalizeScenarioCopyDraft(loaded, scenarioSourceCharts);
      await loadScenarioChartCopies(loaded);
    } catch (err: any) {
      scenarioError = `Could not load scenarios: ${err}`;
    }
  }

  async function loadChartKindNames() {
    try {
      chartKindNames = new Map(((await desktopApi.ListChartKinds()) ?? []).map((d) => [d.kind, d.name]));
    } catch {
      // The stored kind is shown instead.
    }
  }

  async function loadScenarioSources() {
    scenarioCopyError = '';
    try {
      const loaded = (await desktopApi.ListChartSummaries('')) ?? [];
      scenarioSourceCharts = loaded;
      normalizeScenarioCopyDraft(scenarios, loaded);
      await Promise.all(loaded.filter((c) => scheduleKinds.has(c.kind)).map((c) => loadBaselines(c.id)));
    } catch (err: any) {
      scenarioCopyError = `Could not load source charts: ${err}`;
    }
  }

  // Only these charts can have a baseline (isScheduleKind in the backend).
  const scheduleKinds = new Set(['cpm', 'gantt']);

  async function loadBaselines(chartID: string) {
    try {
      const loaded = (await desktopApi.ListScheduleBaselineSummaries(chartID)) ?? [];
      baselinesByChart = { ...baselinesByChart, [chartID]: loaded };
    } catch (err: any) {
      scenarioCopyError = `Could not load baselines: ${err?.message ?? err}`;
    }
  }

  function sourceChartLabel(chart: ChartSummary): string {
    return `${chart.title || chart.kind} (${chartKindNames.get(chart.kind) ?? chart.kind})`;
  }

  // Every baseline a scenario can start from, with its chart, by the
  // baseline's ID.
  const knownBaselines = $derived(
    new Map(
      scenarioSourceCharts.flatMap((chart) =>
        (baselinesByChart[chart.id] ?? []).map((baseline) => [baseline.id, { baseline, chart }] as const),
      ),
    ),
  );

  // A stored ID may not be in the lists: older versions stored any text that
  // was typed, and a list can fail to load.
  function baselineText(id: string, withChart = false): string {
    const known = knownBaselines.get(id);
    if (!known) return t('scenario.baseline.notFound', { id });
    const label = baselineLabel(known.baseline);
    return withChart ? `${label} · ${known.chart.title || known.chart.kind}` : label;
  }

  // What a copy gets when no baseline is chosen for it: the scenario's own, if
  // that belongs to the chart (BranchScenarioChart in the backend).
  const defaultCopyBaseline = $derived.by(() => {
    const id = scenarios.find((s) => s.id === scenarioCopyDraft.scenario_id)?.source_baseline_id;
    if (!id) return t('scenario.baseline.none');
    const known = knownBaselines.get(id);
    if (known && known.chart.id !== scenarioCopyDraft.chart_id) return t('scenario.baseline.none');
    return t('scenario.baseline.fromScenario', { baseline: baselineText(id) });
  });

  async function loadScenarioChartCopies(items: Scenario[]) {
    const next: Record<string, ScenarioChartSummary[]> = {};
    for (const scenario of items) {
      next[scenario.id] = (await desktopApi.ListScenarioCharts(scenario.id)) ?? [];
    }
    scenarioChartCopies = next;
  }

  function normalizeScenarioCopyDraft(
    nextScenarios: Scenario[] = scenarios,
    nextCharts: ChartSummary[] = scenarioSourceCharts,
  ) {
    const scenarioID = nextScenarios.some((s) => s.id === scenarioCopyDraft.scenario_id)
      ? scenarioCopyDraft.scenario_id
      : nextScenarios[0]?.id ?? '';
    const chartID = nextCharts.some((c) => c.id === scenarioCopyDraft.chart_id)
      ? scenarioCopyDraft.chart_id
      : nextCharts[0]?.id ?? '';
    scenarioCopyDraft = {
      scenario_id: scenarioID,
      chart_id: chartID,
      baseline_id: chartID === scenarioCopyDraft.chart_id ? scenarioCopyDraft.baseline_id : '',
    };
  }

  function scenarioCopiesFor(id: string): ScenarioChartSummary[] {
    return scenarioChartCopies[id] ?? [];
  }

  function handleScenarioSourceChartChange() {
    scenarioCopyDraft = { ...scenarioCopyDraft, baseline_id: '' };
    scenarioCopyStatus = '';
    scenarioCopyError = '';
  }

  function editScenario(s: Scenario) {
    scenarioDraft = {
      id: s.id,
      name: s.name,
      source_baseline_id: s.source_baseline_id ?? '',
      description: s.description ?? '',
      is_active: s.is_active,
      updated_at: s.updated_at,
    };
    scenarioGuard.arm();
    staleScenario.clear();
    scenarioStatus = '';
    scenarioError = '';
  }

  function resetScenarioDraft() {
    scenarioDraft = emptyScenarioDraft();
    scenarioGuard.arm();
    staleScenario.clear();
    scenarioStatus = '';
    scenarioError = '';
  }

  async function saveScenario(): Promise<boolean> {
    scenarioBusy = true;
    scenarioStatus = '';
    scenarioError = '';
    try {
      const name = scenarioDraft.name.trim();
      if (!name) throw new Error('Scenario name is required');
      const saved = await desktopApi.SaveScenario({
        id: scenarioDraft.id,
        project_id: '',
        name,
        source_baseline_id: scenarioDraft.source_baseline_id,
        description: scenarioDraft.description.trim(),
        is_active: scenarioDraft.is_active,
        created_at: '',
        updated_at: scenarioDraft.updated_at,
      });
      staleScenario.clear();
      const next = [
        saved,
        ...scenarios.filter((s) => s.id !== saved.id).map((s) => ({
          ...s,
          is_active: saved.is_active ? false : s.is_active,
        })),
      ].sort((a, b) => Number(b.is_active) - Number(a.is_active) || a.name.localeCompare(b.name));
      scenarios = next;
      if (!scenarioCopyDraft.scenario_id) {
        scenarioCopyDraft = { ...scenarioCopyDraft, scenario_id: saved.id };
      }
      scenarioDraft = emptyScenarioDraft();
      scenarioGuard.arm();
      scenarioStatus = 'Saved.';
      // Making one active changed the others as stored; an edit of one of
      // them has to start from that.
      if (saved.is_active) await loadScenarios();
      return true;
    } catch (err: any) {
      if (!staleScenario.note(err)) scenarioError = `Save failed: ${err?.message ?? err}`;
      return false;
    } finally {
      scenarioBusy = false;
    }
  }

  async function storedScenario(): Promise<Scenario | undefined> {
    const id = scenarioDraft.id;
    scenarios = (await desktopApi.ListScenarios()) ?? [];
    return scenarios.find((s) => s.id === id);
  }

  async function showStoredScenario(): Promise<boolean> {
    const stored = await storedScenario();
    if (stored) editScenario(stored);
    return stored !== undefined;
  }

  async function rebaseScenario() {
    const stored = await storedScenario();
    if (stored) scenarioDraft.updated_at = stored.updated_at; // else saving says it is deleted
  }

  const scenarioDeleteText = $derived.by(() => {
    if (!scenarioToDelete) return '';
    const { id, name } = scenarioToDelete;
    const count = scenarioCopiesFor(id).length;
    return count
      ? t('projectSettings.scenario.deleteBody', { name, count })
      : t('projectSettings.scenario.deleteBodyEmpty', { name });
  });

  async function deleteScenario(id: string) {
    scenarioBusy = true;
    scenarioStatus = '';
    scenarioError = '';
    try {
      await desktopApi.DeleteScenario(id);
      scenarios = scenarios.filter((s) => s.id !== id);
      const remainingCopies = { ...scenarioChartCopies };
      delete remainingCopies[id];
      scenarioChartCopies = remainingCopies;
      if (scenarioDraft.id === id) resetScenarioDraft();
      // Its copies are deleted with it, also one that is being edited.
      if (scenarioChartDraft.scenario_id === id) cancelScenarioChartEdit();
      normalizeScenarioCopyDraft(scenarios, scenarioSourceCharts);
      scenarioStatus = 'Deleted.';
    } catch (err: any) {
      scenarioError = `Delete failed: ${err}`;
    } finally {
      scenarioBusy = false;
      scenarioToDelete = null;
    }
  }

  async function branchScenarioChart() {
    scenarioCopyBusy = true;
    scenarioCopyStatus = '';
    scenarioCopyError = '';
    try {
      if (!scenarioCopyDraft.scenario_id) throw new Error('Select a scenario');
      if (!scenarioCopyDraft.chart_id) throw new Error('Select a source chart');
      const copied = await desktopApi.BranchScenarioChart(
        scenarioCopyDraft.scenario_id,
        scenarioCopyDraft.chart_id,
        scenarioCopyDraft.baseline_id,
      );
      scenarioChartCopies = {
        ...scenarioChartCopies,
        [copied.scenario_id]: [
          scenarioChartSummary(copied),
          ...scenarioCopiesFor(copied.scenario_id).filter((chart) => chart.id !== copied.id),
        ],
      };
      scenarioCopyStatus = 'Copied chart into scenario.';
    } catch (err: any) {
      scenarioCopyError = `Copy failed: ${err?.message ?? err}`;
    } finally {
      scenarioCopyBusy = false;
    }
  }

  async function editScenarioChart(copy: ScenarioChartSummary) {
    scenarioChartEditBusy = true;
    scenarioChartEditStatus = '';
    scenarioChartEditError = '';
    try {
      await showStoredScenarioChart(copy.id);
    } catch (err: any) {
      scenarioChartEditError = `Could not open the copy: ${err?.message ?? err}`;
    } finally {
      scenarioChartEditBusy = false;
    }
  }

  async function showStoredScenarioChart(id = scenarioChartDraft.id) {
    // The backend keeps the copy's baseline whatever a save sends.
    scenarioChartDraft = { ...(await desktopApi.GetScenarioChart(id)), baseline_data: '' };
    scenarioChartGuard.arm();
    staleScenarioChart.clear();
  }

  async function rebaseScenarioChart() {
    const stored = await desktopApi.GetScenarioChart(scenarioChartDraft.id);
    scenarioChartDraft.updated_at = stored.updated_at;
  }

  function cancelScenarioChartEdit() {
    staleScenarioChart.clear();
    scenarioChartDraft = emptyScenarioChartDraft();
    scenarioChartGuard.arm();
    scenarioChartEditStatus = '';
    scenarioChartEditError = '';
  }

  async function saveScenarioChart(): Promise<boolean> {
    if (!scenarioChartDraft.id) return false;
    scenarioChartEditBusy = true;
    scenarioChartEditStatus = '';
    scenarioChartEditError = '';
    try {
      const saved = await desktopApi.SaveScenarioChart({
        ...scenarioChartDraft,
        title: scenarioChartDraft.title.trim(), // blank keeps the stored one
        data: compactJSON(scenarioChartDraft.data || '{}'),
        config: compactJSON(scenarioChartDraft.config || '{}'),
      });
      staleScenarioChart.clear();
      scenarioChartCopies = {
        ...scenarioChartCopies,
        [saved.scenario_id]: [
          scenarioChartSummary(saved),
          ...scenarioCopiesFor(saved.scenario_id).filter((chart) => chart.id !== saved.id),
        ],
      };
      const remainingComparisons = { ...scenarioComparisons };
      delete remainingComparisons[saved.id];
      scenarioComparisons = remainingComparisons;
      scenarioChartDraft = emptyScenarioChartDraft();
      scenarioChartGuard.arm();
      scenarioChartEditStatus = 'Scenario edits saved.';
      return true;
    } catch (err: any) {
      if (staleScenarioChart.note(err)) return false;
      const shown: any = explainTooLarge(err);
      scenarioChartEditError = `Save failed: ${shown?.message ?? shown}`;
      return false;
    } finally {
      scenarioChartEditBusy = false;
    }
  }

  async function promoteScenarioChart(chart: ScenarioChartSummary) {
    scenarioPromotionBusy = chart.id;
    scenarioPromotionStatus = '';
    scenarioPromotionError = '';
    try {
      const name = scenarioPromotionName.trim();
      if (!name) throw new Error('Baseline name is required');
      const promoted = await desktopApi.PromoteScenarioChartToBaseline(chart.id, name);
      scenarioPromotionName = '';
      scenarioPromotionStatus = `Promoted ${promoted.name}.`;
      await loadBaselines(promoted.chart_id);
    } catch (err: any) {
      scenarioPromotionError = `Promotion failed: ${err?.message ?? err}`;
    } finally {
      scenarioPromotionBusy = '';
    }
  }

  function scenarioVarianceRows(chartID: string): ScheduleVariance[] {
    return Object.values(scenarioComparisons[chartID] ?? {}).sort((a, b) =>
      a.task_id.localeCompare(b.task_id),
    );
  }

  function formatScenarioVariance(days: number): string {
    if (Math.abs(days) < 1e-9) return '0.0d';
    return `${days > 0 ? '+' : ''}${days.toFixed(1)}d`;
  }

  async function compareScenarioChart(chart: ScenarioChartSummary) {
    scenarioCompareBusy = chart.id;
    scenarioCompareError = '';
    try {
      const variances = await desktopApi.CompareScenarioChart(chart.id);
      // The copy was saved or deleted meanwhile, so this describes the one before.
      if (!scenarioCopiesFor(chart.scenario_id).includes(chart)) return;
      scenarioComparisons = { ...scenarioComparisons, [chart.id]: definedEntries(variances) };
    } catch (err: any) {
      scenarioCompareError = `Comparison failed: ${err?.message ?? err}`;
    } finally {
      scenarioCompareBusy = '';
    }
  }

</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">Project Settings</h1>
    </div>
    <div class="flex gap-2">
      <button
        onclick={revert}
        disabled={!dirty || busy}
        class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-30 px-3 py-1 rounded"
      >
        Revert details
      </button>
      <button
        onclick={save}
        disabled={!dirty || busy}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        {busy ? 'Saving details…' : 'Save details'}
      </button>
    </div>
  </header>

  <main class="p-6 max-w-3xl mx-auto space-y-6">
    <StaleSaveNotice stale={staleProject} load={showStoredProject} rebase={rebaseProject} {save} />
    {#if error}
      <p class="text-xs text-red-400" role="alert">{error}</p>
    {/if}
    {#if calendarPolicyError}
      <p class="text-xs text-red-400" role="alert">{calendarPolicyError}</p>
    {/if}
    {#if status}
      <p class="text-xs text-cyan-400">{status}</p>
    {/if}

    {#if !draft}
      <p class="text-sm text-slate-500">Loading…</p>
    {:else}
      <Tabs tabs={settingsTabs} bind:activeTab idPrefix="settings" label="Project settings sections" />

      {#if activeTab === 'general'}
      <div id="settings-panel-general" role="tabpanel" aria-labelledby="settings-tab-general" tabindex="0" class="space-y-6">
      <!-- Identity -->
      <section class="grid grid-cols-1 md:grid-cols-2 gap-3">
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Project name</span>
          <input
            bind:value={draft.name}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          />
        </label>
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Owner</span>
          <input
            bind:value={draft.owner}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          />
        </label>
        <label class="block md:col-span-2">
          <span class="text-xs text-slate-500 uppercase">Description</span>
          <textarea
            bind:value={draft.description}
            rows="3"
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          ></textarea>
        </label>
      </section>

      <!-- Classification (Launchpad fields) -->
      <section>
        <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
          Classification
        </h2>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Industry</span>
            <select
              bind:value={draft.industry}
              onchange={clearMethodologyOnIndustryChange}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
            >
              <option value="">(none)</option>
              <option value="business">Business</option>
              <option value="administration">Administration</option>
              <option value="engineering">Engineering</option>
              <option value="software">Software</option>
              <option value="construction">Construction</option>
              <option value="custom">Custom</option>
            </select>
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Sub-category</span>
            <input
              bind:value={draft.sub_category}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Methodology</span>
            <select
              bind:value={draft.methodology}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
            >
              <option value="">(none)</option>
              {#each methodologyOptions as m (m.id)}
                <option value={m.id}>{m.label}</option>
              {/each}
            </select>
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Business calendar policy</span>
            <select
              bind:value={draft.country_code}
              onchange={resetTimeZoneForCountry}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
            >
              {#each calendarPolicies as policy (policy.country_code)}
                <option value={policy.country_code}>{policy.name}</option>
              {/each}
            </select>
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Schedule and time-series time zone</span>
            <select bind:value={draft.time_zone} class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded">
              {#each timeZonesFor(draft.country_code) as timeZone (timeZone)}
                <option value={timeZone}>{timeZone}</option>
              {/each}
            </select>
          </label>
        </div>
      </section>

      <!-- Lifecycle -->
      <section>
        <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
          Lifecycle
        </h2>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Status</span>
            <select
              bind:value={draft.status}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
            >
              <option value="planning">Planning</option>
              <option value="active">Active</option>
              <option value="on_hold">On hold</option>
              <option value="complete">Complete</option>
              <option value="cancelled">Cancelled</option>
            </select>
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Phase</span>
            <select
              bind:value={draft.phase}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
            >
              <option value="initiation">Initiation</option>
              <option value="planning">Planning</option>
              <option value="execution">Execution</option>
              <option value="monitoring">Monitoring</option>
              <option value="closing">Closing</option>
            </select>
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">Start date</span>
            <input
              type="date"
              bind:value={draft.start_date}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-xs text-slate-500 uppercase">End date</span>
            <input
              type="date"
              bind:value={draft.end_date}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block md:col-span-2">
            <span class="text-xs text-slate-500 uppercase">Budget</span>
            <input
              type="text"
              inputmode="decimal"
              autocomplete="off"
              bind:value={draft.budget}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            />
            <span class="block text-[10px] text-slate-500 mt-1">
              Feeds the Dashboard Budget panel via stakeholder rates × work-item points.
            </span>
           </label>
          <label class="block md:col-span-2">
            <span class="text-xs text-slate-500 uppercase">Reporting currency</span>
            <select
              aria-describedby="reporting-currency-help"
              bind:value={draft.currency_code}
              class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
            >
              {#each projectCurrencies as [code, label] (code)}
                <option value={code}>{label}</option>
              {/each}
            </select>
            <span id="reporting-currency-help" class="block text-[10px] text-slate-500 mt-1">
              Used for all Cost Control amounts. It can change only while this project has no Budget value, Cost Control entry, non-zero reserve balance, or approved Cost Control baseline, because GoPMgr does not convert stored values.
            </span>
          </label>
       </div>
     </section>
      </div>
      {/if}

      {#if activeTab === 'scenarios'}
      <div id="settings-panel-scenarios" role="tabpanel" aria-labelledby="settings-tab-scenarios" tabindex="0" class="space-y-6">
      <!-- What-if Scenarios -->
      <section>
        <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
          What-if Scenarios
        </h2>
        <div class="space-y-3">
          {#if scenarios.length > 0}
            <div class="divide-y divide-slate-800 border border-slate-800 rounded overflow-hidden">
              {#each scenarios as scenario (scenario.id)}
                <div class="grid grid-cols-1 md:grid-cols-[1fr_auto] gap-2 p-3 bg-slate-900/40">
                  <div>
                    <div class="flex flex-wrap items-center gap-2">
                      <p class="text-sm font-semibold text-slate-100">{scenario.name}</p>
                      {#if scenario.is_active}
                        <span class="text-[10px] uppercase tracking-widest text-cyan-200 border border-cyan-900/70 bg-cyan-950/40 px-2 py-0.5 rounded">
                          Active
                        </span>
                      {/if}
                    </div>
                    {#if scenario.description}
                      <p class="text-xs text-slate-400 mt-1">{scenario.description}</p>
                    {/if}
                    {#if scenario.source_baseline_id}
                      <p class="text-xs text-slate-500 mt-1">
                        {t('scenario.baseline.source', { baseline: baselineText(scenario.source_baseline_id, true) })}
                      </p>
                    {/if}
                    {#if scenarioCopiesFor(scenario.id).length > 0}
                      <p class="text-[10px] text-cyan-300 uppercase mt-1">
                        {scenarioCopiesFor(scenario.id).length} copied chart{scenarioCopiesFor(scenario.id).length === 1 ? '' : 's'}
                      </p>
                    {/if}
                  </div>
                  <div class="flex items-start gap-2 md:justify-end">
                    <button
                      onclick={() => scenarioGuard.replace(() => editScenario(scenario))}
                      disabled={scenarioBusy}
                      class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded"
                    >
                      Edit
                    </button>
                    <button
                      onclick={() => (scenarioToDelete = scenario)}
                      disabled={scenarioBusy}
                      class="text-xs bg-red-950/60 hover:bg-red-900/70 disabled:opacity-50 text-red-100 px-3 py-1 rounded border border-red-900/70"
                    >
                      Delete
                    </button>
                  </div>
                </div>
              {/each}
            </div>
          {:else if scenariosListed}
            <p class="text-xs text-slate-500 border border-slate-800 rounded bg-slate-900/40 p-3">
              No what-if scenarios yet.
            </p>
          {/if}

          <ConfirmDialog
            open={scenarioToDelete !== null}
            title={t('projectSettings.scenario.deleteTitle')}
            message={scenarioDeleteText}
            confirmLabel={t('common.delete')}
            busy={scenarioBusy}
            onConfirm={() => { if (scenarioToDelete) void deleteScenario(scenarioToDelete.id); }}
            onCancel={() => (scenarioToDelete = null)}
          />

          <div class="grid grid-cols-1 md:grid-cols-2 gap-3" inert={scenarioBusy}>
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Scenario name</span>
              <input
                bind:value={scenarioDraft.name}
                class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
              />
            </label>
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Source baseline</span>
              <select
                bind:value={scenarioDraft.source_baseline_id}
                class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
              >
                <option value="">{t('scenario.baseline.none')}</option>
                {#if scenarioDraft.source_baseline_id && !knownBaselines.has(scenarioDraft.source_baseline_id)}
                  <option value={scenarioDraft.source_baseline_id}>{baselineText(scenarioDraft.source_baseline_id)}</option>
                {/if}
                {#each scenarioSourceCharts.filter((c) => baselinesByChart[c.id]?.length) as chart (chart.id)}
                  <optgroup label={sourceChartLabel(chart)}>
                    {#each baselinesByChart[chart.id] as baseline (baseline.id)}
                      <option value={baseline.id}>{baselineLabel(baseline)}</option>
                    {/each}
                  </optgroup>
                {/each}
              </select>
            </label>
            <label class="block md:col-span-2">
              <span class="text-xs text-slate-500 uppercase">Description</span>
              <textarea
                bind:value={scenarioDraft.description}
                rows="2"
                class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
              ></textarea>
            </label>
            <label class="flex items-center gap-3 cursor-pointer md:col-span-2">
              <input type="checkbox" bind:checked={scenarioDraft.is_active} class="accent-cyan-500" />
              <span class="text-sm text-slate-300">Set as active scenario</span>
            </label>
          </div>

          <div class="flex flex-wrap gap-2">
            <button
              onclick={saveScenario}
              disabled={scenarioBusy}
              class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
            >
              {scenarioBusy ? 'Saving…' : scenarioDraft.id ? 'Update scenario' : 'Add scenario'}
            </button>
            <button
              onclick={() => scenarioGuard.replace(resetScenarioDraft)}
              disabled={scenarioBusy}
              class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded"
            >
              Clear
            </button>
          </div>

          {#if scenarioStatus}
            <p class="text-xs text-cyan-400">{scenarioStatus}</p>
          {/if}
          <StaleSaveNotice stale={staleScenario} load={showStoredScenario} rebase={rebaseScenario} save={saveScenario} />
          {#if scenarioError}
            <p class="text-xs text-red-400" role="alert">{scenarioError}</p>
          {/if}

          <div class="border border-slate-800 rounded bg-slate-900/40 p-3 space-y-3">
            <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
              <label class="block">
                <span class="text-xs text-slate-500 uppercase">Scenario</span>
                <select
                  bind:value={scenarioCopyDraft.scenario_id}
                  disabled={scenarioCopyBusy || scenarios.length === 0}
                  class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
                >
                  {#if scenarios.length === 0}
                    <option value="">No scenarios</option>
                  {/if}
                  {#each scenarios as scenario (scenario.id)}
                    <option value={scenario.id}>{scenario.name}</option>
                  {/each}
                </select>
              </label>
              <label class="block">
                <span class="text-xs text-slate-500 uppercase">Source chart</span>
                <select
                  bind:value={scenarioCopyDraft.chart_id}
                  onchange={handleScenarioSourceChartChange}
                  disabled={scenarioCopyBusy || scenarioSourceCharts.length === 0}
                  class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
                >
                  {#if scenarioSourceCharts.length === 0}
                    <option value="">No charts</option>
                  {/if}
                  {#each scenarioSourceCharts as chart (chart.id)}
                    <option value={chart.id}>{sourceChartLabel(chart)}</option>
                  {/each}
                </select>
              </label>
              <label class="block md:col-span-2">
                <span class="text-xs text-slate-500 uppercase">Baseline</span>
                <select
                  bind:value={scenarioCopyDraft.baseline_id}
                  disabled={scenarioCopyBusy || !scenarioCopyDraft.chart_id}
                  class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
                >
                  <option value="">{defaultCopyBaseline}</option>
                  {#each baselinesByChart[scenarioCopyDraft.chart_id] ?? [] as baseline (baseline.id)}
                    <option value={baseline.id}>{baselineLabel(baseline)}</option>
                  {/each}
                </select>
              </label>
            </div>
            <p class="text-xs text-slate-500">{t('scenario.baseline.copyHelp')}</p>

            <div class="flex flex-wrap items-center gap-2">
              <button
                onclick={branchScenarioChart}
                disabled={scenarioCopyBusy || !scenarioCopyDraft.scenario_id || !scenarioCopyDraft.chart_id}
                class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
              >
                {scenarioCopyBusy ? 'Copying…' : 'Copy chart into scenario'}
              </button>
              {#if scenarioCopyStatus}
                <span class="text-xs text-cyan-400">{scenarioCopyStatus}</span>
              {/if}
              {#if scenarioCopyError}
                <span class="text-xs text-red-400" role="alert">{scenarioCopyError}</span>
              {/if}
            </div>

            {#if scenarioCopyDraft.scenario_id && scenarioCopiesFor(scenarioCopyDraft.scenario_id).length > 0}
              <div>
                <p class="text-[10px] uppercase tracking-widest text-slate-500 mb-2">
                  Copied scenario charts
                </p>
                <div class="grid grid-cols-1 md:grid-cols-[1fr_auto] gap-2 mb-2">
                  <label class="block">
                    <span class="text-xs text-slate-500 uppercase">Promoted baseline name</span>
                    <input
                      bind:value={scenarioPromotionName}
                      disabled={scenarioPromotionBusy !== ''}
                      class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
                    />
                  </label>
                  <div class="flex items-end">
                    {#if scenarioPromotionStatus}
                      <span class="text-xs text-cyan-400 pb-2">{scenarioPromotionStatus}</span>
                    {/if}
                    {#if scenarioChartEditStatus}
                      <span class="text-xs text-cyan-400 pb-2">{scenarioChartEditStatus}</span>
                    {/if}
                    {#if scenarioPromotionError}
                      <span class="text-xs text-red-400 pb-2" role="alert">{scenarioPromotionError}</span>
                    {/if}
                    {#if scenarioChartEditError}
                      <span class="text-xs text-red-400 pb-2" role="alert">{scenarioChartEditError}</span>
                    {/if}
                    {#if scenarioCompareError}
                      <span class="text-xs text-red-400 pb-2" role="alert">{scenarioCompareError}</span>
                    {/if}
                  </div>
                </div>
                <div class="divide-y divide-slate-800 border border-slate-800 rounded overflow-hidden">
                  {#each scenarioCopiesFor(scenarioCopyDraft.scenario_id) as chart (chart.id)}
                    <div class="px-3 py-2 bg-slate-950/60">
                      <div class="grid grid-cols-1 md:grid-cols-[1fr_auto] gap-2">
                        <div>
                          <span class="text-xs text-slate-200">{chart.title || chart.kind}</span>
                          <span class="block text-xs text-slate-500">
                            {chartKindNames.get(chart.kind) ?? chart.kind}{chart.source_baseline_id ? ` · ${t('scenario.baseline.ofCopy', { baseline: baselineText(chart.source_baseline_id) })}` : ''}
                          </span>
                        </div>
                        <div class="flex flex-wrap items-start gap-2 md:justify-end">
                          <button
                            onclick={() => goto('scenario_chart', chart.id)}
                            class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded"
                          >
                            Open editor
                          </button>
                          <button
                            onclick={() => scenarioChartGuard.replace(() => editScenarioChart(chart))}
                            disabled={scenarioChartEditBusy}
                            class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded"
                          >
                            Edit
                          </button>
                          <button
                            onclick={() => compareScenarioChart(chart)}
                            disabled={scenarioCompareBusy !== ''}
                            class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded"
                          >
                            {scenarioCompareBusy === chart.id ? 'Comparing…' : 'Compare to baseline'}
                          </button>
                          <button
                            onclick={() => promoteScenarioChart(chart)}
                            disabled={scenarioPromotionBusy !== '' || scenarioPromotionName.trim() === ''}
                            class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded"
                          >
                            {scenarioPromotionBusy === chart.id ? 'Promoting…' : 'Promote to baseline'}
                          </button>
                        </div>
                      </div>
                      {#if scenarioChartDraft.id === chart.id}
                        <div class="mt-3 border border-slate-800 rounded bg-slate-900/60 p-3 space-y-3">
                          <label class="block">
                            <span class="text-xs text-slate-500 uppercase">Scenario chart title</span>
                            <input
                              bind:value={scenarioChartDraft.title}
                              disabled={scenarioChartEditBusy}
                              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50"
                            />
                          </label>
                          <label class="block">
                            <span class="text-xs text-slate-500 uppercase">Scenario chart data JSON</span>
                            <textarea
                              bind:value={scenarioChartDraft.data}
                              disabled={scenarioChartEditBusy}
                              rows="5"
                              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50 font-mono text-[11px]"
                            ></textarea>
                          </label>
                          <label class="block">
                            <span class="text-xs text-slate-500 uppercase">Scenario chart config JSON</span>
                            <textarea
                              bind:value={scenarioChartDraft.config}
                              disabled={scenarioChartEditBusy}
                              rows="3"
                              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none disabled:opacity-50 font-mono text-[11px]"
                            ></textarea>
                          </label>
                          <StaleSaveNotice
                            stale={staleScenarioChart}
                            load={showStoredScenarioChart}
                            rebase={rebaseScenarioChart}
                            save={saveScenarioChart}
                          />
                          <div class="flex flex-wrap gap-2">
                            <button
                              onclick={saveScenarioChart}
                              disabled={scenarioChartEditBusy}
                              class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
                            >
                              {scenarioChartEditBusy ? 'Saving…' : 'Save scenario edits'}
                            </button>
                            <button
                              onclick={() => scenarioChartGuard.replace(cancelScenarioChartEdit)}
                              disabled={scenarioChartEditBusy}
                              class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded"
                            >
                              Cancel
                            </button>
                          </div>
                        </div>
                      {/if}
                      {#if scenarioComparisons[chart.id]}
                        {#if scenarioVarianceRows(chart.id).length > 0}
                          <div class="mt-2 grid grid-cols-[1fr_auto_auto] gap-x-3 gap-y-1 text-[10px] text-slate-400">
                            <span class="uppercase tracking-widest text-slate-500">Task</span>
                            <span class="uppercase tracking-widest text-slate-500">Start</span>
                            <span class="uppercase tracking-widest text-slate-500">Finish</span>
                            {#each scenarioVarianceRows(chart.id) as variance (variance.task_id)}
                              <span class="text-slate-300">{variance.task_title || variance.task_id}</span>
                              <span class={variance.start_var_days > 0 ? 'text-amber-300' : variance.start_var_days < 0 ? 'text-cyan-300' : 'text-slate-400'}>
                                {formatScenarioVariance(variance.start_var_days)}
                              </span>
                              <span class={variance.finish_var_days > 0 ? 'text-amber-300' : variance.finish_var_days < 0 ? 'text-cyan-300' : 'text-slate-400'}>
                                {formatScenarioVariance(variance.finish_var_days)}
                              </span>
                            {/each}
                          </div>
                        {:else}
                          <p class="mt-2 text-xs text-slate-500">
                            {chart.source_baseline_id ? 'No baseline variance' : t('scenario.baseline.nothingToCompare')}
                          </p>
                        {/if}
                      {/if}
                    </div>
                  {/each}
                </div>
              </div>
            {/if}
          </div>
        </div>
      </section>
      </div>
      {/if}

      {#if activeTab === 'resources'}
      <div id="settings-panel-resources" role="tabpanel" aria-labelledby="settings-tab-resources" tabindex="0" class="space-y-6">
      <!-- Resource Capacity -->
      <section>
        <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
           Resource Capacity
         </h2>
         <div class="space-y-3">
           {#if resourceCalendars.length > 0}
             <div class="divide-y divide-slate-800 border border-slate-800 rounded overflow-hidden">
               {#each resourceCalendars as calendar (calendar.id)}
                 <div class="grid grid-cols-1 md:grid-cols-[1fr_auto] gap-2 p-3 bg-slate-900/40">
                   <div>
                     <p class="text-sm font-semibold text-slate-100">{calendar.name || calendar.resource}</p>
                     <p class="text-xs text-slate-400">
                       {calendar.resource || 'Unassigned resource'} · default {calendar.default_capacity || 1}
                     </p>
                     {#if calendar.skill_tags?.length}
                       <p class="text-[10px] text-slate-500 uppercase mt-1">
                         {calendar.skill_tags.join(', ')}
                       </p>
                     {/if}
                   </div>
                   <div class="flex gap-2 md:justify-end">
                     <button
                       onclick={() => calendarGuard.replace(() => editResourceCalendar(calendar))}
                       disabled={resourceCalendarBusy}
                       class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded"
                     >
                       Edit
                     </button>
                     <button
                       onclick={() => (calendarToDelete = calendar)}
                       disabled={resourceCalendarBusy}
                       class="text-xs bg-red-950/60 hover:bg-red-900/70 disabled:opacity-50 text-red-100 px-3 py-1 rounded border border-red-900/70"
                     >
                       Delete
                     </button>
                   </div>
                 </div>
               {/each}
             </div>
           {/if}

           <ConfirmDialog
             open={calendarToDelete !== null}
             title={t('projectSettings.calendar.deleteTitle')}
             message={t('projectSettings.calendar.deleteBody', { name: calendarToDelete?.name || calendarToDelete?.resource || '' })}
             confirmLabel={t('common.delete')}
             busy={resourceCalendarBusy}
             onConfirm={() => { if (calendarToDelete) void deleteResourceCalendar(calendarToDelete.id); }}
             onCancel={() => (calendarToDelete = null)}
           />

           <div class="grid grid-cols-1 md:grid-cols-2 gap-3" inert={resourceCalendarBusy}>
             <label class="block">
               <span class="text-xs text-slate-500 uppercase">Calendar name</span>
               <input
                 bind:value={resourceCalendarDraft.name}
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
               />
             </label>
             <label class="block">
               <span class="text-xs text-slate-500 uppercase">Resource</span>
               <input
                 bind:value={resourceCalendarDraft.resource}
                 autocapitalize="none"
                 autocorrect="off"
                 spellcheck="false"
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
               />
             </label>
             <label class="block">
               <span class="text-xs text-slate-500 uppercase">Default capacity</span>
               <input
                 type="number"
                 min="0.01"
                 step="0.25"
                 bind:value={resourceCalendarDraft.default_capacity}
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
               />
             </label>
             <label class="block">
               <span class="text-xs text-slate-500 uppercase">Skill tags</span>
               <input
                 bind:value={resourceCalendarDraft.skill_tags}
                 autocapitalize="none"
                 autocorrect="off"
                 spellcheck="false"
                 placeholder="piping, qa"
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
               />
             </label>
             <label class="block">
               <span class="text-xs text-slate-500 uppercase">Weekly capacity</span>
               <input
                 bind:value={resourceCalendarDraft.weekly_capacity}
                 placeholder="0:1, 4:0.5"
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
               />
             </label>
             <label class="block">
               <span class="text-xs text-slate-500 uppercase">Day overrides</span>
               <input
                 bind:value={resourceCalendarDraft.overrides}
                 placeholder="12:0, 18:0.5"
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
               />
             </label>
             <label class="block md:col-span-2">
               <span class="text-xs text-slate-500 uppercase">Notes</span>
               <textarea
                 bind:value={resourceCalendarDraft.notes}
                 rows="2"
                 placeholder="12: Medical leave"
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
               ></textarea>
             </label>
           </div>

           <div class="flex flex-wrap gap-2">
             <button
               onclick={saveResourceCalendar}
               disabled={resourceCalendarBusy}
               class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
             >
               {resourceCalendarBusy
                 ? 'Saving…'
                 : resourceCalendarDraft.id
                   ? 'Update calendar'
                   : 'Add calendar'}
             </button>
             <button
               onclick={() => calendarGuard.replace(resetResourceCalendarDraft)}
               disabled={resourceCalendarBusy}
               class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded"
             >
               Clear
             </button>
           </div>

           {#if resourceCalendarStatus}
             <p class="text-xs text-cyan-400">{resourceCalendarStatus}</p>
           {/if}
           <StaleSaveNotice stale={staleCalendar} load={showStoredCalendar} rebase={rebaseCalendar} save={saveResourceCalendar} />
           {#if resourceCalendarError}
             <p class="text-xs text-red-400" role="alert">{resourceCalendarError}</p>
           {/if}
         </div>
       </section>
      </div>
      {/if}

      {#if activeTab === 'protection'}
      <div id="settings-panel-protection" role="tabpanel" aria-labelledby="settings-tab-protection" tabindex="0" class="space-y-6">
       <section>
         <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">Project Backup</h2>
         <div class="border border-slate-800 bg-slate-900/60 rounded p-4 space-y-3">
           <p class="text-xs text-slate-400">
             Create an integrity-checked GoPMgr archive. Restore imports the database as a new project and does not automatically import certificates.
           </p>
           {#if certPath}
             <label class="flex items-start gap-3 cursor-pointer">
               <input type="checkbox" bind:checked={archiveIncludeCert} disabled={archiveBusy} aria-describedby="backup-include-cert-help" class="accent-cyan-500 mt-0.5" />
               <span>
                 <span class="block text-sm text-slate-300">{t('projectSettings.backup.includeCert')}</span>
                 <span id="backup-include-cert-help" class="block text-xs text-slate-400">{t('projectSettings.backup.includeCertHelp')}</span>
               </span>
             </label>
           {/if}
           <button onclick={createBackup} disabled={archiveBusy} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded border border-slate-700">
             {archiveBusy ? 'Creating…' : 'Create backup'}
           </button>
           {#if archiveStatus}<p class="text-xs text-cyan-400 break-all">Backup created: {archiveStatus}</p>{/if}
           {#if archiveError}<p class="text-xs text-red-400" role="alert">{archiveError}</p>{/if}
         </div>
       </section>

       <section>
         <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">Check and Repair</h2>
         <ProjectRepairPanel />
       </section>

       <!-- Database Encryption -->
       <section>
         <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
           Database Encryption
         </h2>
         <div class="border border-slate-800 bg-slate-900/60 rounded p-4 space-y-3">
           <div class="flex flex-wrap items-center justify-between gap-3">
             <div>
               <span class="text-xs text-slate-500 uppercase">State</span>
               <p class="text-sm font-semibold text-slate-50">
                 {encryptionState === 'encrypted'
                   ? 'Encrypted'
                   : encryptionState === 'plaintext'
                     ? 'Plaintext'
                     : 'Unknown'}
               </p>
             </div>
             <button
               onclick={loadEncryptionState}
               class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded"
             >
               Refresh
             </button>
           </div>

           {#if plaintextCopyPath}
             <!-- SEC-04: the kept copy is the whole project unencrypted, so say
                  so, and offer to delete it once the encrypted project is open. -->
             <p class="text-xs text-amber-300" data-testid="encryption-backup-notice">
               {#each tParts('projectSettings.encryption.plaintextCopyKept', { path: plaintextCopyPath }) as part, i (i)}{#if part.param === 'path'}<span class="font-mono break-all">{part.text}</span>{:else}{part.text}{/if}{/each}
             </p>
             <Button variant="danger" size="compact" onclick={() => (copyDeleteConfirming = true)} disabled={copyDeleteBusy}>
               {t('projectSettings.encryption.deleteCopy')}
             </Button>
           {/if}
           <p class="text-xs text-cyan-400 min-h-[1rem]" role="status" tabindex="-1" bind:this={copyStatusEl}>{copyDeleteStatus}</p>
           {#if copyDeleteError}
             <p class="text-xs text-red-400" role="alert">{copyDeleteError}</p>
           {/if}
           <ConfirmDialog
             open={copyDeleteConfirming}
             title={t('projectSettings.encryption.deleteCopyTitle')}
             message={t('projectSettings.encryption.deleteCopyBody', { path: plaintextCopyPath })}
             confirmLabel={t('projectSettings.encryption.deleteCopyConfirm')}
             busy={copyDeleteBusy}
             onConfirm={deletePlaintextCopy}
             onCancel={() => (copyDeleteConfirming = false)}
           />
           {#if encryptionError}
             <p class="text-xs text-red-400" role="alert">{encryptionError}</p>
           {/if}
         </div>
       </section>
      </div>
      {/if}

      {#if activeTab === 'exports'}
      <div id="settings-panel-exports" role="tabpanel" aria-labelledby="settings-tab-exports" tabindex="0" class="space-y-6">
       <!-- Schedule Reports (CPM) -->
       <section>
         <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
           Schedule Reports (CPM)
         </h2>
         <p class="text-xs text-slate-400 mb-3">
           Export the current project schedule with full Critical Path Method (ES/EF/LS/LF/Float/Critical) calculations.
         </p>

         <div class="flex flex-wrap gap-2">
           <button
             onclick={() => exportScheduleReport('pdf')}
             disabled={exporting}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded border border-slate-700"
           >
             {exporting && exportFormat === 'pdf' ? 'Exporting…' : 'Export PDF'}
           </button>

           <button
             onclick={() => exportScheduleReport('docx')}
             disabled={exporting}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded border border-slate-700"
           >
             {exporting && exportFormat === 'docx' ? 'Exporting…' : 'Export DOCX'}
           </button>

           <button
             onclick={() => exportScheduleReport('odt')}
             disabled={exporting}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded border border-slate-700"
           >
             {exporting && exportFormat === 'odt' ? 'Exporting…' : 'Export ODT'}
           </button>

           <button
             onclick={() => exportScheduleReport('csv')}
             disabled={exporting}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded border border-slate-700"
           >
             {exporting && exportFormat === 'csv' ? 'Exporting…' : 'Export CSV'}
           </button>

           <button
             onclick={() => exportScheduleReport('html')}
             disabled={exporting}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded border border-slate-700"
           >
             {exporting && exportFormat === 'html' ? 'Exporting…' : 'Export HTML'}
           </button>

           <button
             onclick={() => exportScheduleReport('mspdi')}
             disabled={exporting}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded border border-slate-700"
           >
             {exporting && exportFormat === 'mspdi' ? 'Exporting…' : 'Export MS Project XML'}
           </button>
         </div>

         {#if exportStatus}
           <p class="text-xs mt-2 break-words {exportError ? 'text-red-400' : 'text-cyan-400'}" role={exportError ? 'alert' : 'status'}>
             {exportStatus}
           </p>
         {/if}
       </section>

       <!-- Export & Signature Settings -->
       <section>
         <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
           Export &amp; Signature Settings
         </h2>
         <div class="space-y-3">
           <div class="space-y-3" inert={settingsLocked}>
           <label class="block">
             <span class="text-xs text-slate-500 uppercase">Export Theme</span>
             <select
               bind:value={exportTheme}
               class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
             >
               <option value="modern">Modern (Dark)</option>
               <option value="classic">Classic (Light)</option>
               <option value="archival">Archival (B&amp;W)</option>
             </select>
           </label>

           <label class="flex items-center gap-3 cursor-pointer">
             <input type="checkbox" bind:checked={autoRepair} class="accent-cyan-500" />
             <span class="text-sm text-slate-300">Check this project for damage when it opens</span>
           </label>

           <label class="block">
             <span class="text-xs text-slate-500 uppercase">Document signing method</span>
             <select
               bind:value={signatureMethod}
               class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
             >
               <option value="none">No digital signature; print and physically sign</option>
               <option value="pades">PAdES embedded PDF signature</option>
               <option value="gpg">GnuPG detached signature sidecar</option>
             </select>
           </label>

           <label class="flex items-center gap-3 cursor-pointer">
             <input type="checkbox" bind:checked={complianceMode} class="accent-cyan-500" />
             <span class="text-sm text-slate-300">Verify tamper-evident audit trail on open</span>
           </label>

           </div>

           <div class="space-y-2">
             <div class="flex flex-wrap gap-2">
               <button
                 onclick={exportAuditVerificationReport}
                 disabled={auditReportBusy}
                 class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-slate-200 font-bold uppercase px-4 py-1.5 rounded"
               >
                 {auditReportBusy ? 'Exporting…' : 'Export audit verification report'}
               </button>
               <button
                 onclick={exportAuditRepairEvidence}
                 disabled={auditRepairBusy}
                 class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-slate-200 font-bold uppercase px-4 py-1.5 rounded"
               >
                 {auditRepairBusy ? 'Exporting…' : 'Export audit repair evidence'}
               </button>
             </div>
             {#if auditReportStatus}
               <p class="text-xs text-cyan-400">{auditReportStatus}</p>
             {/if}
             {#if auditReportError}
               <p class="text-xs text-red-400" role="alert">{auditReportError}</p>
             {/if}
             {#if auditRepairStatus}
               <p class="text-xs text-cyan-400">{auditRepairStatus}</p>
             {/if}
             {#if auditRepairError}
               <p class="text-xs text-red-400" role="alert">{auditRepairError}</p>
             {/if}
           </div>

           <div inert={settingsLocked}>
           {#if signatureMethod === 'pades'}
           <div class="space-y-3">
             <div>
               <span id="pades-cert-path-label" class="text-xs text-slate-500 uppercase">Certificate path</span>
               <div class="flex gap-2 mt-1">
                 <input
                   bind:value={certPath}
                   autocapitalize="none"
                   autocorrect="off"
                   spellcheck="false"
                   aria-labelledby="pades-cert-path-label"
                   placeholder="Path to .p12 / .pfx certificate"
                   class="flex-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none text-sm"
                 />
                 <button
                   onclick={chooseCert}
                   class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded"
                 >
                   Browse…
                 </button>
               </div>
             </div>

             <div class="border border-slate-800 bg-slate-900/60 rounded p-3 space-y-3">
               <label class="flex items-start gap-3 cursor-pointer">
                 <input
                   type="checkbox"
                   bind:checked={timestampEnabled}
                   class="accent-cyan-500 mt-0.5"
                 />
                 <span>
                   <span class="block text-sm text-slate-200">
                     Add an RFC 3161 timestamp (PAdES-T)
                   </span>
                   <span class="block mt-1 text-[11px] text-slate-500">
                     Enabled exports fail if the timestamp authority is unavailable or returns an
                     invalid token. GoPMgr never silently falls back to Baseline B.
                   </span>
                 </span>
               </label>

               {#if timestampEnabled}
                 <label class="block">
                   <span class="text-xs text-slate-500 uppercase">
                     Timestamp authority HTTPS endpoint
                   </span>
                   <input
                     bind:value={tsaEndpoint}
                     required
                     autocomplete="off"
                     autocapitalize="none"
                     autocorrect="off"
                     spellcheck="false"
                     placeholder="https://tsa.example.com/timestamp"
                     class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none text-sm"
                   />
                   <span class="block mt-1 text-[11px] text-slate-500">
                     URLs containing credentials, query strings, or fragments are rejected.
                   </span>
                 </label>

                 <label class="block">
                   <span class="text-xs text-slate-500 uppercase">
                     TSA policy OID (optional)
                   </span>
                   <input
                     bind:value={tsaPolicyOID}
                     autocomplete="off"
                     autocapitalize="none"
                     autocorrect="off"
                     spellcheck="false"
                     placeholder="1.3.6.1.4.1…"
                     class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none text-sm"
                   />
                 </label>

                 <div>
                   <span id="tsa-root-cert-label" class="text-xs text-slate-500 uppercase">
                     TSA trust root certificate (optional PEM)
                   </span>
                   <div class="flex gap-2 mt-1">
                     <input
                       bind:value={tsaRootCertPath}
                       aria-labelledby="tsa-root-cert-label"
                       autocomplete="off"
                       autocapitalize="none"
                       autocorrect="off"
                       spellcheck="false"
                       placeholder="Path to TSA root .pem / .crt"
                       class="flex-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none text-sm"
                     />
                     <button
                       onclick={chooseTSARootCert}
                       class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded"
                     >
                       Browse…
                     </button>
                   </div>
                   <span class="block mt-1 text-[11px] text-slate-500">
                     Without an explicit root, the token signature is validated but TSA chain trust
                     is reported as not evaluated.
                   </span>
                 </div>
               {/if}
             </div>
           </div>
           {:else if signatureMethod === 'gpg'}
           <label class="block">
             <span class="text-xs text-slate-500 uppercase">GnuPG key ID</span>
             <input
               bind:value={gpgKeyID}
               autocapitalize="none"
               autocorrect="off"
               spellcheck="false"
               placeholder="Optional; blank uses the default GnuPG key"
               class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none text-sm"
             />
             <span class="block mt-1 text-[11px] text-slate-500">
               GoPMgr writes an ASCII-armored .asc sidecar and does not mutate the PDF after export.
             </span>
           </label>
           {:else}
           <p class="text-xs text-slate-500">
             Exports remain unsigned for print, wet-signature, or external signing workflows.
           </p>
           {/if}
           </div>

           {#if settingsLoadError}
             <div class="rounded border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200" role="alert">
               <p>{settingsLoadError}</p>
               <button type="button" onclick={() => void loadExportSettings()} class="mt-2 rounded border border-red-700/70 px-3 py-1 font-bold hover:bg-red-950/40">
                 {t('projectSettings.exportSettings.retry')}
               </button>
             </div>
           {/if}
           <button
             onclick={saveExportSettings}
             disabled={settingsLocked}
             class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-1.5 rounded"
           >
             {settingsBusy ? 'Saving…' : 'Save export settings'}
           </button>
           <button
             onclick={() => (resetConfirming = true)}
             disabled={settingsBusy || settingsResetting}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-slate-200 font-bold uppercase px-4 py-1.5 rounded"
           >
             {settingsResetting ? 'Resetting…' : 'Reset defaults'}
           </button>
           <ConfirmDialog
             open={resetConfirming}
             title={t('projectSettings.reset.title')}
             message={t('projectSettings.reset.body')}
             confirmLabel={t('projectSettings.reset.confirm')}
             busy={settingsResetting}
             onConfirm={resetProjectSettings}
             onCancel={() => (resetConfirming = false)}
           />

           {#if settingsStatus}
             <p class="text-xs text-cyan-400">{settingsStatus}</p>
           {/if}
           <StaleSaveNotice stale={staleSettings} load={showStoredSettings} rebase={readSettingsBase} save={saveExportSettings} />
           {#if settingsError}
             <p class="text-xs text-red-400 break-words" role="alert">{settingsError}</p>
           {/if}
         </div>
       </section>

       <!-- Document Font -->
       <section>
         <h2 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
           Document Font
         </h2>
         <p class="text-xs text-slate-400 mb-3">
           Applies to this project's documents exported as PDF, DOCX, or ODT. Schedule
           reports always use IBM Plex Sans, the default. For documents in Japanese,
           Korean, or Simplified Chinese, choose the IBM Plex Sans for that language.
           PDFs can't lay out Arabic, Hebrew, Devanagari, or Thai text; export those
           documents as DOCX or ODT.
         </p>
         <div class="flex flex-wrap gap-2 items-end">
           <div class="flex-1 min-w-40">
             <label class="block">
               <span class="text-xs text-slate-500 uppercase">Font family</span>
               <select
                 bind:value={defaultFont}
                 aria-describedby={selectedFont?.description ? 'document-font-description' : undefined}
                 class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
               >
                 {#if bundledFonts.length}
                   <optgroup label="Included with GoPMgr">
                     {#each bundledFonts as f (f.name)}
                       <option value={f.name}>{f.name === DEFAULT_DOCUMENT_FONT ? `${f.name} (default)` : f.name}</option>
                     {/each}
                   </optgroup>
                 {/if}
                 {#if importedFonts.length}
                   <optgroup label="Imported">
                     {#each importedFonts as f (f.name)}
                       <option value={f.name}>{f.name}</option>
                     {/each}
                   </optgroup>
                 {/if}
               </select>
             </label>
           </div>
           <button
             onclick={applyFont}
             disabled={fontBusy || !defaultFont}
             class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
           >
             Apply font
           </button>
           <button
             onclick={importFont}
             disabled={fontBusy}
             class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-4 py-2 rounded"
           >
             Import font…
           </button>
         </div>
         {#if selectedFont?.description}
           <p id="document-font-description" class="text-xs mt-2 text-slate-400">
             {selectedFont.description}
           </p>
         {/if}
         {#if fontError}
           <p class="text-xs mt-2 text-red-400 break-words" role="alert">{fontError}</p>
         {:else if fontStatus}
           <p class="text-xs mt-2 text-cyan-400 break-words" role="status">{fontStatus}</p>
         {/if}
       </section>
      </div>
      {/if}
     {/if}
   </main>
 </div>
