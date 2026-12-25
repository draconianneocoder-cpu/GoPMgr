// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// newItemID returns the ID for a new item inside a chart: prefix, an
// underscore, and a version 7 UUID (RFC 9562, section 5.7) as 32 hexadecimal
// characters, the same form internal/recordid gives stored records. The first
// 12 characters are the creation time and 74 bits are random.
// crypto.randomUUID is not used: it makes version 4 only.
export function newItemID(prefix: string): string {
  const random = crypto.getRandomValues(new Uint8Array(10));
  random[0] = 0x70 | (random[0] & 0x0f);
  random[2] = 0x80 | (random[2] & 0x3f);
  const time = Date.now().toString(16).padStart(12, '0');
  return `${prefix}_${time}${Array.from(random, (byte) => byte.toString(16).padStart(2, '0')).join('')}`;
}
