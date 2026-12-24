// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { t } from './i18n/i18n.svelte';

// storedObject reads the JSON object stored for a chart or document. The app
// stores nothing else, so anything else is damage and throws: a blank form
// shown instead could be saved over what is left. A field the record leaves
// out, or stores as null, takes its value from `blank`. A list or object
// field that holds something else is damage too.
export function storedObject<T extends object>(raw: string, blank: T): T {
  const stored = parsed(raw);
  if (shape(stored) !== 'object') throw damaged();
  const result: Record<string, unknown> = { ...(stored as object) };
  for (const [key, value] of Object.entries(blank)) {
    result[key] ??= value;
    if (typeof value === 'object' && shape(result[key]) !== shape(value)) throw damaged();
  }
  return result as T;
}

function parsed(raw: string): unknown {
  try {
    return JSON.parse(raw);
  } catch {
    throw damaged();
  }
}

function shape(value: unknown): string {
  if (Array.isArray(value)) return 'list';
  return value === null ? 'null' : typeof value;
}

function damaged(): Error {
  return new Error(t('stored.damaged'));
}
