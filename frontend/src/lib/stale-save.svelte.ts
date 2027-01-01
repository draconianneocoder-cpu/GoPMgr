// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { t } from './i18n/i18n.svelte';

// A save made from an older state of a record than the one stored is refused
// (PROJ-10). Each form then keeps what was typed and shows StaleSaveNotice,
// which offers to reload the stored record or to overwrite it. Charts have
// their own dialog for the same rule (chart-conflict.svelte.ts).

// Parts of db.ErrRecordChanged and db.ErrRecordDeleted, pinned by
// TestSaveFromAnOlderStateIsRefused.
const CHANGED_TEXT = 'changed in another window';
const DELETED_TEXT = 'deleted in another window';
// What reading a deleted record returns, pinned by
// TestDeletedRecordsAreReportedAsNotFound.
const NOT_FOUND_TEXTS = ['db: document not found', 'db: scenario chart not found', 'agile: work item not found'];

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err ?? '');
}

// withStoredFields returns the form's record with the fields that only the
// backend writes taken from the stored one, so that saving it replaces that.
export function withStoredFields<T extends object>(form: T, stored: T, backendOwned: readonly (keyof T)[]): T {
  const result = { ...form };
  for (const key of backendOwned) result[key] = stored[key];
  return result;
}

// StaleSave is the state of one form. Its save calls note for a failure and
// clear for a success. Until the form reads the stored record again, the
// backend refuses each further save, so nothing has to be held here.
export class StaleSave {
  kind = $state<'changed' | 'deleted' | null>(null);
  busy = $state(false);
  error = $state('');
  #refusals = 0;

  // note reports whether err is such a refusal; the notice then explains it.
  note(err: unknown): boolean {
    const text = errorText(err);
    if (text.includes(DELETED_TEXT)) this.kind = 'deleted';
    else if (text.includes(CHANGED_TEXT)) this.kind = 'changed';
    else return false;
    this.#refusals += 1;
    this.error = '';
    return true;
  }

  clear(): void {
    this.kind = null;
    this.error = '';
  }

  // reason is what the unsaved-changes prompt says: it covers the notice.
  get reason(): string {
    if (this.kind === null) return '';
    return this.kind === 'deleted' ? t('staleSave.heldDeleted') : t('staleSave.held');
  }

  // reload shows the stored record. load changes the form only once it has
  // read it, and returns false when the record is not listed any more.
  async reload(load: () => Promise<boolean | void>): Promise<void> {
    if (this.busy) return;
    this.busy = true;
    this.error = '';
    try {
      if ((await load()) === false) this.kind = 'deleted';
      else this.clear();
    } catch (err) {
      if (NOT_FOUND_TEXTS.includes(errorText(err).trim())) this.kind = 'deleted';
      else this.error = errorText(err);
    } finally {
      this.busy = false;
    }
  }

  // overwrite saves the form over the stored record. rebase reads that record
  // and makes it the one the form's next save starts from. When it cannot be
  // read, the save is refused again and says whether the record is gone.
  async overwrite(rebase: () => Promise<void>, save: () => Promise<unknown>): Promise<void> {
    if (this.busy) return;
    this.busy = true;
    this.error = '';
    let readError = '';
    try {
      try {
        await rebase();
      } catch (err) {
        readError = errorText(err);
      }
      const refusals = this.#refusals;
      await save();
      if (this.kind === 'changed' && this.#refusals !== refusals) this.error = readError || t('staleSave.again');
    } finally {
      this.busy = false;
    }
  }
}
