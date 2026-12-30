// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package sysmem

import (
	"testing"
	"testing/fstest"
)

// The layouts are those of the kernel's cgroup v2 documentation, as systemd
// and Docker make them on Ubuntu 26.04. Every figure is worked out by hand
// for a computer of 32,000 bytes with 20,000 available.
func TestAControlGroupLowersTheMemoryThatIsRead(t *testing.T) {
	const slice, scope = "sys/fs/cgroup/user.slice/", "sys/fs/cgroup/user.slice/app.scope/"
	inScope := map[string]string{"proc/self/cgroup": "0::/user.slice/app.scope\n"}
	computer := Info{Total: 32_000, Available: 20_000, AvailableKnown: true}
	for _, tc := range []struct {
		name  string
		info  Info
		files []map[string]string
		want  Info
		fails bool
	}{
		{"no control groups", computer, nil, computer, false},
		{"only the older kind", computer, []map[string]string{{"proc/self/cgroup": "5:memory:/app\n"}}, computer, false},
		{"no limit", computer, []map[string]string{inScope, {scope + "memory.max": "max\n", scope + "memory.high": "max\n", scope + "memory.current": "9000\n"}}, computer, false},
		{"its own limit", computer, []map[string]string{inScope, {scope + "memory.max": "8000\n", scope + "memory.high": "max\n", scope + "memory.current": "3000\n"}},
			Info{Total: 8000, Available: 5000, AvailableKnown: true, Limited: true}, false},
		{"a container sees its group as the root", computer, []map[string]string{{"proc/self/cgroup": "0::/\n", "sys/fs/cgroup/memory.max": "8000\n", "sys/fs/cgroup/memory.current": "3000\n"}},
			Info{Total: 8000, Available: 5000, AvailableKnown: true, Limited: true}, false},
		{"the limit of a group above, of which others use a part", computer, []map[string]string{inScope, {scope + "memory.max": "max\n", scope + "memory.current": "1000\n", slice + "memory.max": "9000\n", slice + "memory.current": "7000\n"}},
			Info{Total: 9000, Available: 2000, AvailableKnown: true, Limited: true}, false},
		{"most is allowed by one group and most is free in another", computer, []map[string]string{inScope, {scope + "memory.max": "6000\n", scope + "memory.current": "1000\n", slice + "memory.max": "9000\n", slice + "memory.current": "7000\n"}},
			Info{Total: 6000, Available: 2000, AvailableKnown: true, Limited: true}, false},
		{"where it is slowed down, below where it is ended", computer, []map[string]string{inScope, {scope + "memory.max": "8000\n", scope + "memory.high": "7000\n", scope + "memory.current": "3000\n"}},
			Info{Total: 7000, Available: 4000, AvailableKnown: true, Limited: true}, false},
		{"file contents that can be dropped are free", computer, []map[string]string{inScope, {scope + "memory.max": "8000\n", scope + "memory.current": "7500\n",
			scope + "memory.stat": "anon 1400\nfile 6100\ninactive_anon 1400\nactive_anon 0\ninactive_file 4000\nactive_file 2000\n"}},
			Info{Total: 8000, Available: 6500, AvailableKnown: true, Limited: true}, false},
		{"more used than allowed", computer, []map[string]string{inScope, {scope + "memory.high": "3000\n", scope + "memory.current": "3500\n"}},
			Info{Total: 3000, Available: 0, AvailableKnown: true, Limited: true}, false},
		{"less free on the computer than in the group", Info{Total: 32_000, Available: 1000, AvailableKnown: true}, []map[string]string{inScope, {scope + "memory.max": "8000\n", scope + "memory.current": "3000\n"}},
			Info{Total: 8000, Available: 1000, AvailableKnown: true, Limited: true}, false},
		{"the computer does not say what is free", Info{Total: 32_000}, []map[string]string{inScope, {scope + "memory.max": "8000\n", scope + "memory.current": "3000\n"}},
			Info{Total: 8000, Available: 5000, AvailableKnown: true, Limited: true}, false},
		{"a limit above what is installed", computer, []map[string]string{inScope, {scope + "memory.max": "64000\n", scope + "memory.current": "3000\n"}}, computer, false},
		{"a limit of nothing", computer, []map[string]string{inScope, {scope + "memory.high": "0\n", scope + "memory.current": "3000\n"}},
			Info{Total: 1, Available: 0, AvailableKnown: true, Limited: true}, false},
		// The caller then allows a cautious fixed amount, or less where the
		// computer has little.
		{"a limit that is not a number", computer, []map[string]string{inScope, {scope + "memory.max": "lots\n"}}, computer, true},
		{"a limit without what is used", computer, []map[string]string{inScope, {scope + "memory.max": "8000\n"}},
			Info{Total: 8000, Limited: true, Available: 8000, AvailableKnown: true}, true},
		{"neither usage nor host availability", Info{Total: 32000}, []map[string]string{inScope, {scope + "memory.max": "8000"}},
			Info{Total: 8000, Limited: true}, true},
		{"bad high with readable max", computer, []map[string]string{inScope, {scope + "memory.high": "bad", scope + "memory.max": "8000", scope + "memory.current": "2000"}},
			Info{Total: 8000, Limited: true, Available: 6000, AvailableKnown: true}, true},
		{"bad child with tighter parent", computer, []map[string]string{inScope, {scope + "memory.max": "8000", slice + "memory.high": "5000", slice + "memory.current": "4000"}},
			Info{Total: 5000, Limited: true, Available: 1000, AvailableKnown: true}, true},
		{"bad parent with tighter child", computer, []map[string]string{inScope, {scope + "memory.max": "5000", scope + "memory.current": "4000", slice + "memory.high": "bad"}},
			Info{Total: 5000, Limited: true, Available: 1000, AvailableKnown: true}, true},
		{"parent pressure without host availability", Info{Total: 32000}, []map[string]string{inScope, {scope + "memory.high": "bad", slice + "memory.max": "64000", slice + "memory.current": "63000"}},
			Info{Total: 32000, Available: 1000, AvailableKnown: true}, true},
		{"bad cache figures", computer, []map[string]string{inScope, {scope + "memory.high": "8000", scope + "memory.current": "3000", scope + "memory.stat": "active_file 500\ninactive_file bad\n"}},
			Info{Total: 8000, Limited: true, Available: 5000, AvailableKnown: true}, true},
		{"a group outside the container", computer, []map[string]string{{"proc/self/cgroup": "0::/../other\n"}}, computer, true},
	} {
		fsys := fstest.MapFS{}
		for _, files := range tc.files {
			for name, text := range files {
				fsys[name] = &fstest.MapFile{Data: []byte(text)}
			}
		}
		got, err := tc.info.within(fsys)
		if (err != nil) != tc.fails || got != tc.want {
			t.Errorf("%s: %+v, %v; want %+v, an error: %v", tc.name, got, err, tc.want, tc.fails)
		}
	}
}
