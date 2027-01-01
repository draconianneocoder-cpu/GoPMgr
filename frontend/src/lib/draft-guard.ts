// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { autosave, STILL_SAVING } from './autosave.svelte';
import { requestNavigation, session } from './session.svelte';

// A form draft protected by the shared unsaved-changes guard: leaving the
// view, closing the project or closing the window asks to save or discard
// it first. There is no timed auto-save, so a half-filled form is never
// written on its own.
//
// arm() takes the current snapshot as the saved state. Call it when the
// form shows stored or blank values: after loading, and after each
// successful save (the backend may store normalised values, so the state
// after a save, not before it, is what counts as clean). That also takes
// text typed during the save as saved, so lock the form while it saves.
// disarm() removes the draft, for example when its dialog closes. close()
// removes it for good: call it when the form unmounts, because a save that
// ends later would arm it again. replace() runs work that puts something else
// in the form, such as another record, and asks first when that would drop
// unsaved text.
export interface DraftGuard {
  arm(): void;
  disarm(): void;
  close(): void;
  replace(work: () => void | Promise<void>): void;
}

export function createDraftGuard(
  snapshot: () => string,
  // Saves the draft and reports whether it was saved.
  save: () => Promise<boolean>,
  // Why the draft was not saved, shown by the leave prompt.
  reason: () => string,
  // Whether the form is busy with a change of its own.
  busy: () => boolean,
): DraftGuard {
  let stop: (() => void) | null = null;
  let armed = '';
  let closed = false;
  const guard: DraftGuard = {
    arm() {
      stop?.();
      armed = snapshot();
      stop = closed ? null : autosave.register(snapshot, saveFromPrompt, false);
    },
    disarm() {
      stop?.();
      stop = null;
    },
    close() {
      closed = true;
      guard.disarm();
    },
    replace(work) {
      if (!stop || snapshot() === armed) {
        void work();
        return;
      }
      // The page stays open, and other forms on it keep their text.
      requestNavigation(session.view, session.editingId, async () => {
        await work();
        return false;
      });
    },
  };
  async function saveFromPrompt(): Promise<boolean> {
    if (busy()) throw new Error(STILL_SAVING);
    if (!(await save())) throw new Error(reason() || 'The form was not saved.');
    // A save that cleared or closed the form leaves nothing to protect.
    if (stop) guard.arm();
    return true;
  }
  return guard;
}
