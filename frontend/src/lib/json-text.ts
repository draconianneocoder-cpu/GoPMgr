// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Stored JSON is shown for editing with indentation and saved without it. Only
// the spaces between its parts change: JSON.parse would round a large number
// and move keys that look like one.

const LITERAL = /[^\s{}[\],:"]+/y; // a number, true, false or null

// partsOf yields the texts, literals and signs of JSON text. A text is looked
// for by its closing quote: one expression for a whole text stops with a wrong
// answer in WebKit when the text holds very many escapes.
function* partsOf(json: string): Generator<string> {
  for (let at = 0; at < json.length; ) {
    const start = at;
    if (json[at] === '"') {
      at = json.indexOf('"', at + 1);
      while (isEscaped(json, at)) at = json.indexOf('"', at + 1);
      at++;
    } else {
      LITERAL.lastIndex = at;
      at = LITERAL.test(json) ? LITERAL.lastIndex : at + 1;
    }
    const part = json.slice(start, at);
    if (part.trim()) yield part;
  }
}

function isEscaped(json: string, at: number): boolean {
  let first = at;
  while (json[first - 1] === '\\') first--;
  return (at - first) % 2 === 1;
}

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
  return isJSON(raw) ? [...partsOf(raw)].join('') : raw;
}

// indentJSON puts each part on a line, as JSON.stringify(value, null, 2) does.
// Text that is not JSON is returned as it is.
export function indentJSON(raw: string): string {
  if (!isJSON(raw)) return raw;
  let out = '';
  let line = '\n';
  let opened = false;
  for (const part of partsOf(raw)) {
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
