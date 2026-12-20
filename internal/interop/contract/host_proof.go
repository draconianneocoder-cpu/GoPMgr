// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"
)

// HostProof authenticates the worker's nonce and the operation ID from the
// validated bootstrap. The caller owns the credential and its lifetime.
func HostProof(key *[32]byte, nonceHex, operationID string) (string, error) {
	if key == nil || operationID == "" || !utf8.ValidString(operationID) {
		return "", errors.New("invalid host proof bootstrap metadata")
	}
	if len(nonceHex) != 64 || strings.ContainsAny(nonceHex, "ABCDEF") {
		return "", errors.New("invalid host proof nonce")
	}
	nonce, err := hex.DecodeString(nonceHex)
	if err != nil {
		return "", errors.New("invalid host proof nonce")
	}
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("GoPMgr/interop/v1/host-proof\x00"))
	mac.Write(nonce)
	mac.Write([]byte(operationID))
	return hex.EncodeToString(mac.Sum(nil)), nil
}
