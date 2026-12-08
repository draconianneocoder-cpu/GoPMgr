// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package pdfmeta provides byte-level PDF metadata operations:
// building the canonical XMP RDF/XML packet GoPMgr claims for its
// generated PDFs, and injecting that packet into an existing PDF via
// a spec-conformant incremental update.
//
// This package is deliberately fpdf-free so it can be imported from
// both internal/documents (where the renderers live) and
// internal/export (where the file-format writers live) without
// creating a cycle. The Catalog rewrite is performed via low-level
// byte handling.
//
// What this package provides
//
//   - MakePDFA turns a rendered PDF into PDF/A-2u: it refuses one with a
//     font it does not embed, repairs the fonts go-pdf/fpdf embeds
//     (RepairFPDFFonts), then adds the XMP identifier
//     and the sRGB OutputIntent, each as an incremental update.
//   - BuildXMPPacket constructs the XMP RDF/XML packet identifying a
//     PDF as GoPMgr-generated PDF/A-2 level U.
//   - InjectXMPStream appends the packet as an incremental update,
//     adding a /Metadata reference to the Catalog dictionary.
//   - InjectPAdESSignature signs the finished PDF/A file as its last
//     incremental update.
//
// Fonts are embedded (internal/fonts, registered by every renderer, and
// checked by MakePDFA),
// the sRGB ICC profile is committed and embedded at build time
// (icc.go), and veraPDF validation runs as a release gate
// (make check-pdfa, scripts/validate-pdfa.sh).
package pdfmeta

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

// XMPSpec describes the metadata we'll claim on a generated PDF.
// Fields default to GoPMgr / gopmgr.local if left blank.
type XMPSpec struct {
	Title       string
	Subject     string
	Description string
	Author      string
	Keywords    []string
	CreateDate  time.Time
	// CreatorTool overrides the default "GoPMgr" creator label if set.
	CreatorTool string
}

// BuildXMPPacket returns the canonical XMP RDF/XML GoPMgr embeds in
// generated PDFs. The packet declares PDF/A-2 level U conformance and
// tags GoPMgr as the producer. Level U requires every character to map
// to Unicode, which RepairFPDFFonts provides for fpdf's fonts.
//
// The output is wrapped in the standard XMP packet markers so
// downstream tooling (pdfcpu, ExifTool, veraPDF) can parse it.
func BuildXMPPacket(spec XMPSpec) []byte {
	if spec.CreateDate.IsZero() {
		spec.CreateDate = time.Now().UTC()
	}
	if spec.Title == "" {
		spec.Title = "GoPMgr document"
	}
	if spec.Author == "" {
		spec.Author = "GoPMgr"
	}
	if spec.CreatorTool == "" {
		spec.CreatorTool = "GoPMgr"
	}

	var buf bytes.Buffer
	fmt.Fprintln(&buf, `<?xpacket begin="`+"\xef\xbb\xbf"+`" id="W5M0MpCehiHzreSzNTczkc9d"?>`)
	fmt.Fprintln(&buf, `<x:xmpmeta xmlns:x="adobe:ns:meta/" x:xmptk="GoPMgr">`)
	fmt.Fprintln(&buf, `  <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">`)
	fmt.Fprintln(&buf, `    <rdf:Description rdf:about=""`)
	fmt.Fprintln(&buf, `        xmlns:dc="http://purl.org/dc/elements/1.1/"`)
	fmt.Fprintln(&buf, `        xmlns:xmp="http://ns.adobe.com/xap/1.0/"`)
	fmt.Fprintln(&buf, `        xmlns:pdf="http://ns.adobe.com/pdf/1.3/"`)
	fmt.Fprintln(&buf, `        xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/">`)
	fmt.Fprintf(&buf, "      <dc:title><rdf:Alt><rdf:li xml:lang=\"x-default\">%s</rdf:li></rdf:Alt></dc:title>\n", xmlEscape(spec.Title))
	fmt.Fprintf(&buf, "      <dc:creator><rdf:Seq><rdf:li>%s</rdf:li></rdf:Seq></dc:creator>\n", xmlEscape(spec.Author))
	if spec.Description != "" {
		fmt.Fprintf(&buf, "      <dc:description><rdf:Alt><rdf:li xml:lang=\"x-default\">%s</rdf:li></rdf:Alt></dc:description>\n", xmlEscape(spec.Description))
	}
	if spec.Subject != "" {
		fmt.Fprintf(&buf, "      <dc:subject><rdf:Bag><rdf:li>%s</rdf:li></rdf:Bag></dc:subject>\n", xmlEscape(spec.Subject))
	}
	fmt.Fprintf(&buf, "      <xmp:CreateDate>%s</xmp:CreateDate>\n", spec.CreateDate.Format(time.RFC3339))
	fmt.Fprintf(&buf, "      <xmp:CreatorTool>%s</xmp:CreatorTool>\n", xmlEscape(spec.CreatorTool))
	fmt.Fprintln(&buf, `      <pdf:Producer>GoPMgr</pdf:Producer>`)
	fmt.Fprintln(&buf, `      <pdfaid:part>2</pdfaid:part>`)
	fmt.Fprintln(&buf, `      <pdfaid:conformance>U</pdfaid:conformance>`)
	fmt.Fprintln(&buf, `    </rdf:Description>`)
	fmt.Fprintln(&buf, `  </rdf:RDF>`)
	fmt.Fprintln(&buf, `</x:xmpmeta>`)
	fmt.Fprintln(&buf, `<?xpacket end="w"?>`)
	return buf.Bytes()
}

// InjectXMPStream appends an XMP metadata stream to an existing PDF
// as a PDF-spec incremental update, and updates the Catalog dictionary
// to reference the new stream via /Metadata. The original byte stream
// is preserved verbatim; modifications are appended after %%EOF.
//
// Returns the modified PDF bytes, or an error if the input is not a
// recognisable PDF structure.
func InjectXMPStream(pdfBytes []byte, xmpPacket []byte) ([]byte, error) {
	if len(pdfBytes) == 0 {
		return nil, fmt.Errorf("pdfmeta: empty PDF input")
	}
	if len(xmpPacket) == 0 {
		return nil, fmt.Errorf("pdfmeta: empty XMP packet")
	}

	xrefOffset, err := findLastStartxref(pdfBytes)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: locate startxref: %w", err)
	}

	trailerSize, catalogID, catalogGen, err := parseTrailerSizeAndRoot(pdfBytes, xrefOffset)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: parse trailer: %w", err)
	}

	catalogOriginal, err := findObjectBody(pdfBytes, catalogID, catalogGen)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: locate Catalog object: %w", err)
	}

	// This function allocates one new object ID from trailerSize
	// (metaID below) and later writes trailerSize+1 as the new /Size
	// -- see checkTrailerSizeRoom's doc comment for why trailerSize
	// alone being in range of math.MaxInt isn't enough.
	if err := checkTrailerSizeRoom(trailerSize, 1); err != nil {
		return nil, err
	}

	metaID := trailerSize
	revisedCatalog := insertMetadataReference(catalogOriginal, metaID)

	var appended bytes.Buffer
	if pdfBytes[len(pdfBytes)-1] != '\n' {
		appended.WriteByte('\n')
	}

	metaObjOffset := len(pdfBytes) + appended.Len()
	xmpStream := streamPayload(xmpPacket)

	fmt.Fprintf(&appended, "%d 0 obj\n", metaID)
	appended.WriteString("<<\n")
	fmt.Fprintf(&appended, "/Type /Metadata\n/Subtype /XML\n/Length %d\n", len(xmpStream))
	appended.WriteString(">>\nstream\n")
	appended.Write(xmpStream)
	appended.WriteByte('\n')
	appended.WriteString("endstream\nendobj\n")

	catalogObjOffset := len(pdfBytes) + appended.Len()
	fmt.Fprintf(&appended, "%d %d obj\n", catalogID, catalogGen)
	appended.Write(revisedCatalog)
	if revisedCatalog[len(revisedCatalog)-1] != '\n' {
		appended.WriteByte('\n')
	}
	appended.WriteString("endobj\n")

	newXrefOffset := len(pdfBytes) + appended.Len()

	appended.WriteString("xref\n")
	appended.WriteString("0 1\n")
	appended.WriteString("0000000000 65535 f \n")

	first, second := catalogID, metaID
	firstOff, secondOff := catalogObjOffset, metaObjOffset
	firstGen, secondGen := catalogGen, 0
	if first > second {
		first, second = second, first
		firstOff, secondOff = secondOff, firstOff
		firstGen, secondGen = secondGen, firstGen
	}
	if err := writeClassicXrefEntry(&appended, first, firstOff, firstGen); err != nil {
		return nil, fmt.Errorf("xmp xref: %w", err)
	}
	if err := writeClassicXrefEntry(&appended, second, secondOff, secondGen); err != nil {
		return nil, fmt.Errorf("xmp xref: %w", err)
	}

	appended.WriteString("trailer\n<<\n")
	fmt.Fprintf(&appended, "/Size %d\n", trailerSize+1)
	fmt.Fprintf(&appended, "/Root %d %d R\n", catalogID, catalogGen)
	fmt.Fprintf(&appended, "/Prev %d\n", xrefOffset)
	appended.WriteString(trailerIDEntry(pdfBytes, xrefOffset))
	appended.WriteString(">>\n")
	fmt.Fprintf(&appended, "startxref\n%d\n%%%%EOF\n", newXrefOffset)

	out := make([]byte, 0, len(pdfBytes)+appended.Len())
	out = append(out, pdfBytes...)
	out = append(out, appended.Bytes()...)
	return out, nil
}

