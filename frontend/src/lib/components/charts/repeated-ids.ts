// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { t } from '../../i18n/i18n.svelte';
import { newItemID } from '../../item-id';
import { showToast } from '../../toast.svelte';

const NAMES_SHOWN = 5;

// withDescendants lists a tree's item and everything below it, parents first.
export function withDescendants<T extends { children?: (T | null)[] }>(item: T | null): T[] {
  return item ? [item, ...(item.children ?? []).flatMap((child) => withDescendants<T>(child))] : [];
}

// separateRepeatedIDs gives every item whose ID a later item in the list has
// an ID of its own, and tells the user which. The last one keeps the ID,
// because the backend kept the last one in a baseline, in calculations and
// in the swimlanes: the baseline then still belongs to its task. The backend
// refuses a chart that repeats an ID, and a keyed list cannot show one, so an
// editor calls this on a stored chart before showing it. It returns true when
// it changed an item: the editor must then store the chart before asking for
// its layout.
//
// `linked` says that other parts of the chart name these items by ID. They
// cannot be told apart, so they stay with the last item, and the user is
// asked to check them. `onChange` moves what an item keeps under its old ID.
export function separateRepeatedIDs<T extends { id: string }>(
  items: T[],
  prefix: string,
  name: (item: T) => string | undefined,
  { linked = false, onChange }: { linked?: boolean; onChange?: (item: T, oldID: string) => void } = {},
): boolean {
  const seen = new Set<string>();
  const changed: string[] = [];
  for (const item of [...items].reverse()) {
    const oldID = item.id ?? ''; // the backend reads a missing ID as an empty one
    if (seen.has(oldID)) {
      item.id = newItemID(prefix);
      onChange?.(item, oldID);
      changed.unshift(name(item) || oldID);
    }
    seen.add(oldID);
  }
  if (changed.length === 0) return false;
  const names = changed.slice(0, NAMES_SHOWN).join(', ');
  const message = changed.length === 1
    ? t('chart.repeatedID', { name: names })
    : changed.length <= NAMES_SHOWN
      ? t('chart.repeatedIDs', { names })
      : t('chart.repeatedIDs.more', { names, count: changed.length - NAMES_SHOWN });
  showToast(linked ? `${message} ${t('chart.repeatedID.links')}` : message, { type: 'info', duration: 20_000 });
  return true;
}
