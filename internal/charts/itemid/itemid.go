// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package itemid checks the IDs of the items in one chart.
package itemid

import (
	"cmp"
	"errors"
	"fmt"
)

// ErrRepeated means that two items of a chart have the same ID. Links, layouts
// and task maps find an item by its ID, so they would mistake one for the
// other or lose one.
var ErrRepeated = errors.New("have the same internal ID")

// RequireUnique returns ErrRepeated, naming both items, for the first ID in
// items that an earlier item has. describe returns an item's ID and the name
// the user gave it.
func RequireUnique[T any](items []T, describe func(T) (id, name string)) error {
	names := make(map[string]string, len(items))
	for _, item := range items {
		id, name := describe(item)
		if first, taken := names[id]; taken {
			return fmt.Errorf("%q and %q %w", cmp.Or(first, id), cmp.Or(name, id), ErrRepeated)
		}
		names[id] = name
	}
	return nil
}
