// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';

import { newItemID } from './item-id';

afterEach(() => vi.restoreAllMocks());

// The same known answers as internal/recordid/recordid_test.go, worked out by
// hand from RFC 9562, section 5.7, so both generators make one kind of ID.
describe('newItemID', () => {
  function fix(ms: number, bytes: number[]) {
    vi.spyOn(Date, 'now').mockReturnValue(ms);
    vi.spyOn(crypto, 'getRandomValues').mockImplementation((array) => {
      (array as Uint8Array).set(bytes);
      return array;
    });
  }

  it.each([
    ['clock and random bits in place', 946684800000, [...'6789abcdef'].map((c) => c.charCodeAt(0)), 'n_00dc6acfac007637b839616263646566'],
    ['every random bit set', 946684800000, Array(10).fill(0xff), 'n_00dc6acfac007fffbfffffffffffffff'],
    ['no random bit set', 946684800000, Array(10).fill(0), 'n_00dc6acfac0070008000000000000000'],
    ['a clock value above 40 bits', 1724284800000, Array(10).fill(0), 'n_019177620c0070008000000000000000'],
  ])('is the prefix and a version 7 UUID: %s', (_name, ms, bytes, want) => {
    fix(ms, bytes);
    expect(newItemID('n')).toBe(want);
  });
});
