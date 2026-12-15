// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package analytics

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/metadata"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
)

// footerOf returns a Parquet file's footer bytes.
func footerOf(t testing.TB, body []byte) []byte {
	t.Helper()
	n := len(body)
	size := int(binary.LittleEndian.Uint32(body[n-8 : n-4]))
	return body[n-8-size : n-8]
}

// arrowCounts is the oracle: Arrow's own Thrift decoder. ok is false when it
// refuses the footer.
func arrowCounts(footer []byte) (elements, rowGroups int, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	md, err := metadata.NewFileMetaData(footer, nil)
	if err != nil {
		return 0, 0, false
	}
	return md.NumSchemaElements(), md.NumRowGroups(), true
}

// nestedEmpty is a file whose schema nests a struct, a list and a map, with
// the Arrow schema stored, so the footer holds every Thrift container type.
func nestedEmpty(t testing.TB) []byte {
	t.Helper()
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "s", Type: arrow.StructOf(arrow.Field{Name: "a", Type: arrow.PrimitiveTypes.Int64}, arrow.Field{Name: "b", Type: arrow.BinaryTypes.String, Nullable: true}), Nullable: true},
		{Name: "l", Type: arrow.ListOf(arrow.PrimitiveTypes.Float64), Nullable: true},
		{Name: "m", Type: arrow.MapOf(arrow.BinaryTypes.String, arrow.FixedWidthTypes.Boolean), Nullable: true},
	}, nil)
	var buf bytes.Buffer
	w, err := pqarrow.NewFileWriter(schema, &buf, parquet.NewWriterProperties(), pqarrow.NewArrowWriterProperties(pqarrow.WithStoreSchema()))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// oneColumn is the start of a hand-written footer: version 1, a schema of
// root "r" and one required int32 column "a", and no rows. It holds 9
// values (version, schema, its 2 elements, their 5 fields, num_rows) and 3
// structs (the footer and the 2 elements).
var oneColumn = []byte{
	0x15, 0x02, // 1 version: 1
	0x19, 0x2c, // 2 schema: two elements
	0x48, 0x01, 'r', 0x15, 0x02, 0x00, //   {4 name: "r", 5 num_children: 1}
	0x15, 0x02, 0x25, 0x00, 0x18, 0x01, 'a', 0x00, //   {1 type: INT32, 3 repetition: REQUIRED, 4 name: "a"}
	0x16, 0x00, // 3 num_rows: 0
}

// listOf appends a list header of n elements of type elem.
func listOf(b []byte, n int, elem byte) []byte {
	return binary.AppendUvarint(append(b, 0xf0|elem), uint64(n))
}

// childrenFooter is a schema of depth nested groups, each declaring
// children children though only the next group follows.
func childrenFooter(depth int, children int32) []byte {
	zigzag := uint64(uint32(children<<1 ^ children>>31))
	b := listOf([]byte{0x15, 0x02, 0x19}, depth, thriftStruct)
	for range depth {
		b = append(binary.AppendUvarint(append(b, 0x48, 0x01, 'g', 0x15), zigzag), 0x00) // name: "g", num_children
	}
	return append(b, 0x16, 0x00, 0x19, 0x0c, 0x00) // num_rows: 0, row_groups: none
}

// createdByFooter is oneColumn with no row groups, written by name.
func createdByFooter(name string) []byte {
	b := append(bytes.Clone(oneColumn), 0x19, 0x0c, 0x28) // 4 row_groups: none; 6 created_by
	b = binary.AppendUvarint(b, uint64(len(name)))
	return append(append(b, name...), 0x00)
}

// parquetFile wraps footer bytes as a Parquet file.
func parquetFile(footer []byte) []byte {
	file := append([]byte("PAR1"), footer...)
	file = binary.LittleEndian.AppendUint32(file, uint32(len(footer)))
	return append(file, "PAR1"...)
}

// columnOrdersFile is oneColumn with no row groups and a column_orders list
// of n empty structs, which Arrow accepts and builds about 80 bytes for
// each: 12 + n values and 3 + n structs.
func columnOrdersFile(n int) []byte {
	b := append(bytes.Clone(oneColumn), 0x19, 0x0c, 0x39) // 4 row_groups: none; 7 column_orders
	b = listOf(b, n, thriftStruct)
	b = append(b, make([]byte, n)...) // each struct is only its stop byte
	return parquetFile(append(b, 0x00))
}

