// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// saveChartWhenDocumentChanges writes a chart only when `data` differs from
// the document string the editor already accepted. Opening a chart accepts
// the loaded document, so a layout refresh does not write it.
export async function saveChartWhenDocumentChanges<T extends { data: string }>(
  chart: T,
  data: string,
  clean: string,
  save: (next: T) => Promise<T>,
  force = false,
): Promise<{ chart: T; clean: string; wrote: boolean }> {
  if (!force && data === clean) {
    return { chart, clean, wrote: false };
  }
  const updated = await save({ ...chart, data });
  return { chart: updated, clean: data, wrote: true };
}

// ChartWriter orders one editor's chart writes and layout requests (REL-04).
// Editors save the chart and then ask for its layout on every edit, and two
// such refreshes can overlap. Without it, two writes in flight at once could
// reach the database in either order, leaving the older document stored, and
// a layout answered out of order drew data the user had already changed.
export interface ChartWriter {
  // write runs `save` after every write asked for earlier has settled, so
  // writes reach the backend in the order they were asked for. A failed
  // write does not block later ones.
  write<T>(save: () => Promise<T>): Promise<T>;
  // begin numbers a layout request. The returned function reports whether it
  // is still the newest one; only the newest result may be applied.
  begin(): () => boolean;
}

export function createChartWriter(): ChartWriter {
  let tail: Promise<unknown> = Promise.resolve();
  let latest = 0;
  return {
    write<T>(save: () => Promise<T>): Promise<T> {
      const run = tail.then(save, save);
      tail = run.catch(() => undefined);
      return run;
    },
    begin() {
      const request = ++latest;
      return () => request === latest;
    },
  };
}
