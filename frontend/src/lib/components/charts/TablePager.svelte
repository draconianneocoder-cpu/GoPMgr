<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later

Chooses which part of a long list a value table shows. It shows nothing
when the whole list fits.
-->
<script lang="ts">
  import { t } from '../../i18n/i18n.svelte';
  import Button from '../Button.svelte';

  let {
    page = $bindable(),
    size,
    names,
    shown,
    previous,
    next,
  }: {
    // The page shown, from 0.
    page: number;
    size: number;
    // Every item's name, so that one can be found without turning pages.
    names: readonly string[];
    // Accessible names of the three controls.
    shown: string;
    previous: string;
    next: string;
  } = $props();

  const pages = $derived(Math.ceil(names.length / size));

  function part(p: number) {
    const from = p * size;
    const to = Math.min(from + size, names.length);
    return { from: from + 1, to, total: names.length, first: names[from], last: names[to - 1] };
  }

  function turn(by: number) {
    page = Math.min(Math.max(page + by, 0), pages - 1);
  }
</script>

{#if pages > 1}
  <div class="flex items-center gap-2 text-xs text-slate-400">
    <span aria-hidden="true">{shown}</span>
    <!-- aria-disabled, not disabled: a disabled button drops the keyboard
         focus when the last page is reached. -->
    <Button size="sm" class="aria-disabled:opacity-50" aria-label={previous} aria-disabled={page === 0} onclick={() => turn(-1)}>‹</Button>
    <select
      bind:value={page}
      aria-label={shown}
      class="max-w-md bg-slate-950 border border-slate-800 px-2 py-1 rounded focus:border-cyan-500 outline-none"
    >
      {#each { length: pages }, p}
        <option value={p}>{t('table.range', part(p))}</option>
      {/each}
    </select>
    <Button size="sm" class="aria-disabled:opacity-50" aria-label={next} aria-disabled={page === pages - 1} onclick={() => turn(1)}>›</Button>
    <!-- No names here: this is read aloud when it changes, and the names are
         edited in the table. -->
    <span class="sr-only" role="status">{t('table.part', part(page))}</span>
  </div>
{/if}
