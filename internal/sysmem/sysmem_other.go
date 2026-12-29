// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && (!windows || !cgo)

package sysmem

import "errors"

// Supported reports whether Read can read memory on this system. Where it
// cannot, Settings disables Measure this computer and MeasureImportCapacity
// refuses; the limit can still be set by hand. Windows is here only in a
// build without C, which checks the source but does not ship.
const Supported = false

func read() (Info, error) {
	return Info{}, errors.New("sysmem: this operating system's memory cannot be read")
}
