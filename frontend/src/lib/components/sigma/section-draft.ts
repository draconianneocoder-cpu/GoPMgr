// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { onDestroy } from 'svelte';

import { autosave } from '../../autosave.svelte';
import type { StaleSave } from '../../stale-save.svelte';

// The unsaved text of one Six Sigma section, held for the shared
// unsaved-changes prompt. It is never saved on a timer.
//
// draft-guard.ts takes what the form shows after a save as saved. Here only
// what was sent counts, so text typed during a save stays unsaved.
export interface SectionDraft {
  // open takes the values now shown as the stored ones.
  open(): void;
  // close holds nothing until the next open.
  close(): void;
  // save stores the section, or throws why it could not.
  save(): Promise<void>;
}

// createSectionDraft is called while the section's component is created, and
// closes the draft with it. `store` throws when the section is not stored;
// `stale` then knows whether another window's save was the reason.
export function createSectionDraft(snapshot: () => string, store: () => Promise<void>, stale: StaleSave): SectionDraft {
  let stop: (() => void) | null = null;
  let destroyed = false;
  const close = () => {
    stop?.();
    stop = null;
  };
  const storeOrExplain = async () => {
    try {
      await store();
      stale.clear();
    } catch (err) {
      if (stale.note(err)) throw new Error(stale.reason);
      // An Overwrite that failed: the notice is still open and has to say why.
      if (stale.kind) stale.error = err instanceof Error ? err.message : String(err);
      throw err;
    }
  };
  onDestroy(() => {
    destroyed = true;
    close();
  });
  return {
    open() {
      close();
      // A section can be closed while it is still loading.
      if (!destroyed) stop = autosave.register(snapshot, storeOrExplain, false);
    },
    close,
    async save() {
      if (!(await autosave.saveRegisteredNow(snapshot))) throw new Error(autosave.lastError);
    },
  };
}
