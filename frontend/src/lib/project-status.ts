// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

const statusStyles: Record<string, string> = {
  active: 'bg-emerald-900 text-emerald-300 border-emerald-700/40',
  planning: 'bg-cyan-900/60 text-cyan-300 border-cyan-700/40',
  on_hold: 'bg-amber-900/60 text-amber-300 border-amber-700/40',
  complete: 'bg-slate-700/40 text-slate-300 border-slate-600/40',
  cancelled: 'bg-red-900/60 text-red-300 border-red-700/40',
};

// projectStatusStyle colors a project's status badge. Each pair is at least
// 4.5:1 in both themes.
export function projectStatusStyle(status: string): string {
  return statusStyles[status] ?? statusStyles.complete;
}

export function projectStatusLabel(status: string): string {
  return status ? status.replace('_', ' ') : 'unknown';
}
