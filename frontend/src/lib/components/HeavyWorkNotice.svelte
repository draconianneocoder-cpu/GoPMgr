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
  import { t } from '../i18n/i18n.svelte';
  import type { MessageKey } from '../i18n/messages/en';
  import Button from './Button.svelte';

  interface HeavyWork {
    revision: number;
    running: string; // empty while another open copy has the turn
    waiting: string[];
  }

  // A wait shorter than this is over before it could be read.
  const SHOW_AFTER_MS = 500;

  let work = $state.raw<HeavyWork>({ revision: 0, running: '', waiting: [] });
  let shown = $state(false);
  let error = $state('');
  let timer: ReturnType<typeof setTimeout> | undefined;

  function receive(next: HeavyWork) {
    if (next.revision <= work.revision) return; // overtaken on its way here
    work = next;
    if (next.waiting.length === 0) {
      clearTimeout(timer);
      timer = undefined;
      shown = false;
      error = '';
    } else {
      timer ??= setTimeout(() => (shown = true), SHOW_AFTER_MS);
    }
  }

  onMount(() => {
    const stop = desktopRuntime.EventsOn('heavy:changed', (data) => receive(data as HeavyWork));
    return () => {
      stop();
      clearTimeout(timer);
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

<!-- Present while empty, so that a screen reader announces each change. -->
<div role="status" class="fixed bottom-4 left-4 z-[9998] max-w-sm">
  {#if shown}
    <div class="rounded-xl border border-slate-700 bg-slate-900 px-4 py-3 text-sm text-slate-200 shadow-2xl">
      <p class="font-bold">{t('heavy.title')}</p>
      <p class="mt-1 text-xs text-slate-400">{t('heavy.why')}</p>
      <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt class="text-slate-400">{t('heavy.running')}</dt>
        <dd>{work.running ? name(work.running) : t('heavy.elsewhere')}</dd>
        <dt class="text-slate-400">{t('heavy.waiting')}</dt>
        <dd>{work.waiting.map(name).join(', ')}</dd>
      </dl>
      {#if error}<p class="mt-2 break-words text-xs text-amber-300">{error}</p>{/if}
      <Button variant="secondary" size="compact" class="mt-3" onclick={stopWaiting}>{t('heavy.stopWaiting')}</Button>
    </div>
  {/if}
</div>
