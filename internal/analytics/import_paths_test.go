// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package analytics

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/compress"
	"github.com/apache/arrow-go/v18/parquet/metadata"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
)

var selectedRow = Dataset{Columns: []string{"marker", "tag"}, Rows: [][]any{{"selected", "ok"}}}

// writeParquet writes a table of string columns through arrow-go. Path and
// limit tests only; format correctness uses the DuckDB-written fixtures.
func writeParquet(t *testing.T, cols map[string][]string, order []string, codec compress.Compression) []byte {
	t.Helper()
	fields := make([]arrow.Field, len(order))
	arrs := make([]arrow.Array, len(order))
	for i, name := range order {
		fields[i] = arrow.Field{Name: name, Type: arrow.BinaryTypes.String}
		b := array.NewStringBuilder(memory.DefaultAllocator)
		b.AppendValues(cols[name], nil)
		arrs[i] = b.NewArray()
	}
	rec := array.NewRecordBatch(arrow.NewSchema(fields, nil), arrs, int64(len(cols[order[0]])))
	tbl := array.NewTableFromRecords(rec.Schema(), []arrow.RecordBatch{rec})
	var buf bytes.Buffer
	props := parquet.NewWriterProperties(parquet.WithCompression(codec))
	if err := pqarrow.WriteTable(tbl, &buf, 1<<20, props, pqarrow.DefaultWriterProps()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func selectedBodies(t *testing.T) map[string][]byte {
	return map[string][]byte{
		"csv":     []byte("marker,tag\nselected,ok\n"),
		"json":    []byte(`[{"marker":"selected","tag":"ok"}]`),
		"parquet": writeParquet(t, map[string][]string{"marker": {"selected"}, "tag": {"ok"}}, []string{"marker", "tag"}, compress.Codecs.Snappy),
	}
}

func writeFile(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires privileges: %v", err)
		}
		t.Fatal(err)
	}
}

func assertImport(t *testing.T, path string, want Dataset) {
	t.Helper()
	ds, err := ImportTabular(context.Background(), path)
	if err != nil {
		t.Fatalf("ImportTabular(%q): %v", path, err)
	}
	if !reflect.DeepEqual(ds, want) {
		t.Fatalf("ImportTabular(%q) = %#v, want %#v", path, ds, want)
	}
}

// Names that DuckDB would have expanded as globs are ordinary file names
// now: the selected file is read and its neighbours are not.
func TestImportTabularReadsLiteralNames(t *testing.T) {
	names := []string{"résumé 2026", "it's-data", "data]", "data{1,2}", "data[12]", "data[", "data*", "data?"}
	for ext, body := range selectedBodies(t) {
		for _, name := range names {
			if runtime.GOOS == "windows" && strings.ContainsAny(name, "*?") {
				continue // invalid in Windows file names
			}
			for _, placement := range []string{"filename", "parent"} {
				t.Run(ext+"/"+name+"/"+placement, func(t *testing.T) {
					dir := t.TempDir()
					selected := filepath.Join(dir, name+"."+ext)
					neighbour := filepath.Join(dir, "data1."+ext)
					if placement == "parent" {
						selected = filepath.Join(dir, name, "data."+ext)
						neighbour = filepath.Join(dir, "data1", "data."+ext)
					}
					writeFile(t, selected, body)
					writeFile(t, neighbour, []byte("unselected-neighbour\x00invalid"))
					assertImport(t, selected, selectedRow)
				})
			}
		}
	}
}

func TestImportTabularSymlinksKeepSourceIdentity(t *testing.T) {
	body := []byte("marker,tag\nselected,ok\n")
	dir := t.TempDir()

	// The format comes from the selected name, even if its target has none.
	target := filepath.Join(dir, "source")
	writeFile(t, target, body)
	alias := filepath.Join(dir, "alias.csv")
	symlink(t, target, alias)
	assertImport(t, alias, selectedRow)

	// jump/.. resolves through the symlink, not by cleaning the path first,
	// which would select the decoy beside it.
	realDir := filepath.Join(dir, "real")
	writeFile(t, filepath.Join(realDir, "selected.csv"), body)
	if err := os.MkdirAll(filepath.Join(realDir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "selected.csv"), []byte("marker,tag\ndecoy,wrong\n"))
	jump := filepath.Join(dir, "jump")
	symlink(t, filepath.Join(realDir, "nested"), jump)
	viaJump := jump + string(filepath.Separator) + ".." + string(filepath.Separator) + "selected.csv"
	assertImport(t, viaJump, selectedRow)
	if err := os.Remove(filepath.Join(dir, "selected.csv")); err != nil {
		t.Fatal(err)
	}
	assertImport(t, viaJump, selectedRow)
}

