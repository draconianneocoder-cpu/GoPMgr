// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import { compactJSON, indentJSON } from './json-text';

// JSON.parse would change each of these: the number, the escape and the order.
const exact = '{"cost":9007199254740993,"rate":1.10,"name":"a \\u003c \\" : , { b","10":[],"2":{}}';

describe('JSON text shown for editing', () => {
  it('is indented as JSON.stringify indents it', () => {
    const chart = { nodes: [{ id: 'a b', n: -1.5e-7, ok: true, none: null }, { id: '"[\\' }], edges: [], view: {} };
    expect(indentJSON(JSON.stringify(chart))).toBe(JSON.stringify(chart, null, 2));
    expect(compactJSON(JSON.stringify(chart, null, 2))).toBe(JSON.stringify(chart));
  });

  it('keeps every number, text and key as it is written', () => {
    expect(indentJSON(exact)).toBe(
      '{\n  "cost": 9007199254740993,\n  "rate": 1.10,\n  "name": "a \\u003c \\" : , { b",\n  "10": [],\n  "2": {}\n}',
    );
    expect(compactJSON(indentJSON(exact))).toBe(exact);
  });

  it('ends a text at its own closing quote', () => {
    const texts = JSON.stringify(['\\', '\\"', '" ]', '', ' ', '\\\\ '.repeat(3)]);
    expect(compactJSON(indentJSON(texts))).toBe(texts);
  });

  it('is shown as it is stored when it is not JSON', () => {
    expect(indentJSON('{"a": [1,}')).toBe('{"a": [1,}');
  });
});
