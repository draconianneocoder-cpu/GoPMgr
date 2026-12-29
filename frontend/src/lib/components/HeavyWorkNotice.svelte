<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // HeavyWorkNotice says which task waits and for what, because GoPMgr runs
  // the tasks that can need much memory one at a time (heavy_queue.go), also
  // when several copies of it are open. It is outside the views: an editor
  // that waits for levelling is inert.
  import { onMount } from 'svelte';
  import { desktopApi } from '../desktop-api';
  import { desktopRuntime } from '../desktop-runtime';
  import { heavyWork, type HeavyWork } from '../heavy-work.svelte';
  import { t } from '../i18n/i18n.svelte';
  import type { MessageKey } from '../i18n/messages/en';
  import Button from './Button.svelte';

  let error = $state('');

  onMount(() => {
    const stop = desktopRuntime.EventsOn('heavy:changed', (data) => {
      heavyWork.receive(data as HeavyWork);
      if (!heavyWork.shown) error = '';
    });
    return () => {
      stop();
      heavyWork.reset();
    };
  });

  function name(kind: string): string {
    return t(`heavy.kind.${kind}` as MessageKey);
  }

  async function stopWaiting() {
    error = '';
    try {
      await desktopApi.StopWaitingWork('');
    } catch (err: any) {
      error = t('heavy.stopFailed', { error: String(err?.message ?? err) });
    }
  }
</script>

<!-- Present while empty, so that a screen reader announces each change. It stays
     at the bottom of the window but has its own place at the end of the page, so
     that whatever it covers can be scrolled clear of it. -->
<div role="status" class="heavy-notice pointer-events-none sticky bottom-0 z-[9998] w-fit max-w-sm">
  {#if heavyWork.shown}
    <div class="p-4">
      <div class="pointer-events-auto rounded-xl border border-slate-700 bg-slate-900 px-4 py-3 text-sm text-slate-200 shadow-2xl">
        <p class="font-bold">{t('heavy.title')}</p>
        <p class="mt-1 text-xs text-slate-400">{t('heavy.why')}</p>
        <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
          <dt class="text-slate-400">{t('heavy.running')}</dt>
          <dd>{heavyWork.work.running ? name(heavyWork.work.running) : t('heavy.elsewhere')}</dd>
          <dt class="text-slate-400">{t('heavy.waiting')}</dt>
          <dd>{heavyWork.work.waiting.map(name).join(', ')}</dd>
        </dl>
        {#if error}<p class="mt-2 break-words text-xs text-amber-300">{error}</p>{/if}
        <Button variant="secondary" size="compact" class="mt-3" onclick={stopWaiting}>{t('heavy.stopWaiting')}</Button>
      </div>
    </div>
  {/if}
</div>
