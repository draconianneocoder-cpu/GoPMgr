// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it, vi } from 'vitest';

import { StaleSave } from './stale-save.svelte';
import { t } from './i18n/i18n.svelte';

// What App.SaveStakeholder answers (internal/desktop/stale_save_test.go,
// TestSaveFromAnOlderStateIsRefused).
const CHANGED = new Error('this stakeholder was changed in another window since you opened it, so your changes were not saved');
const DELETED = new Error('this stakeholder was deleted in another window since you opened it, so your changes were not saved: db: stakeholder not found');

function refused(err = CHANGED) {
  const stale = new StaleSave();
  expect(stale.note(err)).toBe(true);
  return stale;
}

describe('StaleSave', () => {
  it('leaves every other error to the form', () => {
    const stale = new StaleSave();
    expect(stale.note(new Error('database is locked'))).toBe(false);
    expect(stale.kind).toBeNull();
    expect(stale.reason).toBe('');
  });

  it('tells a change from a deletion, also when the error is plain text', () => {
    expect(refused().kind).toBe('changed');
    expect(refused(DELETED).kind).toBe('deleted');
    const stale = new StaleSave();
    expect(stale.note(CHANGED.message)).toBe(true);
    expect(stale.reason).toBe(t('staleSave.held'));
  });

  it('keeps the choice open when the stored record cannot be read', async () => {
    const stale = refused();
    await stale.reload(async () => { throw new Error('disk I/O error'); });
    expect(stale.kind).toBe('changed');
    expect(stale.error).toBe('disk I/O error');
    expect(stale.busy).toBe(false);
  });

  it.each([
    ['is no longer listed', async () => false],
    ['is reported as not found', async () => { throw 'agile: work item not found'; }],
  ])('says that the record is gone when it %s', async (_how, load) => {
    const stale = refused();
    await stale.reload(load);
    expect(stale.kind).toBe('deleted');
  });

  // Another parent record being missing says nothing about this one.
  it('does not take another missing record for this one', async () => {
    const stale = refused();
    await stale.reload(async () => { throw 'db: project not found'; });
    expect(stale.kind).toBe('changed');
  });

  it('reads the stored record before it saves over it', async () => {
    const stale = refused();
    const order: string[] = [];
    await stale.overwrite(async () => void order.push('read'), async () => { order.push('save'); stale.clear(); });
    expect(order).toEqual(['read', 'save']);
    expect(stale.kind).toBeNull();
  });

  it('says so when it was changed once more meanwhile', async () => {
    const stale = refused();
    await stale.overwrite(async () => undefined, async () => { stale.note(CHANGED); });
    expect(stale.kind).toBe('changed');
    expect(stale.error).toBe(t('staleSave.again'));
  });

  it('still saves when the read failed, so that the backend says what is wrong', async () => {
    const stale = refused();
    const read = async () => { throw new Error('disk I/O error'); };
    await stale.overwrite(read, async () => { stale.note(CHANGED); });
    expect(stale.error).toBe('disk I/O error');
    await stale.overwrite(read, async () => { stale.note(DELETED); });
    expect(stale.kind).toBe('deleted');
    expect(stale.error).toBe('');
  });

  it('leaves another failure of that save to the form', async () => {
    const stale = refused();
    await stale.overwrite(async () => undefined, async () => { stale.note(new Error('disk is full')); });
    expect(stale.error).toBe('');
  });

  it('does one thing at a time', async () => {
    const stale = refused();
    let finish!: () => void;
    const save = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
    const first = stale.overwrite(async () => undefined, save);
    await vi.waitFor(() => expect(save).toHaveBeenCalledOnce());
    const load = vi.fn(async () => undefined);
    await stale.reload(load);
    await stale.overwrite(async () => undefined, save);
    finish();
    await first;
    expect(load).not.toHaveBeenCalled();
    expect(save).toHaveBeenCalledOnce();
  });
});
