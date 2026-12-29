<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // PageFailureNotice says that the open page stopped working, and offers to
  // open it again or to leave it. Both go through the unsaved-changes prompt.
  // It is outside the views, so it still shows when the page cannot be drawn.
  import { t } from '../i18n/i18n.svelte';
  import { isDrawingError, pageFailure } from '../page-failure.svelte';
  import { goto, requestNavigation, session } from '../session.svelte';
  import Button from './Button.svelte';

  const exit = $derived.by(() => {
    if (!session.user) return null;
    if (session.project && session.view !== 'dashboard') return 'dashboard';
    return session.view === 'portfolio' ? null : 'portfolio';
  });

  function onerror(event: Event) {
    // An event without an error, such as the browser's note about sizes that
    // settle late, reports no failure.
    const { error } = event as ErrorEvent;
    if (error) pageFailure.report(error);
  }

  function onunhandledrejection({ reason }: PromiseRejectionEvent) {
    // A call that GoPMgr refused says nothing about the page.
    if (isDrawingError(reason)) pageFailure.report(reason);
  }

  function reopen() {
    requestNavigation(session.view, session.editingId, async () => {
      pageFailure.reopened += 1;
      return true;
    });
  }
</script>

<svelte:window {onerror} {onunhandledrejection} />

<!-- Present while empty, so that a screen reader announces the message. -->
<div role="alert" class="page-failure">
  {#if pageFailure.detail}
    <div class="p-4">
      <div class="pointer-events-auto rounded-xl border border-red-400 bg-slate-900 px-4 py-3 text-sm text-slate-200 shadow-2xl">
        <p class="font-bold">{t('pageFailure.title')}</p>
        <p class="mt-1 text-xs text-slate-400">{t('pageFailure.advice')}</p>
        <p class="mt-2 break-words text-xs text-slate-400">{t('pageFailure.detail', { view: session.view, error: pageFailure.detail })}</p>
        <div class="mt-3 flex flex-wrap gap-2">
          <Button variant="primary" size="compact" onclick={reopen}>{t('pageFailure.reopen')}</Button>
          {#if exit}
            <Button variant="secondary" size="compact" onclick={() => goto(exit)}>{t(`pageFailure.exit.${exit}`)}</Button>
          {/if}
          <Button variant="secondary" size="compact" onclick={() => pageFailure.clear()}>{t('pageFailure.close')}</Button>
        </div>
      </div>
    </div>
  {/if}
</div>