// chunksFooter is oneColumn with one row group of n column chunks, each
// {2 file_offset: 0} and, when path is set, {3 meta_data} whose path_in_schema
// lists n empty strings instead.
func chunksFooter(n int, path bool) []byte {
	b := append(bytes.Clone(oneColumn), 0x19, 0x1c, 0x19) // 4 row_groups: one; 1 columns
	if path {
		b = append(b, 0x1c, 0x26, 0x00, 0x1c, 0x15, 0x02, 0x19, 0x00, 0x19) // one chunk: file_offset, meta_data {type, encodings: none, path_in_schema
		b = listOf(b, n, thriftBinary)
		b = append(b, make([]byte, n)...)
		b = append(b, 0x15, 0x00, 0x16, 0x00, 0x16, 0x00, 0x16, 0x00, 0x26, 0x00, 0x00, 0x00) // 4 codec, 5 num_values, 6 and 7 sizes, 9 data_page_offset}}
	} else {
		b = listOf(b, n, thriftStruct)
		for range n {
			b = append(b, 0x26, 0x00, 0x00)
		}
	}
	return append(b, 0x16, 0x00, 0x16, 0x00, 0x00, 0x00) // total_byte_size, num_rows; end of group and footer
}

// chainFooter is a schema of depth nested optional groups, the deepest
// holding leaves int32 columns, every name n bytes long: each leaf's path
// holds every group's name.
func chainFooter(depth, leaves, n int) []byte {
	name := binary.AppendUvarint(nil, uint64(n))
	name = append(name, strings.Repeat("n", n)...)
	children := func(b []byte, c int) []byte { // 5 num_children: c, end of element
		return append(binary.AppendUvarint(append(b, 0x15), uint64(c)<<1), 0x00)
	}
	b := listOf([]byte{0x15, 0x02, 0x19}, depth+leaves, thriftStruct)
	b = children(append(append(b, 0x48), name...), 1) // root: name
	for d := 1; d < depth; d++ {
		c := 1
		if d == depth-1 {
			c = leaves
		}
		b = children(append(append(b, 0x35, 0x02, 0x18), name...), c) // repetition: OPTIONAL, name
	}
	for range leaves {
		b = append(append(append(b, 0x15, 0x02, 0x25, 0x02, 0x18), name...), 0x00) // type: INT32, repetition: OPTIONAL, name
	}
	return append(b, 0x16, 0x00, 0x19, 0x0c, 0x00) // num_rows: 0, row_groups: none
}

