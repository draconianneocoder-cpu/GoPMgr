// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Session is the in-memory state shared across components: who is
// logged in, which project is open. Uses Svelte 5 runes for
// reactivity. Import once and read directly.

import { tick } from 'svelte';
import { autosave } from './autosave.svelte';

export const session = $state<{
  user: Account | null;
  project: ProjectMeta | null;
  projectPath: string | null;
  // High-level view state: drives App.svelte's routing. The union
  // grows as more chart/document editors are implemented.
  view:
    | 'login'
    | 'create_account'
    | 'recovery_reset'
    | 'project_picker'
    | 'portfolio'
    | 'app_settings'
    | 'dashboard'
    | 'wbs'
    | 'network'
    | 'pert'
    | 'cpm'
    | 'gantt'
    | 'fishbone'
    | 'cause_effect'
    | 'workflow'
    | 'activity'
    | 'raci'
    | 'swot'
    | 'stakeholder'
    | 'matrix'
    | 'risk_matrix'
    | 'line'
    | 'bar'
    | 'pareto'
    | 'pie'
    | 'burnup'
    | 'burndown'
    | 'cumulative_flow'
    | 'control'
    | 'charter'
    | 'report_composer'
    | 'kanban'
    | 'backlog'
    | 'sprints'
    | 'dora'
    | 'sigma_dashboard'
    | 'sigma_project'
    | 'launchpad'
    | 'stakeholders'
    | 'catalog'
    | 'timeline'
    | 'project_settings'
    | 'scenario_chart'
    | 'documents'
    | 'charts'
    | 'admin_panel'
    | 'help';
  // When `view` is a chart/doc editor, the currently-edited record ID.
  editingId: string | null;
  // Populated once per sign-in by App.svelte's automatic-check-on-launch
  // effect, when the user has opted in (AppSettings' "Automatically check
  // for updates on launch"). Null until then, or if auto-check is off.
  // AppSettings reads this to avoid a redundant re-check when the user
  // navigates there after already having been notified; downloading and
  // installing is never triggered from here — only ever from an explicit
  // click in AppSettings.
  updateStatus: UpdateStatus | null;
  // The signed-in account object that chose "Not now" on the recovery-code
  // reminder. Every sign-in assigns a new Account object, so the reminder
  // returns at the next sign-in, for this user or another, with no reset.
  recoveryReminderDismissedFor: Account | null;
  // A Project Settings tab to open on the next visit (the Dashboard's damage
  // notice asks for Data Protection); ProjectSettings clears it on use.
  settingsTab: 'protection' | null;
  // The username a successful recovery reset just accepted, for the next
  // sign-in screen to fill in once (Login clears it on use). It only echoes
  // a name the user typed and the backend accepted, so it reveals no other
  // account; it is not the undecided username picker.
  signInUsername: string | null;
}>({
  user: null,
  project: null,
  projectPath: null,
  view: 'login',
  editingId: null,
  updateStatus: null,
  recoveryReminderDismissedFor: null,
  settingsTab: null,
  signInUsername: null,
});

type PendingNavigation = {
  view: typeof session.view;
  editingId: string | null;
  // Reports whether the user leaves the page. Closing a form within its page
  // does not: other editors on that page keep their text.
  beforeCommit?: () => Promise<boolean>;
};

export const navigation = $state<{
  pending: PendingNavigation | null;
  saving: boolean;
  // True while holdPage's work runs.
  leaving: boolean;
  error: string;
}>({ pending: null, saving: false, leaving: false, error: '' });

// The window close and holdPage can both hold the page, so it is given
// back only when neither does.
let pageLocks = 0;

// lockPage takes the page away from the user until the returned function is
// called.
export function lockPage(): () => void {
  pageLocks += 1;
  document.body.inert = true;
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  let held = true;
  return () => {
    if (!held) return;
    held = false;
    pageLocks -= 1;
    document.body.inert = pageLocks > 0;
  };
}

function commit(target: PendingNavigation): void {
  // The pages share the window's scroll position; a new one starts at its top.
  if (target.view !== session.view || target.editingId !== session.editingId) document.documentElement.scrollTop = 0;
  session.view = target.view;
  session.editingId = target.editingId;
}

async function finish(target: PendingNavigation): Promise<void> {
  const left = target.beforeCommit
    ? await target.beforeCommit()
    : target.view !== session.view || target.editingId !== session.editingId;
  if (!left) {
    autosave.stay();
    return;
  }
  commit(target);
}

export function requestNavigation(
  view: typeof session.view,
  editingId: string | null = null,
  beforeCommit?: () => Promise<boolean>,
): void {
  if (navigation.pending || navigation.saving || navigation.leaving) return;
  const target = { view, editingId, beforeCommit };
  if (autosave.hasDirty()) {
    navigation.pending = target;
    navigation.error = '';
    return;
  }
  void finish(target);
}

// leaveProject goes to `view` once `work`, which closes the project or signs
// out, reports success. The prompt has asked about unsaved text by then, so
// the page is locked while `work` runs: text typed, or a view opened,
// meanwhile would be dropped without asking.
export function leaveProject(view: typeof session.view, work: () => Promise<boolean>): void {
  requestNavigation(view, null, () => holdPage(work));
}

// holdPage locks the page and refuses navigation while `work` runs. Use it for
// a change that closes or replaces the open project: a view opened meanwhile
// would show a project that the backend no longer has open.
export async function holdPage<T>(work: () => Promise<T>): Promise<T> {
  const focused = document.activeElement;
  navigation.leaving = true;
  const unlock = lockPage();
  try {
    return await work();
  } finally {
    unlock();
    navigation.leaving = false;
    // After the tick, when a button that was disabled for the work is enabled
    // again. By then the page may be gone, or have moved the focus itself.
    void tick().then(() => {
      const next = focusNext ?? focused;
      focusNext = null;
      if (next instanceof HTMLElement && next.isConnected && document.activeElement === document.body) next.focus();
    });
  }
}

// What shows up while the page is held, such as the offer to encrypt, cannot
// take the focus yet: a browser ignores focus() on a locked page.
let focusNext: HTMLElement | null = null;

// focusWhenFree focuses an element that has just appeared, at once or when
// holdPage gives the page back.
export function focusWhenFree(element: HTMLElement | undefined): void {
  if (navigation.leaving) focusNext = element ?? null;
  else element?.focus();
}

export function goto(view: typeof session.view, editingId: string | null = null): void {
  requestNavigation(view, editingId);
}

export async function saveAndContinueNavigation(): Promise<void> {
  const target = navigation.pending;
  if (!target) return;
  navigation.saving = true;
  navigation.error = '';
  if (!(await autosave.saveAll())) {
    navigation.error = autosave.lastError || 'Could not save the current editor.';
    navigation.saving = false;
    return;
  }
  navigation.pending = null;
  navigation.saving = false;
  await finish(target);
}

export async function discardAndContinueNavigation(): Promise<void> {
  const target = navigation.pending;
  if (!target) return;
  autosave.discardAll();
  navigation.pending = null;
  navigation.error = '';
  await finish(target);
}

export function cancelNavigation(): void {
  navigation.pending = null;
  navigation.error = '';
}
