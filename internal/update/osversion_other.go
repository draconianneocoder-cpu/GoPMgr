// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin

package update

import "errors"

// osProductVersion has no meaning off macOS: validatePayload refuses a
// minimum OS version in any other platform's manifest, so it is not called.
var osProductVersion = func() (string, error) {
	return "", errors.New("not macOS")
}
