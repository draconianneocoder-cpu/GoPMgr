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

  let items = $state<SigmaControlPlanItem[]>([]);
  let loading = $state(true);
  let loadError = $state('');
  let saving = $state(false);

  const stale = new StaleSave();
  // The section as stored when it was read or last saved here.
  let base: Awaited<ReturnType<typeof desktopApi.SigmaGetControlPlan>>;

  const draft = createSectionDraft(
    () => JSON.stringify(items),
    async () => {
      base = await desktopApi.SigmaSaveControlPlan(projectID, $state.snapshot(items), base);
      void onSaved?.();
    },
    stale,
  );

  onMount(async () => {
    await loadControlPlan();
  });

  async function showStored() {
    await readBase();
    items = base ?? [];
    draft.open();
  }

  async function readBase() {
    base = await desktopApi.SigmaGetControlPlan(projectID);
  }

  async function loadControlPlan() {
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

  async function saveControlPlan() {
    saving = true;
    try {
      await draft.save();
      showToast('Control Plan saved', 'success');
    } catch (err: any) {
      if (!stale.kind) showToast(`Failed to save control plan: ${err?.message ?? err}`, 'error');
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

  const fields = [
    { name: 'process_step', label: 'processStep', placeholder: 'Process step' },
    { name: 'metric', label: 'metric', placeholder: 'Metric to monitor' },
    { name: 'specification', label: 'specification', placeholder: 'Target / spec limits' },
    { name: 'measurement_method', label: 'measurementMethod', placeholder: 'How to measure' },
    { name: 'frequency', label: 'frequency', placeholder: 'e.g., Every hour, Daily' },
    { name: 'owner', label: 'owner', placeholder: 'Owner name' },
    { name: 'response_plan', label: 'responsePlan', placeholder: 'Action if out of control' },
  ] as const;
</script>

<div>
  <div class="header">
    <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400">Control Plan</h2>
    {#if !loading && !loadError}
      <div class="actions">
        <Button variant="secondary" size="lg" onclick={addItem}>+ Add Item</Button>
        <Button variant="primary" size="lg" onclick={saveControlPlan} disabled={saving}>Save</Button>
      </div>
    {/if}
  </div>

  <StaleSaveNotice {stale} class="mb-3" load={showStored} rebase={readBase} save={saveControlPlan} />

  {#if loading}
    <p>Loading...</p>
  {:else if loadError}
    <SigmaLoadError what={t('sigma.load.controlPlan')} error={loadError} onretry={loadControlPlan} />
  {:else if items.length === 0}
    <div class="empty-state">
      <p>No control plan items yet. Click "Add Item" to begin.</p>
    </div>
  {:else}
    {#each items as item, index (item)}
      <div class="item">
        <div class="item-header">
          <h3>{t('sigma.controlPlan.item', { number: index + 1 })}</h3>
          <Button variant="danger" size="sm" onclick={() => removeItem(index)} aria-label={t('sigma.controlPlan.remove', { number: index + 1 })}>×</Button>
        </div>
        <div class="fields">
          {#each fields as field (field.name)}
            {@const label = t(`sigma.controlPlan.col.${field.label}`)}
            <label class={{ whole: field.name === 'response_plan' }}>
              <span class="label">{label}</span>
              <input
                type="text"
                bind:value={item[field.name]}
                aria-label={t('a11y.rowField', { field: label, row: index + 1 })}
                placeholder={field.placeholder}
              />
            </label>
          {/each}
        </div>
      </div>
    {/each}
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
  .item {
    border: 1px solid rgb(var(--slate-700));
    border-radius: 8px;
    padding: 1rem;
    margin-bottom: 1rem;
  }
  .item-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 0.75rem;
  }
  .item-header h3 {
    font-weight: 600;
  }
  .fields {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    gap: 0.75rem 1rem;
  }
  .whole {
    grid-column: 1 / -1;
  }
  .label {
    display: block;
    font-size: 0.75rem;
    text-transform: uppercase;
    color: rgb(var(--slate-400));
    margin-bottom: 0.25rem;
  }
  input[type="text"] {
    width: 100%;
    padding: 0.5rem;
    font-size: 0.875rem;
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