// parseDigits accumulates a non-empty run of ASCII '0'-'9' bytes into a
// non-negative int, erroring instead of silently wrapping if the value
// would overflow Go's int. Every digit-run accumulator in this file
// used to do the multiply/add itself with no overflow check; a PDF
// field long enough to overflow (19-20+ digits, never seen in a
// spec-conformant field but not rejected by these functions' own
// digit-scanning loops either) would silently produce a wrong,
// possibly negative value instead of an error. Callers are responsible
// for confirming the run is non-empty first (and producing their own
// "no digit"-style error) — this function's only failure mode is
// overflow, so its error never needs translating back to a different
// meaning at the call site.
func parseDigits(digits []byte) (int, error) {
	n := 0
	for _, c := range digits {
		d := int(c - '0')
		if n > (math.MaxInt-d)/10 {
			return 0, fmt.Errorf("value %q overflows", string(digits))
		}
		n = n*10 + d
	}
	return n, nil
}

// checkTrailerSizeRoom errors out if trailerSize is too close to
// math.MaxInt for a caller to safely add newObjects new object IDs on
// top of it (trailerSize, trailerSize+1, ... trailerSize+newObjects-1)
// and then write trailerSize+newObjects as the incremental update's
// new /Size. parseDigits (the trailer's own /Size parse, upstream in
// parseTrailerSizeAndRoot) already rejects a digit run that would
// exceed math.MaxInt, but it lets math.MaxInt itself through --
// leaving trailerSize within newObjects of math.MaxInt free to
// silently wrap to a negative object ID or a negative /Size with
// err == nil. Shared by InjectXMPStream (newObjects=1),
// InjectOutputIntent, and InjectPAdESSignature (both newObjects=2)
// rather than duplicated per call site, the same way parseDigits
// itself was extracted in increment 4a after the same bug shape
// turned up at multiple sites.
func checkTrailerSizeRoom(trailerSize, newObjects int) error {
	if trailerSize > math.MaxInt-newObjects {
		return fmt.Errorf("pdfmeta: trailer /Size %d leaves no room to allocate %d new object id(s)", trailerSize, newObjects)
	}
	return nil
}

// writeClassicXrefEntry writes one classic-xref-table entry in the fixed
// 20-byte form the PDF spec requires ("nnnnnnnnnn ggggg n \n": 10 digits for
// the offset, 5 for the generation). Unlike shiftClassicXrefOffsets, which
// overwrites an existing fixed-width field with copy() and so truncates a
// too-large value, fmt.Fprintf's %010d/%05d verbs never truncate — an
// overflowing value simply widens the field past its declared width,
// shifting every entry after it and corrupting the table. The offset bound
// (~9.3GB) is unreachable for this application's inputs; the generation
// bound (99999) is reachable from a crafted /Root entry with an unusually
// large generation number, so both are guarded rather than only the
// practical one.
func writeClassicXrefEntry(w *bytes.Buffer, id, offset, gen int) error {
	if offset > 9999999999 {
		return fmt.Errorf("xref entry offset %d exceeds the classic xref format's 10-digit field width", offset)
	}
	if gen > 99999 {
		return fmt.Errorf("xref entry generation %d exceeds the classic xref format's 5-digit field width", gen)
	}
	fmt.Fprintf(w, "%d 1\n%010d %05d n \n", id, offset, gen)
	return nil
}

// findLastStartxref scans backwards from the end for the literal
// `startxref` keyword and parses the integer offset that follows.
func findLastStartxref(b []byte) (int, error) {
	const marker = "startxref"
	idx := bytes.LastIndex(b, []byte(marker))
	if idx < 0 {
		return 0, fmt.Errorf("startxref keyword not found")
	}
	i := idx + len(marker)
	for i < len(b) && (b[i] == '\n' || b[i] == '\r' || b[i] == ' ' || b[i] == '\t') {
		i++
	}
	start := i
	for i < len(b) && b[i] >= '0' && b[i] <= '9' {
		i++
	}
	if i == start {
		return 0, fmt.Errorf("no digits after startxref")
	}
	offset, err := parseDigits(b[start:i])
	if err != nil {
		return 0, fmt.Errorf("startxref offset: %w", err)
	}
	if offset <= 0 || offset >= len(b) {
		return 0, fmt.Errorf("startxref offset %d out of range", offset)
	}
	return offset, nil
}

// parseTrailerSizeAndRoot reads the trailer dictionary near the xref
// table and extracts /Size and /Root <id> <gen> R.
func parseTrailerSizeAndRoot(b []byte, xrefOffset int) (size, rootID, rootGen int, err error) {
	if xrefOffset < 0 || xrefOffset >= len(b) {
		return 0, 0, 0, fmt.Errorf("xref offset %d out of range", xrefOffset)
	}
	trailerIdx := bytes.Index(b[xrefOffset:], []byte("trailer"))
	if trailerIdx < 0 {
		return 0, 0, 0, fmt.Errorf("trailer keyword not found after xref")
	}
	absTrailer := xrefOffset + trailerIdx
	endIdx := bytes.Index(b[absTrailer:], []byte("startxref"))
	if endIdx < 0 {
		return 0, 0, 0, fmt.Errorf("startxref keyword not found after trailer")
	}
	block := b[absTrailer : absTrailer+endIdx]

	size, err = readDictInt(block, "/Size")
	if err != nil {
		return 0, 0, 0, fmt.Errorf("/Size: %w", err)
	}
	rootID, rootGen, err = readDictRef(block, "/Root")
	if err != nil {
		return 0, 0, 0, fmt.Errorf("/Root: %w", err)
	}
	return size, rootID, rootGen, nil
}

