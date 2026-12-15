// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package analytics

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/metadata"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
)

// The budget counts text as encoding/json writes it, because Wails sends
// results through encoding/json; encoding/json itself is the oracle.
func TestEncodedLenMatchesEncodingJSON(t *testing.T) {
	for _, s := range []string{
		"", "plain", `quote " and \ backslash`, "\b\f\n\r\t", "\x00\x01\x1f\x7f",
		"<script>&</script>", "é ü 漢字 🙂", "  ", "bad \xff\xfe utf-8 \xe2\x82",
	} {
		checkEncodedLen(t, s)
	}
}

// Every kind of cell a reader returns is counted as encoding/json writes it.
func TestValueLenMatchesEncodingJSON(t *testing.T) {
	for _, v := range []any{nil, true, false, int64(0), int64(-maxExactJSInteger), 1.5, math.Copysign(0, -1), 1e-7, 1e21, 123456789.125, "a<b"} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		want := int64(len(b))
		if _, ok := v.(string); ok {
			want -= 2
		}
		if got := valueLen(v); got != want {
			t.Errorf("valueLen(%#v) = %d, encoding/json writes %d", v, got, want)
		}
	}
}

func FuzzEncodedLen(f *testing.F) {
	f.Add("<&> \xff\"\\\n")
	f.Fuzz(checkEncodedLen)
}

func checkEncodedLen(t *testing.T, s string) {
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := encodedLen(s), int64(len(b)-2); got != want {
		t.Fatalf("encodedLen(%q) = %d, encoding/json writes %d", s, got, want)
	}
}

// Rows of one field, each n bytes of c: the text of the first record counts
// whether or not it is the header.
func csvLines(rows, n int, c string) []byte {
	return []byte(strings.Repeat(strings.Repeat(c, n)+"\n", rows))
}

// NDJSON rows {"a":"xxx"} whose values hold total bytes in all.
func ndjsonText(rows, total int) []byte {
	var b bytes.Buffer
	for i := range rows {
		n := total / rows
		if i < total%rows {
			n++
		}
		fmt.Fprintf(&b, "{\"a\":%q}\n", strings.Repeat("x", n))
	}
	return b.Bytes()
}

func parquetText(t *testing.T, rows, total int) []byte {
	t.Helper()
	values := make([]string, rows)
	for i := range values {
		n := total / rows
		if i < total%rows {
			n++
		}
		values[i] = strings.Repeat("x", n)
	}
	return writeParquet(t, map[string][]string{"a": values}, []string{"a"}, 0)
}

// headedDigits is an optional header "h" over rows of long decimals, n bytes
// each and 16,384 in the last row. Decimals are numbers, so without the "h"
// the first row is data.
func headedDigits(header bool, rows, n int) []byte {
	var b strings.Builder
	if header {
		b.WriteString("h\n")
	}
	for i := range rows {
		w := n
		if i == rows-1 {
			w = 16384
		}
		b.WriteString("7." + strings.Repeat("7", w-2) + "\n")
	}
	return []byte(b.String())
}

