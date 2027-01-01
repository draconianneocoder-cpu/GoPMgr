<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { onMount, tick } from 'svelte';
  import { session, goto } from '../../session.svelte';
  import Logo from '../Logo.svelte';
  import RecoveryCodesStep from './RecoveryCodesStep.svelte';
  import { t } from '../../i18n/i18n.svelte';

  // After a recovery reset, sign in as the account just reset: the name is
  // filled in once and the cursor waits in the password field.
  const prefilled = session.signInUsername ?? '';
  session.signInUsername = null;
  let username = $state(prefilled);
  let password = $state('');
  let error = $state('');
  let busy = $state(false);
  let showPassword = $state(false);
  let usernameEl = $state<HTMLInputElement>();
  let passwordEl = $state<HTMLInputElement>();
  // What the sign-in screen offers depends on this machine's first-run
  // state: account creation only while no account exists (the backend
  // refuses it otherwise), and a pointer to Become administrator for an
  // install whose accounts predate the administrator role.
  //
  // If the check fails, fail OPEN to the create link rather than to
  // "contact your administrator": on a fresh machine the latter would
  // strand the very first user with nobody to contact. Showing the link is
  // safe because CreateAccount enforces the real rule.
  // An account an administrator created signs in only after its user
  // chooses their own password (the backend sends "Set your own password"
  // after the temporary one matched). That step gives the account a new
  // key; its recovery codes are then made and shown, as for a new account.
  let step = $state<'signin' | 'setPassword' | 'codes'>('signin');
  let newPassword = $state('');
  let confirmPassword = $state('');
  let newPasswordEl = $state<HTMLInputElement>();
  let codes = $state<string[]>([]);
  let codesError = $state('');
  // Set as the signed-in user only once the codes step ends: until then a
  // menu item could open another page, and the codes are shown only once.
  let firstSignedIn: Account | null = null;
  const newPasswordLongEnough = $derived(newPassword.length >= 8);
  const newPasswordsMatch = $derived(confirmPassword.length > 0 && newPassword === confirmPassword);
  let setup = $state<AccountSetup | null>(null);
  let setupChecked = $state(false); // suppress the setup hints until resolved

  // Focus the first empty field on load so the user can type immediately.
  onMount(async () => {
    (prefilled ? passwordEl : usernameEl)?.focus();
    try {
      setup = await desktopApi.AccountSetup();
    } catch {
      setup = null; // unknown → keep the create path open
    } finally {
      setupChecked = true;
    }
  });

  async function submit(e: Event) {
    e.preventDefault();
    if (busy) return;
    error = '';
    busy = true;
    try {
      const acc = await desktopApi.Login(username, password);
      session.user = acc;
      goto('portfolio');
    } catch (err: any) {
      const message = String(err?.message ?? err);
      // Sent only after the password matched, so it tells nothing to
      // someone who does not know it.
      if (message.includes('Set your own password')) {
        step = 'setPassword';
        await tick();
        newPasswordEl?.focus();
        return;
      }
      // Generic message — never reveal whether username or password was
      // wrong. The disabled message is only sent after the password
      // matched, so it reveals nothing to someone who does not know it.
      error = message.includes('account is disabled')
        ? t('login.error.disabled')
        : `${t('login.error.invalid')} ${t('common.username.capitals')}`;
    } finally {
      busy = false;
    }
  }

  async function setOwnPassword(e: Event) {
    e.preventDefault();
    if (busy) return;
    error = '';
    if (!newPasswordLongEnough) {
      error = t('createAccount.error.password');
      return;
    }
    if (newPassword !== confirmPassword) {
      error = t('common.password.error.mismatch');
      return;
    }
    if (newPassword === password) {
      error = t('firstSignIn.error.same');
      return;
    }
    busy = true;
    try {
      firstSignedIn = await desktopApi.CompleteFirstSignIn(username, password, newPassword);
    } catch (err: any) {
      const message = String(err?.message ?? err);
      error = message === 'invalid credentials' ? t('login.error.invalid') : message;
      busy = false;
      return;
    }
    password = '';
    newPassword = '';
    confirmPassword = '';
    // Signed in. A failure here is non-fatal, as for a new account: the
    // user can make codes in App Settings, under Account.
    try {
      codes = (await desktopApi.IssueRecoveryCodes()) ?? [];
    } catch (err: any) {
      codesError = String(err?.message ?? err);
    }
    step = 'codes';
    busy = false;
  }

  function finishFirstSignIn() {
    session.user = firstSignedIn;
    goto('portfolio');
  }

  function backToSignIn() {
    step = 'signin';
    password = '';
    newPassword = '';
    confirmPassword = '';
    error = '';
  }
</script>

