// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Only the part of a large drawing or list that is in and near the window is
// built, because building all of it took gigabytes (MI-9, MI-10).

import { untrack } from 'svelte';

interface Area { left: number; top: number; right: number; bottom: number }

// The window and as much again on each side, so that ordinary scrolling does
// not reach the edge. It moves in steps of half a window, not with every pixel.
function areaAround(left: number, top: number): Area {
  const w = Math.max(1, window.innerWidth), h = Math.max(1, window.innerHeight);
  const x = (Math.round((left / w) * 2) * w) / 2, y = (Math.round((top / h) * 2) * h) / 2;
  return { left: x - w, top: y - h, right: x + 2 * w, bottom: y + 2 * h };
}

/** A row of a list to build, after `gap` rows that are not built. */
export interface DrawnRow {
  index: number;
  gap: number;
}

// DrawnArea is the part to build of the element that `follow` is attached to,
// in pixels from that element's top left corner.
export class DrawnArea {
  #area = $state.raw(areaAround(0, 0));

  get left() { return this.#area.left; }
  get right() { return this.#area.right; }

  /** Whether any of the box is in the area. */
  holds(left: number, top: number, right: number, bottom: number): boolean {
    const a = this.#area;
    return left < a.right && right > a.left && top < a.bottom && bottom > a.top;
  }

  /** The rows in the area, of a list of `count` rows of one height. */
  rows(count: number, height: number): number[] {
    const first = Math.max(0, Math.floor(this.#area.top / height));
    const last = Math.min(count - 1, Math.ceil(this.#area.bottom / height) - 1);
    return Array.from({ length: Math.max(0, last - first + 1) }, (_, i) => first + i);
  }

  // tabRows gives the rows to build of a list that is used with the keyboard.
  // The first and the last, and the neighbours of the focused one, are always
  // there, so Tab reaches each row in turn although most are not built. The
  // browser scrolls to the one it focuses.
  tabRows(count: number, height: number, focused: number): DrawnRow[] {
    const kept = [0, count - 1, ...(focused < 0 ? [] : [focused - 1, focused, focused + 1])];
    let next = 0;
    return [...kept.filter((i) => i >= 0 && i < count), ...this.rows(count, height)]
      .sort((a, b) => a - b)
      .filter((index, i, all) => index !== all[i - 1])
      .map((index) => {
        const gap = index - next;
        next = index + 1;
        return { index, gap };
      });
  }

  // follow is an attachment. It keeps the area up to date. The page scrolls down in
  // the window and sideways in an element around the drawing, whose events do
  // not bubble.
  follow = (element: Element) => {
    const look = () => {
      const box = element.getBoundingClientRect();
      const next = areaAround(-box.left, -box.top), now = this.#area;
      if (next.left !== now.left || next.top !== now.top || next.right !== now.right || next.bottom !== now.bottom) this.#area = next;
    };
    untrack(look);
    window.addEventListener('scroll', look, { capture: true, passive: true });
    window.addEventListener('resize', look);
    return () => {
      window.removeEventListener('scroll', look, { capture: true });
      window.removeEventListener('resize', look);
    };
  };
}
