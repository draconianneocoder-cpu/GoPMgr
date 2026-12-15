// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package analytics

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// readJSON reads a JSON array of rows, or a sequence of JSON values such as
// newline-delimited JSON (NDJSON). Each object is one row; its keys are
// columns, in the order they first appear. A file of non-object values has
// one column named "json", as the DuckDB engine had. Rows are decoded one at
// a time, so a large file is read only as far as the row cap.
func readJSON(ctx context.Context, r io.Reader, ndjson bool) (Dataset, int64, error) {
	br := bufio.NewReader(r)
	if b, _ := br.Peek(len(utf8BOM)); bytes.Equal(b, utf8BOM) {
		_, _ = br.Discard(len(utf8BOM))
	}
	first, err := firstNonSpace(br)
	if errors.Is(err, io.EOF) {
		return Dataset{}, 0, errors.New("analytics: the file is empty")
	}
	if err != nil {
		return Dataset{}, 0, fmt.Errorf("analytics: read file: %w", err)
	}
	var rowStart int64 // where the value being decoded began
	limiter := &recordLimiter{r: br, rowStart: func() int64 { return rowStart }}
	dec := json.NewDecoder(limiter)
	dec.UseNumber()
	array := first == '[' && !ndjson
	if array {
		if _, err := dec.Token(); err != nil {
			return Dataset{}, 0, jsonError(err)
		}
	}

	// Each value is converted as it is read, so the cell and text limits stop
	// the file early and a row's raw bytes and repeated keys are not kept.
	type cellAt struct {
		col  int
		cell any
	}
	var rows [][]cellAt
	var columns []string
	index := map[string]int{}
	var text int64
	objects := false
	truncated := false
	for {
		if len(rows)%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return Dataset{}, 0, err
			}
		}
		if array && !dec.More() {
			break
		}
		var raw json.RawMessage
		start := dec.InputOffset()
		rowStart = start
		if err := dec.Decode(&raw); errors.Is(err, io.EOF) && !array {
			break
		} else if err != nil {
			return Dataset{}, 0, jsonError(err)
		}
		// The decoder drops a read error when the value it is reading ends in
		// the same read, so the limiter alone can miss a row that crosses the
		// cap; measure the row as well.
		if dec.InputOffset()-start > maxRecordBytes {
			return Dataset{}, 0, ErrRecordTooLarge
		}
		if len(rows) == MaxImportRows {
			truncated = true
			break
		}
		if len(rows) == 0 {
			objects = raw[0] == '{'
		} else if (raw[0] == '{') != objects {
			return Dataset{}, 0, fmt.Errorf("analytics: row %d mixes objects with other JSON values", len(rows)+1)
		}
		kvs := []keyValue{{"json", raw}}
		if objects {
			if kvs, err = orderedObject(raw); err != nil {
				return Dataset{}, 0, jsonError(err)
			}
		}
		row := make([]cellAt, len(kvs))
		for k, kv := range kvs {
			col, ok := index[kv.key]
			if !ok {
				col = len(columns)
				index[kv.key] = col
				columns = append(columns, kv.key)
				text += encodedLen(kv.key)
			}
			cell, err := jsonCell(kv.value)
			if err != nil {
				return Dataset{}, 0, jsonError(err)
			}
			text += valueLen(cell)
			row[k] = cellAt{col, cell}
		}
		rows = append(rows, row)
		// Every row gets every column, so the rows read times the columns
		// seen so far bound the result: a dense key union (R-21) stops here.
		if cellsOver(len(rows), len(columns)) {
			return Dataset{}, 0, &cellLimitError{rows: len(rows), columns: len(columns), partial: true}
		}
		if text > MaxImportBytes {
			return Dataset{}, 0, &textLimitError{rows: len(rows)}
		}
	}
	// dec.More reports false on a read error as well as at the end, so an
	// array must be seen to close.
	if array && !truncated {
		if _, err := dec.Token(); err != nil {
			return Dataset{}, 0, jsonError(err)
		}
		// The decoder may have read beyond the closing bracket. Inspect its
		// buffered bytes before the underlying reader so trailing values
		// cannot be silently discarded.
		tail := bufio.NewReader(io.MultiReader(dec.Buffered(), br))
		for n := 0; ; n++ {
			if n%4096 == 0 {
				if err := ctx.Err(); err != nil {
					return Dataset{}, 0, err
				}
			}
			b, err := tail.ReadByte()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return Dataset{}, 0, jsonError(err)
			}
			if b != ' ' && b != '\t' && b != '\r' && b != '\n' {
				return Dataset{}, 0, errors.New("analytics: unexpected data after JSON array")
			}
		}
	}
	if len(rows) == 0 {
		return Dataset{}, 0, errors.New("analytics: the file contains no rows")
	}
	if len(columns) == 0 {
		return Dataset{}, 0, errors.New("analytics: the file's objects have no fields")
	}
	// Keys were counted as read; count the names they become.
	names := uniqueNames(columns)
	if text += namesLen(names) - namesLen(columns); text > MaxImportBytes {
		return Dataset{}, 0, &textLimitError{rows: len(rows)}
	}
	ds := Dataset{Columns: names, Rows: make([][]any, 0, len(rows)), Truncated: truncated}
	for _, kvs := range rows {
		row := make([]any, len(columns))
		for _, c := range kvs {
			row[c.col] = c.cell
		}
		ds.Rows = append(ds.Rows, row)
	}
	return ds, text, nil
}

func jsonError(err error) error {
	if errors.Is(err, ErrRecordTooLarge) {
		return err
	}
	var se *json.SyntaxError
	if errors.As(err, &se) {
		return fmt.Errorf("analytics: invalid JSON at byte %d: %w", se.Offset, err)
	}
	return fmt.Errorf("analytics: read JSON: %w", err)
}

func firstNonSpace(br *bufio.Reader) (byte, error) {
	for {
		b, err := br.ReadByte()
		if err != nil {
			return 0, err
		}
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		}
		return b, br.UnreadByte()
	}
}

type keyValue struct {
	key   string
	value json.RawMessage
}

// orderedObject returns an object's fields in source order. A repeated key
// keeps its first position and its last value.
func orderedObject(raw json.RawMessage) ([]keyValue, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil { // '{'
		return nil, err
	}
	var out []keyValue
	pos := map[string]int{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if i, ok := pos[key]; ok {
			out[i].value = v
			continue
		}
		pos[key] = len(out)
		out = append(out, keyValue{key, v})
	}
	return out, nil
}

// jsonCell converts one JSON value. Integers stay exact (as text beyond
// what JavaScript holds exactly); objects and arrays become compact JSON.
func jsonCell(raw json.RawMessage) (any, error) {
	switch raw[0] {
	case 'n':
		return nil, nil
	case 't':
		return true, nil
	case 'f':
		return false, nil
	case '"':
		var s string
		err := json.Unmarshal(raw, &s)
		return s, err
	case '{', '[':
		var b bytes.Buffer
		if err := json.Compact(&b, raw); err != nil {
			return nil, err
		}
		return b.String(), nil
	}
	text := string(raw)
	if isIntegerText(text) {
		if v, err := strconv.ParseInt(text, 10, 64); err == nil {
			return intCell(v), nil
		}
		return text, nil // beyond int64: keep every digit
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return text, nil
	}
	return floatCell(v), nil
}
