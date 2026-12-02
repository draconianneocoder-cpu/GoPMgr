// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package sysmem

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// memoryStatusEx is Win32 MEMORYSTATUSEX: two DWORDs then seven
// DWORDLONGs, 64 bytes with no padding.
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// The build fails if the layout is not the 64 bytes Windows expects.
var _ [64]byte = [unsafe.Sizeof(memoryStatusEx{})]byte{}

var globalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func read() (Info, error) {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	// The struct is a Go-allocated local whose address is passed straight
	// to the call, so it stays live and unmoved for the call's duration.
	if ok, _, err := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); ok == 0 {
		return Info{}, err
	}
	return Info{Total: m.TotalPhys, Available: m.AvailPhys, AvailableKnown: true}, nil
}
