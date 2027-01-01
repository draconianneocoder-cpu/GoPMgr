<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { modalFocus } from '../../modal-focus';
  import { t } from '../../i18n/i18n.svelte';
  import { desktopApi } from '../../desktop-api';
  import { onMount } from 'svelte';
  import { showToast } from '../../toast.svelte';
  import Button from '../Button.svelte';
  import { createSectionDraft } from './section-draft';
  import StaleSaveNotice from '../StaleSaveNotice.svelte';
  import { StaleSave } from '../../stale-save.svelte';
  import { normaliseFishbone } from '../../desktop-dtos';
  import { fishboneFontSize, layoutFishbone } from './fishbone-layout';

  type Stored = Awaited<ReturnType<typeof desktopApi.SigmaGetFishbone>>;

  let {
    projectId = '',
    data = $bindable<FishboneData>({ problem_statement: '', branches: [] }),
    stored,
    onSaved,
  }: {
    projectId?: string;
    data?: FishboneData;
    // The diagram that data shows, as the backend returned it.
    stored: Stored;
    onSaved?: () => void | Promise<void>;
  } = $props();

  let selectedCause = $state<{ branchIdx: number; causeIdx: number } | null>(null);
  let whysInput = $state('');
  let rootCause = $state(false);
  let evidence = $state('');
  let saving = $state(false);

  const defaultCategories = ['Man', 'Machine', 'Method', 'Material', 'Measurement', 'Environment'];

  const stale = new StaleSave();
  // The diagram as stored when it was read or last saved here.
  let base: Stored;

  onMount(() => {
    base = stored;
    show();
  });

  function show() {
    if (data.branches.length === 0) {
      data.branches = defaultCategories.map(c => ({ category: c, causes: [] }));
    }
    draft.open();
  }

  async function readBase() {
    base = await desktopApi.SigmaGetFishbone(projectId);
  }

  async function showStored() {
    await readBase();
    selectedCause = null;
    addingTo = null;
    data = normaliseFishbone(base);
    show();
  }

  function nextCauseID(): string {
    const usedIDs = new Set(data.branches.flatMap((branch) => branch.causes.map((cause) => cause.id)));
    let suffix = 1;
    while (usedIDs.has(`cause-${suffix}`)) suffix += 1;
    return `cause-${suffix}`;
  }

  // The cause is typed into an in-app dialog: window.prompt() returns null
  // at once in the macOS app (Wails v3.2.0's WKUIDelegate does not
  // implement runJavaScriptTextInputPanel), so it silently added nothing.
  let addingTo = $state<number | null>(null);
  let newCause = $state('');

  function addCause(branchIdx: number) {
    addingTo = branchIdx;
    newCause = '';
  }

  function confirmAddCause() {
    const description = newCause.trim();
    if (addingTo === null || !description) return;
    data.branches[addingTo].causes.push(newCauseNamed(description));
    addingTo = null;
  }

  function newCauseNamed(description: string): FishboneCause {
    return { id: nextCauseID(), description, is_root_cause: false, five_whys: [], evidence: '' };
  }

  function openFiveWhys(branchIdx: number, causeIdx: number) {
    selectedCause = { branchIdx, causeIdx };
    const cause = data.branches[branchIdx].causes[causeIdx];
    whysInput = cause.five_whys.join('\n');
    rootCause = cause.is_root_cause;
    evidence = cause.evidence;
  }

  function saveFiveWhys() {
    if (selectedCause) {
      const { branchIdx, causeIdx } = selectedCause;
      Object.assign(data.branches[branchIdx].causes[causeIdx], drillDown());
      selectedCause = null;
    }
  }

  // What the open drill-down dialog holds for its cause.
  function drillDown(): Pick<FishboneCause, 'five_whys' | 'is_root_cause' | 'evidence'> {
    return {
      five_whys: whysInput.split(/[→\n]/).map(s => s.trim()).filter(Boolean),
      is_root_cause: rootCause,
      evidence,
    };
  }

  // The diagram to store: as shown, with what is typed in an open dialog.
  function diagram(): FishboneData {
    const result = $state.snapshot(data);
    if (selectedCause) {
      Object.assign(result.branches[selectedCause.branchIdx].causes[selectedCause.causeIdx], drillDown());
    }
    if (addingTo !== null && newCause.trim()) {
      result.branches[addingTo].causes.push(newCauseNamed(newCause.trim()));
    }
    return result;
  }

  const draft = createSectionDraft(
    () => JSON.stringify(diagram()),
    async () => {
      base = await desktopApi.SigmaSaveFishbone(projectId, diagram(), base);
      void onSaved?.();
    },
    stale,
  );

  function activateSvgAction(event: KeyboardEvent, action: () => void) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      action();
    }
  }

  async function saveAll() {
    saving = true;
    try {
      await draft.save();
      showToast('Fishbone diagram saved', 'success');
    } catch (err: any) {
      if (!stale.kind) showToast(`Save failed: ${err?.message ?? err}`, 'error');
    } finally {
      saving = false;
    }
  }

  let layout = $derived(layoutFishbone(data.branches));
