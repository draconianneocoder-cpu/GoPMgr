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

  function blankSIPOC(): SIPOCData {
    return {
      project_id: projectID,
      process_name: '',
      process_scope: '',
      start_trigger: '',
      end_trigger: '',
      elements: [],
    };
  }

  let sipocData = $state<SIPOCData>(blankSIPOC());
  let loading = $state(true);
  let loadError = $state('');
  let saving = $state(false);

  const categories = [
    { key: 'supplier', label: 'Suppliers', color: 'border-blue-500' },
    { key: 'input', label: 'Inputs', color: 'border-green-500' },
    { key: 'process', label: 'Process Steps', color: 'border-purple-500' },
    { key: 'output', label: 'Outputs', color: 'border-orange-500' },
    { key: 'customer', label: 'Customers', color: 'border-red-500' },
  ];

  const stale = new StaleSave();
  // The section as stored when it was read or last saved here.
  let base: Awaited<ReturnType<typeof desktopApi.SigmaGetSIPOC>>;

  const draft = createSectionDraft(
    () => JSON.stringify(sipocData),
    async () => {
      base = await desktopApi.SigmaSaveSIPOC(projectID, $state.snapshot(sipocData), base);
      void onSaved?.();
    },
    stale,
  );

  onMount(async () => {
    await loadSIPOC();
  });

  async function showStored() {
    await readBase();
    sipocData = { ...base, elements: base.elements ?? [] };
    draft.open();
  }

  async function readBase() {
    base = await desktopApi.SigmaGetSIPOC(projectID);
  }

  async function loadSIPOC() {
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

  async function saveSIPOC() {
    saving = true;
    try {
      await draft.save();
      showToast('SIPOC saved', 'success');
    } catch (err: any) {
      if (!stale.kind) showToast(`Failed to save SIPOC: ${err?.message ?? err}`, 'error');
    } finally {
      saving = false;
    }
  }

  function addElement(category: string) {
    sipocData.elements = [
      ...sipocData.elements,
      {
        id: '',
        category,
        description: '',
        owner: '',
        requirements: '',
        order: sipocData.elements.filter((e) => e.category === category).length,
      },
    ];
  }

  function removeElement(index: number) {
    sipocData.elements = sipocData.elements.filter((_, i) => i !== index);
  }

  function updateElement(index: number, field: keyof SIPOCElement, value: string) {
    sipocData.elements = sipocData.elements.map((el, i) =>
      i === index ? { ...el, [field]: value } : el
    );
  }

  function getElementsForCategory(category: string) {
    return sipocData.elements.filter((el) => el.category === category);
  }
</script>

<div>
  <div class="header">
    <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400">SIPOC Diagram</h2>
    {#if !loading && !loadError}
      <div class="actions">
        <Button variant="primary" size="lg" onclick={saveSIPOC} disabled={saving}>Save</Button>
      </div>
    {/if}
  </div>

  <StaleSaveNotice {stale} class="mb-3" load={showStored} rebase={readBase} save={saveSIPOC} />

  {#if loading}
    <p>Loading...</p>
  {:else if loadError}
    <SigmaLoadError what={t('sigma.load.sipoc')} error={loadError} onretry={loadSIPOC} />
  {:else}
    <div class="process-info">
      <label class="block">
        <span class="label">Process Name</span>
        <input
          type="text"
          bind:value={sipocData.process_name}
          placeholder="e.g., Order Fulfillment Process"
        />
      </label>
      <label class="block">
        <span class="label">Process Scope</span>
        <input
          type="text"
          bind:value={sipocData.process_scope}
          placeholder="e.g., From order receipt to delivery"
        />
      </label>
      <div class="grid-2">
        <label class="block">
          <span class="label">Start Trigger</span>
          <input
            type="text"
            bind:value={sipocData.start_trigger}
            placeholder="e.g., Customer places order"
          />
        </label>
        <label class="block">
          <span class="label">End Trigger</span>
          <input
            type="text"
            bind:value={sipocData.end_trigger}
            placeholder="e.g., Customer receives product"
          />
        </label>
      </div>
    </div>

    <div class="sipoc-columns">
      {#each categories as cat (cat.key)}
        <div class="sipoc-column border-t-4 {cat.color}">
          <div class="column-header">
            <h3>{cat.label}</h3>
            <Button variant="secondary" size="sm" onclick={() => addElement(cat.key)} aria-label={t('sigma.sipoc.add', { column: cat.label })}>+</Button>
          </div>
          <div class="column-content">
            {#each getElementsForCategory(cat.key) as element, index (element.id || index)}
              <div class="element-card">
                <textarea
                  bind:value={element.description}
                  placeholder="Description"
                  aria-label={t('a11y.fieldFor', { field: t('sigma.sipoc.description'), item: t('sigma.sipoc.item', { column: cat.label, n: index + 1 }) })}
                  rows="2"
                  oninput={() => updateElement(sipocData.elements.indexOf(element), 'description', element.description)}
                ></textarea>
                <input
                  type="text"
                  bind:value={element.owner}
                  placeholder="Owner"
                  aria-label={t('a11y.fieldFor', { field: t('sigma.sipoc.owner'), item: t('sigma.sipoc.item', { column: cat.label, n: index + 1 }) })}
                  oninput={() => updateElement(sipocData.elements.indexOf(element), 'owner', element.owner)}
                />
                <input
                  type="text"
                  bind:value={element.requirements}
                  placeholder="Requirements"
                  aria-label={t('a11y.fieldFor', { field: t('sigma.sipoc.requirements'), item: t('sigma.sipoc.item', { column: cat.label, n: index + 1 }) })}
                  oninput={() => updateElement(sipocData.elements.indexOf(element), 'requirements', element.requirements)}
                />
                <button
                  class="btn-remove"
                  aria-label={t('sigma.sipoc.remove', { column: cat.label, number: index + 1 })}
                  onclick={() => removeElement(sipocData.elements.indexOf(element))}
                >
                  ×
                </button>
              </div>
            {/each}
            {#if getElementsForCategory(cat.key).length === 0}
              <p class="empty-column">No items yet. Click + to add.</p>
            {/if}
          </div>
        </div>
      {/each}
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
  .process-info {
    margin-bottom: 1.5rem;
  }
  .process-info label {
    display: block;
    margin-bottom: 0.75rem;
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
  textarea {
    width: 100%;
    padding: 0.5rem;
    border: 1px solid rgb(var(--slate-700));
    border-radius: 4px;
    background: rgb(var(--slate-950));
    font-size: 0.875rem;
  }
  .sipoc-columns {
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    gap: 1rem;
  }
  .sipoc-column {
    background: rgb(var(--slate-900));
    border-radius: 4px;
    padding: 0.5rem;
  }
  .column-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 0.5rem;
    padding-bottom: 0.5rem;
    border-bottom: 1px solid rgb(var(--slate-700));
  }
  .column-header h3 {
    font-size: 0.875rem;
    font-weight: 600;
    margin: 0;
  }
  .column-content {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .element-card {
    position: relative;
    padding: 0.5rem;
    background: rgb(var(--slate-950));
    border: 1px solid rgb(var(--slate-700));
    border-radius: 4px;
  }
  .element-card textarea,
  .element-card input {
    margin-bottom: 0.25rem;
    font-size: 0.75rem;
    padding: 0.25rem;
  }
  /* Clear of the button that removes the card. */
  .element-card textarea {
    padding-right: 1.5rem;
  }
  .btn-remove {
    /* #B91C1C matches Tailwind's stock red-700 (this app's danger-button
       precedent, incl. Button.svelte's danger variant) — not a themed CSS
       variable, since neither this app nor Tailwind's red-500..800 shades
       flip with the light/dark theme (see tailwind.config.js's red override,
       which only remaps 100/200/300/400/900/950). Was Bootstrap's #dc3545
       via an unset --color-danger custom property that nothing in this repo
       ever defined, i.e. the fallback was always the real value in use. */
    position: absolute;
    top: 0.25rem;
    right: 0.25rem;
    background: #b91c1c;
    color: white;
    border: none;
    border-radius: 50%;
    width: 1.5rem;
    height: 1.5rem;
    font-size: 0.75rem;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .empty-column {
    text-align: center;
    color: rgb(var(--slate-400));
    font-size: 0.75rem;
    padding: 1rem 0;
  }
  @media (max-width: 1024px) {
    .sipoc-columns {
      grid-template-columns: 1fr;
    }
  }
</style>
