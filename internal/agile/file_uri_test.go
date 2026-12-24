// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package agile

import (
	"net/url"
	"path/filepath"
	"strings"
)

// fileURI gives SQLite's address of a file. A Windows drive letter needs a
// slash before it, or it reads as the host.
func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")}).String()
}
