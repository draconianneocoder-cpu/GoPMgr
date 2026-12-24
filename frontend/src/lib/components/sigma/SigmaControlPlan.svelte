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

  let items = $state<SigmaControlPlanItem[]>([]);
  let loading = $state(true);
  let loadError = $state('');
  let saving = $state(false);

  const draft = createSectionDraft(
    () => JSON.stringify(items),
    async () => {
      await desktopApi.SigmaSaveControlPlan(projectID, $state.snapshot(items));
      void onSaved?.();
    },
  );

  onMount(async () => {
    await loadControlPlan();
  });

  async function loadControlPlan() {
    loading = true;
    loadError = '';
    try {
      items = (await desktopApi.SigmaGetControlPlan(projectID) ?? []);
      draft.open();
    } catch (err: any) {
      loadError = String(err?.message ?? err);
    } finally {
      loading = false;
    }
  }

  async function saveControlPlan() {
    saving = true;
    try {
      await draft.save();
      showToast('Control Plan saved', 'success');
    } catch (err: any) {
      showToast(`Failed to save control plan: ${err?.message ?? err}`, 'error');
    } finally {
      saving = false;
    }
  }

  function addItem() {
    items = [
      ...items,
      {
        id: '',
        process_step: '',
        metric: '',
        specification: '',
        measurement_method: '',
        frequency: '',
        owner: '',
        response_plan: '',
      },
    ];
  }

  function removeItem(index: number) {
    items = items.filter((_, i) => i !== index);
  }

  function updateItem(index: number, field: keyof SigmaControlPlanItem, value: string) {
    items = items.map((item, i) => (i === index ? { ...item, [field]: value } : item));
  }
</script>

<div class="control-plan">
  <div class="header">
    <h3>Control Plan</h3>
    {#if !loading && !loadError}
      <div class="actions">
        <Button variant="secondary" size="lg" onclick={addItem}>+ Add Item</Button>
        <Button variant="primary" size="lg" onclick={saveControlPlan} disabled={saving}>Save</Button>
      </div>
    {/if}
  </div>

  {#if loading}
    <p>Loading...</p>
  {:else if loadError}
    <SigmaLoadError what={t('sigma.load.controlPlan')} error={loadError} onretry={loadControlPlan} />
  {:else if items.length === 0}
    <div class="empty-state">
      <p>No control plan items yet. Click "Add Item" to begin.</p>
    </div>
  {:else}
    <div class="table-wrapper">
      <table>
        <thead>
          <tr>
            <th>Process Step</th>
            <th>Metric</th>
            <th>Specification</th>
            <th>Measurement Method</th>
            <th>Frequency</th>
            <th>Owner</th>
            <th>Response Plan</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {#each items as item, index}
            <tr>
              <td>
                <input
                  type="text"
                  bind:value={item.process_step}
                  aria-label={t('a11y.rowField', { field: t('sigma.controlPlan.col.processStep'), row: index + 1 })}
                  placeholder="Process step"
                  oninput={() => updateItem(index, 'process_step', item.process_step)}
                />
              </td>
              <td>
                <input
                  type="text"
                  bind:value={item.metric}
                  aria-label={t('a11y.rowField', { field: t('sigma.controlPlan.col.metric'), row: index + 1 })}
                  placeholder="Metric to monitor"
                  oninput={() => updateItem(index, 'metric', item.metric)}
                />
              </td>
              <td>
                <input
                  type="text"
                  bind:value={item.specification}
                  aria-label={t('a11y.rowField', { field: t('sigma.controlPlan.col.specification'), row: index + 1 })}
                  placeholder="Target / spec limits"
                  oninput={() => updateItem(index, 'specification', item.specification)}
                />
              </td>
              <td>
                <input
                  type="text"
                  bind:value={item.measurement_method}
                  aria-label={t('a11y.rowField', { field: t('sigma.controlPlan.col.measurementMethod'), row: index + 1 })}
                  placeholder="How to measure"
                  oninput={() => updateItem(index, 'measurement_method', item.measurement_method)}
                />
              </td>
              <td>
                <input
                  type="text"
                  bind:value={item.frequency}
                  aria-label={t('a11y.rowField', { field: t('sigma.controlPlan.col.frequency'), row: index + 1 })}
                  placeholder="e.g., Every hour, Daily"
                  oninput={() => updateItem(index, 'frequency', item.frequency)}
                />
              </td>
              <td>
                <input
                  type="text"
                  bind:value={item.owner}
                  aria-label={t('a11y.rowField', { field: t('sigma.controlPlan.col.owner'), row: index + 1 })}
                  placeholder="Owner name"
                  oninput={() => updateItem(index, 'owner', item.owner)}
                />
              </td>
              <td>
                <input
                  type="text"
                  bind:value={item.response_plan}
                  aria-label={t('a11y.rowField', { field: t('sigma.controlPlan.col.responsePlan'), row: index + 1 })}
                  placeholder="Action if out of control"
                  oninput={() => updateItem(index, 'response_plan', item.response_plan)}
                />
              </td>
              <td>
                <Button variant="danger" size="sm" onclick={() => removeItem(index)} aria-label={t('sigma.controlPlan.remove', { number: index + 1 })}>×</Button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</div>

<style>
  .control-plan {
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
  input[type="text"] {
    width: 100%;
    padding: 0.25rem;
    border: 1px solid rgb(var(--slate-700));
    border-radius: 4px;
    background: rgb(var(--slate-950));
  }
  .empty-state {
    text-align: center;
    padding: 2rem;
    color: rgb(var(--slate-400));
  }
</style>
