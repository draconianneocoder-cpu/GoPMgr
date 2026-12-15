// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package analytics

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/file"
	"github.com/apache/arrow-go/v18/parquet/metadata"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
)

// parquetMemoryLimit caps allocations routed through Arrow while reading one
// file, including its page buffers. Codec-internal allocations may fall outside
// this cap. A variable only so tests can lower it.
var parquetMemoryLimit int64 = 512 << 20

// ErrParquetMemory reports a Parquet file that needs more than
// parquetMemoryLimit to read its first rows.
var ErrParquetMemory = errors.New("analytics: reading the Parquet file needs more than 512 MiB of memory")

// Arrow's cost to set up reading does not depend on the rows read. Measured
// with arrow-go v18.9.0, parsing the footer allocates up to about 80 bytes
// per footer byte for a forged footer (footerCost bounds it before Arrow
// parses), and about 10 for an honest one; decoding then
// costs about 23 KB per column chunk (one column of one row group) and
// 4 × columns² bytes per row group, because Arrow rebuilds a row-group reader
// for each column; and a stored Arrow schema (ARROW:schema) is decoded twice.
// Most of it is Go heap the capped allocator never sees, so these limits
// bound it, each checked before the cost it bounds is paid.
const (
	maxParquetFooterBytes = 16 << 20
	maxParquetColumns     = 3_000     // leaf columns: each nested field counts
	maxParquetElements    = 12_000    // schema elements: leaves and the groups that nest them
	maxParquetChunks      = 10_000    // row groups read × leaf columns
	maxParquetMetadata    = 128 << 20 // footerCost: bounds Arrow's allocation to parse the footer
	maxParquetArrowSchema = 1 << 20
)

// ErrParquetLayout reports a Parquet file whose metadata, columns or row
// groups cost more to set up than the limits above allow.
var ErrParquetLayout = errors.New("analytics: the Parquet file's layout costs too much to preview")

type parquetLayoutError struct{ msg string }

func (e *parquetLayoutError) Error() string        { return "analytics: " + e.msg }
func (e *parquetLayoutError) Is(target error) bool { return target == ErrParquetLayout }

// errParquetRows reports metadata whose row counts disagree with each other
// or with the rows the file holds.
var errParquetRows = errors.New("analytics: malformed Parquet file: its metadata lists a different number of rows than it holds")