// readDictInt finds `/Key  N` inside a dict-like byte block.
func readDictInt(block []byte, key string) (int, error) {
	idx := bytes.Index(block, []byte(key))
	if idx < 0 {
		return 0, fmt.Errorf("%s not present", key)
	}
	i := idx + len(key)
	for i < len(block) && (block[i] == ' ' || block[i] == '\t' || block[i] == '\n' || block[i] == '\r') {
		i++
	}
	start := i
	for i < len(block) && block[i] >= '0' && block[i] <= '9' {
		i++
	}
	if i == start {
		return 0, fmt.Errorf("%s: no integer value", key)
	}
	n, err := parseDigits(block[start:i])
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

// readDictRef finds `/Key  <id> <gen> R` inside a dict-like byte block.
func readDictRef(block []byte, key string) (id, gen int, err error) {
	idx := bytes.Index(block, []byte(key))
	if idx < 0 {
		return 0, 0, fmt.Errorf("%s not present", key)
	}
	i := idx + len(key)
	for i < len(block) && (block[i] == ' ' || block[i] == '\t' || block[i] == '\n' || block[i] == '\r') {
		i++
	}
	start := i
	for i < len(block) && block[i] >= '0' && block[i] <= '9' {
		i++
	}
	if i == start {
		return 0, 0, fmt.Errorf("%s: no id digit", key)
	}
	id, err = parseDigits(block[start:i])
	if err != nil {
		return 0, 0, fmt.Errorf("%s: id %w", key, err)
	}
	for i < len(block) && (block[i] == ' ' || block[i] == '\t') {
		i++
	}
	start = i
	for i < len(block) && block[i] >= '0' && block[i] <= '9' {
		i++
	}
	if i == start {
		return 0, 0, fmt.Errorf("%s: no gen digit", key)
	}
	gen, err = parseDigits(block[start:i])
	if err != nil {
		return 0, 0, fmt.Errorf("%s: gen %w", key, err)
	}
	for i < len(block) && (block[i] == ' ' || block[i] == '\t') {
		i++
	}
	if i >= len(block) || block[i] != 'R' {
		return 0, 0, fmt.Errorf("%s: expected R after gen", key)
	}
	return id, gen, nil
}

// findObjectStart returns the offset just past the last `<id> <gen> obj`
// marker, which belongs to the object's latest revision. The marker must
// be preceded by start-of-file or a newline so a substring inside a
// content stream doesn't match.
func findObjectStart(b []byte, id, gen int) (int, error) {
	marker := fmt.Sprintf("%d %d obj", id, gen)
	idx := -1
	start := 0
	for {
		rel := bytes.Index(b[start:], []byte(marker))
		if rel < 0 {
			break
		}
		abs := start + rel
		if abs == 0 || b[abs-1] == '\n' || b[abs-1] == '\r' {
			idx = abs
		}
		start = abs + len(marker)
	}
	if idx < 0 {
		return 0, fmt.Errorf("object %d %d obj not found", id, gen)
	}
	return idx + len(marker), nil
}

// findObjectBody locates the body of the latest revision of an object,
// between `<id> <gen> obj` and `endobj`.
func findObjectBody(b []byte, id, gen int) ([]byte, error) {
	bodyStart, err := findObjectStart(b, id, gen)
	if err != nil {
		return nil, err
	}
	for bodyStart < len(b) && (b[bodyStart] == '\n' || b[bodyStart] == '\r') {
		bodyStart++
	}
	endIdx := bytes.Index(b[bodyStart:], []byte("endobj"))
	if endIdx < 0 {
		return nil, fmt.Errorf("endobj not found for object %d %d", id, gen)
	}
	body := b[bodyStart : bodyStart+endIdx]
	for len(body) > 0 && (body[len(body)-1] == '\n' || body[len(body)-1] == '\r' || body[len(body)-1] == ' ' || body[len(body)-1] == '\t') {
		body = body[:len(body)-1]
	}
	return body, nil
}

// insertMetadataReference returns a copy of the Catalog object body
// with `/Metadata <id> 0 R` inserted into its dictionary.
func insertMetadataReference(catalogBody []byte, metaID int) []byte {
	trimmed := catalogBody
	for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\t' || trimmed[0] == '\n' || trimmed[0] == '\r') {
		trimmed = trimmed[1:]
	}
	leadingLen := len(catalogBody) - len(trimmed)

	if len(trimmed) < 2 || trimmed[0] != '<' || trimmed[1] != '<' {
		return []byte(fmt.Sprintf("<<\n/Metadata %d 0 R\n%s\n>>", metaID, catalogBody))
	}

	if idx := bytes.Index(trimmed, []byte("/Metadata")); idx >= 0 {
		i := idx + len("/Metadata")
		for i < len(trimmed) && (trimmed[i] == ' ' || trimmed[i] == '\t') {
			i++
		}
		for i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9' {
			i++
		}
		for i < len(trimmed) && (trimmed[i] == ' ' || trimmed[i] == '\t') {
			i++
		}
		for i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9' {
			i++
		}
		for i < len(trimmed) && (trimmed[i] == ' ' || trimmed[i] == '\t') {
			i++
		}
		if i < len(trimmed) && trimmed[i] == 'R' {
			i++
			rebuilt := make([]byte, 0, len(catalogBody)+8)
			rebuilt = append(rebuilt, catalogBody[:leadingLen+idx]...)
			rebuilt = append(rebuilt, []byte(fmt.Sprintf("/Metadata %d 0 R", metaID))...)
			rebuilt = append(rebuilt, trimmed[i:]...)
			return rebuilt
		}
	}

	rebuilt := make([]byte, 0, len(catalogBody)+32)
	rebuilt = append(rebuilt, catalogBody[:leadingLen+2]...)
	rebuilt = append(rebuilt, []byte(fmt.Sprintf("\n/Metadata %d 0 R", metaID))...)
	rebuilt = append(rebuilt, catalogBody[leadingLen+2:]...)
	return rebuilt
}

// xmlEscape replaces the five XML-special characters with their entity
// equivalents. Local copy so this package has zero dependencies on
// internal/export.
func xmlEscape(s string) string {
	if len(s) == 0 {
		return s
	}
	out := make([]byte, 0, len(s))
	for _, c := range []byte(s) {
		switch c {
		case '&':
			out = append(out, []byte("&amp;")...)
		case '<':
			out = append(out, []byte("&lt;")...)
		case '>':
			out = append(out, []byte("&gt;")...)
		case '"':
			out = append(out, []byte("&quot;")...)
		case '\'':
			out = append(out, []byte("&apos;")...)
		default:
			out = append(out, c)
		}
	}
	return string(out)
}

// =============================================================================
// PDF/A OutputIntent + ICC profile support
// =============================================================================

