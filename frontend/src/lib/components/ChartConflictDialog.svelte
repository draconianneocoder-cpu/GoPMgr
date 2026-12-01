<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { t } from '../i18n/i18n.svelte';
  import { modalFocus } from '../modal-focus';
  import { navigation, goto } from '../session.svelte';
  import { autosave } from '../autosave.svelte';
  import {
    chartConflict,
    overwriteConflictedChart,
    reloadConflictedChart,
  } from '../chart-conflict.svelte';

  // The choice an editor offers when its save was refused because the chart
  // changed since it was opened (REL-04, owner decision 7A). The
  // unsaved-changes prompt (also used when the window closes) takes
  // precedence: this one hides while that one is open.
  //
  // Both actions lose something (Reload drops the edits here, Overwrite
  // drops the other change), so neither takes focus: the dialog itself does,
  // and Escape does nothing. The editor stays unable to save until the user
  // chooses.
  // Runs after modalFocus, which has recorded the editor control to return
  // focus to when the dialog closes.
  function focusDialog(node: HTMLElement) {
    node.focus();
  }

  // The chart is gone, so the edits here cannot be saved anywhere; the
  // message says so, and leaving does not ask again.
  function leaveDeletedChart() {
    autosave.discardAll();
    goto('dashboard');
  }
</script>

{#if chartConflict.chartId && !navigation.pending}
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4" role="presentation">
    <div
      class="w-full max-w-md rounded-lg border border-slate-700 bg-slate-900 p-5 shadow-2xl outline-none"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="chart-conflict-title"
      aria-describedby="chart-conflict-description"
      tabindex="-1"
      use:modalFocus
      use:focusDialog
    >
      <h2 id="chart-conflict-title" class="text-base font-bold text-slate-100">{t('chartConflict.title')}</h2>
      {#if chartConflict.deleted}
        <p id="chart-conflict-description" class="mt-2 text-sm text-slate-400">{t('chartConflict.deleted')}</p>
        <div class="mt-5 flex justify-end">
          <button onclick={leaveDeletedChart} class="rounded bg-cyan-700 px-3 py-2 text-xs font-bold text-white hover:bg-cyan-800">
            {t('chartConflict.leave')}
          </button>
        </div>
      {:else}
        <p id="chart-conflict-description" class="mt-2 text-sm text-slate-400">{t('chartConflict.description')}</p>
        {#if chartConflict.error}
          <p class="mt-3 text-sm text-red-400" role="alert">{chartConflict.error}</p>
        {/if}
        <div class="mt-5 flex flex-wrap justify-end gap-2">
          <button
            onclick={reloadConflictedChart}
            disabled={chartConflict.busy}
            class="rounded border border-slate-600 px-3 py-2 text-xs text-slate-200 hover:bg-slate-800 disabled:opacity-50"
          >
            {t('chartConflict.reload')}
          </button>
          <button
            onclick={overwriteConflictedChart}
            disabled={chartConflict.busy}
            class="rounded border border-amber-700 px-3 py-2 text-xs font-bold text-amber-200 hover:bg-amber-950/40 disabled:opacity-50"
          >
            {chartConflict.busy ? t('chartConflict.overwriting') : t('chartConflict.overwrite')}
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}
