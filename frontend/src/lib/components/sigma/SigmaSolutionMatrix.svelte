<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->

<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { onMount } from 'svelte';
  import { showToast } from '../../toast.svelte';
  import Button from '../Button.svelte';
  import SigmaLoadError from './SigmaLoadError.svelte';
  import { createSectionDraft } from './section-draft';
  import StaleSaveNotice from '../StaleSaveNotice.svelte';
  import { StaleSave } from '../../stale-save.svelte';
  import { t } from '../../i18n/i18n.svelte';

  let {
    projectID,
    onSaved,
  }: {
    projectID: string;
    onSaved?: () => void | Promise<void>;
  } = $props();

  let solutions = $state<SigmaSolution[]>([]);
  let loading = $state(true);
  let loadError = $state('');
  let saving = $state(false);
  // Costs are in the project's reporting currency.
  let currency = $state('');

  const stale = new StaleSave();
  // The section as stored when it was read or last saved here.
  let base: Awaited<ReturnType<typeof desktopApi.SigmaGetSolutions>>;

  const draft = createSectionDraft(
    () => JSON.stringify(solutions),
    async () => {
      base = await desktopApi.SigmaSaveSolutions(projectID, $state.snapshot(solutions), base);
      void onSaved?.();
    },
    stale,
  );

  onMount(async () => {
    void loadCurrency();
    await loadSolutions();
  });

  async function loadCurrency() {
    try {
      const meta = await desktopApi.GetProjectMeta();
      currency = meta.currency_code ?? '';
    } catch {
      // The Cost header then names no currency; editing is unaffected.
      currency = '';
    }
  }

  async function showStored() {
    await readBase();
    solutions = base ?? [];
    draft.open();
  }

  async function readBase() {
    base = await desktopApi.SigmaGetSolutions(projectID);
  }

  async function loadSolutions() {
    loading = true;
    loadError = '';
    try {
      await showStored();
    } catch (err: any) {
      loadError = String(err?.message ?? err);
    } finally {
      loading = false;
    }
  }

  async function saveSolutions() {
    saving = true;
    try {
      await draft.save();
      showToast('Solutions saved', 'success');
    } catch (err: any) {
      if (!stale.kind) showToast(`Failed to save solutions: ${err?.message ?? err}`, 'error');
    } finally {
      saving = false;
    }
  }

  function addSolution() {
    solutions = [
      ...solutions,
      {
        id: '',
        title: '',
        description: '',
        impact: 5,
        effort: 5,
        risk: 5,
        cost: 0,
        selected: false,
        status: 'proposed',
      },
    ];
  }

  function removeSolution(index: number) {
    solutions = solutions.filter((_, i) => i !== index);
  }

  let ranking = $derived(solutions
    .map((solution) => ({ solution, score: solution.impact - solution.effort - solution.risk }))
    .sort((a, b) => b.score - a.score));
</script>