// InjectOutputIntent appends an OutputIntent dictionary and an ICC profile
// stream to a PDF using a single PDF-spec compliant incremental update.
//
// The resulting PDF will contain a /OutputIntents array in the Catalog
// pointing to a /OutputIntent object whose /DestOutputProfile references
// an ICCBased color space stream. This is the missing piece for full
// PDF/A-2 conformance (in addition to the XMP metadata already provided
// by InjectXMPStream).
//
// iccProfile should be the raw bytes of a valid ICC profile (commonly
// sRGB IEC61966-2.1). Callers are responsible for supplying a profile
// that matches the color space used in the document (usually /DeviceRGB).
//
// The function reuses the same low-level xref/trailer machinery as
// InjectXMPStream so the two operations compose cleanly.
func InjectOutputIntent(pdfBytes []byte, iccProfile []byte) ([]byte, error) {
	if len(pdfBytes) == 0 {
		return nil, fmt.Errorf("pdfmeta: empty PDF input")
	}
	if len(iccProfile) == 0 {
		return nil, fmt.Errorf("pdfmeta: empty ICC profile")
	}

	// Locate the last xref and trailer (identical logic to XMP injection)
	xrefOffset, err := findLastStartxref(pdfBytes)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: locate startxref: %w", err)
	}

	trailerSize, catalogID, catalogGen, err := parseTrailerSizeAndRoot(pdfBytes, xrefOffset)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: parse trailer: %w", err)
	}

	catalogOriginal, err := findObjectBody(pdfBytes, catalogID, catalogGen)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: locate Catalog object: %w", err)
	}

	// This function allocates two new object IDs from trailerSize
	// (iccID/oiID below) and later writes trailerSize+2 as the new
	// /Size -- see checkTrailerSizeRoom's doc comment for why
	// trailerSize alone being within range of math.MaxInt isn't enough
	// (confirmed by direct execution with a fixture literal
	// "/Size 9223372036854775807"; see TEST_COVERAGE_LEDGER.md's
	// increment 5b entry for the full trace).
	if err := checkTrailerSizeRoom(trailerSize, 2); err != nil {
		return nil, err
	}

	// We will add two new objects in this incremental update:
	//   1. ICC profile stream object
	//   2. OutputIntent dictionary object
	//
	// Then we rewrite the Catalog to include /OutputIntents [ oiID 0 R ]

	baseLen := len(pdfBytes)
	var appended bytes.Buffer
	if pdfBytes[baseLen-1] != '\n' {
		appended.WriteByte('\n')
	}

	// --- Object 1: ICCBased color space stream ---
	iccID := trailerSize
	iccObjOffset := baseLen + appended.Len()
	iccStream := streamPayload(iccProfile)

	fmt.Fprintf(&appended, "%d 0 obj\n", iccID)
	appended.WriteString("<<\n")
	fmt.Fprintf(&appended, "  /N 3\n") // 3 components (RGB)
	appended.WriteString("  /Alternate /DeviceRGB\n")
	fmt.Fprintf(&appended, "  /Length %d\n", len(iccStream))
	appended.WriteString(">>\nstream\n")
	appended.Write(iccStream)
	appended.WriteByte('\n')
	appended.WriteString("endstream\nendobj\n")

	// --- Object 2: OutputIntent dictionary ---
	oiID := trailerSize + 1
	oiObjOffset := baseLen + appended.Len()

	fmt.Fprintf(&appended, "%d 0 obj\n", oiID)
	appended.WriteString("<<\n")
	appended.WriteString("  /Type /OutputIntent\n")
	appended.WriteString("  /S /GTS_PDFA1\n") // PDF/A-1/3 OutputIntent subtype
	appended.WriteString("  /OutputConditionIdentifier (sRGB)\n")
	appended.WriteString("  /RegistryName (http://www.color.org)\n")
	fmt.Fprintf(&appended, "  /DestOutputProfile %d 0 R\n", iccID)
	appended.WriteString(">>\nendobj\n")

	// --- Rewrite the Catalog to reference the OutputIntent ---
	// We append /OutputIntents [ oiID 0 R ] (creating the array if necessary)
	revisedCatalog := insertOutputIntentsReference(catalogOriginal, oiID)

	catalogObjOffset := baseLen + appended.Len()
	fmt.Fprintf(&appended, "%d %d obj\n", catalogID, catalogGen)
	appended.Write(revisedCatalog)
	if len(revisedCatalog) > 0 && revisedCatalog[len(revisedCatalog)-1] != '\n' {
		appended.WriteByte('\n')
	}
	appended.WriteString("endobj\n")

	// --- New xref + trailer (incremental update) ---
	newXrefOffset := baseLen + appended.Len()

	appended.WriteString("xref\n")
	appended.WriteString("0 1\n")
	appended.WriteString("0000000000 65535 f \n")

	// Order the new objects for the xref table (smaller ID first).
	//
	// iccID = trailerSize and oiID = trailerSize+1: now that
	// checkTrailerSizeRoom above guarantees trailerSize+1 doesn't
	// overflow, oiID = iccID+1 > iccID always holds (parseDigits never
	// returns a negative trailerSize either), so "first > second" below
	// is unconditionally false for these two locals. The swap is kept
	// rather than deleted -- it costs nothing and doesn't ask a reader
	// to trust that iccID/oiID stay assigned in ascending order forever.
	// Before checkTrailerSizeRoom existed, this was the branch a
	// trailerSize == math.MaxInt overflow rode in on: oiID wrapping to
	// math.MinInt flipped it to true (confirmed by direct execution
	// against a trailer with a literal "/Size 9223372036854775807",
	// which previously produced a silently corrupted PDF -- negative
	// object IDs in both the Catalog rewrite and the xref table -- with
	// err == nil).
	first, second := iccID, oiID
	firstOff, secondOff := iccObjOffset, oiObjOffset
	firstGen, secondGen := 0, 0
	if first > second {
		first, second = second, first
		firstOff, secondOff = secondOff, firstOff
	}
	if err := writeClassicXrefEntry(&appended, first, firstOff, firstGen); err != nil {
		return nil, fmt.Errorf("output intent xref: %w", err)
	}
	if err := writeClassicXrefEntry(&appended, second, secondOff, secondGen); err != nil {
		return nil, fmt.Errorf("output intent xref: %w", err)
	}

	// Also rewrite the Catalog (it already existed, so we need an entry for it too)
	// The Catalog is being overwritten in place in the incremental sense.
	// We must include it in the xref as well.
	if err := writeClassicXrefEntry(&appended, catalogID, catalogObjOffset, catalogGen); err != nil {
		return nil, fmt.Errorf("output intent xref: %w", err)
	}

	appended.WriteString("trailer\n<<\n")
	fmt.Fprintf(&appended, "/Size %d\n", trailerSize+2) // we added two objects
	fmt.Fprintf(&appended, "/Root %d %d R\n", catalogID, catalogGen)
	fmt.Fprintf(&appended, "/Prev %d\n", xrefOffset)
	appended.WriteString(trailerIDEntry(pdfBytes, xrefOffset))
	appended.WriteString(">>\n")
	fmt.Fprintf(&appended, "startxref\n%d\n%%%%EOF\n", newXrefOffset)

	out := make([]byte, 0, baseLen+appended.Len())
	out = append(out, pdfBytes...)
	out = append(out, appended.Bytes()...)
	return out, nil
}

// insertOutputIntentsReference is the OutputIntent analogue of
// insertMetadataReference. It injects or replaces the /OutputIntents
// entry in the Catalog dictionary so that it points at the new
// OutputIntent object.
func insertOutputIntentsReference(catalogBody []byte, oiID int) []byte {
	trimmed := catalogBody
	for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\t' || trimmed[0] == '\n' || trimmed[0] == '\r') {
		trimmed = trimmed[1:]
	}
	leadingLen := len(catalogBody) - len(trimmed)

	if len(trimmed) < 2 || trimmed[0] != '<' || trimmed[1] != '<' {
		return []byte(fmt.Sprintf("<<\n/OutputIntents [ %d 0 R ]\n%s\n>>", oiID, catalogBody))
	}

	// If /OutputIntents already exists, replace its value (simple case)
	if idx := bytes.Index(trimmed, []byte("/OutputIntents")); idx >= 0 {
		// For simplicity in the first implementation we just overwrite the
		// value after the key. A more robust version would parse the array.
		i := idx + len("/OutputIntents")
		for i < len(trimmed) && (trimmed[i] == ' ' || trimmed[i] == '\t') {
			i++
		}
		// Skip over existing array content until we find the next key or >>
		end := i
		depth := 0
		for end < len(trimmed) {
			if trimmed[end] == '[' {
				depth++
			} else if trimmed[end] == ']' {
				depth--
				if depth == 0 {
					end++
					break
				}
			} else if depth == 0 && (trimmed[end] == '/' || (trimmed[end] == '>' && end+1 < len(trimmed) && trimmed[end+1] == '>')) {
				break
			}
			end++
		}
		rebuilt := make([]byte, 0, len(catalogBody)+32)
		rebuilt = append(rebuilt, catalogBody[:leadingLen+idx]...)
		rebuilt = append(rebuilt, []byte(fmt.Sprintf("/OutputIntents [ %d 0 R ]", oiID))...)
		rebuilt = append(rebuilt, trimmed[end:]...)
		return rebuilt
	}

	// Insert a fresh /OutputIntents entry after the opening <<
	rebuilt := make([]byte, 0, len(catalogBody)+64)
	rebuilt = append(rebuilt, catalogBody[:leadingLen+2]...)
	rebuilt = append(rebuilt, []byte(fmt.Sprintf("\n/OutputIntents [ %d 0 R ]", oiID))...)
	rebuilt = append(rebuilt, catalogBody[leadingLen+2:]...)
	return rebuilt
}

