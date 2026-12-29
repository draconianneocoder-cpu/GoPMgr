// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { expect, it } from 'vitest';

import { formatAmount } from './amount';

it.each([
  ['0.00', '0.00'],
  ['999.99', '999.99'],
  ['-1000.05', '-1,000.05'],
  ['480000.00', '480,000.00'],
  // The largest amount that the backend stores. A number would round it.
  ['92233720368547758.07', '92,233,720,368,547,758.07'],
  ['1234567', '1,234,567'],
  ['1.2345', '1.2345'],
])('groups %s as %s without changing a digit', (value, want) => {
  expect(formatAmount(value)).toBe(want);
});
