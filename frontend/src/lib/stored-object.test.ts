// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import { storedObject } from './stored-object';

const blank = () => ({ title: '', nodes: [] as unknown[], root: { id: 'r' } });

describe('storedObject', () => {
  it('fills in what a new or older record leaves out and keeps the rest', () => {
    expect(storedObject('{}', blank())).toEqual({ title: '', nodes: [], root: { id: 'r' } });
    // The backend writes an empty list as null.
    expect(storedObject('{"title":"Plan","nodes":null,"levelled":"x"}', blank()))
      .toEqual({ title: 'Plan', nodes: [], root: { id: 'r' }, levelled: 'x' });
  });

  it.each(['{"nodes":5}', '{"nodes":{}}', '{"root":[]}', '{"root":"r"}', '{"nodes":[1', '[]', 'null', '5', ''])(
    'refuses %j as damaged', (raw) => {
      expect(() => storedObject(raw, blank())).toThrow('stored data is damaged');
    });
});
