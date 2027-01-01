<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  import { onDestroy, onMount } from 'svelte';
  import { session, goto, holdPage } from '../../session.svelte';
  import { opening, openProject } from '../../open-project.svelte';
  import { showToast } from '../../toast.svelte';
  import AppHeader from '../AppHeader.svelte';
  import EncryptProjectOffer from './EncryptProjectOffer.svelte';
  import { t } from '../../i18n/i18n.svelte';

  let projects = $state<ProjectFile[]>([]);
  // False until the list was read, so that the page does not say there are no
  // projects before that, or when reading it failed.
  let listed = $state(false);
  let error = $state('');
  let notice = $state('');
  let query = $state('');
  let restoring = $state(false);
  let filteredProjects = $derived(
    projects.filter((p) => `${p.name} ${p.path}`.toLowerCase().includes(query.trim().toLowerCase())),
  );
  // Path of the project whose Delete button is awaiting a confirming second
  // click (two-step delete so a destructive action can't fire by accident).
  let confirmingDelete = $state<string | null>(null);
  // The project that was not opened because it is not encrypted.
  let unencrypted = $state<ProjectFile | null>(null);
  // Path of a project with a clone/delete request in flight. Only one runs at a
  // time.
  let busyPath = $state<string | null>(null);
  // The signed-in user's deletion log, newest first. Loaded separately so a
  // failure here never hides the project list.
  let deletions = $state<ProjectDeletion[]>([]);
  let deletionsError = $state('');

  onMount(refresh);
  let left = false;
  onDestroy(() => { left = true; });

  async function refresh() {
    try {
      projects = (await desktopApi.ListProjects()) ?? [];
      listed = true;
    } catch (err: any) {
      error = `Could not list projects: ${err}`;
    }
    try {
      deletions = (await desktopApi.ListProjectDeletions()) ?? [];
      deletionsError = '';
    } catch (err: any) {
      deletionsError = `Could not load deleted projects: ${err}`;
    }
  }

  function formatWhen(iso: string): string {
    const when = new Date(iso);
    return Number.isNaN(when.getTime()) ? iso : when.toLocaleString();
  }

  function open(p: ProjectFile) {
    error = '';
    unencrypted = null;
    openProject(p.path, (reason, needsEncryption) => {
      if (needsEncryption) unencrypted = p;
      else error = reason;
    });
  }

  async function clone(p: ProjectFile) {
    if (busyPath) return;
    error = '';
    busyPath = p.path;
    try {
      await desktopApi.CloneProject(p.path);
      await refresh();
    } catch (err: any) {
      error = `Clone failed: ${err}`;
    } finally {
      busyPath = null;
    }
  }

  async function confirmDelete(p: ProjectFile) {
    if (busyPath) return;
    error = '';
    busyPath = p.path;
    await holdPage(() => deleteProject(p));
  }

  async function deleteProject(p: ProjectFile) {
    try {
      await desktopApi.DeleteProject(p.path);
      confirmingDelete = null;
      if (unencrypted?.path === p.path) unencrypted = null;
      await forgetIfOpen(p);
      await refresh();
    } catch (err: any) {
      error = `Delete failed: ${err}`;
      await forgetIfOpen(p);
    } finally {
      busyPath = null;
    }
  }

  // The backend closes the open project before it deletes it, and does not
  // open it again when the deletion fails. Closing it here covers a refusal
  // that came before that.
  async function forgetIfOpen(p: ProjectFile) {
    if (session.projectPath !== p.path) return;
    session.project = null;
    session.projectPath = null;
    await desktopApi.CloseProject();
  }

  async function restoreBackup() {
    error = '';
    notice = '';
    restoring = true;
    try {
      await desktopApi.RestoreProjectArchive();
      if (left) {
        showToast(t('projectPicker.restore.done'), { type: 'info', duration: 10000 });
        return;
      }
      await refresh();
      notice = t('projectPicker.restore.done');
    } catch (err: any) {
      const message = String(err?.message ?? err);
      if (message === 'restore cancelled') return;
      error = `Restore failed: ${message}`;
      if (left) showToast(error, 'error');
    } finally {
      restoring = false;
    }
  }
