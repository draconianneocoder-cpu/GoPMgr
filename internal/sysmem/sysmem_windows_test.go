// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build cgo

package sysmem

import (
	"fmt"
	"os/exec"
	"testing"
)

// Windows itself, asked another way, must agree with Read. The page file and
// the address space are the wrong figures that a reading could give instead.
func TestReadAgreesWithWindows(t *testing.T) {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		`$o = Get-CimInstance Win32_OperatingSystem; "$($o.TotalVisibleMemorySize) $($o.FreePhysicalMemory) $($o.FreeVirtualMemory)"`).Output()
	if err != nil {
		t.Fatalf("asking Windows for its memory: %v", err)
	}
	var total, physical, commit uint64 // kB
	if _, err := fmt.Sscan(string(out), &total, &physical, &commit); err != nil {
		t.Fatalf("Windows answered %q: %v", out, err)
	}
	info, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Read: %+v; Windows: %d kB in all, %d kB free, %d kB still to promise", info, total, physical, commit)
	if !Supported || !info.AvailableKnown || info.Limited {
		t.Errorf("Supported %v, %+v; want memory and what is free read, and no limit", Supported, info)
	}
	if !within(info.Total, total*1024, total*1024/100) {
		t.Errorf("total = %d, Windows says %d", info.Total, total*1024)
	}
	// Other programs take and give back memory between the two readings.
	if free := min(physical, commit) * 1024; !within(info.Available, free, info.Total/8) {
		t.Errorf("available = %d, Windows says %d", info.Available, free)
	}
}

func within(a, b, by uint64) bool { return max(a, b)-min(a, b) <= by }
