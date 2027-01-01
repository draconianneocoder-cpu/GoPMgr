<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { onDestroy, onMount } from 'svelte';
  import AppHeader from '../AppHeader.svelte';
  import AdminUserDataViewer from './AdminUserDataViewer.svelte';
  import Button from '../Button.svelte';
  import Spinner from '../Spinner.svelte';
  import { session } from '../../session.svelte';
  import { showToast } from '../../toast.svelte';
  import { t } from '../../i18n/i18n.svelte';

  let allUsers = $state<Account[]>([]);
  let loading = $state(true);
  let error = $state('');

  // New user form
  let showCreateForm = $state(false);
  let newUsername = $state('');
  let newDisplayName = $state('');
  let newPassword = $state('');
  let newIsAdmin = $state(false);
  let creating = $state(false);

  // Recovery codes for the just-created account, shown once for the admin to
  // hand to the user (an admin-created account otherwise gets none).

  // Per-row action state
  let pendingRoleChange = $state<string | null>(null);
  let pendingDisable = $state<string | null>(null);
  // Permanent deletion needs the username typed exactly (the backend
  // checks it too), so it opens its own panel instead of a two-click confirm.
  let purgeTarget = $state<string | null>(null);
  let purgeTyped = $state('');
  let purging = $state(false);

  let events = $state<AccountEvent[]>([]);
  let eventsError = $state('');

  // Recorded access to another account's data (ADR-004): the row whose
  // reason form is open, and the account being viewed.
  const maxReasonLength = 500;
  let accessTarget = $state<string | null>(null);
  let accessReason = $state('');
  let openingAccess = $state(false);
  let viewing = $state<string | null>(null);

  // The super administrator (ADR-005): the only administrator who changes
  // administrators and opens users' data; every other one is a subordinate
  // who manages standard accounts.
  let superAdmin = $state('');
  let rolesError = $state('');
  let pendingHandOver = $state<string | null>(null);
  let handingOver = $state(false);

  // Succession (ADR-005): the standby, who holds the administrator key and
  // can take over once the super administrator hasn't signed in for the
  // takeover period; with no standby, or once the standby is also away that
  // long, any administrator can, without the key. Whoever takes over picks a
  // reason, which protects the former super administrator for a while.
  const minTakeoverDays = 7;
  const maxTakeoverDays = 365;
  let standby = $state('');
  let standbyHoldsKey = $state(false);
  let takeoverDays = $state(30);
  let superInactiveDays = $state(0);
  let canTakeOver = $state(false);
  let standbyChoice = $state('');
  let daysChoice = $state(30);
  let savingStandby = $state(false);
  let pendingTakeOver = $state(false);
  let takingOver = $state(false);
  let standbyInactiveDays = $state(0);
  let takeoverReasons = $state<{ code: string; label: string; days: number }[]>([]);
  let protections = $state<{ username: string; reason: string; until: string }[]>([]);
  const maxTakeoverNote = 500;
  let takeoverReason = $state('');
  let takeoverNote = $state('');

  // Replacing the administrator key (ADR-005 part 3). The new key goes only
  // to the super administrator and a standby they choose to keep.
  let superHoldsKey = $state(false);
  let rotationPending = $state(false);
  let pendingReplace = $state(false);
  let keepStandby = $state(true);
  let replacing = $state(false);
  let passingKey = $state(false);

  // The administrator key's recovery code (ADR-005 part 3b): shown once,
  // printed or written down, and counted as made once typed back.
  let recoveryCodeExists = $state(false);
  let recoveryConfirmed = $state(false);
  let shownCode = $state('');
  let typedBack = $state('');
  let makingCode = $state(false);
  let confirmingCode = $state(false);
  let pendingNewCode = $state(false);
  let printerList = $state<{ name: string; connection: string; default: boolean }[]>([]);
  let chosenPrinter = $state('');
  let printingCode = $state(false);
  let restoreCode = $state('');
  let restoring = $state(false);

  // A new administrator key when nobody holds the old one (ADR-005 part 3c).
  // Each account moves to it at its next sign-in and is told why.
  const maxNewKeyReason = 500;
  let pendingNewKey = $state(false);
  let newKeyReason = $state('');
  let makingNewKey = $state(false);

  const usernameRule = /^[A-Za-z0-9_-]{3,32}$/;

  let left = false;
  onMount(load);
  onDestroy(() => { left = true; });

  async function load() {
    loading = true;
    error = '';
    try {
      allUsers = (await desktopApi.AdminListUsers() ?? []);
    } catch (err: any) {
      error = `Could not load users: ${err}`;
    } finally {
      loading = false;
    }
    // An unsaved choice outlives a reload for another change.
    const keptStandby = standbyChoice !== standby ? standbyChoice : null;
    const keptDays = daysChoice !== takeoverDays ? daysChoice : null;
    rolesError = '';
    try {
      const roles = await desktopApi.AdminRoles();
      superAdmin = roles.super;
      standby = roles.standby ?? '';
      standbyHoldsKey = roles.standby_holds_key ?? false;
      takeoverDays = roles.takeover_days || 30;
      superInactiveDays = roles.super_inactive_days ?? 0;
      canTakeOver = roles.can_take_over ?? false;
      standbyInactiveDays = roles.standby_inactive_days ?? 0;
      takeoverReasons = roles.takeover_reasons ?? [];
      protections = roles.protections ?? [];
      superHoldsKey = roles.super_holds_key ?? false;
      rotationPending = roles.rotation_pending ?? false;
      recoveryCodeExists = roles.recovery_code_exists ?? false;
      recoveryConfirmed = roles.recovery_code_confirmed ?? false;
    } catch (err: any) {
      rolesError = t('adminPanel.rolesFailed', { error: String(err?.message ?? err) });
      superAdmin = '';
      standby = '';
      canTakeOver = false;
      protections = [];
    }
    const canKeep = keptStandby === '' || standbyCandidates.some((u) => u.username === keptStandby);
    standbyChoice = keptStandby !== null && canKeep ? keptStandby : standby;
    daysChoice = keptDays ?? takeoverDays;
    await loadEvents();
  }

  function startAccess(username: string) {
    cancelPending(username);
    accessTarget = username;
    accessReason = '';
  }

  async function openAccess(username: string) {
    if (!accessReason.trim() || accessReason.length > maxReasonLength || openingAccess) return;
    openingAccess = true;
    try {
      await desktopApi.AdminOpenUserData(username, accessReason);
      if (left) {
        // No viewer will open, so none will stop the access when it closes.
        void desktopApi.AdminStopUserData().catch(() => {});
        return;
      }
      accessTarget = null;
      accessReason = '';
      viewing = username;
    } catch (err: any) {
      showToast(`Could not open ${username}'s data: ${err}`, 'error');
    } finally {
      openingAccess = false;
      if (!left) await loadEvents();
    }
  }

  async function stoppedViewing() {
    viewing = null;
    await loadEvents();
  }

  async function handOver(username: string) {
    if (pendingHandOver !== username) {
      cancelPending(username);
      pendingHandOver = username;
      return;
    }
    handingOver = true;
    try {
      const result = await desktopApi.AdminHandOverSuper(username);
      // Any data this administrator had open was closed with the role.
      viewing = null;
      showToast(
        result.key_passed
          ? `${username} is now the super administrator. You're a subordinate administrator.`
          : `${username} is now the super administrator, but the administrator key couldn't be passed, so no one can open users' data until it is replaced.`,
        result.key_passed ? 'success' : 'error'
      );
      pendingHandOver = null;
      await load();
    } catch (err: any) {
      showToast(`Could not hand over the role: ${err}`, 'error');
    } finally {
      handingOver = false;
    }
  }

  async function passKeyToStandby() {
    if (passingKey || !standby) return;
    passingKey = true;
    try {
      const result = await desktopApi.AdminSetStandby(standby, takeoverDays);
      showToast(
        result.key_passed
          ? `${standby} holds the administrator key again.`
          : `The administrator key couldn't be passed to ${standby}.`,
        result.key_passed ? 'success' : 'error'
      );
      await load();
    } catch (err: any) {
      showToast(`Could not pass the key: ${err}`, 'error');
    } finally {
      passingKey = false;
    }
  }

  async function makeRecoveryCode() {
    if (makingCode) return;
    makingCode = true;
    try {
      shownCode = await desktopApi.AdminCreateEscrowRecoveryCode();
      typedBack = '';
      pendingNewCode = false;
      try {
        printerList = (await desktopApi.AdminPrinters()) ?? [];
      } catch {
        printerList = [];
      }
      chosenPrinter = printerList[0]?.name ?? '';
      await load();
    } catch (err: any) {
      showToast(`Could not make a recovery code: ${err}`, 'error');
    } finally {
      makingCode = false;
    }
  }

  async function printRecoveryCode() {
    if (printingCode || !shownCode || !chosenPrinter) return;
    printingCode = true;
    try {
      await desktopApi.AdminPrintEscrowRecoveryCode(shownCode, chosenPrinter);
      showToast(`Sent to ${chosenPrinter}. Check that it printed, then type the code back below.`, 'success');
    } catch (err: any) {
      showToast(`Could not print: ${err}. Write the code down instead.`, 'error');
    } finally {
      printingCode = false;
    }
  }

  async function confirmRecoveryCode() {
    if (confirmingCode || !typedBack.trim()) return;
    confirmingCode = true;
    try {
      await desktopApi.AdminConfirmEscrowRecoveryCode(typedBack);
      shownCode = '';
      typedBack = '';
      showToast('Recovery code confirmed. Keep the paper somewhere safe.', 'success');
      await load();
    } catch (err: any) {
      showToast(`${err}`, 'error');
    } finally {
      confirmingCode = false;
    }
  }

  function closeRecoveryCode() {
    shownCode = '';
    typedBack = '';
  }

  async function restoreKey() {
    if (restoring || !restoreCode.trim()) return;
    restoring = true;
    const replaced = rotationPending;
    try {
      await desktopApi.AdminRecoverEscrowKey(restoreCode);
      restoreCode = '';
      showToast(
        replaced
          ? 'Administrator key restored and replaced, so the old recovery code no longer works. Make a new one.'
          : 'Administrator key restored.',
        'success'
      );
      await load();
    } catch (err: any) {
      showToast(`Could not restore the administrator key: ${err}`, 'error');
    } finally {
      restoring = false;
    }
  }

  async function makeNewKey() {
    if (makingNewKey || !newKeyValid) return;
    makingNewKey = true;
    try {
      const moved = await desktopApi.AdminCreateNewEscrowKey(newKeyReason.trim());
      pendingNewKey = false;
      newKeyReason = '';
      showToast(
        `New administrator key made. ${moved} ${moved === 1 ? 'account moves' : 'accounts move'} to it at their next sign-in.`,
        'success'
      );
      await load();
    } catch (err: any) {
      showToast(`Could not make a new administrator key: ${err}`, 'error');
    } finally {
      makingNewKey = false;
    }
  }

  async function replaceKey() {
    if (replacing) return;
    replacing = true;
    try {
      const result = await desktopApi.AdminReplaceEscrowKey(standby && keepStandby ? standby : '');
      const later = result.reenroll > 0 ? ` ${result.reenroll} will be moved when they next sign in.` : '';
      showToast(`Administrator key replaced. ${result.resealed} accounts moved to the new key.${later}`, 'success');
      pendingReplace = false;
      await load();
    } catch (err: any) {
      showToast(`Could not replace the administrator key: ${err}`, 'error');
    } finally {
      replacing = false;
    }
  }

  async function saveSuccession(e: Event) {
    e.preventDefault();
    if (savingStandby) return;
    const days = Number(daysChoice);
    if (!Number.isInteger(days) || days < minTakeoverDays || days > maxTakeoverDays) {
      showToast(`The takeover period must be ${minTakeoverDays} to ${maxTakeoverDays} days.`, 'error');
      return;
    }
    savingStandby = true;
    const chosen = standbyChoice;
    try {
      const result = await desktopApi.AdminSetStandby(chosen, days);
      if (!chosen) {
        showToast(`No standby. If you don't sign in for ${days} days, any administrator can become the super administrator.`, 'success');
      } else if (result.key_passed) {
        showToast(`${chosen} is your standby successor.`, 'success');
      } else {
        showToast(
          `${chosen} is your standby successor, but the administrator key couldn't be passed to them, so after a takeover no one could open users' data.`,
          'error'
        );
      }
      await load();
    } catch (err: any) {
      showToast(`Could not save the standby: ${err}`, 'error');
    } finally {
      savingStandby = false;
    }
  }

  function startTakeOver() {
    takeoverReason = '';
    takeoverNote = '';
    pendingTakeOver = true;
  }

  async function takeOver() {
    if (!takeoverValid || takingOver) return;
    takingOver = true;
    try {
      const result = await desktopApi.AdminTakeOverSuper(takeoverReason, takeoverNote.trim());
      showToast(
        result.key_held
          ? "You're now the super administrator."
          : "You're now the super administrator. You don't hold the administrator key, so no one can open users' data until it is replaced.",
        result.key_held ? 'success' : 'error'
      );
    } catch (err: any) {
      showToast(`Could not take over: ${err}`, 'error');
    } finally {
      pendingTakeOver = false;
      takingOver = false;
      await load();
    }
  }

  async function loadEvents() {
    eventsError = '';
    try {
      events = (await desktopApi.AdminListAccountEvents()) ?? [];
    } catch (err: any) {
      eventsError = `Could not load account history: ${err}`;
    }
  }

  async function createUser(e: Event) {
    e.preventDefault();
    if (!usernameRule.test(newUsername)) {
      showToast('Username must be 3–32 letters, digits, _ or -.', 'error');
      return;
    }
    if (newPassword.length < 8) {
      showToast('Password must be at least 8 characters.', 'error');
      return;
    }
    creating = true;
    const uname = newUsername;
    const pw = newPassword;
    try {
      await desktopApi.CreateAccount(uname, newDisplayName || uname, pw, newIsAdmin);
      // The user chooses their own password and makes their own recovery
      // codes at their first sign-in, which also replaces the account's
      // key, so nobody else ever holds either.
      showToast(`Account "${uname}" created. ${uname} chooses their own password when they first sign in.`, 'success');
      newUsername = '';
      newDisplayName = '';
      newPassword = '';
      newIsAdmin = false;
      showCreateForm = false;
      await load();
    } catch (err: any) {
      showToast(`Create failed: ${err}`, 'error');
    } finally {
      creating = false;
    }
  }

  async function toggleDisabled(user: Account) {
    if (pendingDisable !== user.username) {
      cancelPending(user.username);
      pendingDisable = user.username;
      return;
    }
    pendingDisable = null;
    const disable = !user.disabled;
    try {
      await desktopApi.AdminSetUserDisabled(user.username, disable);
      showToast(
        disable
          ? `${user.username} is disabled. Their projects are kept.`
          : `${user.username} can sign in again.`,
        'success'
      );
      await load();
    } catch (err: any) {
      showToast(`Could not ${disable ? 'disable' : 'enable'} ${user.username}: ${err}`, 'error');
    }
  }

  function startPurge(username: string) {
    cancelPending(username);
    purgeTarget = username;
    purgeTyped = '';
  }

  async function purge(username: string) {
    if (purgeTyped !== username || purging) return;
    purging = true;
    try {
      await desktopApi.AdminPurgeUser(username, purgeTyped);
      showToast(`${username} and their folder were permanently deleted.`, 'success');
      purgeTarget = null;
      purgeTyped = '';
    } catch (err: any) {
      const message = String(err?.message ?? err);
      // The account is gone but part of its folder is not: say so plainly
      // rather than calling it a failed delete.
      if (message.startsWith('the account was deleted')) {
        showToast(message.charAt(0).toUpperCase() + message.slice(1), 'error');
        purgeTarget = null;
        purgeTyped = '';
      } else {
        showToast(`Delete failed: ${message}`, 'error');
      }
    } finally {
      purging = false;
      await load();
    }
  }

  async function toggleRole(user: Account) {
    if (pendingRoleChange !== user.username) {
      pendingRoleChange = user.username;
      return;
    }
    pendingRoleChange = null;
    const newRole = !user.is_admin;
    try {
      await desktopApi.AdminSetUserRole(user.username, newRole);
      showToast(
        `${user.username} is now ${newRole ? 'an administrator' : 'a standard user'}.`,
        'success'
      );
      await load();
    } catch (err: any) {
      showToast(`Role change failed: ${err}`, 'error');
    }
  }

  function cancelPending(username: string) {
    if (pendingRoleChange === username) pendingRoleChange = null;
    if (pendingDisable === username) pendingDisable = null;
    if (pendingHandOver === username) pendingHandOver = null;
    if (accessTarget === username) {
      accessTarget = null;
      accessReason = '';
    }
    if (purgeTarget === username) {
      purgeTarget = null;
      purgeTyped = '';
    }
  }

  // One sentence per history entry. An action this version does not know
  // (written by a newer GoPMgr) falls back to its raw name.
  function describeEvent(e: AccountEvent): string {
    const self = e.actor === e.username;
    switch (e.action) {
      case 'created':
        return self
          ? `${e.username} created the first account (${e.detail})`
          : `${e.actor} created ${e.username} (${e.detail})`;
      case 'promoted':
        return self
          ? `${e.username} claimed the administrator role`
          : `${e.actor} made ${e.username} an administrator`;
      case 'demoted':
        return `${e.actor} removed ${e.username}'s administrator role`;
      case 'disabled':
        return `${e.actor} disabled ${e.username}`;
      case 'enabled':
        return `${e.actor} enabled ${e.username}`;
      case 'purged':
        return `${e.actor} permanently deleted ${e.username}`;
      case 'folder_not_removed':
        return `${e.actor} could not fully remove the folder of ${e.username}`;
      case 'admin_access':
        return `${e.actor} opened ${e.username}'s data as an administrator`;
      case 'escrow_key_mismatch':
        return `A key check failed for ${e.username}; GoPMgr's key records may have been changed outside GoPMgr`;
      case 'escrow_reenrolled':
        return `${e.username}'s key records were made again at sign-in, trusting the current administrator key`;
      case 'personal_key_repaired':
        return `${e.username}'s account key was changed outside GoPMgr and was repaired at sign-in`;
      case 'personal_key_trusted':
        return `${e.actor} accepted ${e.username}'s account key without an earlier check`;
      case 'escrow_rotated':
        return `${e.actor} replaced the administrator key (${e.detail})`;
      case 'escrow_recovery_code_created':
        return e.detail
          ? `${e.actor} made a new recovery code for the administrator key (${e.detail})`
          : `${e.actor} made a recovery code for the administrator key`;
      case 'escrow_key_recovered':
        return `${e.actor} restored the administrator key with its recovery code`;
      case 'escrow_key_new':
        return e.actor === e.username
          ? `${e.actor} made a new administrator key because nobody held the old one (${e.detail})`
          : `${e.actor} made a new administrator key; ${e.username}'s data moves to it at their next sign-in (${e.detail})`;
      case 'super_admin_assigned':
        return `${e.username} became the super administrator (${e.detail})`;
      case 'super_admin_handed_over':
        return `${e.actor} handed the super administrator role to ${e.username}`;
      case 'super_admin_taken_over':
        return `${e.actor} became the super administrator in place of ${e.username} (${e.detail})`;
      case 'super_standby_named':
        return `${e.actor} named ${e.username} standby successor (${e.detail})`;
      case 'super_standby_removed':
        return `${e.username} is no longer the standby successor (${e.detail})`;
      case 'super_takeover_period_changed':
        return `${e.actor} set the takeover period to ${e.detail}`;
      case 'first_password_set':
        return `${e.username} chose their own password at their first sign-in`;
      case 'admin_recovery_codes_notice':
        return `${e.username} was told to replace recovery codes from when ${e.actor} created the account`;
      case 'access_notice_read':
        return `${e.username} read their sign-in notice (${e.detail})`;
      default:
        return `${e.actor} ${e.action} ${e.username}`;
    }
  }

  function formatEventTime(value: string): string {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
  }

  function formatLastLogin(value: string): string {
    if (!value) return 'Never';
    const date = new Date(value);
    if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return 'Never';
    return date.toLocaleDateString();
  }

  const isSelf = (u: Account) => u.username === session.user?.username;
  // Your own row has no actions: the backend refuses changes to your own
  // account, which is also what keeps at least one administrator able to
  // sign in. Counted like the backend's guard: disabled admins don't count.
  const iAmSuper = $derived(superAdmin !== '' && session.user?.username === superAdmin);
  // Subordinates manage standard accounts; administrators are the super
  // administrator's to change.
  const canManage = (u: Account) => iAmSuper || !u.is_admin;
  const iAmStandby = $derived(standby !== '' && session.user?.username === standby);
  // Characters, not UTF-16 units, like the backend's limit.
  const takeoverNoteLength = $derived([...takeoverNote].length);
  const newKeyReasonLength = $derived([...newKeyReason].length);
  const newKeyValid = $derived(newKeyReason.trim() !== '' && newKeyReasonLength <= maxNewKeyReason);
  const chosenReason = $derived(takeoverReasons.find((r) => r.code === takeoverReason));
  const takeoverValid = $derived(
    chosenReason !== undefined &&
      (takeoverReason !== 'other' || takeoverNote.trim() !== '') &&
      takeoverNoteLength <= maxTakeoverNote
  );
  const protectionOf = (u: Account) => protections.find((p) => p.username === u.username);
  function formatDate(value: string): string {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString();
  }
  // The backend also refuses anyone who hasn't signed in since enrollment.
  const standbyCandidates = $derived(
    allUsers.filter((u) => u.is_admin && !u.disabled && u.username !== superAdmin)
  );
