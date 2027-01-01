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

  function blankVoC(): VoCData {
    return {
      project_id: projectID,
      entries: [],
    };
  }

  let vocData = $state<VoCData>(blankVoC());
  let loading = $state(true);
  let loadError = $state('');
  let saving = $state(false);

  const stale = new StaleSave();
  // The section as stored when it was read or last saved here.
  let base: Awaited<ReturnType<typeof desktopApi.SigmaGetVoC>>;

  const draft = createSectionDraft(
    () => JSON.stringify(vocData),
    async () => {
      base = await desktopApi.SigmaSaveVoC(projectID, $state.snapshot(vocData), base);
      void onSaved?.();
    },
    stale,
  );

  onMount(async () => {
    await loadVoC();
  });

  async function showStored() {
    await readBase();
    vocData = { ...base, entries: base.entries ?? [] };
    draft.open();
  }

  async function readBase() {
    base = await desktopApi.SigmaGetVoC(projectID);
  }

  async function loadVoC() {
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

  async function saveVoC() {
    saving = true;
    try {
      await draft.save();
      showToast('VoC data saved', 'success');
    } catch (err: any) {
      if (!stale.kind) showToast(`Failed to save VoC data: ${err?.message ?? err}`, 'error');
    } finally {
      saving = false;
    }
  }

  function addEntry() {
    vocData.entries = [
      ...vocData.entries,
      {
        id: '',
        customer_need: '',
        ctq: '',
        lower_spec: 0,
        upper_spec: 0,
        measurement: '',
        data_collection: '',
        priority: 3,
        source: '',
      },
    ];
  }

  function removeEntry(index: number) {
    vocData.entries = vocData.entries.filter((_, i) => i !== index);
  }

  function updateEntry(index: number, field: keyof VoCEntry, value: string | number) {
    vocData.entries = vocData.entries.map((entry, i) =>
      i === index ? { ...entry, [field]: value } : entry
    );
  }

  // Convert VoC entries to CTQs for the charter
  let ctqs = $derived(vocData.entries
    .filter(entry => entry.ctq.trim() !== '' && (entry.lower_spec !== 0 || entry.upper_spec !== 0))
    .map(entry => ({
      customer_need: entry.customer_need,
      ctq: entry.ctq,
      lower_spec: entry.lower_spec,
      upper_spec: entry.upper_spec,
    })));
</script>

<div>
  <div class="header">
    <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400">Voice of Customer → CTQ Tree</h2>
    {#if !loading && !loadError}
      <div class="actions">
        <Button variant="secondary" size="lg" onclick={addEntry}>+ Add Entry</Button>
        <Button variant="primary" size="lg" onclick={saveVoC} disabled={saving}>Save</Button>
      </div>
    {/if}
  </div>

  <StaleSaveNotice {stale} class="mb-3" load={showStored} rebase={readBase} save={saveVoC} />

  {#if loading}
    <p>Loading...</p>
  {:else if loadError}
    <SigmaLoadError what={t('sigma.load.voc')} error={loadError} onretry={loadVoC} />
  {:else if vocData.entries.length === 0}
    <div class="empty-state">
      <p>No VoC entries yet. Click "Add Entry" to begin capturing customer needs.</p>
    </div>
  {:else}
    <div class="voc-entries">
      {#each vocData.entries as entry, index (entry.id || index)}
        <div class="voc-entry-card">
          <div class="entry-header">
            <h3>Entry #{index + 1}</h3>
            <Button variant="danger" size="sm" onclick={() => removeEntry(index)} aria-label={t('sigma.voc.remove', { number: index + 1 })}>×</Button>
          </div>

          <div class="entry-content">
            <label class="block">
              <span class="label">Customer Need</span>
              <textarea
                bind:value={entry.customer_need}
                placeholder="What does the customer say they need or want?"
                rows="2"
                oninput={() => updateEntry(index, 'customer_need', entry.customer_need)}
              ></textarea>
            </label>

            <label class="block">
              <span class="label">CTQ (Critical to Quality)</span>
              <input
                type="text"
                bind:value={entry.ctq}
                placeholder="What must we control to satisfy this need?"
                oninput={() => updateEntry(index, 'ctq', entry.ctq)}
              />
            </label>

            <div class="grid-2">
              <label class="block">
                <span class="label">Lower Spec</span>
                <input
                  type="number"
                  bind:value={entry.lower_spec}
                  step="any"
                  oninput={() => updateEntry(index, 'lower_spec', entry.lower_spec)}
                />
              </label>
              <label class="block">
                <span class="label">Upper Spec</span>
                <input
                  type="number"
                  bind:value={entry.upper_spec}
                  step="any"
                  oninput={() => updateEntry(index, 'upper_spec', entry.upper_spec)}
                />
              </label>
            </div>

            <div class="grid-2">
              <label class="block">
                <span class="label">Measurement</span>
                <input
                  type="text"
                  bind:value={entry.measurement}
                  placeholder="How do we measure this?"
                  oninput={() => updateEntry(index, 'measurement', entry.measurement)}
                />
              </label>
              <label class="block">
                <span class="label">Data Collection Plan</span>
                <input
                  type="text"
                  bind:value={entry.data_collection}
                  placeholder="How will we collect data?"
                  oninput={() => updateEntry(index, 'data_collection', entry.data_collection)}
                />
              </label>
            </div>

            <div class="grid-2">
              <label class="block">
                <span class="label">Priority (1-5)</span>
                <input
                  type="number"
                  min="1"
                  max="5"
                  bind:value={entry.priority}
                  oninput={() => updateEntry(index, 'priority', Number(entry.priority))}
                />
              </label>
              <label class="block">
                <span class="label">Source</span>
                <input
                  type="text"
                  bind:value={entry.source}
                  placeholder="Survey, interview, complaint, etc."
                  oninput={() => updateEntry(index, 'source', entry.source)}
                />
              </label>
            </div>
          </div>
        </div>
      {/each}
    </div>

    {#if ctqs.length > 0}
      <div class="ctq-summary">
        <h3>CTQs for Charter ({ctqs.length})</h3>
        <ol>
          {#each ctqs as ctq (ctq)}
            <li>
              <strong>{ctq.ctq}</strong>: {ctq.customer_need}
              [{ctq.lower_spec}, {ctq.upper_spec}]
            </li>
          {/each}
        </ol>
      </div>
    {/if}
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
  .voc-entries {
    margin-bottom: 1.5rem;
  }
  .voc-entry-card {
    border: 1px solid rgb(var(--slate-700));
    border-radius: 8px;
    padding: 1rem;
    margin-bottom: 1rem;
    background: rgb(var(--slate-900) / 0.6);
  }
  .entry-header {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    margin-bottom: 0.75rem;
  }
  .entry-header h3 {
    margin: 0 0 0.25rem 0;
    font-size: 1rem;
    color: rgb(var(--slate-100));
  }
  .entry-content {
    display: grid;
    gap: 0.75rem;
  }
  .label {
    display: block;
    font-size: 0.75rem;
    text-transform: uppercase;
    color: rgb(var(--slate-400));
    margin-bottom: 0.25rem;
  }
  .grid-2 {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 1rem;
  }
  input[type="text"],
  input[type="number"],
  textarea {
    width: 100%;
    padding: 0.5rem;
    border: 1px solid rgb(var(--slate-700));
    border-radius: 4px;
    background: rgb(var(--slate-950));
    font-size: 0.875rem;
  }
  input[type="text"]:focus,
  input[type="number"]:focus,
  textarea:focus {
    outline: none;
    border-color: rgb(var(--cyan-500));
    box-shadow: 0 0 0 2px rgb(var(--focus-ring) / 0.35);
  }
  .ctq-summary {
    margin-top: 1.5rem;
  }
  .ctq-summary h3 {
    margin-top: 0;
    margin-bottom: 0.75rem;
    font-size: 1.125rem;
    color: rgb(var(--slate-100));
  }
  .ctq-summary ol {
    list-style: decimal;
    padding-left: 1.5rem;
  }
  .ctq-summary li {
    margin-bottom: 0.5rem;
  }
  .empty-state {
    text-align: center;
    padding: 2rem;
    color: rgb(var(--slate-400));
  }
</style>