<div>
  <div class="header">
    <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400">Solution Selection Matrix</h2>
    {#if !loading && !loadError}
      <div class="actions">
        <Button variant="secondary" size="lg" onclick={addSolution}>+ Add Solution</Button>
        <Button variant="primary" size="lg" onclick={saveSolutions} disabled={saving}>Save</Button>
      </div>
    {/if}
  </div>

  <StaleSaveNotice {stale} class="mb-3" load={showStored} rebase={readBase} save={saveSolutions} />

  {#if loading}
    <p>Loading...</p>
  {:else if loadError}
    <SigmaLoadError what={t('sigma.load.solutions')} error={loadError} onretry={loadSolutions} />
  {:else if solutions.length === 0}
    <div class="empty-state">
      <p>No solutions added yet. Click "Add Solution" to begin.</p>
    </div>
  {:else}
    <div class="table-wrapper">
      <table>
        <thead>
          <tr>
            <th class="wide">Solution</th>
            <th class="number">Impact <span>(1-10)</span></th>
            <th class="number">Effort <span>(1-10)</span></th>
            <th class="number">Risk <span>(1-10)</span></th>
            <th class="money">{currency ? t('sigma.solutions.costIn', { currency }) : t('sigma.solutions.cost')}</th>
            <th>Priority Score</th>
            <th>Select</th>
            <th>Status</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {#each solutions as solution, index (solution)}
            <tr>
              <td>
                <input
                  type="text"
                  bind:value={solution.title}
                  title={solution.title}
                  placeholder="Solution title"
                  aria-label={t('a11y.rowField', { field: t('sigma.solutions.title'), row: index + 1 })}
                />
                <textarea
                  rows="2"
                  bind:value={solution.description}
                  placeholder={t('sigma.solutions.description')}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.description'), item: solution.title || String(index + 1) })}
                ></textarea>
              </td>
              <td>
                <input
                  type="number"
                  min="1"
                  max="10"
                  bind:value={solution.impact}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.impact'), item: solution.title || String(index + 1) })}
                />
              </td>
              <td>
                <input
                  type="number"
                  min="1"
                  max="10"
                  bind:value={solution.effort}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.effort'), item: solution.title || String(index + 1) })}
                />
              </td>
              <td>
                <input
                  type="number"
                  min="1"
                  max="10"
                  bind:value={solution.risk}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.risk'), item: solution.title || String(index + 1) })}
                />
              </td>
              <td>
                <input
                  type="number"
                  min="0"
                  step="0.01"
                  bind:value={solution.cost}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.cost'), item: solution.title || String(index + 1) })}
                />
              </td>
              <td class="score">{solution.impact - solution.effort - solution.risk}</td>
              <td>
                <input
                  type="checkbox"
                  bind:checked={solution.selected}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.select'), item: solution.title || String(index + 1) })}
                />
              </td>
              <td>
                <select bind:value={solution.status} aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.status'), item: solution.title || String(index + 1) })}>
                  <option value="proposed">Proposed</option>
                  <option value="pilot">Pilot</option>
                  <option value="implemented">Implemented</option>
                </select>
              </td>
              <td>
                <Button variant="danger" size="sm" onclick={() => removeSolution(index)} aria-label={t('sigma.solutions.remove', { number: index + 1 })}>×</Button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <div class="summary">
      <h3>Priority Ranking</h3>
      <ol>
        {#each ranking as { solution, score } (solution)}
          <li>{solution.title || 'Untitled'} (score {score})</li>
        {/each}
      </ol>
    </div>
  {/if}
</div>

<style>
  .header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 1rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
  }
  .table-wrapper {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    margin-bottom: 1rem;
  }
  th, td {
    padding: 0.5rem;
    border: 1px solid rgb(var(--slate-700));
    text-align: left;
    font-size: 0.875rem;
  }
  th {
    font-weight: 600;
    font-size: 0.75rem;
    color: rgb(var(--slate-400));
  }
  /* The name takes the width the short columns leave. */
  .wide {
    width: 100%;
    min-width: 16rem;
  }
  .number {
    min-width: 4.75rem;
  }
  .number span {
    white-space: nowrap;
  }
  .money {
    min-width: 7.5rem;
  }
  select {
    min-width: 8rem;
  }
  input[type="text"],
  input[type="number"],
  textarea,
  select {
    width: 100%;
    padding: 0.25rem;
    border: 1px solid rgb(var(--slate-700));
    border-radius: 4px;
    background: rgb(var(--slate-950));
  }
  textarea {
    display: block;
    margin-top: 0.25rem;
    resize: vertical;
  }
  .score {
    font-weight: bold;
    text-align: center;
  }
  .summary {
    font-size: 0.875rem;
  }
  .summary h3 {
    font-weight: 600;
    margin-bottom: 0.5rem;
  }
  .summary ol {
    list-style: decimal;
    padding-left: 1.5rem;
  }
  .summary li {
    margin-bottom: 0.25rem;
    overflow-wrap: anywhere;
  }
  .empty-state {
    text-align: center;
    padding: 2rem;
    color: rgb(var(--slate-400));
  }
</style>