// Partition columns come from the path the user selected when it refers to
// the file being read, as with the DuckDB engine.
func TestImportTabularPreservesSelectedPathPartitions(t *testing.T) {
	for ext, body := range selectedBodies(t) {
		for _, c := range []struct {
			name, target, selected string
			year                   int64
		}{
			{"target-partition", "year=2026/data.", "alias.", 0},
			{"selected-partition", "data.", "year=2025/alias.", 2025},
			{"direct-partition", "year=2027/data.", "year=2027/data.", 2027},
		} {
			t.Run(ext+"/"+c.name, func(t *testing.T) {
				dir := t.TempDir()
				target := filepath.Join(dir, c.target+ext)
				selected := filepath.Join(dir, c.selected+ext)
				writeFile(t, target, body)
				if target != selected {
					symlink(t, target, selected)
				}
				want := Dataset{Columns: []string{"marker", "tag"}, Rows: [][]any{{"selected", "ok"}}}
				if c.year != 0 {
					want.Columns = append(want.Columns, "year")
					want.Rows[0] = append(want.Rows[0], c.year)
				}
				assertImport(t, selected, want)
			})
		}
	}
	t.Run("existing column wins", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "marker=x", "data.csv")
		writeFile(t, p, []byte("marker,tag\nselected,ok\n"))
		assertImport(t, p, selectedRow)
	})
	// A partition value is typed as the same text in a file cell would be
	// (R-23): leading zeros and integers beyond int64 stay text, booleans
	// become booleans, and canonical numbers stay numbers.
	for dir, want := range map[string]any{
		"zip=001":                 "001",
		"n=-007":                  "-007",
		"id=99999999999999999999": "99999999999999999999",
		"big=9007199254740993":    "9007199254740993",
		"flag=true":               true,
		"flag=TRUE":               true,
		"year=2025":               int64(2025),
		"rate=1.5":                1.5,
		"day=2026-01-01":          "2026-01-01",
		"v=null":                  "null",
		"k=":                      nil,
	} {
		t.Run("typed like a cell/"+dir, func(t *testing.T) {
			key, _, _ := strings.Cut(dir, "=")
			p := filepath.Join(t.TempDir(), dir, "data.csv")
			writeFile(t, p, []byte("marker,tag\nselected,ok\n"))
			assertImport(t, p, Dataset{Columns: []string{"marker", "tag", key}, Rows: [][]any{{"selected", "ok", want}}})
		})
	}
}

func TestImportTabularFailures(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.csv")
	writeFile(t, valid, []byte("marker,tag\nselected,ok\n"))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, p := range []string{valid, filepath.Join("testdata", "import", "array.json"), filepath.Join("testdata", "import", "types-zstd.parquet")} {
		if ds, err := ImportTabular(ctx, p); !errors.Is(err, context.Canceled) || !reflect.DeepEqual(ds, Dataset{}) {
			t.Errorf("cancelled import of %s = %#v, %v", p, ds, err)
		}
	}
	for name, body := range map[string][]byte{
		"broken.parquet":           []byte("not parquet"),
		"garbage.parquet":          append(append([]byte("PAR1"), bytes.Repeat([]byte{0xff}, 64)...), []byte("\x10\x00\x00\x00PAR1")...),
		"broken.json":              []byte(`[{"a":1},`),
		"trailing.json":            []byte(`[{"a":1},]`),
		"after-array-garbage.json": []byte(`[{"a":1}] garbage`),
		"after-array-value.json":   []byte(`[{"a":1}][{"a":2}]`),
		"after-array-far.json":     []byte(`[{"a":1}]` + strings.Repeat(" ", 64<<10) + "x"), // beyond the decoder's buffer
		"mixed.json":               []byte(`[{"a":1}, 2]`),
		"empty.json":               []byte(`[]`),
		"noquote.csv":              []byte("a,b\n\"x,1\n"),
	} {
		p := filepath.Join(dir, name)
		writeFile(t, p, body)
		if ds, err := ImportTabular(context.Background(), p); err == nil || !reflect.DeepEqual(ds, Dataset{}) {
			t.Errorf("%s = %#v, %v; want an error and no data", name, ds, err)
		}
	}
	for _, p := range []string{filepath.Join(dir, "data.xlsx"), filepath.Join(dir, "missing.csv")} {
		if _, err := ImportTabular(context.Background(), p); err == nil {
			t.Errorf("%s was accepted", p)
		}
	}
	folder := filepath.Join(dir, "folder.csv")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportTabular(context.Background(), folder); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a directory was accepted: %v", err)
	}
	assertImport(t, valid, selectedRow) // nothing above left state behind
}

