// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// formatPerformanceIndex prints a schedule or cost performance index.
// defined is false when the denominator is zero. A defined zero prints 0.00.
export function formatPerformanceIndex(value: number, defined: boolean): string {
  if (!defined) return 'n/a';
  return value.toFixed(2);
}
