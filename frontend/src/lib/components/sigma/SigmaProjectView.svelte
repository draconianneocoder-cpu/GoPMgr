<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { normaliseCharter, normaliseFishbone } from '../../desktop-dtos';
  import { desktopApi } from '../../desktop-api';
import { onMount } from 'svelte';
import { session, goto, requestNavigation } from '../../session.svelte';
import { autosave } from '../../autosave.svelte';
import { showToast } from '../../toast.svelte';
import SigmaPhaseStepper from './SigmaPhaseStepper.svelte';
import SigmaParetoChart from './SigmaParetoChart.svelte';
import SigmaFishbone from './SigmaFishbone.svelte';
import SigmaSolutionMatrix from './SigmaSolutionMatrix.svelte';
import SigmaControlPlan from './SigmaControlPlan.svelte';
import SigmaSIPOC from './SigmaSIPOC.svelte';
import SigmaVoCCTQ from './SigmaVoCCTQ.svelte';
import SigmaLoadError from './SigmaLoadError.svelte';
import { createSectionDraft } from './section-draft';
import StaleSaveNotice from '../StaleSaveNotice.svelte';
import { StaleSave } from '../../stale-save.svelte';
import { t } from '../../i18n/i18n.svelte';
import TollgateChecklist from './TollgateChecklist.svelte';
import { phaseIndex, phaseLabel, sigmaPhases } from './phases';
import Button from '../Button.svelte';

  let project = $state<SigmaProject | null>(null);
  // The phase on screen: the project's own, or an earlier one opened from the
  // phase bar.
  let viewed = $state('');
  let atGate = $derived(project !== null && viewed === project.phase);
  let nextPhase = $derived(project ? sigmaPhases[phaseIndex(project.phase) + 1] : undefined);
  let charter = $state<SigmaCharter | null>(null);
  // The scope lists as typed, one item per line.
  let scopeIn = $state('');
  let scopeOut = $state('');
  let loading = $state(true);
  let saving = $state(false);
  let status = $state('');
  let projectError = $state('');
  let charterError = $state('');
  let fishboneError = $state('');

  // Measure phase data
  let datasetInput = $state('');
  let uslInput = $state('');
  let lslInput = $state('');
  let descResult = $state<DescriptiveResult | null>(null);
  let capResult = $state<CapabilityResult | null>(null);

  // Analyze phase: Pareto data
  let paretoCategories = $state('');
  let paretoCounts = $state('');
  let paretoItems = $state<ParetoItem[]>([]);

  // Analyze phase: Fishbone data
  let fishboneData = $state<FishboneData | null>(null);
  // As returned by the backend, for the diagram's save.
  let storedFishbone = $state.raw<Awaited<ReturnType<typeof desktopApi.SigmaGetFishbone>> | null>(null);

  // Tollgate
  let readiness = $state<TollgateResult | null>(null);
  let showTollgate = $state(false);
  // The phase is being checked, advanced or changed on screen.
  let moving = $state(false);

  onMount(async () => {
    await loadProject();
  });

  async function loadProject() {
    loading = true;
    projectError = '';
    try {
      const projectID = session.editingId ?? '';
      if (!projectID) {
        throw new Error('Missing Six Sigma project id');
      }
      project = await desktopApi.SigmaGetProject(projectID);
      if (viewed === '' || phaseIndex(viewed) > phaseIndex(project.phase)) viewed = project.phase;
      await loadCharter();
      await loadFishbone();
      await loadToolStatus();
    } catch (err: any) {
      projectError = String(err?.message ?? err);
    } finally {
      loading = false;
    }
  }

  function lines(text: string): string[] {
    return text.split('\n').map((line) => line.trim()).filter(Boolean);
  }

  const staleCharter = new StaleSave();
  // The charter as stored when it was read or last saved here.
  let charterBase: Awaited<ReturnType<typeof desktopApi.SigmaGetCharter>>;

  const charterDraft = createSectionDraft(
    () => JSON.stringify([charter, scopeIn, scopeOut]),
    async () => {
      if (!charter || !project) return;
      charterBase = await desktopApi.SigmaSaveCharter({
        ...$state.snapshot(charter),
        project_id: project.id,
        scope_in: lines(scopeIn),
        scope_out: lines(scopeOut),
      }, charterBase);
      void loadToolStatus();
    },
    staleCharter,
  );

  async function readCharterBase() {
    charterBase = await desktopApi.SigmaGetCharter(project!.id);
  }

  async function showStoredCharter() {
    await readCharterBase();
    const loaded = normaliseCharter(charterBase);
    scopeIn = loaded.scope_in.join('\n');
    scopeOut = loaded.scope_out.join('\n');
    charter = loaded;
    charterDraft.open();
  }


  async function saveCharter() {
    saving = true;
    status = '';
    try {
      await charterDraft.save();
      status = 'Charter saved.';
      showToast('Charter saved successfully', 'success');
    } catch (err: any) {
      if (staleCharter.kind) return; // the notice says why
      status = `Save failed: ${err?.message ?? err}`;
      showToast(`Charter save failed: ${err?.message ?? err}`, 'error');
    } finally {
      saving = false;
    }
  }

  async function loadCharter() {
    if (!project) return;
    charterError = '';
    staleCharter.clear();
    charterDraft.close();
    charter = null;
    try {
      await showStoredCharter();
    } catch (err: any) {
      charterError = String(err?.message ?? err);
    }
  }

  async function loadFishbone() {
    if (!project) return;
    fishboneError = '';
    fishboneData = null;
    try {
      storedFishbone = await desktopApi.SigmaGetFishbone(project.id);
      fishboneData = normaliseFishbone(storedFishbone);
    } catch (err: any) {
      fishboneError = String(err?.message ?? err);
    }
  }

  // The number that all of text spells, or null. parseFloat would read the
  // start of a longer text: 2026 from "2026-12-23", 1 from "1,5".
  function readNumber(text: string): number | null {
    const value = text.trim() === '' ? NaN : Number(text);
    return Number.isFinite(value) ? value : null;
  }

  async function calculateStats() {
    if (!datasetInput.trim()) return;
    // Results of an earlier dataset must not stand beside this one.
    descResult = null;
    capResult = null;
    try {
      const values: number[] = [];
      for (const token of datasetInput.split(/[\s,]+/).filter(Boolean)) {
        const value = readNumber(token);
        if (value === null) {
          showToast(`"${token}" is not a number`, 'error');
          return;
        }
        values.push(value);
      }
      if (values.length < 2) {
        showToast('Enter at least 2 numeric values', 'error');
        return;
      }
      descResult = await desktopApi.SigmaCalculateDescriptive(values);

      const usl = parseFloat(uslInput);
      const lsl = parseFloat(lslInput);
      if (!isNaN(usl) && !isNaN(lsl)) {
        if (usl <= lsl) {
          showToast('No capability: the upper limit must be above the lower limit', 'error');
          return;
        }
        capResult = await desktopApi.SigmaCalculateCapability(values, usl, lsl);
      }
      showToast('Statistics calculated', 'success');
    } catch (err: any) {
      showToast(`Calculation failed: ${err}`, 'error');
    }
  }

  async function handleDataImport(event: Event) {
    const target = event.target as HTMLInputElement;
    const file = target.files?.[0];
    if (!file) return;

    try {
      let values: number[] = [];
      let skippedDates = 0;
      let skippedText = 0;
      const addCell = (text: string) => {
        if (text.trim() === '') return;
        const value = readNumber(text);
        if (value === null) skippedText++;
        else values.push(value);
      };
      const ext = file.name.split('.').pop()?.toLowerCase();

      if (ext === 'xlsx') {
        // read-excel-file is a maintained, npm-native reader. It replaced the
        // dead-ended SheetJS `xlsx` (frozen at 0.18.5 with unpatched prototype-
        // pollution / ReDoS CVEs). `readSheet` returns the first sheet's rows;
        // legacy binary `.xls` is intentionally unsupported (re-save as .xlsx/CSV).
        const { readSheet } = await import('read-excel-file/browser');
        const rows = await readSheet(file);

        for (const row of rows) {
          for (const cell of row) {
            // Excel stores dates and times as numbers; only the cell format
            // tells them apart, and the reader returns those as Date. Their
            // unit is unknown here, so say they were left out.
            if (cell instanceof Date) {
              skippedDates++;
              continue;
            }
            addCell(String(cell ?? ''));
          }
        }
      } else if (ext === 'xls') {
        showToast('Legacy .xls is not supported — re-save as .xlsx or export to CSV.', 'error');
        return;
      } else {
        const text = await file.text();
        const lines = text.split(/\r?\n/).filter(line => line.trim());

        let delimiter = ',';
        if (text.includes('\t')) {
          delimiter = '\t';
        } else if (text.includes(';')) {
          delimiter = ';';
        }

        for (const line of lines) {
          for (const part of line.split(delimiter)) addCell(part);
        }
      }

      const skipped = (skippedDates > 0 ? `; skipped ${skippedDates} date or time cells` : '')
        + (skippedText > 0 ? `; skipped ${skippedText} cells that are not numbers` : '');
      if (values.length < 2) {
        showToast(`No valid numeric data found in file${skipped}`, 'error');
        return;
      }

      datasetInput = values.join(', ');
      showToast(`Imported ${values.length} values from ${file.name}${skipped}`, skipped ? 'info' : 'success');
    } catch (err: any) {
      showToast(`Failed to import file: ${err}`, 'error');
    } finally {
      target.value = ''; // so that choosing the same file again imports it again
    }
  }

  async function calculatePareto() {
    paretoItems = [];
    try {
      // A comma may end a list. Any other blank keeps its place, so that a
      // count is never paired with another category.
      const entries = (text: string) => text.replace(/,\s*$/, '').split(',').map(s => s.trim());
      const cats = entries(paretoCategories);
      const countTexts = entries(paretoCounts);
      if (cats.length !== countTexts.length || cats.includes('')) {
        showToast('Categories and counts must match and not be empty', 'error');
        return;
      }
      const counts = countTexts.map(text => (/^\d+$/.test(text) ? Number(text) : NaN));
      const wrong = counts.findIndex(count => !Number.isSafeInteger(count));
      if (wrong >= 0) {
        showToast(`Count ${wrong + 1} is not a whole number`, 'error');
        return;
      }
      paretoItems = (await desktopApi.SigmaCalculatePareto(cats, counts) ?? []);
      showToast('Pareto chart calculated', 'success');
    } catch (err: any) {
      showToast(`Pareto failed: ${err}`, 'error');
    }
  }

  async function checkTollgate() {
    if (!project) return;
    try {
      const loaded = await desktopApi.SigmaCheckReadiness(project.id, project.phase);
      readiness = { ...loaded, checks: loaded.checks ?? [] };
      showTollgate = true;
    } catch (err: any) {
      showToast(`Readiness check failed: ${err}`, 'error');
    }
  }

  // Unsaved text is saved or discarded before the phase is checked, because
  // the check reads what is stored.
  function advancePhase() {
    if (moving) return;
    const hadDraft = autosave.hasDirty();
    requestNavigation(session.view, session.editingId, async () => {
      await advance(hadDraft);
      return false; // this view stays, or the one opened meanwhile
    });
  }

  async function advance(hadDraft: boolean) {
    if (!project) return;
    moving = true;
    // Discarded text is still on screen and would look saved.
    let reload = hadDraft;
    // A save still being written would land after the check and the reload.
    await autosave.settle();
    try {
      const res = await desktopApi.SigmaCheckReadiness(project.id, project.phase);
      if (!res.can_advance) {
        showToast(`Cannot advance: ${res.missing_list}`, 'error');
        readiness = { ...res, checks: res.checks ?? [] };
        showTollgate = true;
        return;
      }
      if (nextPhase) {
        const next = nextPhase.id;
        await desktopApi.SigmaAdvancePhase(project.id, project.phase, next);
        showToast(`Advanced to ${next} phase`, 'success');
        viewed = next;
        showTollgate = false;
        status = '';
        reload = true;
      }
    } catch (err: any) {
      showToast(`Advance failed: ${err}`, 'error');
      reload = true; // another window may have moved the project on
    } finally {
      if (reload) await loadProject();
      moving = false;
    }
  }

  // The stored text is read again with every phase opened. Text that was
  // discarded is otherwise still held here, and would be taken for stored.
  function viewPhase(id: string) {
    if (moving || loading || id === viewed) return;
    requestNavigation(session.view, session.editingId, async () => {
      moving = true;
      await autosave.settle();
      viewed = id;
      showTollgate = false;
      status = '';
      await loadProject();
      moving = false;
      return false; // this view stays, or the one opened meanwhile
    });
  }

  let phaseTools = $state<PhaseTools>({ phase: '', tools: [] });

  async function loadToolStatus() {
    if (!project) return;
    try {
      const loaded = await desktopApi.SigmaGetToolStatus(project.id, viewed);
      phaseTools = { ...loaded, tools: loaded.tools ?? [] };
    } catch (err: any) {
      showToast(`Could not load tool status: ${err}`, 'error');
    }
  }

  // The report is made from what is stored, so unsaved text is saved or
  // discarded first, as before a phase is advanced.
  function exportProjectReport() {
    if (moving) return;
    const hadDraft = autosave.hasDirty();
    requestNavigation(session.view, session.editingId, async () => {
      await writeReport(hadDraft);
      return false; // this view stays, or the one opened meanwhile
    });
  }

  async function writeReport(hadDraft: boolean) {
    if (!project) return;
    moving = true;
    await autosave.settle();
    try {
      const path = await desktopApi.SigmaExportProjectReport(project.id);
      showToast(`Report exported: ${path}`, 'success');
    } catch (err: any) {
      if (!String(err).includes('export cancelled')) showToast(`Export failed: ${err}`, 'error');
    } finally {
      // Discarded text is still on screen and would look saved.
      if (hadDraft) await loadProject();
      moving = false;
    }
  }

