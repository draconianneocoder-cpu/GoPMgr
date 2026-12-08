// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package documents

import (
	"fmt"

	"gopmgr/internal/pdfmeta"
)

// tagPDFA makes a rendered document PDF/A-2u. If tagging fails the export
// fails and no file is written or signed: every GoPMgr PDF is PDF/A-2u.
func tagPDFA(raw []byte, spec pdfmeta.XMPSpec) ([]byte, error) {
	tagged, err := pdfmeta.TagPDFA(raw, spec)
	if err != nil {
		return nil, fmt.Errorf("documents: make the PDF PDF/A-2u: %w", err)
	}
	return tagged, nil
}
