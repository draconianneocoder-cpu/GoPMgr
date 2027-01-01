<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->

<!-- The choice a form offers when its save was refused because the record was
     changed or deleted in another window after it was opened (PROJ-10). What
     was typed stays in the form. -->
<script lang="ts">
  import { t } from '../i18n/i18n.svelte';
  import type { StaleSave } from '../stale-save.svelte';
  import Button from './Button.svelte';

  let {
    stale,
    load,
    rebase,
    save,
    class: klass = '',
  }: {
    stale: StaleSave;
    // See StaleSave.reload and StaleSave.overwrite.
    load: () => Promise<boolean | void>;
    rebase: () => Promise<void>;
    save: () => Promise<unknown>;
    class?: string;
  } = $props();

  // The form can be longer than the window.
  function bringIntoView(node: HTMLElement) {
    node.scrollIntoView?.({ block: 'nearest' });
  }
</script>

{#if stale.kind}
  <div class="rounded border border-amber-700 bg-amber-950/40 p-3 text-xs text-amber-100 {klass}" role="alert" {@attach bringIntoView}>
    {#if stale.kind === 'deleted'}
      <p>{t('staleSave.deleted')}</p>
    {:else}
      <p>{t('staleSave.changed')}</p>
      {#if stale.error}
        <p class="mt-2 text-red-300">{stale.error}</p>
      {/if}
      <div class="mt-3 flex flex-wrap gap-2">
        <Button variant="secondary" size="sm" disabled={stale.busy} onclick={() => stale.reload(load)}>
          {t('chartConflict.reload')}
        </Button>
        <Button variant="secondary" size="sm" disabled={stale.busy} onclick={() => stale.overwrite(rebase, save)}>
          {t('chartConflict.overwrite')}
        </Button>
      </div>
    {/if}
  </div>
{/if}