func TestImportJSONSequencesAndArrayWhitespace(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, body string
		want       Dataset
	}{
		{"array.json", "[{\"a\":1}] \t\r\n", Dataset{Columns: []string{"a"}, Rows: [][]any{{int64(1)}}}},
		{"sequence.json", "{\"a\":1} {\"a\":2}", Dataset{Columns: []string{"a"}, Rows: [][]any{{int64(1)}, {int64(2)}}}},
		{"sequence.ndjson", "[1]\n[2]\n", Dataset{Columns: []string{"json"}, Rows: [][]any{{"[1]"}, {"[2]"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name)
			writeFile(t, path, []byte(tc.body))
			assertImport(t, path, tc.want)
		})
	}
}

func TestImportTabularRefusesFIFOWithoutBlocking(t *testing.T) {
	fifo := makeFIFO(t)
	done := make(chan error, 1)
	go func() {
		_, err := ImportTabular(context.Background(), fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("FIFO import err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ImportTabular blocked on a FIFO")
	}
}

func TestImportTabularCapsOneRecordNotTheFile(t *testing.T) {
	dir := t.TempDir()
	huge := strings.Repeat("x", maxRecordBytes+1)
	for name, body := range map[string]string{
		"line.csv":    "a\n" + huge + "\n",
		"value.json":  `[{"a":"` + huge + `"}]`,
		"line.ndjson": `{"a":"` + huge + `"}` + "\n",
	} {
		p := filepath.Join(dir, name)
		writeFile(t, p, []byte(body))
		if _, err := ImportTabular(context.Background(), p); !errors.Is(err, ErrRecordTooLarge) {
			t.Errorf("%s: err = %v, want ErrRecordTooLarge", name, err)
		}
	}
	// Many ordinary rows adding up to more than the record cap are fine.
	var b strings.Builder
	b.WriteString("a\n")
	row := strings.Repeat("y", 4096) + "\n"
	for b.Len() < 2*maxRecordBytes {
		b.WriteString(row)
	}
	p := filepath.Join(dir, "many.csv")
	writeFile(t, p, []byte(b.String()))
	ds, err := ImportTabular(context.Background(), p)
	if err != nil || len(ds.Rows) == 0 {
		t.Fatalf("a file larger than the record cap: rows=%d err=%v", len(ds.Rows), err)
	}
}

func TestImportTabularTruncationIsExact(t *testing.T) {
	// 100 columns: at the row cap the result is exactly MaxImportCells, so a
	// longer file is truncated, not refused.
	dir := t.TempDir()
	var header, line, object strings.Builder
	for c := range 100 {
		if c > 0 {
			header.WriteByte(',')
			line.WriteByte(',')
			object.WriteByte(',')
		}
		fmt.Fprintf(&header, "c%d", c)
		line.WriteByte('1')
		fmt.Fprintf(&object, `"c%d":1`, c)
	}
	for rows, want := range map[int]bool{MaxImportRows: false, MaxImportRows + 1: true} {
		var csvBody, ndjson strings.Builder
		csvBody.WriteString(header.String() + "\n")
		for i := 0; i < rows; i++ {
			csvBody.WriteString(line.String() + "\n")
			ndjson.WriteString("{" + object.String() + "}\n")
		}
		array := "[" + strings.TrimSuffix(strings.ReplaceAll(ndjson.String(), "\n", ","), ",") + "]"
		for name, body := range map[string]string{"t.csv": csvBody.String(), "t.ndjson": ndjson.String(), "t.json": array} {
			p := filepath.Join(dir, name)
			writeFile(t, p, []byte(body))
			ds, err := ImportTabular(context.Background(), p)
			if err != nil || ds.Truncated != want || len(ds.Rows) != MaxImportRows || len(ds.Columns) != 100 {
				t.Errorf("%s with %d rows: truncated=%t rows=%d columns=%d err=%v; want truncated=%t", name, rows, ds.Truncated, len(ds.Rows), len(ds.Columns), err, want)
			}
		}
	}
}

// csvGrid is a header c0..c(cols-1) and rows lines of "1".
func csvGrid(rows, cols int) []byte {
	var b strings.Builder
	for c := range cols {
		if c > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "c%d", c)
	}
	b.WriteByte('\n')
	line := strings.TrimSuffix(strings.Repeat("1,", cols), ",") + "\n"
	for range rows {
		b.WriteString(line)
	}
	return []byte(b.String())
}

