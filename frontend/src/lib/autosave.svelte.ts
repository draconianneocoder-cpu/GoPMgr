// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Timed auto-save coordinator. Editors register a (snapshot, save) pair;
// a single 1-second heartbeat, running only while auto-save is on and an
// editor is registered, saves each registered editor whose snapshot has
// changed since its last save, once per configured interval. The
// interval comes from the user's app settings (auto_save_seconds): 0 turns
// auto-save off. Snapshot-based change detection means an idle editor is
// never re-saved, so auto-save never churns updated_at without real edits.
//
// Manual save (Ctrl/Cmd+S and the toolbar Save button) is unchanged and
// always available; this only adds the timed safety net.

import { untrack } from 'svelte';

// Shown when the leave prompt asks an editor to save while it is still storing
// a change: a save, a deleted column or an approved baseline. That may well
// succeed, so the prompt must not say that saving failed.
export const STILL_SAVING = 'A change is still being saved. Try again when that is done.';

interface Entry {
  snapshot: () => string;
  save: () => unknown | Promise<unknown>;
  last: string;
  automatic: boolean;
  // What the editor knows is stored, when it also saves without going
  // through this registry; it replaces `last`.
  stored?: () => string;
  // The snapshot the user chose to discard. The timer never stores it.
  discarded?: string;
  // Set when the user is still on the page after that choice: the discarded
  // text is then unsaved again.
  stayed?: boolean;
  // True while a save is in flight, so a slow save can never overlap the
  // next interval's save for the same editor (overlapping whole-doc writes
  // could land out of order and persist the older snapshot last).
  saving?: boolean;
  // The save in flight, so a caller can wait for it instead of failing.
  inflight?: Promise<boolean>;
}

let intervalSeconds = $state(0); // 0 = auto-save off
let elapsed = 0;
const entries = new Set<Entry>();
let heartbeat: ReturnType<typeof setInterval> | null = null;
let lastError = $state('');

function safeSnapshot(fn: () => string): string {
  try {
    return fn();
  } catch {
    return '';
  }
}

function isDirty(e: Entry): boolean {
  const now = safeSnapshot(e.snapshot);
  if (now === e.discarded && !e.stayed) return false;
  return now !== (e.stored ? safeSnapshot(e.stored) : e.last);
}

function saveEntry(e: Entry): Promise<boolean> {
  if (e.saving) return Promise.resolve(false);
  const run = runSave(e);
  e.inflight = run;
  void run.finally(() => {
    if (e.inflight === run) e.inflight = undefined;
  });
  return run;
}

async function runSave(e: Entry): Promise<boolean> {
  e.saving = true;
  const savedSnapshot = safeSnapshot(e.snapshot);
  try {
    const result = await e.save();
    if (result === false) throw new Error('The editor reported that the save failed.');
    if (entries.has(e)) {
      e.last = savedSnapshot;
      e.discarded = undefined;
      lastError = '';
    }
    return true;
  } catch (err: unknown) {
    if (entries.has(e)) {
      lastError = err instanceof Error ? err.message : String(err ?? 'Save failed.');
    }
    return false;
  } finally {
    e.saving = false;
  }
}

// saveAfterInflight saves the editor registered with snapshot once any save
// in flight has finished; with onlyIfDirty it skips an editor whose content
// matches its last recorded save.
async function saveAfterInflight(snapshot: () => string, onlyIfDirty: boolean): Promise<boolean> {
  const matches = [...entries].filter((e) => e.snapshot === snapshot);
  if (matches.length !== 1) return false;
  const e = matches[0];
  while (e.inflight) await e.inflight;
  if (onlyIfDirty && !isDirty(e)) return true;
  return saveEntry(e);
}

function tick(): void {
  elapsed += 1;
  if (elapsed < intervalSeconds) return;
  elapsed = 0;
  for (const e of entries) {
    if (!e.automatic) continue;
    if (e.saving) continue; // previous save still in flight
    if (!isDirty(e) || safeSnapshot(e.snapshot) === e.discarded) continue; // nothing to store
    void saveEntry(e);
  }
}

