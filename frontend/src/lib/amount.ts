// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// formatAmount groups the digits of an exact decimal amount from the backend.
// It works on the text, because a number would round a large amount.
export function formatAmount(value: string): string {
  const [whole, ...fraction] = value.split('.');
  return [whole.replace(/\B(?=(\d{3})+(?!\d))/g, ','), ...fraction].join('.');
}
