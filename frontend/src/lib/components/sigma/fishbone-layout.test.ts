// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import { fishboneFontSize, layoutFishbone } from './fishbone-layout';

interface Box { name: string; left: number; right: number; top: number; bottom: number }

// A lowercase letter of the app's font is about 0.57 em wide.
const width = (text: string) => text.length * 0.6 * fishboneFontSize;
const box = (name: string, left: number, text: string, y: number): Box =>
  ({ name, left, right: left + width(text), top: y - fishboneFontSize, bottom: y + 3 });

function boxes(causeCounts: number[], text: string): { all: Box[]; width: number; height: number; spineY: number } {
  const layout = layoutFishbone(causeCounts.map((count, index) => ({
    category: `category ${index}`,
    causes: Array.from({ length: count }, () => ({ description: text })),
  })));
  const all = layout.bones.flatMap((bone, b) => [
    box(`label ${b}`, bone.label.x - width(bone.label.text) / 2, bone.label.text, bone.label.y),
    ...bone.causes.map((cause, c) => box(`cause ${b}.${c}`, cause.x - width(cause.text), cause.text, cause.y)),
    box(`add ${b}`, bone.add.x - width('+ Add Cause'), '+ Add Cause', bone.add.y),
  ]);
  return { all, width: layout.width, height: layout.height, spineY: layout.spineY };
}

// Categories and causes were drawn over each other, and the "add" text on
// the bone.
describe('layoutFishbone', () => {
  it.each([
    { name: 'a new diagram', counts: [0, 0, 0, 0, 0, 0] },
    { name: 'uneven causes', counts: [1, 9, 0, 3, 12, 2] },
    { name: 'one category', counts: [4] },
    { name: 'nine categories', counts: [2, 2, 2, 2, 2, 2, 2, 2, 2] },
  ])('draws no text over another or outside: $name', ({ counts }) => {
    const { all, width: right, height, spineY } = boxes(counts, 'a'.repeat(60));
    for (const [i, a] of all.entries()) {
      expect(a.left, a.name).toBeGreaterThanOrEqual(0);
      expect(a.right, a.name).toBeLessThanOrEqual(right);
      expect(a.top, a.name).toBeGreaterThanOrEqual(0);
      expect(a.bottom, a.name).toBeLessThanOrEqual(height);
      expect(a.top > spineY || a.bottom < spineY, `${a.name} crosses the spine`).toBe(true);
      for (const b of all.slice(i + 1)) {
        const apart = a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
        expect(apart, `${a.name} over ${b.name}`).toBe(true);
      }
    }
  });

  it('shows a short cause whole', () => {
    const [bone] = layoutFishbone([{ category: 'Man', causes: [{ description: 'One clerk at noon' }] }]).bones;
    expect(bone.causes[0].text).toBe('One clerk at noon');
  });
});
