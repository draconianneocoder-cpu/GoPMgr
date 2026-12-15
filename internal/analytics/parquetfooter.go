// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package analytics

import "errors"

// errParquetFooter reports a footer that is not well-formed Thrift.
var errParquetFooter = errors.New("analytics: malformed Parquet file: its metadata cannot be read")

// Thrift compact-protocol type codes, as Apache Thrift v0.25.0 (Arrow's
// footer decoder) reads them.
const (
	thriftTrue   = 1
	thriftFalse  = 2
	thriftByte   = 3
	thriftI16    = 4
	thriftI32    = 5
	thriftI64    = 6
	thriftDouble = 7
	thriftBinary = 8
	thriftList   = 9
	thriftSet    = 10
	thriftMap    = 11
	thriftStruct = 12
	thriftUUID   = 13
)

// maxThriftDepth bounds the nesting of a skipped value as Apache Thrift's
// skip does (DEFAULT_RECURSION_DEPTH, counted afresh for each skipped
// field), and of walked structs; Parquet's own metadata nests a few levels.
const maxThriftDepth = 64

// footerCounts walks a Parquet footer (Thrift FileMetaData, compact protocol)
// without building it and returns what it holds: its schema elements and
// row groups, and the counts that bound what Arrow allocates to
// parse it. A forged footer can make Arrow allocate gigabytes from a few
// bytes, so these must be known before it parses. It allocates only a stack
// as deep as the schema, for schemas within maxParquetElements.
//
// It must read the footer exactly as Arrow does, or a forged footer could
// show it a small schema and Arrow a large one. Arrow's generated decoder
// (arrow-go v18.9.0, Apache Thrift v0.25.0) skips a field whose declared
// type differs from its schema, as a skip by declared type does, but reads
// the elements of its known list fields as their schema says, whatever type
// the list header declares. So the structs that hold lists, and the structs
// that lead to them, are walked by the layout below; all others hold no
// lists and are skipped by declared type. The schema elements are also
// read for their names and numbers of children, and the tree Arrow builds
// from them replayed (schemaTree), since that build is where Arrow
// allocates for each declared child and each leaf's path.
func footerCounts(b []byte) (footerTally, error) {
	w := footerWalker{s: thriftScanner{b: b}}
	if !w.walk(fileMetaData, 1) {
		return footerTally{}, errParquetFooter
	}
	t := w.tree.footerTally
	t.rowGroups, t.structs, t.values, t.bytes, t.createdBy = w.rowGroups, w.s.structs, w.s.values, len(b), w.createdBy
	return t, nil
}

// footerTally is what footerCounts finds in a footer.
type footerTally struct {
	elements, rowGroups  int   // as Arrow will count them
	structs, values      int   // see thriftScanner
	bytes                int   // the footer's length
	createdBy            int   // the length of the writer's name
	pathBytes, pathParts int64 // the leaf columns' paths: names and dots, and names
}

// The terms of cost, measured with arrow-go v18.9.0. Its decoder allocates
// one Go struct for each struct it reads: the largest footer struct,
// ColumnMetaData, is 200 bytes, which Go allocates as 208. For each field,
// list slot or optional scalar it allocates at most a string header or a
// pointer and its target, and it copies each string. Building the schema
// costs about 1 KB for each element (with a slot for each child a group
// declares, made before the children are read: schemaTree refuses a group
// declaring more than follow), and for each leaf its path
// (its ancestors' names) as a list of names and twice as a dotted string:
// up to about 4 bytes for each byte of a path, and 50 to 80 for each name
// in it, rising with depth. The writer's name (created_by) is lowercased
// and matched by a regular expression: lowercasing can lengthen non-ASCII
// text by half, and the whole costs up to about 8 bytes for each byte of
// it. A parse costs some tens of kilobytes however small the footer.
// TestFooterCostBoundsArrow checks the struct size and that the bound holds.
const (
	footerFixedCost     = 256 << 10
	footerElementCost   = 1536
	footerStructCost    = 208
	footerValueCost     = 32
	footerByteCost      = 6
	footerPathByteCost  = 6
	footerPathPartCost  = 128
	footerCreatedByCost = 16
)