// footerCounts must read the same counts as Arrow from every file Arrow and
// DuckDB wrote: the import fixtures (DuckDB, with statistics and nested
// types), nested schemas, many row groups and stored Arrow schemas.
func TestFooterCountsMatchArrow(t *testing.T) {
	files := map[string][]byte{
		"nested":       nestedEmpty(t),
		"many groups":  stringGrid(t, 1000, 3, 7),
		"no rows":      emptyGrid(t, 5),
		"stored":       storeSchema(t, parquetGrid(t, 2, 2), arrowSchemaOf(t, 10)),
		"forged count": forgeRows(t, parquetGrid(t, 10, 10), 3, 3),
	}
	fixtures, err := filepath.Glob(filepath.Join("testdata", "import", "*.parquet"))
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("no Parquet fixtures: %v", err)
	}
	for _, p := range fixtures {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(p)] = b
	}
	footers := map[string][]byte{
		// Hand-written: one row group whose columns list declares binary
		// elements; Arrow reads its ColumnChunk as a struct regardless. (The
		// fuzz target found a scanner that trusted the declared type.)
		"declared type ignored": {
			0x15, 0x02, // 1 version: i32 1
			0x19, 0x1c, 0x48, 0x01, 'a', 0x00, // 2 schema: [{4 name: "a"}]
			0x16, 0x00, // 3 num_rows: i64 0
			0x19, 0x1c, // 4 row_groups: one struct
			0x19, 0x18, 0x26, 0x00, 0x00, //   1 columns: one "binary", really {2 file_offset: 0}
			0x16, 0x00, 0x16, 0x00, 0x00, //   2 total_byte_size: 0, 3 num_rows: 0
			0x00,
		},
	}
	for name, body := range files {
		footers[name] = footerOf(t, body)
	}
	for name, footer := range footers {
		wantE, wantG, ok := arrowCounts(footer)
		if !ok {
			t.Fatalf("%s: Arrow refused its own footer", name)
		}
		got, err := footerCounts(footer)
		gotE, gotG := got.elements, got.rowGroups
		if err != nil || gotE != wantE || gotG != wantG {
			t.Errorf("%s: got %d elements, %d row groups, %v; Arrow reads %d, %d", name, gotE, gotG, err, wantE, wantG)
		}
	}
	// A field given twice takes its last value: this root declares 5
	// children, then 1, and has one.
	twice := []byte{0x15, 0x02, 0x19, 0x2c,
		0x48, 0x01, 'r', 0x15, 0x0a, 0x05, 0x0a, 0x02, 0x00, // name: "r", num_children: 5, then field 5 again (long form): 1
		0x15, 0x02, 0x25, 0x00, 0x18, 0x01, 'a', 0x00, // type: INT32, repetition: REQUIRED, name: "a"
		0x16, 0x00, 0x19, 0x0c, 0x00} // num_rows: 0, row_groups: none
	if _, _, ok := arrowCounts(twice); !ok {
		t.Fatal("Arrow refuses the footer whose root gives num_children twice")
	}
	if got, err := footerCounts(twice); err != nil || got.pathParts != 2 {
		t.Fatalf("root giving num_children twice: got %+v, %v; want its one column read", got, err)
	}
	// Arrow ignores elements after the root's last descendant, whatever
	// they declare: here a third element with -1 children.
	trailing := []byte{0x15, 0x02, 0x19, 0x3c,
		0x48, 0x01, 'r', 0x15, 0x02, 0x00, // name: "r", num_children: 1
		0x15, 0x02, 0x25, 0x00, 0x18, 0x01, 'a', 0x00, // type: INT32, repetition: REQUIRED, name: "a"
		0x48, 0x01, 'x', 0x15, 0x01, 0x00, // name: "x", num_children: -1
		0x16, 0x00, 0x19, 0x0c, 0x00} // num_rows: 0, row_groups: none
	if _, _, ok := arrowCounts(trailing); !ok {
		t.Fatal("Arrow refuses the footer with a trailing element")
	}
	if got, err := footerCounts(trailing); err != nil || got.elements != 3 || got.pathParts != 2 {
		t.Fatalf("trailing element: got %+v, %v; want 3 elements and one column", got, err)
	}
	// Arrow panics on a group with a negative number of children.
	if got, err := footerCounts(childrenFooter(1, -1)); err == nil {
		t.Fatalf("a root with -1 children was read as %+v", got)
	}
	// Thrift reads a list length as an int32: 2^31 is negative and refused,
	// where a 64-bit count would pass every limit.
	huge := []byte{0x15, 0x02, 0x19, 0xfc, 0x80, 0x80, 0x80, 0x80, 0x08, 0x00}
	if got, err := footerCounts(huge); err == nil {
		t.Fatalf("a schema list of 2^31 elements was read as %d elements", got.elements)
	}
	// A footer cut short anywhere is refused, never read past its end.
	footer := footerOf(t, nestedEmpty(t))
	for n := range len(footer) {
		if _, err := footerCounts(footer[:n]); err == nil {
			t.Fatalf("a footer cut to %d of %d bytes was read", n, len(footer))
		}
	}
}

// Any footer Arrow accepts, footerCounts reads with Arrow's counts; none
// makes it panic or read out of bounds.
func FuzzFooterCounts(f *testing.F) {
	f.Add(footerOf(f, nestedEmpty(f)))
	fixtures, _ := filepath.Glob(filepath.Join("testdata", "import", "*.parquet"))
	for _, p := range fixtures {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(footerOf(f, b))
		}
	}
	f.Fuzz(func(t *testing.T, footer []byte) {
		got, err := footerCounts(footer)
		gotE, gotG := got.elements, got.rowGroups
		wantE, wantG, ok := arrowCounts(footer)
		if !ok {
			return
		}
		if err != nil || gotE != wantE || gotG != wantG {
			t.Fatalf("got %d elements, %d row groups, %v; Arrow reads %d, %d", gotE, gotG, err, wantE, wantG)
		}
	})
}

