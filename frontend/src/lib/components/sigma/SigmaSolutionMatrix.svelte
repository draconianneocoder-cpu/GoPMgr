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

  const draft = createSectionDraft(
    () => JSON.stringify(solutions),
    async () => {
      await desktopApi.SigmaSaveSolutions(projectID, $state.snapshot(solutions));
      void onSaved?.();
    },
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

  async function loadSolutions() {
    loading = true;
    loadError = '';
    try {
      solutions = (await desktopApi.SigmaGetSolutions(projectID) ?? []);
      draft.open();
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
      showToast(`Failed to save solutions: ${err?.message ?? err}`, 'error');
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

  function updateSolution(index: number, field: keyof SigmaSolution, value: unknown) {
    solutions = solutions.map((s, i) => (i === index ? { ...s, [field]: value } : s));
  }

  let prioritySolutions = $derived([...solutions]
    .map((s) => ({ ...s, score: s.impact - s.effort - s.risk }))
    .sort((a, b) => b.score - a.score));
</script>

<div class="solution-matrix">
  <div class="header">
    <h3>Solution Selection Matrix</h3>
    {#if !loading && !loadError}
      <div class="actions">
        <Button variant="secondary" size="lg" onclick={addSolution}>+ Add Solution</Button>
        <Button variant="primary" size="lg" onclick={saveSolutions} disabled={saving}>Save</Button>
      </div>
    {/if}
  </div>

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
            <th>Solution</th>
            <th>Impact (1-10)</th>
            <th>Effort (1-10)</th>
            <th>Risk (1-10)</th>
            <th>{currency ? t('sigma.solutions.costIn', { currency }) : t('sigma.solutions.cost')}</th>
            <th>Priority Score</th>
            <th>Select</th>
            <th>Status</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {#each solutions as solution, index}
            <tr>
              <td>
                <input
                  type="text"
                  bind:value={solution.title}
                  placeholder="Solution title"
                  aria-label={t('a11y.rowField', { field: t('sigma.solutions.title'), row: index + 1 })}
                  oninput={() => updateSolution(index, 'title', solution.title)}
                />
              </td>
              <td>
                <input
                  type="number"
                  min="1"
                  max="10"
                  bind:value={solution.impact}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.impact'), item: solution.title || String(index + 1) })}
                  oninput={() => updateSolution(index, 'impact', +solution.impact)}
                />
              </td>
              <td>
                <input
                  type="number"
                  min="1"
                  max="10"
                  bind:value={solution.effort}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.effort'), item: solution.title || String(index + 1) })}
                  oninput={() => updateSolution(index, 'effort', +solution.effort)}
                />
              </td>
              <td>
                <input
                  type="number"
                  min="1"
                  max="10"
                  bind:value={solution.risk}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.risk'), item: solution.title || String(index + 1) })}
                  oninput={() => updateSolution(index, 'risk', +solution.risk)}
                />
              </td>
              <td>
                <input
                  type="number"
                  min="0"
                  step="0.01"
                  bind:value={solution.cost}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.cost'), item: solution.title || String(index + 1) })}
                  oninput={() => updateSolution(index, 'cost', +solution.cost)}
                />
              </td>
              <td class="score">{solution.impact - solution.effort - solution.risk}</td>
              <td>
                <input
                  type="checkbox"
                  bind:checked={solution.selected}
                  aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.select'), item: solution.title || String(index + 1) })}
                  onchange={() => updateSolution(index, 'selected', solution.selected)}
                />
              </td>
              <td>
                <select bind:value={solution.status} aria-label={t('a11y.fieldFor', { field: t('sigma.solutions.status'), item: solution.title || String(index + 1) })} onchange={() => updateSolution(index, 'status', solution.status)}>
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
      <h4>Priority Ranking</h4>
      <ol>
        {#each prioritySolutions as s}
          <li>{s.title || 'Untitled'} (Score: {s.impact - s.effort - s.risk})</li>
        {/each}
      </ol>
    </div>
  {/if}
</div>

<style>
  .solution-matrix {
    padding: 1rem;
  }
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
  }
  th {
    background: rgb(var(--slate-900));
    font-weight: 600;
  }
  input[type="text"],
  input[type="number"],
  select {
    width: 100%;
    padding: 0.25rem;
    border: 1px solid rgb(var(--slate-700));
    border-radius: 4px;
    background: rgb(var(--slate-950));
  }
  .score {
    font-weight: bold;
    text-align: center;
  }
  .summary {
    margin-top: 1rem;
    padding: 1rem;
    background: rgb(var(--slate-900));
    border-radius: 4px;
  }
  .empty-state {
    text-align: center;
    padding: 2rem;
    color: rgb(var(--slate-400));
  }
</style>
