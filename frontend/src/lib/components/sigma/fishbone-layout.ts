// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { fitText } from '../../text-fit';

export const fishboneFontSize = 12;

interface Placed {
  text: string;
  x: number;
  y: number;
}

interface Bone {
  // From the category's end to the spine.
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  // Centered on x.
  label: Placed;
  // Ends at x; a stroke runs from strokeX to the bone at boneX.
  causes: (Placed & { strokeX: number; boneX: number; lineY: number })[];
  // Where the text that adds a cause ends.
  add: { x: number; y: number };
}

const minWidth = 860;
const minColumn = 270;
const headRoom = 40; // for the arrow at the right end
const rowHeight = 26;
const labelHeight = 30;
const slant = 80;
const boneEdge = 12; // between a bone and the right edge of its column
const stroke = 16;

// layoutFishbone places categories in columns, by turns above and below the
// spine. Every cause has a row of its own to the left of its bone, and the
// row after the last one adds a cause.
export function layoutFishbone(branches: { category: string; causes: { description: string }[] }[]): {
  width: number;
  height: number;
  spineY: number;
  bones: Bone[];
} {
  const columns = Math.max(1, Math.ceil(branches.length / 2));
  const column = Math.max((minWidth - headRoom) / columns, minColumn);
  const sideHeight = (side: number) => {
    const rows = branches.filter((_, index) => index % 2 === side).map((branch) => branch.causes.length + 1);
    return rows.length === 0 ? rowHeight : labelHeight + Math.max(...rows) * rowHeight + 10;
  };
  const spineY = sideHeight(0);
  const height = spineY + sideHeight(1);

  const bones = branches.map((branch, index): Bone => {
    const above = index % 2 === 0;
    const left = Math.floor(index / 2) * column;
    const x2 = left + column - boneEdge;
    const x1 = x2 - slant;
    const y1 = above ? labelHeight - 8 : height - labelHeight + 8;
    const top = above ? labelHeight : spineY + 10;
    const row = (at: number) => {
      const lineY = top + (at + 0.5) * rowHeight;
      return { lineY, y: lineY + 4, boneX: x1 + (slant * (lineY - y1)) / (spineY - y1) };
    };
    const causes = branch.causes.map((cause, at) => {
      const { lineY, y, boneX } = row(at);
      const strokeX = boneX - stroke;
      const x = strokeX - 7; // clear of the root cause's dot
      return { text: fitText(cause.description, x - left - 4, fishboneFontSize), x, y, lineY, boneX, strokeX };
    });
    const last = row(branch.causes.length);
    return {
      x1,
      y1,
      x2,
      y2: spineY,
      label: {
        text: fitText(branch.category, 2 * (slant + boneEdge) - 8, fishboneFontSize),
        x: x1,
        y: above ? y1 - 6 : y1 + 16,
      },
      causes,
      add: { x: last.boneX - stroke, y: last.y },
    };
  });
  return { width: columns * column + headRoom, height, spineY, bones };
}