// cost bounds what Arrow allocates to parse the footer.
func (t footerTally) cost() int64 {
	return footerFixedCost + int64(t.elements)*footerElementCost + int64(t.structs)*footerStructCost +
		int64(t.values)*footerValueCost + int64(t.bytes)*footerByteCost + t.pathBytes*footerPathByteCost + t.pathParts*footerPathPartCost +
		int64(t.createdBy)*footerCreatedByCost
}

// schemaTree replays the tree Arrow's schema.FromParquet builds from the
// schema elements, in preorder: each group takes the next num_children
// elements as its children. It refuses a negative number of children (on
// which Arrow panics) and a tree its elements cannot complete, which Arrow
// refuses only after making room for every child a group declares.
// Elements after the root's last descendant are ignored, as Arrow ignores
// them, or refuses them cheaply when the root has no children.
type schemaTree struct {
	footerTally
	n     int // elements in the list
	next  int // index of the next element
	stack []schemaFrame
	bad   bool
}

type schemaFrame struct {
	left   int32 // children not yet read
	prefix int64 // path bytes of the group: its ancestors' names and dots
	parts  int64 // names in that path
}

// reset starts the tree of a schema list of n elements. A later schema
// list replaces an earlier one, as in Arrow's decoder.
func (t *schemaTree) reset(n int) {
	*t = schemaTree{n: n, stack: t.stack[:0]}
	t.elements = n
}

// add takes the next element: its name's length and number of children.
func (t *schemaTree) add(name int, children int32) {
	i := t.next
	t.next++
	if t.bad || t.n > maxParquetElements {
		return // refused for its elements, or already
	}
	if i > 0 && len(t.stack) == 0 {
		return // after the root's last descendant
	}
	if children < 0 {
		t.bad = true
		return
	}
	if i == 0 {
		if children > 0 {
			t.stack = append(t.stack, schemaFrame{children, int64(name) + 1, 1})
		}
		return
	}
	top := &t.stack[len(t.stack)-1]
	top.left--
	prefix, parts := top.prefix, top.parts
	if children > 0 {
		t.stack = append(t.stack, schemaFrame{children, prefix + int64(name) + 1, parts + 1})
		return
	}
	t.pathBytes += prefix + int64(name)
	t.pathParts += parts + 1
	for len(t.stack) > 0 && t.stack[len(t.stack)-1].left == 0 {
		t.stack = t.stack[:len(t.stack)-1]
	}
}

// complete reports whether the tree holds every element it was promised.
func (t *schemaTree) complete() bool {
	return !t.bad && (t.n > maxParquetElements || len(t.stack) == 0)
}

// thriftStructKind names a footer struct whose layout footerCounts follows.
type thriftStructKind uint8

const (
	otherStruct thriftStructKind = iota // holds no lists: skipped by declared type
	fileMetaData
	rowGroup
	columnChunk
	columnMetaData
	sizeStatistics
	geospatialStatistics
	columnCryptoMetaData
	encryptionWithColumnKey
)

// footerField is one field of a walked struct: a list of elem (a scalar
// type, or structs of kind child), or a struct of kind child.
type footerField struct {
	typ   byte
	elem  byte
	child thriftStructKind
}

// footerLayout lists, from Arrow's generated parquet.go, each walked
// struct's list fields and the struct fields that lead to other lists.
var footerLayout = [...]map[int16]footerField{
	fileMetaData: {
		2: {thriftList, thriftStruct, otherStruct}, // schema: SchemaElement
		4: {thriftList, thriftStruct, rowGroup},    // row_groups
		5: {thriftList, thriftStruct, otherStruct}, // key_value_metadata: KeyValue
		7: {thriftList, thriftStruct, otherStruct}, // column_orders: ColumnOrder
	},
	rowGroup: {
		1: {thriftList, thriftStruct, columnChunk}, // columns
		4: {thriftList, thriftStruct, otherStruct}, // sorting_columns: SortingColumn
	},
	columnChunk: {
		3: {thriftStruct, 0, columnMetaData},       // meta_data
		8: {thriftStruct, 0, columnCryptoMetaData}, // crypto_metadata
	},
	columnMetaData: {
		2:  {thriftList, thriftI32, otherStruct},    // encodings
		3:  {thriftList, thriftBinary, otherStruct}, // path_in_schema
		8:  {thriftList, thriftStruct, otherStruct}, // key_value_metadata: KeyValue
		13: {thriftList, thriftStruct, otherStruct}, // encoding_stats: PageEncodingStats
		16: {thriftStruct, 0, sizeStatistics},
		17: {thriftStruct, 0, geospatialStatistics},
	},
	sizeStatistics: {
		2: {thriftList, thriftI64, otherStruct}, // repetition_level_histogram
		3: {thriftList, thriftI64, otherStruct}, // definition_level_histogram
	},
	geospatialStatistics: {
		2: {thriftList, thriftI32, otherStruct}, // geospatial_types
	},
	columnCryptoMetaData: {
		2: {thriftStruct, 0, encryptionWithColumnKey},
	},
	encryptionWithColumnKey: {
		1: {thriftList, thriftBinary, otherStruct}, // path_in_schema
	},
}

