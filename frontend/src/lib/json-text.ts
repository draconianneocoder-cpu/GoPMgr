// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Stored JSON is shown for editing with indentation and saved without it. Only
// the spaces between its parts change: JSON.parse would round a large number
// and move keys that look like one.

const TEXT = String.raw`"[^"\\]*(?:\\.[^"\\]*)*"`;
const PARTS = new RegExp(String.raw`${TEXT}|[{}[\],:]|[^\s{}[\],:"]+`, 'g');
const SPACES = new RegExp(String.raw`(${TEXT})|\s+`, 'g');

function isJSON(raw: string): boolean {
  try {
    JSON.parse(raw);
    return true;
  } catch {
    return false;
  }
}

// compactJSON removes the spaces between the parts. Text that is not JSON is
// returned as it is.
export function compactJSON(raw: string): string {
  return isJSON(raw) ? raw.replace(SPACES, '$1') : raw;
}

// indentJSON puts each part on a line, as JSON.stringify(value, null, 2) does.
// Text that is not JSON is returned as it is.
export function indentJSON(raw: string): string {
  if (!isJSON(raw)) return raw;
  let out = '';
  let line = '\n';
  let opened = false;
  for (const [part] of raw.matchAll(PARTS)) {
    const closes = part === '}' || part === ']';
    if (closes) line = line.slice(0, -2);
    if (opened !== closes) out += line; // {} and [] stay on one line
    opened = part === '{' || part === '[';
    if (opened) line += '  ';
    out += part;
    if (part === ',') out += line;
    if (part === ':') out += ' ';
  }
  return out;
}
