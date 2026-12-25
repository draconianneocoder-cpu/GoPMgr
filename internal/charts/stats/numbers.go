// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package stats

import (
	"bytes"
	"encoding/json"
	"math"
)

// Numbers is a list of numbers in which NaN stands for a box the user left
// empty. An empty box is null in JSON, which a []float64 reads as 0: a value
// nobody entered. Entries keep their position, so code that reads the list
// must skip the empty ones rather than remove them.
type Numbers []float64

// Number is a single number that may be empty, with the same rule as
// Numbers. A key missing from the JSON is still 0.
type Number float64

func empty(v float64) bool { return math.IsNaN(v) }

// UnmarshalJSON reads null entries as empty, and null in place of the whole
// list as a list without entries.
func (n *Numbers) UnmarshalJSON(data []byte) error {
	if !bytes.Contains(data, []byte("null")) {
		return json.Unmarshal(data, (*[]float64)(n))
	}
	var entries []*float64
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	out := make(Numbers, len(entries))
	for i, e := range entries {
		out[i] = math.NaN()
		if e != nil {
			out[i] = *e
		}
	}
	*n = out
	return nil
}

// MarshalJSON writes empty entries as null.
func (n Numbers) MarshalJSON() ([]byte, error) {
	if len(n.given()) == len(n) {
		return json.Marshal([]float64(n))
	}
	entries := make([]*float64, len(n))
	for i := range n {
		if !empty(n[i]) {
			entries[i] = &n[i]
		}
	}
	return json.Marshal(entries)
}

// given returns the entries that are not empty: n itself if none are.
func (n Numbers) given() []float64 {
	for i, v := range n {
		if !empty(v) {
			continue
		}
		out := append([]float64{}, n[:i]...)
		for _, v := range n[i+1:] {
			if !empty(v) {
				out = append(out, v)
			}
		}
		return out
	}
	return n
}

// UnmarshalJSON reads null as empty.
func (n *Number) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*n = Number(math.NaN())
		return nil
	}
	return json.Unmarshal(data, (*float64)(n))
}