type footerWalker struct {
	s         thriftScanner
	rowGroups int
	createdBy int
	tree      schemaTree
}

// schema reads the n schema elements of the footer's schema list, as
// Arrow's decoder does: of each, the name (field 4, a string) and the
// number of children (field 5, an i32), the last of each kept and fields of
// another type skipped; and replays the tree Arrow builds from them.
func (w *footerWalker) schema(n, depth int) bool {
	w.tree.reset(n)
	for range n {
		if depth > maxThriftDepth {
			return false
		}
		w.s.structs++
		name, children := 0, int32(0)
		var id int16
		for {
			typ, delta, ok := w.s.fieldHeader()
			if !ok {
				return false
			}
			if typ == 0 {
				break
			}
			if delta == 0 {
				v, ok := w.s.varint()
				if !ok {
					return false
				}
				id = int16(zigzag(v))
			} else {
				id += int16(delta)
			}
			switch {
			case id == 4 && typ == thriftBinary:
				l, ok := w.s.length()
				if !ok || !w.s.advance(uint64(l)) {
					return false
				}
				name = l
			case id == 5 && typ == thriftI32:
				v, ok := w.s.varint()
				if !ok {
					return false
				}
				children = zigzag32(int32(v))
			default:
				if !w.s.skipField(typ, 1) { // Thrift gives each skipped field its own depth
					return false
				}
			}
		}
		w.tree.add(name, children)
	}
	return w.tree.complete()
}

// walk reads one struct of kind k, as Arrow's decoder would.
func (w *footerWalker) walk(k thriftStructKind, depth int) bool {
	if k == otherStruct {
		return w.s.skip(thriftStruct, depth)
	}
	if depth > maxThriftDepth {
		return false
	}
	w.s.structs++
	var id int16
	for {
		typ, delta, ok := w.s.fieldHeader()
		if !ok {
			return false
		}
		if typ == 0 {
			return true
		}
		if delta == 0 {
			v, ok := w.s.varint()
			if !ok {
				return false
			}
			id = int16(zigzag(v))
		} else {
			id += int16(delta)
		}
		if k == fileMetaData && id == 6 && typ == thriftBinary { // created_by
			l, ok := w.s.length()
			if !ok || !w.s.advance(uint64(l)) {
				return false
			}
			w.createdBy = l
			continue
		}
		f, known := footerLayout[k][id]
		if !known || typ != f.typ {
			if !w.s.skipField(typ, 1) { // Thrift gives each skipped field its own depth
				return false
			}
			continue
		}
		if f.typ == thriftStruct {
			if !w.walk(f.child, depth+1) {
				return false
			}
			continue
		}
		n, _, ok := w.s.listHeader() // the declared element type is ignored
		if !ok {
			return false
		}
		if k == fileMetaData && id == 2 {
			if !w.schema(n, depth+1) {
				return false
			}
			continue
		}
		if k == fileMetaData && id == 4 {
			w.rowGroups = n
		}
		for range n {
			if f.elem == thriftStruct {
				ok = w.walk(f.child, depth+1)
			} else {
				ok = w.s.skip(f.elem, depth+1)
			}
			if !ok {
				return false
			}
		}
	}
}