// MakePDFA turns a rendered PDF into PDF/A-2u in four steps: it adds the
// binary header comment, refuses a PDF with a font it does not embed
// (checkFontsEmbedded) and repairs fpdf's embedded fonts (RepairFPDFFonts),
// then appends the XMP identifier and the OutputIntent with its ICC
// profile. Any PAdES signature must be applied afterwards, as the final
// mutation.
//
// This is the entry point for renderers that want archival output; most
// call TagPDFA, which supplies the embedded sRGB profile.
func MakePDFA(pdfBytes []byte, spec XMPSpec, iccProfile []byte) ([]byte, error) {
	base, err := ensureBinaryHeaderComment(pdfBytes)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: binary header comment: %w", err)
	}

	if err := checkFontsEmbedded(base); err != nil {
		return nil, err
	}

	base, err = RepairFPDFFonts(base)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: font repair: %w", err)
	}

	// Then inject XMP (one incremental update)
	withXMP, err := InjectXMPStream(base, BuildXMPPacket(spec))
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: xmp injection: %w", err)
	}

	// Then inject OutputIntent (second incremental update on the result)
	withOI, err := InjectOutputIntent(withXMP, iccProfile)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: outputintent injection: %w", err)
	}
	return withOI, nil
}

// TagPDFA applies MakePDFA with the embedded sRGB profile. When tagging
// fails it returns no PDF, only the error: GoPMgr's PDFs are PDF/A-2u, so
// an export that cannot be made one fails rather than writing (or signing)
// an untagged file.
func TagPDFA(pdfBytes []byte, spec XMPSpec) ([]byte, error) {
	tagged, err := MakePDFA(pdfBytes, spec, DefaultICCProfile())
	if err != nil {
		return nil, err
	}
	return tagged, nil
}

func streamPayload(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	if data[len(data)-1] != '\n' && data[len(data)-1] != '\r' {
		return data
	}
	return append([]byte(nil), data...)
}

func trailerIDEntry(pdfBytes []byte, xrefOffset int) string {
	if id, ok := readTrailerIDValue(pdfBytes, xrefOffset); ok {
		return fmt.Sprintf("/ID %s\n", id)
	}
	sum := sha256.Sum256(pdfBytes)
	id := fmt.Sprintf("%x", sum[:16])
	return fmt.Sprintf("/ID [<%s> <%s>]\n", id, id)
}

func readTrailerIDValue(b []byte, xrefOffset int) (string, bool) {
	if xrefOffset < 0 || xrefOffset >= len(b) {
		return "", false
	}
	trailerIdx := bytes.Index(b[xrefOffset:], []byte("trailer"))
	if trailerIdx < 0 {
		return "", false
	}
	absTrailer := xrefOffset + trailerIdx
	endIdx := bytes.Index(b[absTrailer:], []byte("startxref"))
	if endIdx < 0 {
		return "", false
	}
	block := b[absTrailer : absTrailer+endIdx]
	idx := bytes.Index(block, []byte("/ID"))
	if idx < 0 {
		return "", false
	}
	i := idx + len("/ID")
	for i < len(block) && (block[i] == ' ' || block[i] == '\t' || block[i] == '\n' || block[i] == '\r') {
		i++
	}
	if i >= len(block) || block[i] != '[' {
		return "", false
	}
	start := i
	for i < len(block) && block[i] != ']' {
		i++
	}
	if i >= len(block) {
		return "", false
	}
	return string(block[start : i+1]), true
}

func ensureBinaryHeaderComment(pdfBytes []byte) ([]byte, error) {
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		return nil, fmt.Errorf("missing PDF header")
	}
	headerEnd := bytes.IndexByte(pdfBytes, '\n')
	if headerEnd < 0 {
		return nil, fmt.Errorf("PDF header line is unterminated")
	}
	nextLine := pdfBytes[headerEnd+1:]
	if hasBinaryHeaderComment(nextLine) {
		return pdfBytes, nil
	}

	comment := []byte("%\xe2\xe3\xcf\xd3\n")
	xrefOffset, err := findLastStartxref(pdfBytes)
	if err != nil {
		return nil, err
	}

	out := make([]byte, 0, len(pdfBytes)+len(comment))
	out = append(out, pdfBytes[:headerEnd+1]...)
	out = append(out, comment...)
	out = append(out, pdfBytes[headerEnd+1:]...)

	newXrefOffset := xrefOffset + len(comment)
	if err := shiftClassicXrefOffsets(out, newXrefOffset, len(comment)); err != nil {
		return nil, err
	}
	out, err = replaceStartxrefValue(out, newXrefOffset)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func hasBinaryHeaderComment(line []byte) bool {
	if len(line) < 6 || line[0] != '%' {
		return false
	}
	for i := 1; i <= 4; i++ {
		if line[i] <= 127 {
			return false
		}
	}
	return line[5] == '\n' || line[5] == '\r'
}

// shiftClassicXrefOffsets rewrites pdfBytes in place as it walks the
// xref entries. On error the buffer may already be partially
// rewritten (entries before the failure point shifted, entries at and
// after it not) and must be discarded by the caller rather than
// reused — ensureBinaryHeaderComment, its only caller, does this by
// construction (it only returns `out` on the nil-error path).
func shiftClassicXrefOffsets(pdfBytes []byte, xrefOffset, delta int) error {
	if xrefOffset < 0 || xrefOffset >= len(pdfBytes) || !bytes.HasPrefix(pdfBytes[xrefOffset:], []byte("xref")) {
		return fmt.Errorf("xref offset %d does not point to classic xref", xrefOffset)
	}
	pos := xrefOffset + len("xref")
	pos = skipLineEOL(pdfBytes, pos)
	for pos < len(pdfBytes) {
		lineStart := pos
		lineEnd := bytes.IndexByte(pdfBytes[lineStart:], '\n')
		if lineEnd < 0 {
			return fmt.Errorf("unterminated xref line")
		}
		lineEnd += lineStart
		line := bytes.TrimSpace(pdfBytes[lineStart:lineEnd])
		pos = lineEnd + 1
		if bytes.Equal(line, []byte("trailer")) {
			return nil
		}
		fields := bytes.Fields(line)
		if len(fields) != 2 {
			return fmt.Errorf("malformed xref subsection header %q", string(line))
		}
		count, err := parsePositiveDecimal(fields[1])
		if err != nil {
			return fmt.Errorf("xref subsection count: %w", err)
		}
		for i := 0; i < count; i++ {
			entryStart := pos
			entryEnd := bytes.IndexByte(pdfBytes[entryStart:], '\n')
			if entryEnd < 0 {
				return fmt.Errorf("unterminated xref entry")
			}
			entryEnd += entryStart
			entry := pdfBytes[entryStart:entryEnd]
			if len(entry) >= 18 && entry[17] == 'n' {
				oldOff, err := parsePositiveDecimal(entry[:10])
				if err != nil {
					return fmt.Errorf("xref entry offset: %w", err)
				}
				// Classic xref entries reserve exactly 10 decimal digits
				// for the offset (PDF spec, 7.5.4). copy() into that
				// fixed-width slice would silently truncate a wider
				// %010d result, corrupting the offset instead of
				// failing loudly, so the shifted value must be checked
				// against the field's max representable value first.
				newOff := oldOff + delta
				if newOff > 9999999999 {
					return fmt.Errorf("xref entry offset %d exceeds the classic xref format's 10-digit field width after shifting by %d", newOff, delta)
				}
				copy(pdfBytes[entryStart:entryStart+10], []byte(fmt.Sprintf("%010d", newOff)))
			}
			pos = entryEnd + 1
		}
	}
	return fmt.Errorf("xref trailer not found")
}

func skipLineEOL(b []byte, pos int) int {
	for pos < len(b) && (b[pos] == '\r' || b[pos] == '\n') {
		pos++
	}
	return pos
}

func parsePositiveDecimal(b []byte) (int, error) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return 0, fmt.Errorf("empty decimal")
	}
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid decimal %q", string(b))
		}
	}
	n, err := parseDigits(b)
	if err != nil {
		return 0, fmt.Errorf("decimal %q: %w", string(b), err)
	}
	return n, nil
}

