<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { desktopApi } from '../../desktop-api';
  import { focusWhenFree, leaveProject, session } from '../../session.svelte';
  import { recoveryGateNeeded, type RecoveryGate } from '../../recovery-gate';
  import { showToast } from '../../toast.svelte';
  import { t, tParts } from '../../i18n/i18n.svelte';
  import RecoveryCodesGate from '../auth/RecoveryCodesGate.svelte';
  import Button from '../Button.svelte';

  // Shown where a project is opened when it is not encrypted: one from an
  // older version, or restored from such a project's backup. GoPMgr opens only
  // encrypted projects, so this is the one place where it can be encrypted.
  let { path, name, onclose }: { path: string; name: string; onclose: () => void } = $props();

  let busy = $state(false);
  let error = $state('');
  // Set when encrypting needs recovery codes (or acceptance) first.
  let gate = $state<RecoveryGate | null>(null);
  // Where the unencrypted copy is, once the project is encrypted.
  let copyPath = $state('');

  // The offer appears away from the project that was clicked.
  let heading = $state<HTMLHeadingElement>();
  onMount(() => focusWhenFree(heading));
  let left = false;
  onDestroy(() => { left = true; });

  async function encryptAndOpen() {
    if (busy) return;
    busy = true;
    error = '';
    gate = await recoveryGateNeeded();
    busy = false;
    if (left || gate) return;
    // Does nothing while something else holds the page.
    leaveProject('dashboard', async () => {
      busy = true;
      try {
        return await encryptThenOpen();
      } finally {
        busy = false;
      }
    });
  }

  async function encryptThenOpen(): Promise<boolean> {
    try {
      copyPath = await desktopApi.EncryptProjectAtRest(path);
    } catch (err: any) {
      // The backend refuses when codes changed since the check; ask again.
      gate = await recoveryGateNeeded();
      if (!gate) error = t('encryptOffer.failed', { error: String(err?.message ?? err) });
      return false;
    }
    try {
      session.project = await desktopApi.OpenProject(path);
      session.projectPath = path;
    } catch (err: any) {
      error = t('encryptOffer.notOpened', { error: String(err?.message ?? err) });
      return false;
    }
    showToast(t('encryptOffer.done', { path: copyPath }), { type: 'info', duration: 15000 });
    return true;
  }

  function continueAfterGate() {
    gate = null;
    void encryptAndOpen();
  }
</script>

<section class="mb-5 space-y-3 rounded-lg border border-slate-700 bg-slate-900 p-4" aria-labelledby="encrypt-offer-heading">
  <h2 id="encrypt-offer-heading" bind:this={heading} tabindex="-1" class="text-sm font-bold text-slate-100 break-words outline-none">
    {t('encryptOffer.title', { name })}
  </h2>
  {#if copyPath}
    {#if error}
      <p class="text-xs text-red-400 break-words" role="alert">{error}</p>
    {/if}
    <!-- SEC-04: the kept copy is the whole project unencrypted, so say so. -->
    <p class="text-xs text-amber-300" data-testid="encryption-backup-notice">
      {#each tParts('projectSettings.encryption.plaintextCopyKept', { path: copyPath }) as part, i (i)}{#if part.param === 'path'}<span class="font-mono break-all">{part.text}</span>{:else}{part.text}{/if}{/each}
    </p>
    <Button variant="secondary" size="sm" disabled={busy} onclick={onclose}>{t('common.close')}</Button>
  {:else}
    <p class="text-xs text-slate-300">{t('encryptOffer.body')}</p>
    {#if error}
      <p class="text-xs text-red-400 break-words" role="alert">{error}</p>
    {/if}
    {#if gate}
      <RecoveryCodesGate variant={gate} onready={continueAfterGate} oncancel={() => (gate = null)} />
    {:else}
      <div class="flex flex-wrap gap-2">
        <Button variant="primary" size="sm" disabled={busy} onclick={encryptAndOpen}>
          {busy ? t('encryptOffer.busy') : t('encryptOffer.confirm')}
        </Button>
        <Button variant="secondary" size="sm" disabled={busy} onclick={onclose}>{t('common.cancel')}</Button>
      </div>
    {/if}
  {/if}
</section>
