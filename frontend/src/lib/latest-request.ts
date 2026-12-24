// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// latestRequest tells overlapping requests apart when their answers can
// arrive in any order. Call it once per view. Each call of the result starts
// a request and returns a check: true while no newer request has started.
export function latestRequest(): () => () => boolean {
  let newest = 0;
  return () => {
    const mine = ++newest;
    return () => mine === newest;
  };
}
