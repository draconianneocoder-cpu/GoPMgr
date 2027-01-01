// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// emptyValue is what a document field holds before anything is entered. A
// bounded number stays unset: 0 would be out of range.
export function emptyValue(field: DocumentField): unknown {
  switch (field.type) {
    case 'number':       return field.min === undefined ? 0 : undefined;
    case 'bool':         return false;
    case 'string_array': return [];
    case 'object_array': return [];
    default:             return '';
  }
}

// withEmptyValues adds the fields that a document stored by an earlier
// version of the app does not have, so that showing them is not an edit.
export function withEmptyValues(content: Record<string, unknown>, fields: readonly DocumentField[]): Record<string, unknown> {
  const filled = { ...content };
  for (const field of fields) {
    const empty = emptyValue(field);
    if ((filled[field.key] ?? undefined) === undefined && empty !== undefined) filled[field.key] = empty;
  }
  return filled;
}
