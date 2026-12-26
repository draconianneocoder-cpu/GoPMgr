<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later

Chooses which resources a large histogram draws, and says what it leaves out.
-->
<script lang="ts">
  import { t } from '../../i18n/i18n.svelte';
  import Button from '../Button.svelte';
  import TablePager from './TablePager.svelte';
  import { withResource, withoutResource, type HistogramResource, type ResourceChoice } from './histogram-resources';

  let {
    resources,
    chosen = $bindable(),
  }: {
    resources: HistogramResource[];
    chosen: ResourceChoice;
  } = $props();

  const LISTED = 50;
  let query = $state('');
  let page = $state(0);

  const drawn = $derived(resources.filter((r) => chosen.has(r.name)).length);
  const overLeftOut = $derived(resources.filter((r) => r.over > 0 && !chosen.has(r.name)).length);
  const found = $derived(resources.filter((r) => r.name.toLowerCase().includes(query.trim().toLowerCase())));
  // The page can lie past the end once a search finds fewer.
  const shownPage = $derived(Math.min(page, Math.max(Math.ceil(found.length / LISTED) - 1, 0)));
  const listed = $derived(found.slice(shownPage * LISTED, (shownPage + 1) * LISTED));

  function choose(name: string, on: boolean) {
    chosen = on ? withResource(chosen, name) : withoutResource(chosen, name);
  }
</script>

<div class="mb-3 text-xs text-slate-400">
  <p role="status">
    {t('histogram.drawn', { drawn, total: resources.length })}
    {#if overLeftOut > 0}<span class="text-amber-300">{t('histogram.overLeftOut', { count: overLeftOut })}</span>{/if}
  </p>
  <details class="mt-1">
    <summary class="cursor-pointer w-fit text-cyan-400">{t('histogram.choose')}</summary>
    <div class="mt-2 space-y-2">
      <div class="flex flex-wrap items-center gap-x-6 gap-y-2">
        <input
          type="search"
          bind:value={query}
          aria-label={t('histogram.find')}
          placeholder={t('histogram.find')}
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          class="rounded border border-slate-800 bg-slate-950 px-2 py-1 outline-none focus:border-cyan-500"
        />
        <TablePager
          bind:page={() => shownPage, (p) => (page = p)}
          size={LISTED}
          names={found.map((r) => r.name)}
          shown={t('histogram.list.shown')}
          previous={t('histogram.list.previous')}
          next={t('histogram.list.next')}
        />
        <Button size="sm" onclick={() => (chosen = new Map())}>{t('histogram.clear')}</Button>
      </div>
      <ul class="grid max-h-48 grid-cols-2 gap-x-4 gap-y-1 overflow-y-auto md:grid-cols-4">
        {#each listed as r (r.name)}
          <li>
            <label class="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                class="accent-cyan-500"
                checked={chosen.has(r.name)}
                onchange={(e) => choose(r.name, e.currentTarget.checked)}
              />
              <span class="truncate" title={r.name}>{r.name}</span>
              {#if r.over > 0}<span class="shrink-0 text-amber-300">{t('histogram.over')}</span>{/if}
            </label>
          </li>
        {:else}
          <li>{t('histogram.notFound')}</li>
        {/each}
      </ul>
    </div>
  </details>
</div>