// No format may keep more than MaxImportBytes of text, counted as JSON
// writes it (H1). A file over the limit is refused with no data.
func TestImportTabularTextLimit(t *testing.T) {
	refusal := func(shape string) string {
		return "analytics: this file needs more than 64 MiB of text to preview: " + shape +
			". Split the file or shorten its values, and import it again."
	}
	const side = 8192 // side × side bytes = MaxImportBytes
	cases := map[string]struct {
		path    string
		body    []byte
		refused bool
		message string
	}{
		"csv at the limit":     {path: "a.csv", body: csvLines(side, side, "x")},
		"csv one byte over":    {path: "b.csv", body: append(csvLines(side, side, "x"), "x\n"...), refused: true, message: refusal("its first 8,193 rows hold more")},
		"csv escaped over":     {path: "c.csv", body: csvLines(side/4, side, "<"), refused: true, message: refusal("its first 1,366 rows hold more")},
		"csv header keeps row": {path: "d.csv", body: headedDigits(true, MaxImportRows, 6710), refused: true, message: refusal("its first 10,001 rows hold more")},
		"csv cap drops row":    {path: "e.csv", body: headedDigits(false, MaxImportRows+1, 6710)},
		// The key "a" counts once, as the column name.
		"ndjson at the limit":      {path: "a.ndjson", body: ndjsonText(side, side*side-1)},
		"ndjson one byte over":     {path: "b.ndjson", body: ndjsonText(side, side*side), refused: true, message: refusal("its first 8,192 rows hold more")},
		"parquet at the limit":     {path: "a.parquet", body: parquetText(t, side, side*side-1)},
		"parquet one byte over":    {path: "b.parquet", body: parquetText(t, side, side*side), refused: true, message: refusal("its first 8,192 rows hold more")},
		"partition pushes over":    {path: "p=1/a.ndjson", body: ndjsonText(side, side*side-side), refused: true, message: refusal("its 8,192 rows hold more with the values from its folder names")},
		"partition stays at limit": {path: "p=1/b.ndjson", body: ndjsonText(side, side*side-side-2)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), filepath.FromSlash(c.path))
			writeFile(t, path, c.body)
			ds, err := ImportTabular(context.Background(), path)
			if !c.refused {
				if err != nil {
					t.Fatalf("refused a file within the limit: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrTooMuchText) || !reflect.DeepEqual(ds, Dataset{}) {
				t.Fatalf("got %d rows, %v; want ErrTooMuchText and no data", len(ds.Rows), err)
			}
			if err.Error() != c.message {
				t.Errorf("message\n got %q\nwant %q", err.Error(), c.message)
			}
		})
	}
}

// A file far over the text limit must stop reading once the limit is
// passed, not hold the whole file first.
func TestImportTabularTextLimitStopsEarly(t *testing.T) {
	big := strings.Repeat("x", 25_000)
	var nd strings.Builder
	for range MaxImportRows {
		fmt.Fprintf(&nd, "{\"a\":%q}\n", big)
	}
	// The files hold 250 MB. Stopping at the limit allocated 74 MB (CSV) and
	// 397 MB (NDJSON, whose decoder copies each value about six times, all
	// short-lived) on macOS arm64; reading every row costs about four times
	// as much.
	for name, c := range map[string]struct {
		body  []byte
		limit uint64
	}{
		"wide.csv":    {csvLines(MaxImportRows, len(big), "x"), 150 << 20},
		"wide.ndjson": {[]byte(nd.String()), 800 << 20},
	} {
		body := c.body
		path := filepath.Join(t.TempDir(), name)
		writeFile(t, path, body)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, err := ImportTabular(context.Background(), path)
		runtime.ReadMemStats(&after)
		if !errors.Is(err, ErrTooMuchText) {
			t.Fatalf("%s: %v; want ErrTooMuchText", name, err)
		}
		if got := after.TotalAlloc - before.TotalAlloc; got > c.limit {
			t.Errorf("%s: allocated %d bytes before refusing; want under %d MiB", name, got, c.limit>>20)
		}
	}
}