</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <AppHeader active="admin" />

  <main class="max-w-3xl mx-auto p-8 space-y-6">
    <div class="flex items-center justify-between gap-4">
      <div>
        <h1 class="text-xl font-bold">User management</h1>
        <p class="text-xs text-slate-500 mt-0.5">
          Administrators create, disable, and delete accounts on this machine.
          {#if superAdmin && !iAmSuper}
            Only the super administrator, {superAdmin}, changes administrators and can open users' data.
          {/if}
        </p>
      </div>
      <button
        onclick={() => { showCreateForm = !showCreateForm; pendingRoleChange = null; pendingDisable = null; purgeTarget = null; }}
        class="bg-cyan-700 hover:bg-cyan-800 text-white text-xs font-bold uppercase tracking-wider px-4 py-2 rounded shrink-0"
      >
        {showCreateForm ? 'Cancel' : 'Create user'}
      </button>
    </div>

    {#if error}
      <p class="text-sm text-red-400" role="alert">{error}</p>
    {/if}
    {#if rolesError}
      <div class="flex flex-wrap items-center gap-3">
        <p class="text-sm text-red-400" role="alert">{rolesError}</p>
        <Button variant="secondary" size="compact" onclick={load}>{t('common.tryAgain')}</Button>
      </div>
    {/if}

    {#if iAmSuper && standby && !standbyHoldsKey}
      <div class="p-3 bg-amber-950/30 border border-amber-700/60 rounded-lg flex flex-wrap items-center gap-3" role="alert">
        <p class="text-xs text-amber-200 flex-1 min-w-60">
          {standby}, your standby successor, doesn't hold the administrator key, so after a takeover no one could open
          users' data.
        </p>
        <button
          onclick={passKeyToStandby}
          disabled={passingKey}
          class="text-[11px] bg-amber-700 hover:bg-amber-600 disabled:opacity-50 text-white px-2 py-1 rounded"
        >{passingKey ? 'Passing…' : `Pass the key to ${standby}`}</button>
      </div>
    {/if}

    {#if iAmSuper && superHoldsKey && !recoveryConfirmed && !shownCode}
      <div class="p-3 bg-amber-950/30 border border-amber-700/60 rounded-lg flex flex-wrap items-center gap-3" role="alert">
        <p class="text-xs text-amber-200 flex-1 min-w-60">
          {#if recoveryCodeExists}
            The administrator key's recovery code wasn't confirmed, so there's no sign it was kept. Make a new one
            and type it back.
          {:else}
            There's no recovery code for the administrator key. If nobody can open the key, its recovery code is the
            only way to restore it.
          {/if}
        </p>
        <button
          onclick={makeRecoveryCode}
          disabled={makingCode}
          class="text-[11px] bg-amber-700 hover:bg-amber-600 disabled:opacity-50 text-white px-2 py-1 rounded"
        >{makingCode ? 'Making…' : recoveryCodeExists ? 'Make a new recovery code' : 'Make a recovery code'}</button>
      </div>
    {/if}

    {#if shownCode}
      <section
        class="p-4 bg-slate-900 border border-amber-700/60 rounded-lg space-y-3"
        aria-labelledby="recovery-code-heading"
      >
        <h2 id="recovery-code-heading" class="text-xs font-bold uppercase tracking-widest text-amber-300">
          Administrator key recovery code
        </h2>
        <p class="text-xs text-slate-300">
          Print this code or write it down, and keep it somewhere safe away from this computer. It's shown only now.
          Anyone with this code and a copy of GoPMgr's account file can open every user's data.
        </p>
        <p class="font-mono text-lg tracking-wider text-slate-100 select-all">{shownCode}</p>
        {#if printerList.length > 0}
          <div class="flex flex-wrap items-end gap-2">
            <label class="block">
              <span class="text-[11px] text-slate-400">Printer</span>
              <select
                bind:value={chosenPrinter}
                class="block mt-1 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-amber-500 outline-none"
              >
                {#each printerList as printer (printer.name)}
                  <option value={printer.name}>
                    {printer.name} ({printer.connection === 'local' ? 'connected to this computer' : 'on the network'})
                  </option>
                {/each}
              </select>
            </label>
            <button
              onclick={printRecoveryCode}
              disabled={printingCode || !chosenPrinter}
              class="text-[11px] bg-slate-700 hover:bg-slate-600 disabled:opacity-50 text-slate-100 px-2 py-1.5 rounded"
            >{printingCode ? 'Printing…' : 'Print'}</button>
          </div>
          <p class="text-[11px] text-slate-500">
            The code is sent to this printer and kept by the print system until it prints; choose one connected to this
            computer.
          </p>
        {:else}
          <p class="text-[11px] text-slate-400">No printer that prints on paper was found, so write the code down.</p>
        {/if}
        <label for="recovery-type-back" class="block text-[11px] text-slate-400">Type the code to confirm you kept it</label>
        <div class="flex flex-wrap items-center gap-2">
          <input
            id="recovery-type-back"
            type="text"
            autocomplete="off"
            autocapitalize="none"
            autocorrect="off"
            spellcheck="false"
            bind:value={typedBack}
            class="w-96 max-w-full bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-amber-500 outline-none"
          />
          <button
            onclick={confirmRecoveryCode}
            disabled={confirmingCode || !typedBack.trim()}
            class="text-[11px] bg-amber-700 hover:bg-amber-600 disabled:opacity-50 disabled:cursor-not-allowed text-white px-2 py-1 rounded"
          >{confirmingCode ? 'Checking…' : 'Confirm'}</button>
          <button onclick={closeRecoveryCode} class="text-[11px] text-slate-400 hover:text-slate-200 underline">
            Close without confirming
          </button>
        </div>
      </section>
    {/if}

    {#if canTakeOver}
      <section
        class="p-4 bg-amber-950/30 border border-amber-700/60 rounded-lg space-y-2"
        aria-labelledby="takeover-heading"
      >
        <h2 id="takeover-heading" class="text-xs font-bold uppercase tracking-widest text-amber-300">
          The super administrator hasn't signed in
        </h2>
        <p class="text-xs text-slate-300">
          {superAdmin} hasn't signed in for at least {superInactiveDays} days; the takeover period is {takeoverDays} days.
          {#if standby && !iAmStandby}
            {standby}, the standby successor, hasn't signed in for at least {standbyInactiveDays} days either.
          {/if}
          You can become the super administrator. {superAdmin} will become a subordinate administrator, and the
          change is recorded in the account history.
        </p>
        {#if !iAmStandby}
          <p class="text-xs text-amber-300">
            You won't hold the administrator key, so no one can open users' data until it is replaced.
          </p>
        {/if}
        {#if pendingTakeOver}
          <div class="space-y-2" role="group" aria-label="Take over the super administrator role">
            <label for="takeover-reason" class="block text-[11px] text-slate-400">Reason (required)</label>
            <select
              id="takeover-reason"
              bind:value={takeoverReason}
              class="block bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-amber-500 outline-none"
            >
              <option value="" disabled>Choose a reason</option>
              {#each takeoverReasons as reason (reason.code)}
                <option value={reason.code}>{reason.label} (protected {reason.days} days)</option>
              {/each}
            </select>
            {#if chosenReason}
              <p class="text-[11px] text-slate-300">
                For {chosenReason.days} days, {superAdmin} can't be disabled, deleted, or removed as an administrator.
                You can still make them super administrator again.
              </p>
            {/if}
            <label for="takeover-note" class="block text-[11px] text-slate-400">
              Note {takeoverReason === 'other' ? '(required)' : '(optional)'}
            </label>
            <textarea
              id="takeover-note"
              bind:value={takeoverNote}
              rows="2"
              class="w-full bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-amber-500 outline-none"
            ></textarea>
            <div class="flex items-center gap-2">
              <p class="text-[10px] text-slate-500">
                Every administrator can see the reason and note in the account history. Don't include medical or
                personal details.
              </p>
              <span class="ml-auto text-[10px] {takeoverNoteLength > maxTakeoverNote ? 'text-red-400' : 'text-slate-500'}">
                {takeoverNoteLength}/{maxTakeoverNote}
              </span>
            </div>
            <div class="flex items-center gap-2">
              <button
                onclick={takeOver}
                disabled={!takeoverValid || takingOver}
                class="text-[11px] bg-amber-800 hover:bg-amber-700 disabled:opacity-50 disabled:cursor-not-allowed text-white px-2 py-1 rounded"
              >{takingOver ? 'Taking over…' : 'Become super administrator'}</button>
              <button
                onclick={() => (pendingTakeOver = false)}
                class="text-[11px] text-slate-400 hover:text-slate-200 underline"
              >Cancel</button>
            </div>
          </div>
        {:else}
          <button
            onclick={startTakeOver}
            class="text-xs font-bold uppercase tracking-wider bg-amber-700 hover:bg-amber-600 text-white px-3 py-1.5 rounded"
          >Become super administrator</button>
        {/if}
      </section>
    {/if}

    {#if showCreateForm}
      <form
        onsubmit={createUser}
        class="p-4 bg-slate-900 border border-slate-800 rounded-lg space-y-4"
      >
        <h2 class="text-xs font-bold uppercase tracking-widest text-cyan-400">New account</h2>
        <div class="grid grid-cols-2 gap-4">
          <label class="block">
            <span class="text-xs font-semibold text-slate-500 uppercase">Username</span>
            <input
              type="text"
              autocomplete="off"
              autocapitalize="none"
              autocorrect="off"
              spellcheck="false"
              bind:value={newUsername}
              placeholder="username"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded text-sm focus:border-cyan-500 outline-none"
            />
          </label>
          <label class="block">
            <span class="text-xs font-semibold text-slate-500 uppercase">Display name</span>
            <input
              type="text"
              autocomplete="off"
              bind:value={newDisplayName}
              placeholder="Full Name"
              class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded text-sm focus:border-cyan-500 outline-none"
            />
          </label>
        </div>
        <label class="block">
          <span class="text-xs font-semibold text-slate-500 uppercase">Initial password</span>
          <input
            type="password"
            autocomplete="new-password"
            bind:value={newPassword}
            class="w-full mt-1 bg-slate-950 border border-slate-800 p-2 rounded text-sm focus:border-cyan-500 outline-none"
          />
          <span class="mt-1 block text-[10px] leading-snug text-slate-500">8 characters minimum. Share it securely. The user replaces it with their own at their first sign-in; if they lose it before then, delete the account and create it again.</span>
        </label>
        {#if iAmSuper}
          <label class="flex items-center gap-2">
            <input type="checkbox" bind:checked={newIsAdmin} class="accent-cyan-500" />
            <span class="text-xs text-slate-300">Administrator account</span>
          </label>
        {/if}
        <div class="flex gap-2 pt-1">
          <button
            type="submit"
            disabled={creating}
            class="bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white text-xs font-bold uppercase tracking-wider px-4 py-2 rounded"
          >
            {creating ? 'Creating…' : 'Create account'}
          </button>
        </div>
      </form>
    {/if}

    {#if viewing}
      <AdminUserDataViewer username={viewing} onstop={stoppedViewing} />
    {/if}

    {#if loading}
      <Spinner label="Loading users…" class="py-8" />
    {:else}
      <div class="bg-slate-900 border border-slate-800 rounded-lg overflow-hidden">
        <table class="w-full text-sm">
          <thead>
            <tr class="border-b border-slate-800 text-xs text-slate-500 uppercase tracking-wider">
              <th class="text-left px-4 py-3">Username</th>
              <th class="text-left px-4 py-3">Display name</th>
              <th class="text-left px-4 py-3">Role</th>
              <th class="text-left px-4 py-3">Last login</th>
              <th class="px-4 py-3"></th>
            </tr>
          </thead>
          <tbody>
            {#each allUsers as user (user.username)}
              <tr class="border-b border-slate-800/60 last:border-0 hover:bg-slate-800/30">
                <td class="px-4 py-3 font-mono text-xs">
                  {user.username}
                  {#if isSelf(user)}
                    <span class="ml-1 text-[10px] text-cyan-400 font-sans">(you)</span>
                  {/if}
                </td>
                <td class="px-4 py-3 min-w-32 text-slate-300">{user.display_name}</td>
                <td class="px-4 py-3">
                  {#if user.username === superAdmin}
                    <span class="inline-flex whitespace-nowrap items-center gap-1 text-[11px] font-semibold text-amber-300 bg-amber-900/50 border border-amber-500/60 rounded px-2 py-0.5">
                      Super administrator
                    </span>
                  {:else if user.is_admin}
                    <span class="inline-flex whitespace-nowrap items-center gap-1 text-[11px] font-semibold text-amber-400 bg-amber-900/30 border border-amber-700/40 rounded px-2 py-0.5">
                      Admin
                    </span>
                  {:else}
                    <span class="text-[11px] text-slate-500">Standard</span>
                  {/if}
                  {#if user.username === standby}
                    <span class="ml-1 inline-flex whitespace-nowrap items-center text-[11px] font-semibold text-cyan-300 bg-cyan-950/40 border border-cyan-800/60 rounded px-2 py-0.5">
                      Standby
                    </span>
                  {/if}
                  {#if user.disabled}
                    <span class="ml-1 inline-flex whitespace-nowrap items-center text-[11px] font-semibold text-slate-300 bg-slate-800 border border-slate-700 rounded px-2 py-0.5">
                      Disabled
                    </span>
                  {/if}
                  {#if protectionOf(user)}
                    <span class="ml-1 inline-flex whitespace-nowrap items-center text-[11px] font-semibold text-emerald-300 bg-emerald-950/40 border border-emerald-800/60 rounded px-2 py-0.5">
                      Protected
                    </span>
                  {/if}
                </td>
                <td class="px-4 py-3 text-[11px] text-slate-500 font-mono">
                  {formatLastLogin(user.last_login)}
                </td>
                <td class="px-4 py-3">
                  {#if !isSelf(user) && !canManage(user)}
                    <p class="text-[11px] text-slate-500 text-right">Only the super administrator can change administrators.</p>
                  {:else if !isSelf(user)}
                    <div class="flex flex-wrap items-center justify-end gap-x-2 gap-y-1">
                      {#if pendingHandOver === user.username}
                        <span class="text-[11px] text-amber-400">
                          Make {user.username} super administrator? You'll become a subordinate administrator.
                        </span>
                        <button
                          onclick={() => handOver(user.username)}
                          disabled={handingOver}
                          class="text-[11px] bg-amber-800 hover:bg-amber-700 disabled:opacity-50 text-white px-2 py-0.5 rounded"
                        >Confirm</button>
                        <button
                          onclick={() => cancelPending(user.username)}
                          class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                        >Cancel</button>
                      {:else if pendingRoleChange === user.username}
                        <span class="text-[11px] text-amber-400">
                          {user.is_admin ? 'Remove admin?' : 'Grant admin?'}
                        </span>
                        <button
                          onclick={() => toggleRole(user)}
                          class="text-[11px] bg-amber-800 hover:bg-amber-700 text-white px-2 py-0.5 rounded"
                        >Confirm</button>
                        <button
                          onclick={() => cancelPending(user.username)}
                          class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                        >Cancel</button>
                      {:else if pendingDisable === user.username}
                        <span class="text-[11px] text-amber-400">
                          {user.disabled ? 'Let them sign in again?' : 'Disable? Projects are kept.'}
                        </span>
                        <button
                          onclick={() => toggleDisabled(user)}
                          class="text-[11px] bg-amber-800 hover:bg-amber-700 text-white px-2 py-0.5 rounded"
                        >Confirm</button>
                        <button
                          onclick={() => cancelPending(user.username)}
                          class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                        >Cancel</button>
                      {:else if purgeTarget !== user.username && accessTarget !== user.username}
                        {#if iAmSuper && user.is_admin && !user.disabled}
                          <button
                            onclick={() => handOver(user.username)}
                            class="text-[11px] text-slate-400 hover:text-amber-400 underline"
                            aria-label={`Make ${user.username} super administrator`}
                          >Make super administrator</button>
                        {/if}
                        {#if iAmSuper && !viewing}
                          <!-- One account at a time: stop viewing before opening another. -->
                          <button
                            onclick={() => startAccess(user.username)}
                            class="text-[11px] text-slate-400 hover:text-amber-400 underline"
                            aria-label={`Open ${user.username}'s data`}
                          >Open data</button>
                        {/if}
                        {#if protectionOf(user)}
                          {@const protection = protectionOf(user)!}
                          <p class="basis-full text-[11px] text-emerald-300 text-right">
                            Protected until {formatDate(protection.until)} after the takeover ({protection.reason}): they
                            can't be disabled, deleted, or removed as an administrator until then.
                          </p>
                        {:else}
                        {#if iAmSuper}
                          <button
                            onclick={() => toggleRole(user)}
                            class="text-[11px] text-slate-400 hover:text-amber-400 underline"
                            title={user.is_admin ? 'Remove administrator' : 'Grant administrator'}
                          >
                            {user.is_admin ? 'Remove admin' : 'Grant admin'}
                          </button>
                        {/if}
                        <button
                          onclick={() => toggleDisabled(user)}
                          class="text-[11px] text-slate-400 hover:text-amber-400 underline"
                          aria-label={`${user.disabled ? 'Enable' : 'Disable'} account ${user.username}`}
                        >{user.disabled ? 'Enable' : 'Disable'}</button>
                        <button
                          onclick={() => startPurge(user.username)}
                          class="text-[11px] text-slate-400 hover:text-red-400 underline"
                          aria-label={`Delete account ${user.username} permanently`}
                        >Delete permanently</button>
                        {/if}
                      {/if}
                    </div>
                  {:else}
                    <p class="text-[11px] text-slate-500 text-right">
                      {iAmSuper
                        ? "You're the super administrator, so no one can change your account. To step down, make another administrator who has signed in the super administrator."
                        : 'Only the super administrator can change your account.'}
                    </p>
                  {/if}
                </td>
              </tr>
              {#if accessTarget === user.username}
                <tr class="border-b border-slate-800/60 bg-amber-950/10">
                  <td colspan="5" class="px-4 py-3">
                    <div class="space-y-2" role="group" aria-label={`Open ${user.username}'s data`}>
                      <p class="text-xs font-semibold text-amber-300">Open {user.username}'s data?</p>
                      <p class="text-xs text-slate-300">
                        You'll see {user.username}'s projects read only: you can't change, export, or print
                        anything. Opening is recorded in the account history with your reason.
                      </p>
                      <label for={`access-reason-${user.username}`} class="block text-[11px] text-slate-400">
                        Reason (required)
                      </label>
                      <textarea
                        id={`access-reason-${user.username}`}
                        bind:value={accessReason}
                        maxlength={maxReasonLength}
                        rows="2"
                        class="w-full bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-amber-500 outline-none"
                      ></textarea>
                      <div class="flex items-center gap-2">
                        <button
                          onclick={() => openAccess(user.username)}
                          disabled={!accessReason.trim() || openingAccess}
                          class="text-[11px] bg-amber-700 hover:bg-amber-600 disabled:opacity-50 disabled:cursor-not-allowed text-white px-2 py-1 rounded"
                        >{openingAccess ? 'Opening…' : 'Open data'}</button>
                        <button
                          onclick={() => cancelPending(user.username)}
                          class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                        >Cancel</button>
                        <span class="ml-auto text-[10px] text-slate-500">{accessReason.length}/{maxReasonLength}</span>
                      </div>
                    </div>
                  </td>
                </tr>
              {/if}
              {#if purgeTarget === user.username}
                <tr class="border-b border-slate-800/60 bg-red-950/20">
                  <td colspan="5" class="px-4 py-3">
                    <div class="space-y-2" role="group" aria-label={`Permanently delete ${user.username}`}>
                      <p class="text-xs font-semibold text-red-300">Permanently delete {user.username}?</p>
                      <p class="text-xs text-slate-300">
                        This deletes the account and its folder: all of {user.username}'s projects
                        (including encrypted ones), certificates, exports, and recovery codes. It can't be
                        undone. To keep the data, disable the account instead.
                      </p>
                      <label for={`purge-confirm-${user.username}`} class="block text-[11px] text-slate-400">
                        Type <span class="font-mono text-slate-200">{user.username}</span> to confirm
                      </label>
                      <div class="flex items-center gap-2">
                        <input
                          id={`purge-confirm-${user.username}`}
                          type="text"
                          autocomplete="off"
                          autocapitalize="none"
                          autocorrect="off"
                          spellcheck="false"
                          bind:value={purgeTyped}
                          class="w-48 bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-red-500 outline-none"
                        />
                        <button
                          onclick={() => purge(user.username)}
                          disabled={purgeTyped !== user.username || purging}
                          class="text-[11px] bg-red-700 hover:bg-red-600 disabled:opacity-50 disabled:cursor-not-allowed text-white px-2 py-1 rounded"
                        >{purging ? 'Deleting…' : 'Delete permanently'}</button>
                        <button
                          onclick={() => cancelPending(user.username)}
                          class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                        >Cancel</button>
                      </div>
                    </div>
                  </td>
                </tr>
              {/if}
            {/each}
          </tbody>
        </table>
        {#if allUsers.length === 0}
          <p class="text-center text-slate-500 text-xs py-6">No accounts found.</p>
        {/if}
      </div>

      {#if superAdmin}
        <section class="space-y-2" aria-labelledby="succession-heading">
          <h2 id="succession-heading" class="text-xs font-bold uppercase tracking-widest text-slate-400">Succession</h2>
          {#if iAmSuper}
            <p class="text-xs text-slate-300">
              {#if standby}
                If you don't sign in for {takeoverDays} days, {standby}, your standby successor, can become the super
                administrator. They hold the administrator key but act as a subordinate administrator until then. If
                {standby} doesn't sign in for {takeoverDays} days either, any administrator can, without the key.
              {:else}
                If you don't sign in for {takeoverDays} days, any administrator can become the super administrator,
                but they won't hold the administrator key. Name a standby to pass it on.
              {/if}
            </p>
            <form onsubmit={saveSuccession} class="flex flex-wrap items-end gap-4">
              <label class="block">
                <span class="text-xs font-semibold text-slate-500 uppercase">Standby successor</span>
                <select
                  bind:value={standbyChoice}
                  class="block mt-1 bg-slate-950 border border-slate-800 p-2 rounded text-sm focus:border-cyan-500 outline-none"
                >
                  <option value="">None (any administrator)</option>
                  {#each standbyCandidates as candidate (candidate.username)}
                    <option value={candidate.username}>{candidate.username}</option>
                  {/each}
                </select>
              </label>
              <label class="block">
                <span class="text-xs font-semibold text-slate-500 uppercase">Days without signing in</span>
                <input
                  type="number"
                  min={minTakeoverDays}
                  max={maxTakeoverDays}
                  step="1"
                  bind:value={daysChoice}
                  class="block w-24 mt-1 bg-slate-950 border border-slate-800 p-2 rounded text-sm focus:border-cyan-500 outline-none"
                />
              </label>
              <button
                type="submit"
                disabled={savingStandby}
                class="bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white text-xs font-bold uppercase tracking-wider px-4 py-2 rounded"
              >{savingStandby ? 'Saving…' : 'Save'}</button>
            </form>
            {#if standbyCandidates.length === 0}
              <p class="text-[11px] text-slate-500">
                To name a standby, first make another account an administrator; they must have signed in once.
              </p>
            {/if}
            <div class="pt-2 space-y-2" role="group" aria-label="Administrator key">
              {#if rotationPending}
                <p class="text-xs text-amber-300">
                  {#if superHoldsKey}
                    The administrator key is waiting to be replaced because someone who held it no longer does. It's
                    replaced the next time you sign in, or now.
                  {:else if standby && standbyHoldsKey}
                    The administrator key is waiting to be replaced. You don't hold it, so {standby} replaces it at
                    their next sign-in.
                  {:else if recoveryCodeExists}
                    The administrator key is waiting to be replaced, but nobody holds it. Restore it with its recovery
                    code below.
                  {:else}
                    The administrator key is waiting to be replaced, but nobody holds it. Make a new key below.
                  {/if}
                </p>
              {/if}
              {#if superHoldsKey && recoveryConfirmed && !shownCode}
                {#if pendingNewCode}
                  <p class="text-xs text-slate-300">
                    Make a new recovery code? The old one stops working, so destroy the old paper.
                  </p>
                  <div class="flex items-center gap-2">
                    <button
                      onclick={makeRecoveryCode}
                      disabled={makingCode}
                      class="text-[11px] bg-amber-800 hover:bg-amber-700 disabled:opacity-50 text-white px-2 py-1 rounded"
                    >{makingCode ? 'Making…' : 'Make new code'}</button>
                    <button
                      onclick={() => (pendingNewCode = false)}
                      class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                    >Cancel</button>
                  </div>
                {:else}
                  <p class="text-xs text-slate-400">
                    This key has a recovery code.
                    <button
                      onclick={() => (pendingNewCode = true)}
                      class="text-[11px] text-slate-400 hover:text-amber-400 underline"
                    >Replace recovery code</button>
                  </p>
                {/if}
              {/if}
              {#if !superHoldsKey && recoveryCodeExists}
                <div class="space-y-2" role="group" aria-label="Restore the administrator key">
                  <label for="restore-code" class="block text-xs text-slate-300">
                    You don't hold the administrator key. Enter its recovery code to restore it.
                  </label>
                  <div class="flex flex-wrap items-center gap-2">
                    <input
                      id="restore-code"
                      type="text"
                      autocomplete="off"
                      autocapitalize="none"
                      autocorrect="off"
                      spellcheck="false"
                      bind:value={restoreCode}
                      class="w-96 max-w-full bg-slate-950 border border-slate-800 p-1.5 rounded text-xs font-mono focus:border-amber-500 outline-none"
                    />
                    <button
                      onclick={restoreKey}
                      disabled={restoring || !restoreCode.trim()}
                      class="text-[11px] bg-amber-700 hover:bg-amber-600 disabled:opacity-50 disabled:cursor-not-allowed text-white px-2 py-1 rounded"
                    >{restoring ? 'Restoring…' : 'Restore key'}</button>
                  </div>
                </div>
              {/if}
              {#if !superHoldsKey}
                {#if standby && standbyHoldsKey}
                  <p class="text-xs text-slate-300">
                    You don't hold the administrator key, but {standby}, your standby successor, does, and can't pass
                    it to you. To make a new key, first remove {standby} as standby, which removes their key.
                  </p>
                {:else if pendingNewKey}
                  <div class="space-y-2" role="group" aria-label="Make a new administrator key">
                    <p class="text-xs text-slate-300">
                      Make a new administrator key? Nobody can open a user's data until they next sign in, which
                      moves it to the new key; a disabled account moves only once it's enabled and signs in. Each
                      user is told at sign-in that you made a new key, when, and why.
                    </p>
                    <label for="new-key-reason" class="block text-[11px] text-slate-400">Why is a new key needed?</label>
                    <textarea
                      id="new-key-reason"
                      bind:value={newKeyReason}
                      rows="2"
                      class="w-full bg-slate-950 border border-slate-800 p-1.5 rounded text-xs focus:border-amber-500 outline-none"
                    ></textarea>
                    <div class="flex items-center gap-2">
                      <p class="text-[10px] text-slate-500">
                        Every user is shown the reason, and every administrator can see it in the account history.
                        Don't include medical or personal details.
                      </p>
                      <span class="ml-auto text-[10px] {newKeyReasonLength > maxNewKeyReason ? 'text-red-400' : 'text-slate-500'}">
                        {newKeyReasonLength}/{maxNewKeyReason}
                      </span>
                    </div>
                    <div class="flex items-center gap-2">
                      <button
                        onclick={makeNewKey}
                        disabled={!newKeyValid || makingNewKey}
                        class="text-[11px] bg-amber-800 hover:bg-amber-700 disabled:opacity-50 disabled:cursor-not-allowed text-white px-2 py-1 rounded"
                      >{makingNewKey ? 'Making…' : 'Make new key'}</button>
                      <button
                        onclick={() => {
                          pendingNewKey = false;
                          newKeyReason = '';
                        }}
                        class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                      >Cancel</button>
                    </div>
                  </div>
                {:else if recoveryCodeExists}
                  <button
                    onclick={() => (pendingNewKey = true)}
                    class="text-[11px] text-slate-400 hover:text-amber-400 underline"
                  >Lost the recovery code? Make a new key</button>
                {:else}
                  <p class="text-xs text-slate-300">
                    You don't hold the administrator key and it has no recovery code, so nobody can open users' data.
                  </p>
                  <button
                    onclick={() => (pendingNewKey = true)}
                    class="text-[11px] bg-amber-800 hover:bg-amber-700 text-white px-2 py-1 rounded"
                  >Make a new administrator key</button>
                {/if}
              {/if}
              {#if superHoldsKey}
                {#if pendingReplace}
                  <p class="text-xs text-slate-300">
                    Replace the administrator key? Every account is moved to a new key and nobody has to do anything.
                    Copies of GoPMgr's account file made before now still open the data sealed in them.
                  </p>
                  {#if standby}
                    <label class="flex items-center gap-2">
                      <input type="checkbox" bind:checked={keepStandby} class="accent-cyan-500" />
                      <span class="text-xs text-slate-300">{standby}, your standby successor, keeps the new key</span>
                    </label>
                  {/if}
                  <div class="flex items-center gap-2">
                    <button
                      onclick={replaceKey}
                      disabled={replacing}
                      class="text-[11px] bg-amber-800 hover:bg-amber-700 disabled:opacity-50 text-white px-2 py-1 rounded"
                    >{replacing ? 'Replacing…' : 'Replace key'}</button>
                    <button
                      onclick={() => (pendingReplace = false)}
                      class="text-[11px] text-slate-400 hover:text-slate-200 underline"
                    >Cancel</button>
                  </div>
                {:else}
                  <button
                    onclick={() => {
                      keepStandby = true;
                      pendingReplace = true;
                    }}
                    class="text-[11px] text-slate-400 hover:text-amber-400 underline"
                  >Replace administrator key</button>
                {/if}
              {/if}
            </div>
          {:else}
            <p class="text-xs text-slate-300">
              {#if iAmStandby}
                You're the standby successor. If {superAdmin} doesn't sign in for {takeoverDays} days, you can become
                the super administrator.
              {:else if standby}
                If {superAdmin} doesn't sign in for {takeoverDays} days, {standby}, the standby successor, can become
                the super administrator. If {standby} doesn't sign in for {takeoverDays} days either, any administrator
                can.
              {:else}
                If {superAdmin} doesn't sign in for {takeoverDays} days, any administrator can become the super
                administrator.
              {/if}
            </p>
          {/if}
        </section>
      {/if}

      <section class="space-y-2" aria-labelledby="account-history-heading">
        <h2 id="account-history-heading" class="text-xs font-bold uppercase tracking-widest text-slate-400">Account history</h2>
        {#if eventsError}
          <p class="text-xs text-red-400" role="alert">{eventsError}</p>
        {:else if events.length === 0}
          <p class="text-xs text-slate-500">No account changes yet.</p>
        {:else}
          <ul class="text-xs text-slate-300 space-y-1">
            {#each events as event (event.id)}
              <li>
                <span class="text-slate-500 font-mono">{formatEventTime(event.occurred_at)}</span>
                — {describeEvent(event)}
                {#if event.action === 'admin_access' && event.detail}
                  <span class="block text-[11px] text-slate-400 break-words">Reason: {event.detail}</span>
                {:else if (event.action === 'folder_not_removed' || event.action === 'escrow_key_mismatch' || event.action === 'personal_key_repaired') && event.detail}
                  <span class="block text-[11px] text-slate-500 font-mono break-all">{event.detail}</span>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </section>
    {/if}
  </main>
</div>