// ndjsonKeys is rows objects whose keys, taken together, are keys distinct
// names: row i holds key k<i>, and the last row also holds the remainder.
// This is the R-21 shape: a small file with a dense key union.
func ndjsonKeys(rows, keys int) []byte {
	var b strings.Builder
	for i := range rows {
		fmt.Fprintf(&b, `{"k%d":1`, i)
		if i == rows-1 {
			for k := rows; k < keys; k++ {
				fmt.Fprintf(&b, `,"k%d":1`, k)
			}
		}
		b.WriteString("}\n")
	}
	return []byte(b.String())
}

func parquetGrid(t *testing.T, rows, cols int) []byte {
	t.Helper()
	values := make([]string, rows)
	for i := range values {
		values[i] = "1"
	}
	data := map[string][]string{}
	order := make([]string, cols)
	for c := range order {
		order[c] = fmt.Sprintf("c%d", c)
		data[order[c]] = values
	}
	return writeParquet(t, data, order, compress.Codecs.Snappy)
}

// understateRows rewrites a Parquet file's footer so the file and every row
// group claim one row while the pages keep every row: metadata must not be
// trusted to bound the result.
func understateRows(t *testing.T, body []byte) []byte {
	t.Helper()
	n := len(body)
	size := int(binary.LittleEndian.Uint32(body[n-8 : n-4]))
	md, err := metadata.NewFileMetaData(body[n-8-size:n-8], nil)
	if err != nil {
		t.Fatal(err)
	}
	md.NumRows = 1
	for _, rg := range md.RowGroups {
		rg.NumRows = 1
	}
	footer, err := md.Serialize(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := append(append([]byte{}, body[:n-8-size]...), footer...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(footer)))
	return append(out, "PAR1"...)
}

// No format may return more than MaxImportCells cells (R-21). At the limit
// the import succeeds; over it, the import fails with no data and says why.
func TestImportTabularCellLimit(t *testing.T) {
	dir := t.TempDir()
	type tc struct {
		path       string
		body       []byte
		rows, cols int    // accepted shape; 0 rows means refused
		message    string // exact refusal text, when the case pins it
	}
	refusal := func(shape string) string {
		return "analytics: this file needs more than 1,000,000 cells (rows × columns) to preview: " + shape + ". Remove columns or rows and import it again."
	}
	cases := map[string]tc{
		"csv at the limit":    {path: "a.csv", body: csvGrid(10000, 100), rows: 10000, cols: 100},
		"csv one column over": {path: "b.csv", body: csvGrid(10000, 101), message: refusal("it has more than 9,900 rows and 101 columns")},
		"csv header only":     {path: "c.csv", body: []byte(strings.Repeat(",", 1_000_000) + "\n"), message: refusal("it has 1,000,001 columns")},
		// No header: every record is data, one more than the early bound counts.
		"csv headerless one row over": {path: "d.csv", body: []byte(strings.Repeat(strings.TrimSuffix(strings.Repeat("1,", 1000), ",")+"\n", 1001)), message: refusal("it has 1,001 rows and 1,000 columns")},
		"ndjson at the limit":         {path: "a.ndjson", body: ndjsonKeys(1000, 1000), rows: 1000, cols: 1000},
		// Stopped early: the union is still growing, so columns are a lower bound.
		"ndjson keys stop early":          {path: "c.ndjson", body: ndjsonKeys(2000, 2000), message: refusal("it has 2,000 rows and more than 500 columns")},
		"ndjson one key over":             {path: "b.ndjson", body: ndjsonKeys(1000, 1001), message: refusal("it has 1,000 rows and 1,001 columns")},
		"parquet at the limit":            {path: "a.parquet", body: parquetGrid(t, 10000, 100), rows: 10000, cols: 100},
		"parquet one column over":         {path: "b.parquet", body: parquetGrid(t, 10000, 101), message: refusal("by its metadata, it has 10,000 rows and 101 columns")},
		"parquet footer understates rows": {path: "d.parquet", body: understateRows(t, parquetGrid(t, 10000, 101)), message: refusal("it has more than 9,900 rows and 101 columns")},
		"parquet truncated over":          {path: "c.parquet", body: parquetGrid(t, 10001, 101), message: refusal("by its metadata, its first 10,000 rows have 101 columns")},
		"partition pushes over":           {path: "p=1/d.csv", body: csvGrid(10000, 100), message: refusal("it has 10,000 rows and 101 columns, including 1 from its folder names")},
		// c0=x is skipped (the file has c0), so only p is added: exactly at
		// the limit. Counting skipped keys would refuse it.
		"partition already a column": {path: "c0=x/p=1/d.csv", body: csvGrid(10000, 99), rows: 10000, cols: 100},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(dir, name, c.path)
			writeFile(t, p, c.body)
			ds, err := ImportTabular(context.Background(), p)
			if c.rows > 0 {
				if err != nil || len(ds.Rows) != c.rows || len(ds.Columns) != c.cols {
					t.Fatalf("rows=%d columns=%d err=%v; want %d×%d", len(ds.Rows), len(ds.Columns), err, c.rows, c.cols)
				}
				return
			}
			if !errors.Is(err, ErrTooManyCells) || !reflect.DeepEqual(ds, Dataset{}) {
				t.Fatalf("got %d×%d, %v; want ErrTooManyCells and no data", len(ds.Rows), len(ds.Columns), err)
			}
			if c.message != "" && err.Error() != c.message {
				t.Fatalf("message:\n got %q\nwant %q", err.Error(), c.message)
			}
		})
	}
}