function updateHeartbeat(): void {
  // Untracked: an effect that registers an editor must not run again, and
  // take the draft as saved, when the user changes the interval.
  const needed = entries.size > 0 && untrack(() => intervalSeconds) > 0;
  if (needed && heartbeat === null) {
    elapsed = 0;
    heartbeat = setInterval(tick, 1000);
  } else if (!needed && heartbeat !== null) {
    clearInterval(heartbeat);
    heartbeat = null;
  }
}

export const autosave = {
  /** Current interval in seconds (0 = off). Reactive in components. */
  get intervalSeconds(): number {
    return intervalSeconds;
  },
  get lastError(): string {
    return lastError;
  },
  hasDirty(): boolean {
    return [...entries].some((e) => e.saving || isDirty(e));
  },
  /**
   * Save one registered editor only when it has changes its last save did
   * not record. A save already in flight is waited for, then the snapshot is
   * checked again, so a timed save in progress is never reported as a
   * failure. Returns true when nothing needed saving.
   */
  async saveRegisteredIfDirty(snapshot: () => string): Promise<boolean> {
    return saveAfterInflight(snapshot, true);
  },
  /**
   * Save one registered editor now, as a manual save does: wait for a save
   * already in flight, then save and record the result, so a later
   * saveRegisteredIfDirty knows the chart is saved.
   */
  async saveRegisteredNow(snapshot: () => string): Promise<boolean> {
    return saveAfterInflight(snapshot, false);
  },
  /** Save one registered editor through the same gate and baseline as timed saves. */
  async saveRegistered(snapshot: () => string): Promise<boolean> {
    const matches = [...entries].filter((e) => e.snapshot === snapshot);
    if (matches.length !== 1) return false;
    return saveEntry(matches[0]);
  },
  /** Wait for every save in flight to finish. */
  async settle(): Promise<void> {
    await Promise.all([...entries].map((e) => e.inflight));
  },
  /** Whether the editor registered with snapshot has unsaved changes. */
  isDirty(snapshot: () => string): boolean {
    return [...entries].some((e) => e.snapshot === snapshot && isDirty(e));
  },
  /** Save every registered editor now, changed or not. */
  async saveAllNow(): Promise<boolean> {
    const results = await Promise.all([...entries].map(saveEntry));
    return results.every(Boolean);
  },
  async saveAll(): Promise<boolean> {
    const dirty = [...entries].filter(isDirty);
    const busy = dirty.some((e) => e.saving);
    const results = await Promise.all(dirty.map(saveEntry));
    if (busy) lastError = STILL_SAVING;
    if (!results.every(Boolean)) return false;
    if (this.hasDirty()) {
      lastError = 'Changes were made while saving. Save again before continuing.';
      return false;
    }
    return true;
  },
  discardAll(): void {
    for (const e of entries) {
      e.discarded = safeSnapshot(e.snapshot);
      e.stayed = false;
    }
    lastError = '';
  },
  /** Call when a discard did not end in leaving, so leaving asks again. */
  stay(): void {
    for (const e of entries) e.stayed = true;
  },
  /** Set the interval (seconds); 0 disables auto-save. */
  setInterval(seconds: number): void {
    intervalSeconds = Math.max(0, Math.floor(seconds || 0));
    elapsed = 0;
    updateHeartbeat();
  },
  /**
   * Register an editor for auto-save. `snapshot` returns a string that
   * changes when the editor's working content changes; `save` persists it.
   * An editor that also saves on its own passes `stored`, the snapshot of
   * what is stored, or its next edit would be compared with older text.
   * Returns an unregister function — call it in onDestroy.
   */
  register(
    snapshot: () => string,
    save: () => unknown | Promise<unknown>,
    automatic = true,
    stored?: () => string,
  ): () => void {
    const entry: Entry = { snapshot, save, last: safeSnapshot(snapshot), automatic, stored };
    entries.add(entry);
    updateHeartbeat();
    return () => {
      entries.delete(entry);
      updateHeartbeat();
    };
  },
};
