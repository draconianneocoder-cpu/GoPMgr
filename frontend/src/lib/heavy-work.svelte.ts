// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// heavyWork holds which large tasks run and wait, as the backend tells it
// (heavy_queue.go). HeavyWorkNotice listens and passes each state on; panels
// ask it whether their task has started or still waits for its turn.

export interface HeavyWork {
  revision: number;
  running: string; // empty while another open copy has the turn
  waiting: string[];
}

// A wait shorter than this is over before it could be read.
const SHOW_AFTER_MS = 500;

const none: HeavyWork = { revision: 0, running: '', waiting: [] };

class HeavyWorkState {
  work = $state.raw<HeavyWork>(none);
  /** Whether tasks have waited long enough to say so. */
  shown = $state(false);
  #timer: ReturnType<typeof setTimeout> | undefined;

  receive(next: HeavyWork) {
    if (next.revision <= this.work.revision) return; // overtaken on its way here
    this.work = next;
    if (next.waiting.length === 0) this.#hide();
    else this.#timer ??= setTimeout(() => (this.shown = true), SHOW_AFTER_MS);
  }

  reset() {
    this.work = none;
    this.#hide();
  }

  /** Whether the user is told that a task of this kind waits for its turn. */
  waits(kind: string): boolean {
    return this.shown && this.work.running !== kind && this.work.waiting.includes(kind);
  }

  #hide() {
    clearTimeout(this.#timer);
    this.#timer = undefined;
    this.shown = false;
  }
}

export const heavyWork = new HeavyWorkState();