// A file far over MaxImportCells is refused before its dense result is
// built (R-21): each format's early check must stop it, not only an exact
// count after the rows exist. Each shape could produce millions of cells.
// TotalAlloc is measured around ImportTabular alone. Measured 2026-12-15,
// Go 1.27.5 darwin/arm64, plain and -race (repeat runs were identical):
//
//	shape         refused early   check moved after the rows exist
//	keys.ndjson   1.7–2.1 MB      67.8 MB
//	wide.csv      19.7 MB         176.6 MB
//	wide.parquet  2.9–3.0 MB      163.8 MB
//
// Each limit is at most a quarter of the late figure. Not parallel:
// TotalAlloc is process-wide.
func TestImportTabularCellLimitStopsEarly(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name  string
		body  []byte
		limit uint64
	}{
		{"keys.ndjson", ndjsonKeys(2000, 2000), 16 << 20},
		{"wide.csv", csvGrid(2500, 4000), 40 << 20},
		{"wide.parquet", parquetGrid(t, 2000, 1000), 32 << 20},
	} {
		p := filepath.Join(dir, c.name)
		writeFile(t, p, c.body)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, err := ImportTabular(context.Background(), p)
		runtime.ReadMemStats(&after)
		used := after.TotalAlloc - before.TotalAlloc
		t.Logf("%s: allocated %d bytes", c.name, used)
		if !errors.Is(err, ErrTooManyCells) {
			t.Fatalf("%s: err = %v, want ErrTooManyCells", c.name, err)
		}
		if used > c.limit {
			t.Errorf("%s: allocated %d bytes before refusing, want at most %d", c.name, used, c.limit)
		}
	}
}

// A Parquet file whose pages need more memory than the cap is refused
// rather than allowed to exhaust memory.
func TestImportTabularParquetMemoryCap(t *testing.T) {
	big := strings.Repeat("z", 4<<20)
	body := writeParquet(t, map[string][]string{"blob": {big}}, []string{"blob"}, compress.Codecs.Zstd)
	if len(body) > 1<<20 {
		t.Fatalf("fixture is not compressed: %d bytes", len(body))
	}
	p := filepath.Join(t.TempDir(), "bomb.parquet")
	writeFile(t, p, body)
	old := parquetMemoryLimit
	t.Cleanup(func() { parquetMemoryLimit = old })
	parquetMemoryLimit = 1 << 20
	if _, err := ImportTabular(context.Background(), p); !errors.Is(err, ErrParquetMemory) {
		t.Fatalf("err = %v, want ErrParquetMemory", err)
	}
	parquetMemoryLimit = old
	ds, err := ImportTabular(context.Background(), p)
	if err != nil || len(ds.Rows) != 1 || ds.Rows[0][0] != big {
		t.Fatalf("under the normal cap: rows=%d err=%v", len(ds.Rows), err)
	}
}

// cancelTailReader cancels after the decoder has consumed the array and is
// reading the following whitespace, without relying on timing.
type cancelTailReader struct {
	r      *strings.Reader
	cancel context.CancelFunc
	read   int
}

func (r *cancelTailReader) Read(p []byte) (int, error) {
	if len(p) > 32 {
		p = p[:32]
	}
	n, err := r.r.Read(p)
	r.read += n
	if r.read >= 1024 {
		r.cancel()
	}
	return n, err
}

func TestImportJSONArrayTrailingWhitespaceCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &cancelTailReader{r: strings.NewReader(`[{"a":1}]` + strings.Repeat(" ", 8192)), cancel: cancel}
	ds, err := readJSON(ctx, r, false)
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(ds, Dataset{}) {
		t.Fatalf("cancelled trailing whitespace = %#v, %v; want cancellation and no data", ds, err)
	}
}