func replaceStartxrefValue(pdfBytes []byte, xrefOffset int) ([]byte, error) {
	marker := []byte("startxref")
	idx := bytes.LastIndex(pdfBytes, marker)
	if idx < 0 {
		return nil, fmt.Errorf("startxref keyword not found")
	}
	i := idx + len(marker)
	for i < len(pdfBytes) && (pdfBytes[i] == ' ' || pdfBytes[i] == '\t' || pdfBytes[i] == '\n' || pdfBytes[i] == '\r') {
		i++
	}
	start := i
	for i < len(pdfBytes) && pdfBytes[i] >= '0' && pdfBytes[i] <= '9' {
		i++
	}
	if i == start {
		return nil, fmt.Errorf("startxref value missing")
	}
	replacement := []byte(fmt.Sprintf("%d", xrefOffset))
	out := make([]byte, 0, len(pdfBytes)-i+start+len(replacement))
	out = append(out, pdfBytes[:start]...)
	out = append(out, replacement...)
	out = append(out, pdfBytes[i:]...)
	return out, nil
}

// =============================================================================
// Real PAdES signature embedding
// =============================================================================

// InjectPAdESSignature builds a proper PAdES signature structure
// (incremental update with /Sig dictionary, /ByteRange, and /Contents)
// and signs the *exact* byte ranges.
//
// The caller provides a signing function that will be called with the
// concatenation of the two ByteRange segments. The returned bytes must
// be a CMS/PKCS#7 detached signature over that data.
//
// This produces a fully correct /ByteRange and signature for the final PDF.
func InjectPAdESSignature(pdfBytes []byte, signRanges func([]byte) ([]byte, error)) ([]byte, error) {
	if len(pdfBytes) == 0 {
		return nil, fmt.Errorf("pdfmeta: empty PDF for signing")
	}
	if signRanges == nil {
		return nil, fmt.Errorf("pdfmeta: signRanges callback required")
	}

	// PAdES-T adds a TSA token and usually its certificate chain to the CMS
	// unsigned attributes. Reserve 32 KiB so the timestamped form fits without
	// changing the already-signed ByteRange layout.
	const padesContentsCapacityBytes = 32 * 1024
	const placeholderHexLen = padesContentsCapacityBytes * 2
	const byteRangePlaceholderLen = 96

	// Locate trailer and Catalog of the *original* PDF
	xrefOffset, err := findLastStartxref(pdfBytes)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: locate startxref: %w", err)
	}
	trailerSize, catalogID, catalogGen, err := parseTrailerSizeAndRoot(pdfBytes, xrefOffset)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: parse trailer: %w", err)
	}
	catalogOriginal, err := findObjectBody(pdfBytes, catalogID, catalogGen)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: locate Catalog: %w", err)
	}

	// This function allocates two new object IDs from trailerSize
	// (sigID/fieldID below) and later writes trailerSize+2 as the new
	// /Size -- see checkTrailerSizeRoom's doc comment for why
	// trailerSize alone being in range of math.MaxInt isn't enough.
	if err := checkTrailerSizeRoom(trailerSize, 2); err != nil {
		return nil, err
	}

	base := len(pdfBytes)
	var appended bytes.Buffer
	if pdfBytes[base-1] != '\n' {
		appended.WriteByte('\n')
	}

	// === Write Signature Dictionary with placeholder Contents and ByteRange ===
	sigID := trailerSize
	sigObjOffset := base + appended.Len()

	fmt.Fprintf(&appended, "%d 0 obj\n", sigID)
	appended.WriteString("<<\n")
	appended.WriteString("  /Type /Sig\n")
	appended.WriteString("  /Filter /Adobe.PPKLite\n")
	appended.WriteString("  /SubFilter /ETSI.CAdES.detached\n")
	fmt.Fprintf(&appended, "  /M (%s)\n", pdfDateUTC(time.Now()))
	// Large zero placeholder for Contents
	fmt.Fprintf(&appended, "  /Contents <%s>\n", bytes.Repeat([]byte("00"), placeholderHexLen/2))
	fmt.Fprintf(&appended, "  /ByteRange [%s]\n", bytes.Repeat([]byte(" "), byteRangePlaceholderLen))
	appended.WriteString("  /Name (GoPMgr Digital Signature)\n")
	appended.WriteString(">>\nendobj\n")

	// === Signature Field ===
	fieldID := trailerSize + 1
	fieldObjOffset := base + appended.Len()

	fmt.Fprintf(&appended, "%d 0 obj\n", fieldID)
	appended.WriteString("<<\n")
	appended.WriteString("  /Type /Annot\n")
	appended.WriteString("  /Subtype /Widget\n")
	appended.WriteString("  /Rect [0 0 0 0]\n")
	appended.WriteString("  /FT /Sig\n")
	fmt.Fprintf(&appended, "  /T (Signature%d)\n", sigID)
	fmt.Fprintf(&appended, "  /V %d 0 R\n", sigID)
	appended.WriteString("  /F 4\n")
	appended.WriteString(">>\nendobj\n")

	// === Updated Catalog / AcroForm references ===
	// The signature widget must be reachable through the document AcroForm.
	// If the PDF already has one, merge the field instead of creating an
	// orphan widget that validators cannot discover from the form tree.
	revisedCatalog, extraRewrites, err := signatureFieldReferenceRewrites(pdfBytes, catalogOriginal, fieldID)
	if err != nil {
		return nil, err
	}
	catalogObjOffset := base + appended.Len()
	fmt.Fprintf(&appended, "%d %d obj\n", catalogID, catalogGen)
	appended.Write(revisedCatalog)
	if len(revisedCatalog) > 0 && revisedCatalog[len(revisedCatalog)-1] != '\n' {
		appended.WriteByte('\n')
	}
	appended.WriteString("endobj\n")

	rewriteOffsets := make([]int, len(extraRewrites))
	for i, rewrite := range extraRewrites {
		rewriteOffsets[i] = base + appended.Len()
		fmt.Fprintf(&appended, "%d %d obj\n", rewrite.id, rewrite.gen)
		appended.Write(rewrite.body)
		if len(rewrite.body) > 0 && rewrite.body[len(rewrite.body)-1] != '\n' {
			appended.WriteByte('\n')
		}
		appended.WriteString("endobj\n")
	}

	// === xref + trailer ===
	newXrefOffset := base + appended.Len()
	appended.WriteString("xref\n0 1\n0000000000 65535 f \n")

	ids := []int{catalogID, sigID, fieldID}
	offsets := []int{catalogObjOffset, sigObjOffset, fieldObjOffset}
	gens := []int{catalogGen, 0, 0}
	for i, rewrite := range extraRewrites {
		ids = append(ids, rewrite.id)
		offsets = append(offsets, rewriteOffsets[i])
		gens = append(gens, rewrite.gen)
	}
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
				offsets[i], offsets[j] = offsets[j], offsets[i]
				gens[i], gens[j] = gens[j], gens[i]
			}
		}
	}
	for i := 0; i < len(ids); i++ {
		if err := writeClassicXrefEntry(&appended, ids[i], offsets[i], gens[i]); err != nil {
			return nil, fmt.Errorf("signature xref: %w", err)
		}
	}
	appended.WriteString("trailer\n<<\n")
	fmt.Fprintf(&appended, "/Size %d\n", trailerSize+2)
	fmt.Fprintf(&appended, "/Root %d %d R\n", catalogID, catalogGen)
	fmt.Fprintf(&appended, "/Prev %d\n", xrefOffset)
	// PDF/A (ISO 19005-2, 6.1.3) requires /ID in the last trailer, so a
	// signed PDF/A file must keep the identifier of the file it signs.
	appended.WriteString(trailerIDEntry(pdfBytes, xrefOffset))
	appended.WriteString(">>\n")
	fmt.Fprintf(&appended, "startxref\n%d\n%%%%EOF\n", newXrefOffset)

	// Final file (with zero placeholder)
	out := make([]byte, 0, base+appended.Len())
	out = append(out, pdfBytes...)
	out = append(out, appended.Bytes()...)

	// === Find exact position of the Contents hex value in the final file ===
	//
	// The five guards below (through the ByteRange-malformed check) are
	// unreachable — and one is provably impossible — through any input to
	// this function, not merely hard to construct a fixture for. They are
	// kept anyway as defense-in-depth: each checks an invariant this same
	// function establishes a few lines earlier, and a future edit to
	// placeholderHexLen, byteRangePlaceholderLen, or the write order above
	// could silently violate that invariant and corrupt a signed
	// document's declared byte range without them. Coverage gap disclosed
	// in TEST_COVERAGE_LEDGER.md rather than forced via an unrealistic
	// fixture or removed as dead code.
	contentsTag := []byte("/Contents <")
	tagIdx := bytes.Index(out[sigObjOffset:], contentsTag)
	if tagIdx < 0 {
		// Unreachable: contentsTag is written unconditionally by the
		// "/Contents <...>" Fprintf above, with no branch in between.
		return nil, fmt.Errorf("pdfmeta: could not locate /Contents in signature dictionary")
	}
	contentsHexStart := sigObjOffset + tagIdx + len(contentsTag)
	contentsHexEnd := contentsHexStart + placeholderHexLen
	if contentsHexEnd >= len(out) || out[contentsHexEnd] != '>' {
		// Unreachable (both the fallback lookup and its own error path):
		// bytes.Repeat writes exactly placeholderHexLen bytes followed by
		// '>', so contentsHexEnd always lands on the real '>' already.
		closeRel := bytes.IndexByte(out[contentsHexStart:], '>')
		if closeRel < 0 {
			return nil, fmt.Errorf("pdfmeta: could not locate closing /Contents delimiter")
		}
		contentsHexEnd = contentsHexStart + closeRel
	}
	contentsStart := contentsHexStart - 1 // the opening '<'
	contentsEnd := contentsHexEnd + 1     // just after the closing '>'

	// === Build correct ByteRange ===
	// Range 1: 0 .. contentsStart-1 (up to but not including the first '<')
	// Range 2: contentsEnd .. end of file (after the closing '>')
	byteRange := fmt.Sprintf("0 %d %d %d", contentsStart, contentsEnd, len(out)-contentsEnd)
	if len(byteRange) > byteRangePlaceholderLen {
		// Provably impossible, not just unreachable: even three
		// max-int64 (19-digit) offsets formatted into "0 %d %d %d" total
		// at most 61 characters, under byteRangePlaceholderLen (96).
		return nil, fmt.Errorf("pdfmeta: ByteRange too large for placeholder")
	}

	// Patch ByteRange into the signature dictionary
	brTag := []byte("/ByteRange [")
	brIdx := bytes.Index(out[sigObjOffset:], brTag)
	if brIdx < 0 {
		// Unreachable: brTag is written unconditionally by the
		// "/ByteRange [...]" Fprintf above, with no branch in between.
		return nil, fmt.Errorf("pdfmeta: could not locate /ByteRange in signature dictionary")
	}
	brValueStart := sigObjOffset + brIdx + len(brTag)
	brValueEnd := brValueStart + byteRangePlaceholderLen
	if brValueEnd >= len(out) || out[brValueEnd] != ']' {
		// Unreachable: the placeholder is exactly byteRangePlaceholderLen
		// spaces followed by ']', written unconditionally above.
		return nil, fmt.Errorf("pdfmeta: ByteRange placeholder malformed")
	}
	copy(out[brValueStart:brValueEnd], bytes.Repeat([]byte(" "), byteRangePlaceholderLen))
	copy(out[brValueStart:], []byte(byteRange))

	// === Compute the data to be signed (the two ranges) ===
	range1 := out[0:contentsStart]
	range2 := out[contentsEnd:]
	toSign := make([]byte, 0, len(range1)+len(range2))
	toSign = append(toSign, range1...)
	toSign = append(toSign, range2...)

	// Sign the exact ranges
	cmsSignature, err := signRanges(toSign)
	if err != nil {
		return nil, fmt.Errorf("pdfmeta: range signing failed: %w", err)
	}

	if len(cmsSignature)*2 > placeholderHexLen {
		return nil, fmt.Errorf("pdfmeta: produced CMS signature too large for placeholder")
	}

	// Build the real hex for Contents (right-padded with 0s)
	realContents := make([]byte, placeholderHexLen)
	hexEncodeTo(cmsSignature, realContents)
	for i := len(cmsSignature) * 2; i < placeholderHexLen; i++ {
		realContents[i] = '0'
	}

	// Overwrite the placeholder Contents with the real signature
	copy(out[contentsHexStart:], realContents)

	return out, nil
}

