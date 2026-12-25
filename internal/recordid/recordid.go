// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package recordid makes the IDs of new stored records.
package recordid

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"time"
)

// New returns prefix, an underscore, and a version 7 UUID (RFC 9562, section
// 5.7) as 32 lowercase hexadecimal characters without hyphens: 48 bits of Unix
// milliseconds, then 74 random bits around the version and variant.
//
// An ID therefore shows when its record was made, and is not a secret. IDs
// made within one millisecond have no order, and stored IDs of other forms
// stay valid: readers must treat an ID as an opaque string.
//
// It does not use uuid.NewV7, which ends the program when the system has no
// random bytes to give; here the caller gets the error and saves nothing.
func New(prefix string) (string, error) {
	var id [16]byte
	if _, err := io.ReadFull(rand.Reader, id[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	var clock [8]byte
	binary.BigEndian.PutUint64(clock[:], uint64(time.Now().UnixMilli()))
	copy(id[:6], clock[2:])
	id[6] = 0x70 | id[6]&0x0f
	id[8] = 0x80 | id[8]&0x3f
	return prefix + "_" + hex.EncodeToString(id[:]), nil
}