</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <AppHeader active="projects" />

  <main class="max-w-3xl mx-auto p-8">
    <div class="flex items-center justify-between gap-3 mb-6">
      <h1 class="text-xl font-bold">Your projects</h1>
      <div class="flex gap-2">
        <button onclick={restoreBackup} disabled={restoring} class="bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-slate-200 text-xs font-bold uppercase tracking-wider px-3 py-2 rounded">
          {restoring ? 'Restoring…' : 'Restore backup'}
        </button>
        <button
          onclick={() => goto('launchpad')}
          class="bg-cyan-700 hover:bg-cyan-800 text-white text-xs font-bold uppercase tracking-wider px-3 py-2 rounded"
        >
          + New Project
        </button>
      </div>
    </div>

    {#if error}
      <p class="text-sm text-red-400 mb-4" role="alert">{error}</p>
    {/if}
    {#if notice}
      <p class="text-sm text-slate-300 mb-4" role="status">{notice}</p>
    {/if}

    {#if unencrypted}
      {#key unencrypted.path}
        <EncryptProjectOffer path={unencrypted.path} name={unencrypted.name} onclose={() => { unencrypted = null; void refresh(); }} />
      {/key}
    {/if}

    {#if projects.length > 0}
      <label class="mb-4 block">
        <span class="sr-only">Search projects</span>
        <input bind:value={query} type="search" placeholder="Search projects" class="w-full rounded border border-slate-800 bg-slate-900 px-3 py-2 text-sm outline-none focus:border-cyan-500" />
      </label>
    {/if}

    {#if !listed}
      {#if !error}<p class="text-sm text-slate-500 text-center py-12">{t('common.loading')}</p>{/if}
    {:else if projects.length === 0}
      <p class="text-sm text-slate-500 text-center py-12">
        No projects yet. Click <strong>+ New Project</strong> to get started.
      </p>
    {:else if filteredProjects.length === 0}
      <p class="text-sm text-slate-500 text-center py-12">No projects match this search.</p>
    {:else}
      <ul class="space-y-2">
        {#each filteredProjects as p (p.path)}
          <li class={['flex items-stretch gap-2', { 'opacity-50': busyPath === p.path }]}>
            <button
              onclick={() => open(p)}
              disabled={busyPath === p.path}
              class="flex-1 min-w-0 text-left p-4 bg-slate-900 hover:bg-slate-800 border border-slate-800 rounded-lg flex items-center justify-between gap-4"
            >
              <div class="min-w-0">
                <div class="font-bold text-slate-50 truncate" title={p.name}>{p.name}</div>
                <div class="text-xs text-slate-500 truncate" title={p.path}>{p.path}</div>
              </div>
              <div class="text-xs text-slate-500 shrink-0">{opening.path === p.path ? t('projectOpen.opening') : formatWhen(p.modified)}</div>
            </button>

            <div class="flex flex-col justify-center gap-1 shrink-0">
              {#if confirmingDelete === p.path}
                <button
                  onclick={() => confirmDelete(p)}
                  disabled={busyPath !== null}
                  class="text-[11px] font-bold uppercase tracking-wider px-3 py-1.5 rounded bg-red-700 hover:bg-red-600 disabled:opacity-50 text-white"
                  aria-label={`Confirm delete ${p.name}`}
                >
                  Confirm
                </button>
                <button
                  onclick={() => (confirmingDelete = null)}
                  class="text-[11px] uppercase tracking-wider px-3 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-300"
                >
                  Cancel
                </button>
              {:else}
                <button
                  onclick={() => clone(p)}
                  disabled={busyPath !== null}
                  class="text-[11px] uppercase tracking-wider px-3 py-1.5 rounded bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-slate-300"
                  aria-label={`Clone ${p.name}`}
                >
                  Clone
                </button>
                <button
                  onclick={() => (confirmingDelete = p.path)}
                  disabled={busyPath !== null}
                  class="text-[11px] uppercase tracking-wider px-3 py-1.5 rounded bg-slate-800 hover:bg-red-700 hover:text-white disabled:opacity-50 text-slate-400"
                  aria-label={`Delete ${p.name}`}
                >
                  Delete
                </button>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}

    {#if deletions.length > 0 || deletionsError}
      <details class="mt-10 border-t border-slate-800 pt-6">
        <summary class="cursor-pointer text-sm font-semibold text-slate-400 hover:text-slate-200">
          Deleted projects ({deletions.length})
        </summary>
        <p class="mt-3 text-xs text-slate-500">
          A record of each project you deleted. To bring one back, restore it from a backup.
        </p>
        {#if deletionsError}
          <p class="mt-3 text-sm text-red-400" role="alert">{deletionsError}</p>
        {:else}
          <ul class="mt-3 space-y-2" aria-label="Deleted projects">
            {#each deletions as d (d.id)}
              <li class="p-3 bg-slate-900/60 border border-slate-800 rounded-lg text-xs text-slate-400">
                <div class="font-bold text-sm text-slate-200 truncate" title={d.project_name}>{d.project_name}</div>
                {#if d.outcome === 'deleted'}
                  <div>Deleted {formatWhen(d.outcome_at)} by {d.deleted_by}</div>
                {:else if d.outcome === 'failed'}
                  <div class="text-amber-400">
                    Deletion failed {formatWhen(d.outcome_at)}: {d.detail}. Some files may already be gone.
                  </div>
                {:else}
                  <div class="text-amber-400">
                    Deletion started {formatWhen(d.requested_at)} by {d.deleted_by}; the result was not recorded.
                  </div>
                {/if}
                <!-- Failed verification is checked first so nothing can mask tampering. -->
                {#if d.project_id === ''}
                  <div>Empty file with no project data.</div>
                {:else if !d.audit_valid}
                  <div class="text-amber-400">Audit trail failed verification before deletion.</div>
                {:else if d.audit_events === 0}
                  <div>No audit trail was recorded for this project.</div>
                {:else}
                  <div>
                    Audit trail verified: {d.audit_events} events, final hash
                    <span class="font-mono" title={d.audit_terminal_hash}>{d.audit_terminal_hash.slice(0, 12)}…</span>
                  </div>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </details>
    {/if}
  </main>
</div>