// readParquet reads up to MaxImportRows rows through f, the already checked
// handle, in batches. Truncated comes from the file's own row count. It also
// returns the text it kept, as MaxImportBytes counts it.
func readParquet(ctx context.Context, f *os.File, size int64) (ds Dataset, text int64, err error) {
	// Arrow can panic on a malformed file, and the capped allocator refuses
	// an allocation by panicking. Neither may take the application down.
	// recover only sees panics on this goroutine, so the reader must stay
	// serial: ArrowReadProperties.Parallel would move decoding (and these
	// panics) onto other goroutines and crash the app instead.
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok && errors.Is(e, ErrParquetMemory) {
				err = e
				return
			}
			err = fmt.Errorf("analytics: malformed Parquet file: %v", r)
		}
	}()
	if size < 12 {
		return Dataset{}, 0, errors.New("analytics: the file is too short to be Parquet")
	}
	// Nothing is parsed before the footer's size and counts are known.
	var tail [8]byte
	if _, err := f.ReadAt(tail[:], size-8); err != nil {
		return Dataset{}, 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}
	n := int64(binary.LittleEndian.Uint32(tail[:4]))
	if n > maxParquetFooterBytes {
		return Dataset{}, 0, &parquetLayoutError{fmt.Sprintf("this Parquet file's metadata is %s bytes; a preview reads at most %d MiB of it. Write the file with fewer row groups or columns and import it again.", groupDigits(int(n)), maxParquetFooterBytes>>20)}
	}
	if string(tail[4:]) != "PAR1" || n+12 > size {
		return Dataset{}, 0, errors.New("analytics: malformed Parquet file: its footer is missing or encrypted")
	}
	footer := make([]byte, n)
	if _, err := f.ReadAt(footer, size-8-n); err != nil {
		return Dataset{}, 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}
	tally, err := footerCounts(footer)
	if err != nil {
		return Dataset{}, 0, err
	}
	elements, cost := tally.elements, tally.cost()
	if elements > maxParquetElements {
		return Dataset{}, 0, &parquetLayoutError{fmt.Sprintf("this Parquet file's schema has %s fields and nested groups; a preview reads at most %s. Write the file with fewer columns and import it again.", groupDigits(elements), groupDigits(maxParquetElements))}
	}
	if cost > maxParquetMetadata {
		return Dataset{}, 0, &parquetLayoutError{fmt.Sprintf("this Parquet file's metadata could need up to %s MiB of memory to read; a preview allows %s MiB. Write the file with fewer row groups or columns and import it again.", groupDigits(int((cost+1<<20-1)>>20)), groupDigits(maxParquetMetadata>>20))}
	}
	md, err := metadata.NewFileMetaData(footer, nil)
	if err != nil {
		return Dataset{}, 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}
	// From here the metadata gives the result's shape and Arrow's set-up
	// cost, checked before any reader is built. Top-level fields are the
	// result's columns.
	leaves := md.Schema.NumColumns()
	if leaves > maxParquetColumns {
		return Dataset{}, 0, &parquetLayoutError{fmt.Sprintf("this Parquet file has %s columns, counting each nested field; a preview reads at most %s. Write the file with fewer columns and import it again.", groupDigits(leaves), groupDigits(maxParquetColumns))}
	}
	total := md.NumRows
	if total < 0 {
		return Dataset{}, 0, errParquetRows
	}
	if rows, columns := int(min(total, MaxImportRows)), md.Schema.Root().NumFields(); cellsOver(rows, columns) {
		return Dataset{}, 0, &cellLimitError{rows: rows, columns: columns, partial: total > MaxImportRows, fromMetadata: true}
	}
	// The reader trusts each row group's row count to size its reads: a
	// count forged low makes it decode the group in tiny batches. So the
	// counts must add up, and each group read must return what it lists.
	var listed int64
	for _, rg := range md.RowGroups {
		if rg.NumRows < 0 || rg.NumRows > total-listed {
			return Dataset{}, 0, errParquetRows
		}
		listed += rg.NumRows
	}
	if listed != total {
		return Dataset{}, 0, errParquetRows
	}
	want := min(total, MaxImportRows)
	// Read only the leading row groups that list the rows a preview keeps.
	var groups []int
	for claimed := int64(0); claimed < want; {
		claimed += md.RowGroups[len(groups)].NumRows
		groups = append(groups, len(groups))
	}
	if chunks := len(groups) * leaves; chunks > maxParquetChunks {
		return Dataset{}, 0, &parquetLayoutError{fmt.Sprintf("this Parquet file stores the rows a preview reads in %s row groups of %s columns, %s column chunks; a preview reads at most %s. Write the file with larger row groups and import it again.", groupDigits(len(groups)), groupDigits(leaves), groupDigits(chunks), groupDigits(maxParquetChunks))}
	}
	if stored := md.KeyValueMetadata().FindValue("ARROW:schema"); stored != nil && len(*stored) > maxParquetArrowSchema {
		return Dataset{}, 0, &parquetLayoutError{fmt.Sprintf("this Parquet file's stored Arrow schema is %s bytes; a preview reads at most %d MiB of it. Write the file without it or with fewer columns and import it again.", groupDigits(len(*stored)), maxParquetArrowSchema>>20)}
	}

	md.SetSourceFileSize(size)
	mem := &cappedAllocator{limit: parquetMemoryLimit}
	// Column chunks are read whole (the default). The allocator cap bounds
	// that memory. Buffered streaming in arrow-go v18.5.1 mis-read a
	// multi-row-group file DuckDB wrote ("snappy: corrupt input"), which the
	// many.parquet fixture covers.
	// The checked metadata is handed over, so Arrow neither parses the
	// footer again nor reads one the checks never saw. With no decryption
	// properties, Arrow does nothing more for an encrypted file's plaintext
	// footer.
	pf, err := file.NewParquetReader(readerAtOnly{f}, file.WithReadProps(parquet.NewReaderProperties(mem)), file.WithMetadata(md))
	if err != nil {
		return Dataset{}, 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}
	defer func() { _ = pf.Close() }()
	fr, err := pqarrow.NewFileReader(pf, pqarrow.ArrowReadProperties{BatchSize: 1024}, mem)
	if err != nil {
		return Dataset{}, 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}
	schema, err := fr.Schema()
	if err != nil {
		return Dataset{}, 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}

	fields := schema.Fields()
	names := make([]string, len(fields))
	for i, fl := range fields {
		names[i] = fl.Name
	}
	ds = Dataset{Columns: uniqueNames(names), Rows: [][]any{}, Truncated: total > MaxImportRows}
	text = namesLen(ds.Columns)
	if want == 0 {
		return ds, text, nil
	}
	// Each group is read on its own, so the rows it returns can be held to
	// the count it lists; the last may stop early at want.
	for _, g := range groups {
		got, err := readParquetGroup(ctx, fr, g, md.RowGroups[g].NumRows, want, &ds, &text)
		if err != nil {
			return Dataset{}, 0, err
		}
		if int64(len(ds.Rows)) == want {
			return ds, text, nil
		}
		if got < md.RowGroups[g].NumRows {
			return Dataset{}, 0, errParquetRows
		}
	}
	// The groups list at least want rows and each returned what it lists.
	return ds, text, nil
}