</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('sigma_dashboard')}>
        &larr; Sigma Home
      </Button>
      <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">
        {project?.title ?? 'Loading...'}
      </h1>
      {#if project}
        <span class="text-xs text-slate-500">{project.belt_level.toUpperCase()} · {project.phase.toUpperCase()}</span>
      {/if}
    </div>
    <button
      onclick={exportProjectReport}
      class="text-xs bg-emerald-800 hover:bg-emerald-700 text-white font-bold uppercase px-3 py-1.5 rounded"
    >
      Export Report
    </button>
  </header>

  {#if project}
    <SigmaPhaseStepper phase={project.phase} {viewed} onview={viewPhase} />
  {/if}

  <main class="p-6 max-w-5xl mx-auto space-y-6" inert={moving}>
    {#if status}
      <p class="text-xs {status.includes('failed') ? 'text-red-400' : 'text-cyan-400'}">{status}</p>
    {/if}

    {#if loading}
      <p class="text-sm text-slate-500">Loading project data...</p>
    {:else if projectError}
      <SigmaLoadError what={t('sigma.load.project')} error={projectError} onretry={loadProject} />
    {:else if project}
      {#if !atGate}
        <div class="flex flex-wrap items-center justify-between gap-3 rounded border border-slate-800 bg-slate-900 px-4 py-2 text-xs text-slate-300">
          <p>{t('sigma.phase.earlier', { viewed: phaseLabel(viewed), phase: phaseLabel(project.phase) })}</p>
          <Button variant="secondary" size="sm" onclick={() => viewPhase(project!.phase)}>
            {t('sigma.phase.back', { phase: phaseLabel(project.phase) })}
          </Button>
        </div>
      {/if}

      <!-- Phase-specific tools -->
      <section class="grid grid-cols-1 md:grid-cols-3 gap-4">
        {#each phaseTools.tools as tool (tool.name)}
          <div class="bg-slate-900 border border-slate-800 rounded-lg p-4 flex items-center gap-3">
            <span class="text-2xl">{tool.icon}</span>
            <div class="flex-1">
              <div class="text-sm font-medium text-slate-50">{tool.name}</div>
              <div class="text-[10px] uppercase tracking-wider {tool.status === 'completed' ? 'text-emerald-400' : tool.status === 'active' ? 'text-amber-400' : 'text-slate-400'}">
                {tool.status === 'completed' ? '✓ Completed' : tool.status === 'active' ? '● In Progress' : tool.status === 'calculator' ? t('sigma.tool.calculator') : '○ Not Started'}
              </div>
            </div>
          </div>
        {/each}
      </section>

      <!-- Define Phase: Charter Builder -->
      {#if viewed === 'define'}
        {#if charterError}
          <SigmaLoadError what={t('sigma.load.charter')} error={charterError} onretry={loadCharter} />
        {:else if charter}
        <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
          <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400 mb-4">Project Charter</h2>
          <StaleSaveNotice stale={staleCharter} class="mb-4" load={showStoredCharter} rebase={readCharterBase} save={saveCharter} />

          <label class="block mb-4">
            <span class="text-xs text-slate-500 uppercase">Problem Statement</span>
            <textarea
              bind:value={charter.problem_statement}
              rows="3"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm focus:border-cyan-500 outline-none"
              placeholder="What is wrong? Where is it happening? When did it start? How large is the problem?"
            ></textarea>
          </label>

          <label class="block mb-4">
            <span class="text-xs text-slate-500 uppercase">Business Case</span>
            <textarea
              bind:value={charter.business_case}
              rows="2"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm focus:border-cyan-500 outline-none"
              placeholder="Why does this matter to the organization?"
            ></textarea>
          </label>

          <label class="block mb-4">
            <span class="text-xs text-slate-500 uppercase">Goal Statement</span>
            <input
              bind:value={charter.goal_statement}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm focus:border-cyan-500 outline-none"
              placeholder="Reduce X from Y to Z by [date]"
            />
          </label>

          <label class="block mb-4">
            <span class="text-xs text-slate-500 uppercase">{t('sigma.charter.sponsor')}</span>
            <input
              bind:value={charter.sponsor}
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm focus:border-cyan-500 outline-none"
              placeholder={t('sigma.charter.sponsor.placeholder')}
            />
          </label>

          <div class="grid grid-cols-1 md:grid-cols-2 gap-4 mb-4">
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">{t('sigma.charter.scopeIn')}</span>
              <textarea
                bind:value={scopeIn}
                rows="3"
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm focus:border-cyan-500 outline-none"
              ></textarea>
            </label>
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">{t('sigma.charter.scopeOut')}</span>
              <textarea
                bind:value={scopeOut}
                rows="3"
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm focus:border-cyan-500 outline-none"
              ></textarea>
            </label>
          </div>

          <div class="flex justify-end gap-3 mt-6">
            <button
              onclick={() => goto('sigma_dashboard')}
              class="text-xs bg-slate-800 hover:bg-slate-700 px-4 py-2 rounded"
            >
              Cancel
            </button>
            <button
              onclick={saveCharter}
              disabled={saving}
              class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
            >
              {saving ? 'Saving...' : 'Save Charter'}
            </button>
          </div>
        </section>
        {/if}

         <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
           <SigmaSIPOC projectID={project.id} onSaved={loadToolStatus} />
         </section>

         <!-- Define Phase: Voice of Customer to CTQ Tree -->
         <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
           <SigmaVoCCTQ projectID={project.id} onSaved={loadToolStatus} />
         </section>
       {/if}

      <!-- Measure Phase: Analytics -->
      {#if viewed === 'measure'}
        <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
          <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400 mb-4">Descriptive Statistics & Capability</h2>

          <div class="mb-4">
            <label class="block mb-2">
              <span class="text-xs text-slate-500 uppercase">Import Data File</span>
              <div class="mt-1 flex items-center gap-3">
                <input
                  type="file"
                  accept=".csv,.tsv,.txt,.xlsx"
                  onchange={handleDataImport}
                  class="text-sm text-slate-400 file:mr-4 file:py-2 file:px-4 file:rounded file:border-0 file:text-sm file:font-semibold file:bg-cyan-700 file:text-white hover:file:bg-cyan-800"
                />
                <span class="text-xs text-slate-500">Supports CSV, TSV, Excel (.xlsx)</span>
              </div>
            </label>
          </div>

          <label class="block mb-4">
            <span class="text-xs text-slate-500 uppercase">Dataset (comma or space separated numbers)</span>
            <textarea
              bind:value={datasetInput}
              rows="3"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm font-mono focus:border-cyan-500 outline-none"
              placeholder="12.5, 13.1, 12.8, 13.4, 12.9..."
            ></textarea>
          </label>

          <div class="grid grid-cols-2 gap-4 mb-4">
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Upper Spec Limit (USL)</span>
              <input
                type="number"
                bind:value={uslInput}
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm font-mono focus:border-cyan-500 outline-none"
              />
            </label>
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Lower Spec Limit (LSL)</span>
              <input
                type="number"
                bind:value={lslInput}
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm font-mono focus:border-cyan-500 outline-none"
              />
            </label>
          </div>

          <button
            onclick={calculateStats}
            disabled={!datasetInput.trim()}
            class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
          >
            Calculate
          </button>

          {#if descResult}
            <div class="mt-6 grid grid-cols-2 md:grid-cols-3 gap-4">
              <div class="bg-slate-950 p-3 rounded border border-slate-800">
                <div class="text-[10px] text-slate-500 uppercase">Mean</div>
                <div class="text-lg font-mono text-cyan-400">{descResult.mean.toFixed(3)}</div>
              </div>
              <div class="bg-slate-950 p-3 rounded border border-slate-800">
                <div class="text-[10px] text-slate-500 uppercase">Std Dev</div>
                <div class="text-lg font-mono text-cyan-400">{descResult.std_dev.toFixed(3)}</div>
              </div>
              <div class="bg-slate-950 p-3 rounded border border-slate-800">
                <div class="text-[10px] text-slate-500 uppercase">Count</div>
                <div class="text-lg font-mono text-cyan-400">{descResult.count}</div>
              </div>
            </div>
          {/if}

          {#if capResult}
            <div class="mt-6 grid grid-cols-2 md:grid-cols-3 gap-4">
              <div class="bg-slate-950 p-3 rounded border border-slate-800">
                <div class="text-[10px] text-slate-500 uppercase">Cp</div>
                <div class="text-lg font-mono text-emerald-400">{capResult.cp.toFixed(2)}</div>
              </div>
              <div class="bg-slate-950 p-3 rounded border border-slate-800">
                <div class="text-[10px] text-slate-500 uppercase">Cpk</div>
                <div class="text-lg font-mono text-emerald-400">{capResult.cpk.toFixed(2)}</div>
              </div>
              <div class="bg-slate-950 p-3 rounded border border-slate-800">
                <div class="text-[10px] text-slate-500 uppercase">Sigma Level</div>
                <div class="text-lg font-mono text-emerald-400">{capResult.sigma_level.toFixed(1)}</div>
              </div>
              <div class="bg-slate-950 p-3 rounded border border-slate-800">
                <div class="text-[10px] text-slate-500 uppercase">DPMO</div>
                <div class="text-lg font-mono text-emerald-400">{capResult.dpmo.toFixed(0)}</div>
              </div>
            </div>
          {/if}
        </section>
      {/if}

      <!-- Analyze Phase: Pareto Chart -->
      {#if viewed === 'analyze'}
        <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
          <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400 mb-4">Pareto Analysis</h2>

          <div class="grid grid-cols-2 gap-4 mb-4">
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Categories (comma separated)</span>
              <input
                bind:value={paretoCategories}
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm font-mono focus:border-cyan-500 outline-none"
                placeholder="Defect A, Defect B, Defect C"
              />
            </label>
            <label class="block">
              <span class="text-xs text-slate-500 uppercase">Counts (comma separated)</span>
              <input
                bind:value={paretoCounts}
                class="w-full mt-1 bg-slate-950 border border-slate-800 p-3 rounded text-sm font-mono focus:border-cyan-500 outline-none"
                placeholder="45, 22, 12"
              />
            </label>
          </div>

          <button
            onclick={calculatePareto}
            disabled={!paretoCategories || !paretoCounts}
            class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
          >
            Generate Pareto
          </button>

          {#if paretoItems.length > 0}
            <div class="mt-6">
              <SigmaParetoChart items={paretoItems} />
            </div>
          {/if}
        </section>

        <section class="mt-6">
          {#if fishboneError}
            <SigmaLoadError what={t('sigma.load.fishbone')} error={fishboneError} onretry={loadFishbone} />
          {:else if fishboneData}
            <SigmaFishbone bind:data={fishboneData} stored={storedFishbone!} projectId={project.id} onSaved={loadToolStatus} />
          {/if}
        </section>
      {/if}

      <!-- Improve Phase: Solution Matrix -->
      {#if viewed === 'improve'}
        <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
          <SigmaSolutionMatrix projectID={project.id} onSaved={loadToolStatus} />
        </section>
      {/if}

      <!-- Control Phase: Control Plan -->
      {#if viewed === 'control'}
        <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
          <SigmaControlPlan projectID={project.id} onSaved={loadToolStatus} />
        </section>
      {/if}

      <!-- Tollgate Readiness: always about the phase the project is in -->
      {#if atGate}
      <section class="bg-slate-900 border border-slate-800 rounded-lg p-6">
        <div class="flex items-center justify-between mb-4">
          <h2 class="text-sm font-bold uppercase tracking-widest text-amber-400">Tollgate Readiness</h2>
          <div class="flex gap-2">
            <Button variant="secondary" size="compact" onclick={checkTollgate}>Check Readiness</Button>
            {#if nextPhase}
              <Button variant="primary" size="compact" onclick={advancePhase}>Advance Phase →</Button>
            {/if}
          </div>
        </div>

        {#if showTollgate && readiness}
          <TollgateChecklist
            score={readiness.score}
            canAdvance={readiness.can_advance}
            last={!nextPhase}
            checks={readiness.checks}
            missingList={readiness.missing_list}
          />
        {/if}
      </section>
      {/if}
    {/if}
  </main>
</div>
