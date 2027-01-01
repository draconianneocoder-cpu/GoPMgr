// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { formatList, t } from '../../i18n/i18n.svelte';

interface Link {
  from: string;
  to: string;
  label?: string;
}

const key = (from: string, to: string, label: string) => JSON.stringify([from, to, label]);

/**
 * The links of the document whose label the last layout could not read, so
 * that the schedule counts them as FS with no lag. The backend alone decides
 * what it can read (dag.ParseLinkLabel). A label edited since then is not
 * reported until the next layout.
 */
export function unreadLinks(edges: readonly Link[], laidOut: readonly { from: string; to: string; unread_label?: string }[] | null | undefined): Set<Link> {
  const unread = new Set<string>();
  for (const e of laidOut ?? []) if (e.unread_label) unread.add(key(e.from, e.to, e.unread_label));
  // Reading every link makes the caller follow each one (MI-10).
  if (unread.size === 0) return new Set();
  return new Set(edges.filter((e) => e.label && unread.has(key(e.from, e.to, e.label))));
}

/** Names the first three links and counts all of them. */
export function unreadLinksMessage(links: Set<Link>, labelFor: (id: string) => string): string {
  const named = [...links].slice(0, 3).map((e) => `${labelFor(e.from)} → ${labelFor(e.to)} (${e.label})`);
  if (links.size > named.length) named.push('…');
  return t('chart.link.unread', { count: links.size, links: formatList(named) });
}
