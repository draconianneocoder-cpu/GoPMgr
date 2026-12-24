// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// agile.ErrNoWorkItem's text, which App.GetWorkItem returns for an item that
// was deleted (pinned by TestDeletedWorkItemIsReportedAsNotFound).
const NOT_FOUND_TEXT = 'agile: work item not found';

export function isWorkItemGone(err: unknown): boolean {
  return String(err) === NOT_FOUND_TEXT;
}