// stringGrid writes rows × cols of "1" in row groups of group rows.
func stringGrid(t *testing.T, rows, cols int, group int64) []byte {
	t.Helper()
	fields := make([]arrow.Field, cols)
	for c := range fields {
		fields[c] = arrow.Field{Name: fmt.Sprintf("c%d", c), Type: arrow.BinaryTypes.String}
	}
	schema := arrow.NewSchema(fields, nil)
	b := array.NewRecordBuilder(memory.DefaultAllocator, schema)
	defer b.Release()
	for c := range cols {
		sb := b.Field(c).(*array.StringBuilder)
		for range rows {
			sb.Append("1")
		}
	}
	rec := b.NewRecordBatch()
	defer rec.Release()
	var buf bytes.Buffer
	w, err := pqarrow.NewFileWriter(schema, &buf, parquet.NewWriterProperties(parquet.WithMaxRowGroupLength(group)), pqarrow.DefaultWriterProps())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(rec); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// forgeRows rewrites a Parquet footer so the file lists total rows and every
// row group lists group rows, while the pages keep every row.
func forgeRows(t *testing.T, body []byte, total, group int64) []byte {
	t.Helper()
	n := len(body)
	size := int(binary.LittleEndian.Uint32(body[n-8 : n-4]))
	md, err := metadata.NewFileMetaData(body[n-8-size:n-8], nil)
	if err != nil {
		t.Fatal(err)
	}
	md.NumRows = total
	for _, rg := range md.RowGroups {
		rg.NumRows = group
	}
	footer, err := md.Serialize(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := append(append([]byte{}, body[:n-8-size]...), footer...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(footer)))
	return append(out, "PAR1"...)
}

// A Parquet file's metadata must not make the reader do more set-up work
// than the largest file the cell limit allows, nor return rows it does not
// list. Each case is just past (or at) one limit.
func TestImportParquetMetadataLimits(t *testing.T) {
	// The footer length is read before Arrow parses anything: a file that is
	// only zeros and a tail naming a 17 MiB footer must stop there.
	hugeFooter := make([]byte, 17<<20+8)
	binary.LittleEndian.PutUint32(hugeFooter[len(hugeFooter)-8:], 17<<20)
	copy(hugeFooter[len(hugeFooter)-4:], "PAR1")

	cases := map[string]struct {
		body    []byte
		want    error // nil: accepted
		message string
		empty   bool // accepted with no rows
	}{
		"footer too large":     {body: hugeFooter, want: ErrParquetLayout, message: "analytics: this Parquet file's metadata is 17,825,792 bytes; a preview reads at most 16 MiB of it. Write the file with fewer row groups or columns and import it again."},
		"columns at the limit": {body: stringGrid(t, 1, maxParquetColumns, 1)},
		"one column over":      {body: stringGrid(t, 1, maxParquetColumns+1, 1), want: ErrParquetLayout, message: "analytics: this Parquet file has 3,001 columns, counting each nested field; a preview reads at most 3,000. Write the file with fewer columns and import it again."},
		"chunks at the limit":  {body: stringGrid(t, MaxImportRows, 100, 100)},
		"one row group over":   {body: stringGrid(t, MaxImportRows, 100, 99), want: ErrParquetLayout, message: "analytics: this Parquet file stores the rows a preview reads in 102 row groups of 100 columns, 10,200 column chunks; a preview reads at most 10,000. Write the file with larger row groups and import it again."},
		"later groups unread":  {body: stringGrid(t, 2*MaxImportRows, 100, 100)},
		"counts do not add up": {body: forgeRows(t, parquetGrid(t, 100, 10), 100, 1), want: errParquetRows},
		"groups list too few":  {body: forgeRows(t, parquetGrid(t, 1000, 1000), 1, 1), want: errParquetRows},
		"groups list too many": {body: forgeRows(t, parquetGrid(t, 10, 100), 5000, 5000), want: errParquetRows},
		// Nothing is decoded for a file that lists no rows.
		"no rows listed": {body: forgeRows(t, parquetGrid(t, 10, 10), 0, 0), empty: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "f.parquet")
			writeFile(t, path, c.body)
			ds, err := ImportTabular(context.Background(), path)
			if c.want == nil {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if c.empty && len(ds.Rows) != 0 {
					t.Fatalf("got %d rows from a file that lists none", len(ds.Rows))
				}
				return
			}
			if !errors.Is(err, c.want) || !reflect.DeepEqual(ds, Dataset{}) {
				t.Fatalf("got %d rows, %v; want %v and no data", len(ds.Rows), err, c.want)
			}
			if c.message != "" && err.Error() != c.message {
				t.Errorf("message\n got %q\nwant %q", err.Error(), c.message)
			}
		})
	}
}

// Refusing a forged or costly layout must cost no more than reading the
// largest file the cell limit allows (1,000 × 1,000: about 112 MB).
func TestImportParquetMetadataLimitsStopEarly(t *testing.T) {
	for name, body := range map[string][]byte{
		"forged.parquet": forgeRows(t, parquetGrid(t, 1000, 1000), 1, 1),
		"groups.parquet": stringGrid(t, MaxImportRows, 100, 50),
		"wide.parquet":   stringGrid(t, 1, 3*maxParquetColumns, 1),
	} {
		path := filepath.Join(t.TempDir(), name)
		writeFile(t, path, body)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, err := ImportTabular(context.Background(), path)
		runtime.ReadMemStats(&after)
		if err == nil {
			t.Fatalf("%s: accepted; want a refusal", name)
		}
		if got := after.TotalAlloc - before.TotalAlloc; got > 64<<20 {
			t.Errorf("%s: allocated %d bytes before refusing; want under 64 MiB", name, got)
		}
		t.Logf("%s: allocated %d bytes", name, after.TotalAlloc-before.TotalAlloc)
	}
}