// footerLayout is a security contract: footerCounts must read a footer
// exactly as Arrow's generated decoder does, or a forged footer can show it
// fewer schema elements than Arrow builds. This derives, from the decoder in
// the module the build uses, every field that holds a list or leads to one,
// and requires footerLayout to list exactly those. An arrow-go upgrade that
// changes them fails here.
func TestFooterLayoutMatchesArrowDecoder(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/apache/arrow-go/v18").Output()
	if err != nil {
		t.Fatalf("locate arrow-go: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "parquet", "internal", "gen-go", "parquet", "parquet.go"))
	if err != nil {
		t.Fatal(err)
	}
	type field struct {
		list  bool
		elem  byte   // scalar list element
		child string // struct, or list-of-struct element
	}
	structs := map[string]map[int16]field{}
	readField := regexp.MustCompile(`(?ms)^func \(p \*(\w+)\) ReadField(\d+)\(.*?^}`)
	newStruct := regexp.MustCompile(`:?= &(\w+)\{\}`)
	for _, m := range readField.FindAllStringSubmatch(string(src), -1) {
		id, _ := strconv.Atoi(m[2])
		body := m[0]
		if strings.Contains(body, "ReadSetBegin") || strings.Contains(body, "ReadMapBegin") {
			t.Fatalf("%s.%d is a set or map, which footerCounts does not walk by schema", m[1], id)
		}
		f := field{list: strings.Contains(body, "ReadListBegin")}
		if c := newStruct.FindStringSubmatch(body); c != nil {
			f.child = c[1]
		} else if f.list {
			switch {
			case strings.Contains(body, "ReadI32"):
				f.elem = thriftI32
			case strings.Contains(body, "ReadI64"):
				f.elem = thriftI64
			case strings.Contains(body, "ReadString"), strings.Contains(body, "ReadBinary"):
				f.elem = thriftBinary
			case strings.Contains(body, "ReadBool"):
				f.elem = thriftTrue
			default:
				t.Fatalf("%s.%d: a list of an element type the test does not know", m[1], id)
			}
		}
		if structs[m[1]] == nil {
			structs[m[1]] = map[int16]field{}
		}
		structs[m[1]][int16(id)] = f
	}
	if len(structs["FileMetaData"]) == 0 {
		t.Fatal("found no FileMetaData fields in Arrow's decoder")
	}
	// footerWalker reads a schema element's name and number of children,
	// and the footer's created_by, as Arrow does.
	for field, read := range map[string][2]string{"SchemaElement) ReadField4": {"ReadString", "p.Name = v"}, "SchemaElement) ReadField5": {"ReadI32", "p.NumChildren = &v"}, "FileMetaData) ReadField6": {"ReadString", "p.CreatedBy = &v"}} {
		body := regexp.MustCompile(`(?ms)^func \(p \*` + regexp.QuoteMeta(field) + `\(.*?^}`).FindString(string(src))
		if !strings.Contains(body, read[0]) || !strings.Contains(body, read[1]) {
			t.Errorf("%s is no longer read with %s into %q", field, read[0], read[1])
		}
	}
	// holdsList reports whether a struct, or one it contains, has a list.
	memo := map[string]bool{}
	var holdsList func(name string) bool
	holdsList = func(name string) bool {
		if v, ok := memo[name]; ok {
			return v
		}
		memo[name] = false // a cycle adds nothing
		for _, f := range structs[name] {
			if f.list || (f.child != "" && holdsList(f.child)) {
				memo[name] = true
				return true
			}
		}
		return false
	}
	names := map[thriftStructKind]string{
		fileMetaData: "FileMetaData", rowGroup: "RowGroup", columnChunk: "ColumnChunk",
		columnMetaData: "ColumnMetaData", sizeStatistics: "SizeStatistics",
		geospatialStatistics: "GeospatialStatistics", columnCryptoMetaData: "ColumnCryptoMetaData",
		encryptionWithColumnKey: "EncryptionWithColumnKey",
	}
	for kind, name := range names {
		want := map[int16]footerField{}
		for id, f := range structs[name] {
			child := otherStruct
			if f.child != "" && holdsList(f.child) {
				found := false
				for k, n := range names {
					if n == f.child {
						child, found = k, true
					}
				}
				if !found {
					t.Errorf("%s.%d leads to lists in %s, which footerLayout does not walk", name, id, f.child)
					continue
				}
			}
			switch {
			case f.list && f.child != "":
				want[id] = footerField{thriftList, thriftStruct, child}
			case f.list:
				want[id] = footerField{thriftList, f.elem, otherStruct}
			case f.child != "" && child != otherStruct:
				want[id] = footerField{thriftStruct, 0, child}
			}
		}
		if got := footerLayout[kind]; !reflect.DeepEqual(got, want) {
			t.Errorf("footerLayout for %s\n got %v\nwant %v", name, got, want)
		}
	}
}

// footerTally.cost is what lets readParquet refuse a footer before Arrow
// parses it, so it must bound what Arrow allocates, whether Arrow then
// accepts the footer or not. This checks its struct term against arrow-go's
// types and its result against Arrow's measured allocation for forged
// footers of each shape found costly, deep and wide schemas and honest
// files. An arrow-go upgrade that grows a footer struct or its
// parse cost fails here.
func TestFooterCostBoundsArrow(t *testing.T) {
	md, err := metadata.NewFileMetaData(footerOf(t, columnOrdersFile(1)), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[reflect.Type]bool{}
	var visit func(reflect.Type)
	visit = func(ty reflect.Type) {
		for ty.Kind() == reflect.Pointer || ty.Kind() == reflect.Slice {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || seen[ty] {
			return
		}
		seen[ty] = true
		if ty.Size() > footerStructCost {
			t.Errorf("%v is %d bytes; footerStructCost allows %d", ty, ty.Size(), footerStructCost)
		}
		for i := range ty.NumField() {
			visit(ty.Field(i).Type)
		}
	}
	visit(reflect.TypeOf(md.FileMetaData))
	if len(seen) < 20 {
		t.Fatalf("found %d footer struct types; expected Arrow's whole footer", len(seen))
	}

	// Counted by hand: see oneColumn and columnOrdersFile.
	footer := footerOf(t, columnOrdersFile(5))
	want := footerTally{elements: 2, structs: 8, values: 17, bytes: len(footer), pathBytes: 3, pathParts: 2}
	if got, err := footerCounts(footer); err != nil || got != want {
		t.Errorf("column-orders footer: got %+v, %v; want %+v", got, err, want)
	}

	cases := map[string][]byte{
		"column orders": footerOf(t, columnOrdersFile(300_000)),
		"column chunks": chunksFooter(300_000, false),
		"path strings":  chunksFooter(1_000_000, true),
		"long names":    chainFooter(4_000, 1, 1_000),
		"deep schema":   chainFooter(maxParquetElements-1, 1, 1),
		"deep and wide": chainFooter(1_000, 1_000, 1),
		"deeper":        chainFooter(9_000, 100, 1),
		"named paths":   chainFooter(50, 1_000, 200),
		// Arrow lowercases the writer's name: Ⱥ becomes a longer ⱥ.
		"created by":       createdByFooter(strings.Repeat("Ⱥ", 2_000_000)),
		"created by ASCII": createdByFooter("X VERSION " + strings.Repeat("A", 4_000_000)),
		// Arrow refuses these, missing required fields, after allocating.
		"empty row groups": append(listOf(append(bytes.Clone(oneColumn), 0x19), 300_000, thriftStruct), append(make([]byte, 300_000), 0x00)...),
		"wide schema":      footerOf(t, emptyGrid(t, maxParquetElements-1)),
		"nested schema":    footerOf(t, nestedEmpty(t)),
		"row groups":       footerOf(t, stringGrid(t, 10_000, 100, 20)),
	}
	files, _ := filepath.Glob(filepath.Join("testdata", "import", "*.parquet"))
	for _, path := range files {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cases[filepath.Base(path)] = footerOf(t, body)
	}
	for name, footer := range cases {
		tally, err := footerCounts(footer)
		cost := tally.cost()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		alloc := uint64(1 << 63)
		for range 3 { // the least of three runs leaves out other goroutines' allocations
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			parsed, _ := metadata.NewFileMetaData(footer, nil)
			runtime.ReadMemStats(&after)
			runtime.KeepAlive(parsed)
			alloc = min(alloc, after.TotalAlloc-before.TotalAlloc)
		}
		if uint64(cost) < alloc {
			t.Errorf("%s: footerCost %d bytes, but Arrow allocated %d", name, cost, alloc)
		}
		t.Logf("%s: footer %d bytes, footerCost %d, Arrow allocated %d", name, len(footer), cost, alloc)
	}
}