type thriftScanner struct {
	b   []byte
	off int
	// structs counts the structs read and values the fields, list and set
	// elements and map entries: what Arrow allocates for. Each takes at
	// least one byte, so neither can pass the footer's length.
	structs, values int
}

func zigzag(v uint64) int64 { return int64(v>>1) ^ -int64(v&1) }

// zigzag32 decodes an i32 as Thrift does, from the low 32 bits of its varint.
func zigzag32(n int32) int32 { return int32(uint32(n)>>1) ^ -(n & 1) }

// length reads a string or list length as Thrift does: the low 32 bits of
// a varint, refused when negative.
func (s *thriftScanner) length() (int, bool) {
	v, ok := s.varint()
	if !ok || int32(v) < 0 {
		return 0, false
	}
	return int(int32(v)), true
}

func (s *thriftScanner) byte() (byte, bool) {
	if s.off >= len(s.b) {
		return 0, false
	}
	c := s.b[s.off]
	s.off++
	return c, true
}

func (s *thriftScanner) varint() (uint64, bool) {
	var v uint64
	for shift := 0; shift < 64; shift += 7 {
		c, ok := s.byte()
		if !ok {
			return 0, false
		}
		v |= uint64(c&0x7f) << shift
		if c < 0x80 {
			return v, true
		}
	}
	return 0, false
}

// advance skips n bytes, failing past the end.
func (s *thriftScanner) advance(n uint64) bool {
	if n > uint64(len(s.b)-s.off) {
		return false
	}
	s.off += int(n)
	return true
}

// fieldHeader returns a struct field's type and id delta; type 0 is STOP.
func (s *thriftScanner) fieldHeader() (typ, delta byte, ok bool) {
	c, ok := s.byte()
	if ok && c&0x0f != 0 {
		s.values++
	}
	return c & 0x0f, c >> 4, ok
}

// listHeader returns a list's length and element type. Each element takes
// at least one byte, so a length past the remaining bytes is malformed;
// this also bounds every loop over elements by the footer's size.
func (s *thriftScanner) listHeader() (n int, elem byte, ok bool) {
	c, ok := s.byte()
	if !ok {
		return 0, 0, false
	}
	size := int(c >> 4)
	if size == 15 {
		if size, ok = s.length(); !ok {
			return 0, 0, false
		}
	}
	if size > len(s.b)-s.off {
		return 0, 0, false
	}
	s.values += size
	return size, c & 0x0f, true
}

// skipField skips a struct field's value: a boolean field holds its value
// in the type code and has no bytes.
func (s *thriftScanner) skipField(typ byte, depth int) bool {
	if typ == thriftTrue || typ == thriftFalse {
		return true
	}
	return s.skip(typ, depth)
}

// skip skips one value of type typ; booleans inside lists take one byte.
func (s *thriftScanner) skip(typ byte, depth int) bool {
	if depth > maxThriftDepth {
		return false
	}
	switch typ {
	case thriftTrue, thriftFalse, thriftByte:
		return s.advance(1)
	case thriftI16, thriftI32, thriftI64:
		_, ok := s.varint()
		return ok
	case thriftDouble:
		return s.advance(8)
	case thriftUUID:
		return s.advance(16)
	case thriftBinary:
		n, ok := s.length()
		return ok && s.advance(uint64(n))
	case thriftList, thriftSet:
		n, elem, ok := s.listHeader()
		if !ok {
			return false
		}
		for range n {
			if !s.skip(elem, depth+1) {
				return false
			}
		}
		return true
	case thriftMap:
		n, ok := s.length()
		if !ok || n > len(s.b)-s.off {
			return false
		}
		if n == 0 {
			return true
		}
		s.values += 2 * int(n)
		kv, ok := s.byte()
		if !ok {
			return false
		}
		for range n {
			if !s.skip(kv>>4, depth+1) || !s.skip(kv&0x0f, depth+1) {
				return false
			}
		}
		return true
	case thriftStruct:
		s.structs++
		for {
			t, delta, ok := s.fieldHeader()
			if !ok {
				return false
			}
			if t == 0 {
				return true
			}
			if delta == 0 {
				if _, ok := s.varint(); !ok {
					return false
				}
			}
			if !s.skipField(t, depth+1) {
				return false
			}
		}
	default:
		return false
	}
}