</script>

<div class="w-full bg-slate-900 border border-slate-800 rounded-lg p-6">
  <div class="flex justify-between items-center mb-4">
    <h2 class="text-sm font-bold uppercase tracking-widest text-cyan-400">Fishbone Diagram</h2>
    <Button variant="primary" size="lg" onclick={saveAll} disabled={saving}>{saving ? 'Saving...' : 'Save Diagram'}</Button>
  </div>

  <StaleSaveNotice {stale} class="mb-4" load={showStored} rebase={readBase} save={saveAll} />

  <input
    bind:value={data.problem_statement}
    aria-label={t('sigma.fishbone.problem')}
    class="w-full mb-4 bg-slate-950 border border-slate-800 p-2 rounded text-sm text-center font-bold text-red-400"
    placeholder="Effect / Problem Statement"
  />

  <div class="overflow-x-auto">
    <svg
      viewBox="0 0 {layout.width} {layout.height}"
      style:min-width="{layout.width}px"
      class="w-full h-auto select-none"
      font-size={fishboneFontSize}
    >
      <line x1="4" y1={layout.spineY} x2={layout.width - 14} y2={layout.spineY} class="stroke-slate-400" stroke-width="3" />
      <polygon
        points="{layout.width - 4},{layout.spineY} {layout.width - 19},{layout.spineY - 9} {layout.width - 19},{layout.spineY + 9}"
        class="fill-slate-400"
      />

      {#each layout.bones as bone, bIdx (bIdx)}
        {@const branch = data.branches[bIdx]}
        <g role="group" aria-label={branch.category}>
          <line x1={bone.x1} y1={bone.y1} x2={bone.x2} y2={bone.y2} class="stroke-slate-400" stroke-width="2" />
          <text x={bone.label.x} y={bone.label.y} text-anchor="middle" font-weight="bold" class="fill-slate-100">
            {bone.label.text}<title>{branch.category}</title>
          </text>

          {#each bone.causes as placed, cIdx (branch.causes[cIdx].id)}
            {@const cause = branch.causes[cIdx]}
            <line x1={placed.strokeX} y1={placed.lineY} x2={placed.boneX} y2={placed.lineY} class="stroke-slate-500" />
            {#if cause.is_root_cause}
              <circle cx={placed.strokeX} cy={placed.lineY} r="3" class="fill-red-400" />
            {/if}
            <text
              x={placed.x}
              y={placed.y}
              text-anchor="end"
              class={['cursor-pointer hover:underline', cause.is_root_cause ? 'fill-red-400' : 'fill-slate-200']}
              role="button"
              tabindex="0"
              aria-label={cause.is_root_cause ? t('sigma.fishbone.rootCause.named', { cause: cause.description }) : cause.description}
              onclick={() => openFiveWhys(bIdx, cIdx)}
              onkeydown={(event) => activateSvgAction(event, () => openFiveWhys(bIdx, cIdx))}
            >
              {placed.text}<title>{cause.description}</title>
            </text>
          {/each}

          <text
            x={bone.add.x}
            y={bone.add.y}
            text-anchor="end"
            class="cursor-pointer fill-cyan-400 hover:underline"
            role="button"
            tabindex="0"
            onclick={() => addCause(bIdx)}
            onkeydown={(event) => activateSvgAction(event, () => addCause(bIdx))}
          >
            + Add Cause
          </text>
        </g>
      {/each}
    </svg>
  </div>

  {#if addingTo !== null}
    <div class="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
      <div
        class="bg-slate-900 border border-slate-700 rounded-lg p-6 w-full max-w-md mx-4"
        role="dialog"
        aria-modal="true"
        aria-labelledby="add-cause-title"
        tabindex="-1"
        use:modalFocus={{ onEscape: () => (addingTo = null) }}
      >
        <form onsubmit={(event) => { event.preventDefault(); confirmAddCause(); }}>
          <h3 id="add-cause-title" class="text-sm font-bold uppercase tracking-widest text-amber-400 mb-1">{t('fishbone.addCause.title')}</h3>
          <p class="text-xs text-slate-400 mb-4">{data.branches[addingTo].category}</p>
          <label class="block text-xs text-slate-400">
            {t('fishbone.addCause.label')}
            <input
              bind:value={newCause}
              class="mt-1 w-full bg-slate-950 border border-slate-800 p-2 rounded text-sm text-slate-100 focus:border-amber-500 outline-none"
            />
          </label>
          <div class="flex justify-end gap-3 mt-4">
            <button type="button" onclick={() => (addingTo = null)} class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1.5 rounded">{t('fishbone.addCause.cancel')}</button>
            <button type="submit" disabled={!newCause.trim()} class="text-xs bg-amber-800 hover:bg-amber-700 disabled:opacity-50 text-white font-bold uppercase px-3 py-1.5 rounded">{t('fishbone.addCause.add')}</button>
          </div>
        </form>
      </div>
    </div>
  {/if}

  {#if selectedCause}
    <div class="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
      <div
        class="bg-slate-900 border border-slate-700 rounded-lg p-6 w-full max-w-md mx-4"
        role="dialog"
        aria-modal="true"
        aria-labelledby="five-whys-title"
        tabindex="-1"
        use:modalFocus={{ onEscape: () => (selectedCause = null) }}
      >
        <h3 id="five-whys-title" class="text-sm font-bold uppercase tracking-widest text-amber-400 mb-2">5 Whys Drill-Down</h3>
        <p class="text-xs text-slate-400 mb-4">Cause: {data.branches[selectedCause.branchIdx].causes[selectedCause.causeIdx].description}</p>

        <textarea
          bind:value={whysInput}
          aria-label={t('sigma.fishbone.whys')}
          rows="4"
          class="w-full bg-slate-950 border border-slate-800 p-3 rounded text-sm focus:border-amber-500 outline-none"
          placeholder={t('sigma.fishbone.whys.placeholder')}
        ></textarea>

        <label class="mt-3 flex items-center gap-2 text-sm text-slate-200">
          <input type="checkbox" bind:checked={rootCause} />
          {t('sigma.fishbone.rootCause')}
        </label>
        <label class="mt-3 block text-xs text-slate-400">
          {t('sigma.fishbone.evidence')}
          <textarea
            bind:value={evidence}
            rows="3"
            class="mt-1 w-full bg-slate-950 border border-slate-800 p-3 rounded text-sm text-slate-100 focus:border-amber-500 outline-none"
            placeholder={t('sigma.fishbone.evidence.placeholder')}
          ></textarea>
        </label>

        <div class="flex justify-end gap-3 mt-4">
          <button onclick={() => selectedCause = null} class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1.5 rounded">Cancel</button>
          <button onclick={saveFiveWhys} class="text-xs bg-amber-800 hover:bg-amber-700 text-white font-bold uppercase px-3 py-1.5 rounded">Save Drill-Down</button>
        </div>
      </div>
    </div>
  {/if}
</div>