func pdfDateUTC(t time.Time) string {
	return t.UTC().Format("D:20060102150405Z")
}

// hexEncodeTo writes the hex representation of src into dst (must be large enough).
func hexEncodeTo(src, dst []byte) {
	const hex = "0123456789abcdef"
	for i, b := range src {
		dst[i*2] = hex[b>>4]
		dst[i*2+1] = hex[b&0x0f]
	}
}

type objectRewrite struct {
	id   int
	gen  int
	body []byte
}

// signatureFieldReferenceRewrites adds the signature widget to the document's
// AcroForm. Existing direct AcroForm dictionaries are merged in the rewritten
// Catalog. Existing indirect AcroForm dictionaries are rewritten as their own
// incremental-update object so existing form fields remain intact.
func signatureFieldReferenceRewrites(pdfBytes, catalogBody []byte, fieldID int) ([]byte, []objectRewrite, error) {
	trimmed := bytes.TrimLeft(catalogBody, " \t\n\r")
	if len(trimmed) < 2 || trimmed[0] != '<' || trimmed[1] != '<' {
		return []byte(fmt.Sprintf("<<\n/AcroForm << /Fields [ %d 0 R ] /SigFlags 3 >>\n%s\n>>", fieldID, catalogBody)), nil, nil
	}
	leadingLen := len(catalogBody) - len(trimmed)

	acroIdx := bytes.Index(trimmed, []byte("/AcroForm"))
	if acroIdx < 0 {
		rebuilt := make([]byte, 0, len(catalogBody)+128)
		rebuilt = append(rebuilt, catalogBody[:leadingLen+2]...)
		rebuilt = append(rebuilt, []byte(fmt.Sprintf("\n/AcroForm << /Fields [ %d 0 R ] /SigFlags 3 >>", fieldID))...)
		rebuilt = append(rebuilt, catalogBody[leadingLen+2:]...)
		return rebuilt, nil, nil
	}

	valueStart := acroIdx + len("/AcroForm")
	valueStart = skipPDFWhitespace(trimmed, valueStart)
	if valueStart >= len(trimmed) {
		return nil, nil, fmt.Errorf("pdfmeta: malformed /AcroForm entry")
	}

	if valueStart+1 < len(trimmed) && trimmed[valueStart] == '<' && trimmed[valueStart+1] == '<' {
		valueEnd, err := findDictionaryEnd(trimmed, valueStart)
		if err != nil {
			return nil, nil, fmt.Errorf("pdfmeta: parse direct /AcroForm: %w", err)
		}
		merged, err := mergeSignatureFieldIntoAcroForm(trimmed[valueStart:valueEnd], fieldID)
		if err != nil {
			return nil, nil, fmt.Errorf("pdfmeta: merge direct /AcroForm: %w", err)
		}
		rebuilt := make([]byte, 0, len(catalogBody)+len(merged)+32)
		rebuilt = append(rebuilt, catalogBody[:leadingLen+valueStart]...)
		rebuilt = append(rebuilt, merged...)
		rebuilt = append(rebuilt, trimmed[valueEnd:]...)
		return rebuilt, nil, nil
	}

	acroID, acroGen, err := readRefAt(trimmed, valueStart, "/AcroForm")
	if err != nil {
		return nil, nil, fmt.Errorf("pdfmeta: unsupported /AcroForm entry: %w", err)
	}
	acroBody, err := findObjectBody(pdfBytes, acroID, acroGen)
	if err != nil {
		return nil, nil, fmt.Errorf("pdfmeta: locate AcroForm object: %w", err)
	}
	merged, err := mergeSignatureFieldIntoAcroForm(acroBody, fieldID)
	if err != nil {
		return nil, nil, fmt.Errorf("pdfmeta: merge indirect /AcroForm: %w", err)
	}
	return catalogBody, []objectRewrite{{id: acroID, gen: acroGen, body: merged}}, nil
}

