<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // The step after a new account's password is set: its recovery codes,
  // shown once, which the user must say they saved before going on. When
  // they could not be made, the user is told and goes on; they can make
  // them in App Settings, under Account.
  import Logo from '../Logo.svelte';
  import RecoveryCodeList from './RecoveryCodeList.svelte';
  import { t } from '../../i18n/i18n.svelte';

  let {
    username,
    codes,
    codesError,
    onfinish,
  }: { username: string; codes: string[]; codesError: string; onfinish: () => void } = $props();

  let acknowledged = $state(false);
</script>

<div class="space-y-5">
  <div class="space-y-2 text-center">
    <Logo class="h-32 w-auto mx-auto" />
    <h1 class="text-sm font-bold text-slate-300 tracking-widest uppercase">{t('recoveryCodes.title')}</h1>
  </div>

  {#if codesError}
    <div class="bg-amber-950/40 border border-amber-700/50 rounded-lg p-3 text-xs text-amber-300 space-y-1" role="alert">
      <p class="font-semibold">{t('recoveryCodes.failed.title')}</p>
      <p class="text-amber-400/80">{t('recoveryCodes.failed.body', { error: codesError })}</p>
    </div>
    <button
      type="button"
      onclick={onfinish}
      class="w-full bg-cyan-700 hover:bg-cyan-800 text-white font-bold py-2 rounded transition-colors"
    >
      {t('recoveryCodes.continue')}
    </button>
  {:else}
    <div class="bg-cyan-950/20 border border-cyan-900/60 rounded-lg p-3 text-xs space-y-1">
      <p class="font-semibold text-cyan-100">{t('recoveryCodes.onlyWay.title')}</p>
      <p class="text-cyan-300/80">{t('recoveryCodes.onlyWay.body')}</p>
    </div>

    <RecoveryCodeList {username} {codes} />

    <label class="flex items-start gap-3 cursor-pointer select-none">
      <input type="checkbox" bind:checked={acknowledged} class="mt-0.5 accent-cyan-500" />
      <span class="text-xs text-slate-300">{t('recoveryCodes.saved')}</span>
    </label>

    <button
      type="button"
      disabled={!acknowledged}
      onclick={onfinish}
      class="w-full bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 disabled:cursor-not-allowed text-white font-bold py-2 rounded transition-colors"
    >
      {t('recoveryCodes.continue')}
    </button>
  {/if}
</div>