<div class="min-h-screen flex items-center justify-center bg-slate-950 p-4">
  {#if step === 'codes'}
  <div class="w-full max-w-md p-8 bg-slate-900 border border-slate-800 rounded-xl shadow-xl">
    <RecoveryCodesStep {username} {codes} {codesError} onfinish={finishFirstSignIn} />
  </div>
  {:else if step === 'setPassword'}
  <form
    class="w-full max-w-sm p-8 bg-slate-900 border border-slate-800 rounded-xl shadow-xl space-y-4"
    onsubmit={setOwnPassword}
  >
    <div class="space-y-2 text-center">
      <Logo class="h-32 w-auto mx-auto" />
      <h1 class="text-sm font-bold text-slate-300 tracking-widest uppercase">{t('firstSignIn.title')}</h1>
      <p class="text-xs text-slate-400">{t('firstSignIn.body')}</p>
    </div>

    <div>
      <label for="fs-new" class="block text-xs font-semibold text-slate-500 uppercase">{t('common.password.new')}</label>
      <input
        id="fs-new"
        type={showPassword ? 'text' : 'password'}
        autocomplete="new-password"
        autocapitalize="none"
        autocorrect="off"
        spellcheck="false"
        bind:this={newPasswordEl}
        bind:value={newPassword}
        aria-describedby="fs-new-hint"
        class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
      />
      <p id="fs-new-hint" class="text-[10px] mt-1 {newPasswordLongEnough ? 'text-emerald-400' : 'text-slate-500'}">
        {t('common.password.minLength')}
      </p>
    </div>

    <div>
      <label for="fs-confirm" class="block text-xs font-semibold text-slate-500 uppercase">{t('common.password.confirmNew')}</label>
      <input
        id="fs-confirm"
        type={showPassword ? 'text' : 'password'}
        autocomplete="new-password"
        autocapitalize="none"
        autocorrect="off"
        spellcheck="false"
        bind:value={confirmPassword}
        aria-describedby="fs-confirm-hint"
        class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
      />
      <p id="fs-confirm-hint" class="text-[10px] mt-1 {newPasswordsMatch ? 'text-emerald-400' : 'text-amber-400'}" class:hidden={confirmPassword.length === 0}>
        {newPasswordsMatch ? t('common.password.match') : t('common.password.mismatch')}
      </p>
    </div>

    <label class="flex items-center gap-2 text-xs text-slate-400">
      <input type="checkbox" bind:checked={showPassword} class="accent-cyan-500" />
      {t('common.password.show')}
    </label>

    {#if error}
      <p class="text-xs text-red-400" role="alert" aria-live="assertive">{error}</p>
    {/if}

    <button
      type="submit"
      disabled={busy || !newPassword || !confirmPassword}
      class="w-full bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 disabled:cursor-not-allowed text-white font-bold py-2 rounded transition-colors"
    >
      {busy ? t('firstSignIn.submitting') : t('firstSignIn.submit')}
    </button>

    <button type="button" onclick={backToSignIn} disabled={busy} class="w-full text-xs text-cyan-400 hover:text-cyan-300 disabled:opacity-50 underline">
      {t('common.backToSignIn')}
    </button>
  </form>
  {:else}
  <form
    class="w-full max-w-sm p-8 bg-slate-900 border border-slate-800 rounded-xl shadow-xl space-y-4"
    onsubmit={submit}
  >
    <div class="space-y-2 text-center">
      <Logo class="h-32 w-auto mx-auto" />
      <p class="text-xs text-slate-500">{t('login.tagline')}</p>
    </div>

    {#if setupChecked && setup && !setup.has_accounts}
      <div class="bg-slate-800/60 border border-slate-700 rounded-lg p-2.5 text-xs text-slate-300">
        {t('login.noAccounts')}
      </div>
    {:else if setupChecked && setup && !setup.has_admin}
      <div class="bg-amber-950/40 border border-amber-700/50 rounded-lg p-2.5 text-xs text-amber-300">
        {t('login.noAdmin')}
      </div>
    {/if}

    <div>
      <label for="lg-username" class="block text-xs font-semibold text-slate-500 uppercase">{t('common.username')}</label>
      <input
        id="lg-username"
        type="text"
        autocomplete="username"
        autocapitalize="none"
        autocorrect="off"
        spellcheck="false"
        bind:this={usernameEl}
        bind:value={username}
        class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
      />
    </div>

    <div>
      <label for="lg-password" class="block text-xs font-semibold text-slate-500 uppercase">{t('common.password')}</label>
      <div class="relative mt-1">
        <input
          id="lg-password"
          type={showPassword ? 'text' : 'password'}
          autocomplete="current-password"
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          bind:this={passwordEl}
          bind:value={password}
          class="w-full bg-slate-950 border border-slate-800 p-2 pr-11 rounded focus:border-cyan-500 outline-none"
        />
        <button
          type="button"
          onclick={() => (showPassword = !showPassword)}
          aria-label={showPassword ? t('common.password.hide') : t('common.password.show')}
          aria-pressed={showPassword}
          class="absolute inset-y-0 right-0 flex items-center px-3 text-slate-500 hover:text-slate-300 rounded-r"
        >
          {#if showPassword}
            <svg class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
              <path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19m-6.72-1.07a3 3 0 1 1-4.24-4.24" stroke-linecap="round" stroke-linejoin="round" />
              <line x1="1" y1="1" x2="23" y2="23" stroke-linecap="round" />
            </svg>
          {:else}
            <svg class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
              <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8Z" stroke-linecap="round" stroke-linejoin="round" />
              <circle cx="12" cy="12" r="3" />
            </svg>
          {/if}
        </button>
      </div>
    </div>

    {#if error}
      <p class="text-xs text-red-400" role="alert" aria-live="assertive">{error}</p>
    {/if}

    <button
      type="submit"
      disabled={busy || !username || !password}
      class="w-full bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 disabled:cursor-not-allowed text-white font-bold py-2 rounded transition-colors"
    >
      {busy ? t('login.submitting') : t('login.submit')}
    </button>

    {#if setupChecked}
      {#if !setup || !setup.has_accounts}
        <button
          type="button"
          onclick={() => goto('create_account')}
          class="w-full text-xs text-cyan-400 hover:text-cyan-300 underline"
        >
          {t('login.createAccount')}
        </button>
      {:else if setup.has_admin}
        <p class="text-center text-xs text-slate-500">
          {t('login.contactAdmin')}
        </p>
      {/if}
    {/if}

    <button
      type="button"
      onclick={() => goto('recovery_reset')}
      class="w-full text-xs text-slate-500 hover:text-slate-300 underline"
    >
      {t('login.forgotPassword')}
    </button>
  </form>
  {/if}
</div>
