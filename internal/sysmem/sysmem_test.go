// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package sysmem

import (
	"strings"
	"testing"
)

func TestParseMemAvailable(t *testing.T) {
	got, err := parseMemAvailable(strings.NewReader("MemTotal:       16303428 kB\nMemFree:         1234 kB\nMemAvailable:    8123456 kB\n"))
	if err != nil || got != 8123456*1024 {
		t.Errorf("MemAvailable = %d, %v; want %d", got, err, 8123456*1024)
	}
	for name, in := range map[string]string{
		"missing":      "MemTotal: 1 kB\n",
		"not kB":       "MemAvailable: 5 MB\n",
		"not a number": "MemAvailable: lots kB\n",
		"overflows":    "MemAvailable: 18446744073709551615 kB\n",
	} {
		if _, err := parseMemAvailable(strings.NewReader(in)); err == nil {
			t.Errorf("%s: parsed, want an error", name)
		}
	}
}

// Windows refuses memory beyond the lower of the two, whatever the other says.
func TestFreeMemoryIsTheLowerOfPhysicalAndPromised(t *testing.T) {
	const gib = 1 << 30
	for _, tc := range []struct{ physical, commit, want uint64 }{
		{6 * gib, 20 * gib, 6 * gib},
		{6 * gib, 2 * gib, 2 * gib}, // much promised to other programs, a small page file
		{6 * gib, 0, 0},
	} {
		if got := freeMemory(tc.physical, tc.commit); got != tc.want {
			t.Errorf("free %d, still to promise %d: got %d, want %d", tc.physical, tc.commit, got, tc.want)
		}
	}
}

// The real query on the machine running the tests.
func TestReadReportsInstalledMemory(t *testing.T) {
	info, err := Read()
	if !Supported {
		if err == nil {
			t.Fatal("Read succeeded where Supported is false")
		}
		t.Skipf("memory cannot be read here: %v", err)
	}
	if err != nil {
		t.Fatalf("Read failed where Supported is true: %v", err)
	}
	if info.Total < 256<<20 {
		t.Errorf("total memory = %d bytes, implausibly small", info.Total)
	}
	if info.AvailableKnown && info.Available > info.Total {
		t.Errorf("available %d is more than total %d", info.Available, info.Total)
	}
}