func mergeSignatureFieldIntoAcroForm(acroFormBody []byte, fieldID int) ([]byte, error) {
	withField, err := appendSignatureFieldToFields(acroFormBody, fieldID)
	if err != nil {
		return nil, err
	}
	return ensureSignatureFieldFlags(withField)
}

func appendSignatureFieldToFields(acroFormBody []byte, fieldID int) ([]byte, error) {
	trimmed := bytes.TrimLeft(acroFormBody, " \t\n\r")
	if len(trimmed) < 2 || trimmed[0] != '<' || trimmed[1] != '<' {
		return nil, fmt.Errorf("AcroForm is not a direct dictionary")
	}
	leadingLen := len(acroFormBody) - len(trimmed)

	fieldsIdx := bytes.Index(trimmed, []byte("/Fields"))
	if fieldsIdx < 0 {
		rebuilt := make([]byte, 0, len(acroFormBody)+32)
		rebuilt = append(rebuilt, acroFormBody[:leadingLen+2]...)
		rebuilt = append(rebuilt, []byte(fmt.Sprintf("\n/Fields [ %d 0 R ]", fieldID))...)
		rebuilt = append(rebuilt, acroFormBody[leadingLen+2:]...)
		return rebuilt, nil
	}

	valueStart := fieldsIdx + len("/Fields")
	valueStart = skipPDFWhitespace(trimmed, valueStart)
	if valueStart >= len(trimmed) || trimmed[valueStart] != '[' {
		return nil, fmt.Errorf("AcroForm /Fields is not a direct array")
	}
	valueEnd, err := findArrayEnd(trimmed, valueStart)
	if err != nil {
		return nil, fmt.Errorf("parse AcroForm /Fields: %w", err)
	}
	closingBracket := valueEnd - 1
	insertAt := closingBracket
	for insertAt > valueStart+1 && isPDFWhitespace(trimmed[insertAt-1]) {
		insertAt--
	}
	rebuilt := make([]byte, 0, len(acroFormBody)+16)
	rebuilt = append(rebuilt, acroFormBody[:leadingLen+insertAt]...)
	rebuilt = append(rebuilt, []byte(fmt.Sprintf(" %d 0 R ", fieldID))...)
	rebuilt = append(rebuilt, trimmed[closingBracket:]...)
	return rebuilt, nil
}

func ensureSignatureFieldFlags(acroFormBody []byte) ([]byte, error) {
	trimmed := bytes.TrimLeft(acroFormBody, " \t\n\r")
	if len(trimmed) < 2 || trimmed[0] != '<' || trimmed[1] != '<' {
		return nil, fmt.Errorf("AcroForm is not a direct dictionary")
	}
	leadingLen := len(acroFormBody) - len(trimmed)

	flagsIdx := bytes.Index(trimmed, []byte("/SigFlags"))
	if flagsIdx < 0 {
		rebuilt := make([]byte, 0, len(acroFormBody)+16)
		rebuilt = append(rebuilt, acroFormBody[:leadingLen+2]...)
		rebuilt = append(rebuilt, []byte("\n/SigFlags 3")...)
		rebuilt = append(rebuilt, acroFormBody[leadingLen+2:]...)
		return rebuilt, nil
	}

	valueStart := flagsIdx + len("/SigFlags")
	valueStart = skipPDFWhitespace(trimmed, valueStart)
	valueEnd := valueStart
	for valueEnd < len(trimmed) && trimmed[valueEnd] >= '0' && trimmed[valueEnd] <= '9' {
		valueEnd++
	}
	if valueEnd == valueStart {
		return nil, fmt.Errorf("AcroForm /SigFlags is not an integer")
	}
	flags, err := parseDigits(trimmed[valueStart:valueEnd])
	if err != nil {
		return nil, fmt.Errorf("AcroForm /SigFlags: %w", err)
	}
	flags |= 3

	rebuilt := make([]byte, 0, len(acroFormBody)+4)
	rebuilt = append(rebuilt, acroFormBody[:leadingLen+flagsIdx]...)
	rebuilt = append(rebuilt, []byte(fmt.Sprintf("/SigFlags %d", flags))...)
	rebuilt = append(rebuilt, trimmed[valueEnd:]...)
	return rebuilt, nil
}

func skipPDFWhitespace(b []byte, i int) int {
	for i < len(b) && isPDFWhitespace(b[i]) {
		i++
	}
	return i
}

func isPDFWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func readRefAt(block []byte, i int, key string) (id, gen int, err error) {
	start := i
	for i < len(block) && block[i] >= '0' && block[i] <= '9' {
		i++
	}
	if i == start {
		return 0, 0, fmt.Errorf("%s: no id digit", key)
	}
	id, err = parseDigits(block[start:i])
	if err != nil {
		return 0, 0, fmt.Errorf("%s: id %w", key, err)
	}
	i = skipPDFWhitespace(block, i)
	start = i
	for i < len(block) && block[i] >= '0' && block[i] <= '9' {
		i++
	}
	if i == start {
		return 0, 0, fmt.Errorf("%s: no gen digit", key)
	}
	gen, err = parseDigits(block[start:i])
	if err != nil {
		return 0, 0, fmt.Errorf("%s: gen %w", key, err)
	}
	i = skipPDFWhitespace(block, i)
	if i >= len(block) || block[i] != 'R' {
		return 0, 0, fmt.Errorf("%s: expected R after gen", key)
	}
	return id, gen, nil
}

func findDictionaryEnd(b []byte, start int) (int, error) {
	if start+1 >= len(b) || b[start] != '<' || b[start+1] != '<' {
		return 0, fmt.Errorf("dictionary does not start with <<")
	}
	depth := 0
	for i := start; i+1 < len(b); i++ {
		if b[i] == '<' && b[i+1] == '<' {
			depth++
			i++
			continue
		}
		if b[i] == '>' && b[i+1] == '>' {
			depth--
			i++
			if depth == 0 {
				return i + 1, nil
			}
		}
	}
	return 0, fmt.Errorf("unterminated dictionary")
}

func findArrayEnd(b []byte, start int) (int, error) {
	if start >= len(b) || b[start] != '[' {
		return 0, fmt.Errorf("array does not start with [")
	}
	depth := 0
	for i := start; i < len(b); i++ {
		switch b[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i + 1, nil
			}
		}
	}
	return 0, fmt.Errorf("unterminated array")
}

// ApplyPDFAMetadata sets the standard PDF metadata fields on a fpdf
// instance in a way that is friendly to PDF/A (Title, Author, Subject,
// Creator, Keywords). It is safe to call with a nil pdf.
//
// This is the canonical home for the helper so both document renderers
// and export renderers can use it without duplication.
func ApplyPDFAMetadata(pdf *fpdf.Fpdf, spec XMPSpec) {
	if pdf == nil {
		return
	}
	if spec.Title != "" {
		pdf.SetTitle(spec.Title, true)
	}
	if spec.Author == "" {
		spec.Author = "GoPMgr"
	}
	pdf.SetAuthor(spec.Author, true)
	if spec.Subject != "" {
		pdf.SetSubject(spec.Subject, true)
	}
	// Honor spec.CreatorTool the same way BuildXMPPacket does (default to
	// "GoPMgr" when unset), so the /Info dict's Creator field and the XMP
	// packet's <xmp:CreatorTool> element agree when both are built from the
	// same spec.
	if spec.CreatorTool == "" {
		spec.CreatorTool = "GoPMgr"
	}
	pdf.SetCreator(spec.CreatorTool, true)
	if len(spec.Keywords) > 0 {
		pdf.SetKeywords(strings.Join(spec.Keywords, ", "), true)
	}
}