// readParquetGroup appends row group g's rows to ds until it holds want,
// counting their text, and returns how many it read. A row past the count
// the group lists makes the file malformed.
func readParquetGroup(ctx context.Context, fr *pqarrow.FileReader, g int, listed, want int64, ds *Dataset, text *int64) (int64, error) {
	rr, err := fr.GetRecordReader(ctx, nil, []int{g})
	if err != nil {
		return 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}
	defer rr.Release()
	var got int64
	for rr.Next() {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		rec := rr.RecordBatch()
		for row := range int(rec.NumRows()) {
			if got == listed {
				return 0, errParquetRows
			}
			if int64(len(ds.Rows)) == want {
				return got, nil
			}
			cells := make([]any, rec.NumCols())
			for c := range cells {
				cells[c] = arrowCell(rec.Column(c), row)
				*text += valueLen(cells[c])
			}
			if *text > MaxImportBytes {
				return 0, &textLimitError{rows: len(ds.Rows) + 1}
			}
			ds.Rows = append(ds.Rows, cells)
			got++
		}
	}
	if err := rr.Err(); err != nil && !errors.Is(err, io.EOF) {
		return 0, fmt.Errorf("analytics: read Parquet: %w", err)
	}
	return got, nil
}

// readerAtOnly hides os.File's Close, so the Parquet reader's Close cannot
// close the caller's handle.
type readerAtOnly struct{ f *os.File }

func (r readerAtOnly) ReadAt(p []byte, off int64) (int, error) { return r.f.ReadAt(p, off) }
func (r readerAtOnly) Seek(off int64, whence int) (int64, error) {
	return r.f.Seek(off, whence)
}
func (r readerAtOnly) Read(p []byte) (int, error) { return r.f.Read(p) }

// arrowCell converts one Arrow value to a JSON-safe cell: numbers JavaScript
// holds exactly stay numbers; decimals, dates, times and nested values are
// text, so nothing is rounded or shown as "[object Object]".
func arrowCell(col arrow.Array, i int) any {
	if col.IsNull(i) {
		return nil
	}
	switch a := col.(type) {
	case *array.Boolean:
		return a.Value(i)
	case *array.Int8:
		return int64(a.Value(i))
	case *array.Int16:
		return int64(a.Value(i))
	case *array.Int32:
		return int64(a.Value(i))
	case *array.Int64:
		return intCell(a.Value(i))
	case *array.Uint8:
		return int64(a.Value(i))
	case *array.Uint16:
		return int64(a.Value(i))
	case *array.Uint32:
		return int64(a.Value(i))
	case *array.Uint64:
		if v := a.Value(i); v <= maxExactJSInteger {
			return int64(v)
		}
		return fmt.Sprint(a.Value(i))
	case *array.Float32:
		return floatCell(float64(a.Value(i)))
	case *array.Float64:
		return floatCell(a.Value(i))
	case *array.String:
		return a.Value(i)
	case *array.LargeString:
		return a.Value(i)
	case *array.Binary:
		return base64.StdEncoding.EncodeToString(a.Value(i))
	case *array.LargeBinary:
		return base64.StdEncoding.EncodeToString(a.Value(i))
	case *array.Date32:
		return a.Value(i).ToTime().Format(time.DateOnly)
	case *array.Date64:
		return a.Value(i).ToTime().Format(time.DateOnly)
	case *array.Timestamp:
		dt := a.DataType().(*arrow.TimestampType)
		t := a.Value(i).ToTime(dt.Unit)
		if dt.TimeZone == "" {
			// A timestamp without a zone is local wall time; do not label it UTC.
			return t.Format("2006-01-02 15:04:05.999999999")
		}
		return t.Format(time.RFC3339Nano)
	case *array.Time32:
		return a.Value(i).ToTime(a.DataType().(*arrow.Time32Type).Unit).Format("15:04:05.999999999")
	case *array.Time64:
		return a.Value(i).ToTime(a.DataType().(*arrow.Time64Type).Unit).Format("15:04:05.999999999")
	case *array.Decimal128:
		return a.Value(i).ToString(a.DataType().(*arrow.Decimal128Type).Scale)
	case *array.Decimal256:
		return a.Value(i).ToString(a.DataType().(*arrow.Decimal256Type).Scale)
	}
	b, err := json.Marshal(col.GetOneForMarshal(i))
	if err != nil {
		return col.ValueStr(i)
	}
	return string(b)
}

// cappedAllocator refuses, by panicking with ErrParquetMemory, any
// allocation that would take the bytes it holds past limit; readParquet
// recovers the panic. Arrow offers no error path from an allocator, and a
// short buffer would corrupt memory instead of failing.
type cappedAllocator struct {
	live  atomic.Int64
	limit int64
}

func (a *cappedAllocator) reserve(n int64) {
	if n < 0 || a.live.Add(n) > a.limit {
		panic(ErrParquetMemory)
	}
}

func (a *cappedAllocator) Allocate(size int) []byte {
	a.reserve(int64(size))
	return memory.DefaultAllocator.Allocate(size)
}

func (a *cappedAllocator) Reallocate(size int, b []byte) []byte {
	if grow := int64(size) - int64(len(b)); grow > 0 {
		a.reserve(grow)
	} else {
		a.live.Add(grow)
	}
	return memory.DefaultAllocator.Reallocate(size, b)
}

func (a *cappedAllocator) Free(b []byte) {
	a.live.Add(-int64(len(b)))
	memory.DefaultAllocator.Free(b)
}
