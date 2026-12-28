// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

type failingPasswordReader struct{}

func (failingPasswordReader) Read([]byte) (int, error) {
	return 0, errors.New("entropy unavailable")
}

func TestHashPasswordReturnsEntropyFailure(t *testing.T) {
	restoreRand := replacePasswordRandReader(t, failingPasswordReader{})
	defer restoreRand()

	_, err := HashPassword("valid password")
	if err == nil || !strings.Contains(err.Error(), "auth: read salt") {
		t.Fatalf("HashPassword error = %v, want read salt error", err)
	}
}

// A damaged or altered hash must be refused before it can cost memory or
// time (MI-6). Each row differs from what HashPassword writes in one setting.
// The recorder stands in for Argon2id, because the unguarded function would
// really ask for the 4 TiB.
func TestVerifyPasswordRefusesSettingsAboveThoseItWrites(t *testing.T) {
	calls := 0
	old := deriveKey
	deriveKey = func(_, _ []byte, _, _ uint32, _ uint8, _ uint32) []byte {
		calls++
		return nil
	}
	t.Cleanup(func() { deriveKey = old })

	encoded := func(settings string, keyLen int) string {
		return "$argon2id$v=19$" + settings +
			"$" + base64.RawStdEncoding.EncodeToString(make([]byte, 16)) +
			"$" + base64.RawStdEncoding.EncodeToString(make([]byte, keyLen))
	}
	for _, tc := range []struct {
		name, encoded string
		wantErr       error
		wantCalls     int
	}{
		{"as written", encoded("m=65536,t=3,p=4", 32), ErrMismatch, 1},
		{"memory", encoded("m=65537,t=3,p=4", 32), ErrInvalidHash, 0},
		{"most memory", encoded("m=4294967295,t=3,p=4", 32), ErrInvalidHash, 0},
		{"passes", encoded("m=65536,t=4,p=4", 32), ErrInvalidHash, 0},
		{"threads", encoded("m=65536,t=3,p=5", 32), ErrInvalidHash, 0},
		{"threads that wrap to zero", encoded("m=65536,t=3,p=256", 32), ErrInvalidHash, 0},
		{"key length", encoded("m=65536,t=3,p=4", 33), ErrInvalidHash, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls = 0
			if err := VerifyPassword("password", tc.encoded); !errors.Is(err, tc.wantErr) || calls != tc.wantCalls {
				t.Fatalf("VerifyPassword = %v after %d derivations, want %v after %d", err, calls, tc.wantErr, tc.wantCalls)
			}
		})
	}
}

func replacePasswordRandReader(t *testing.T, r io.Reader) func() {
	t.Helper()
	original := rand.Reader
	rand.Reader = r
	return func() {
		rand.Reader = original
	}
}

func TestVerifyPasswordRejectsEmptyDerivedKey(t *testing.T) {
	hash := "$argon2id$v=19$m=65536,t=3,p=4$c2FsdHNhbHRzYWx0MTIzNA$"

	if err := VerifyPassword("password", hash); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("VerifyPassword err = %v, want ErrInvalidHash", err)
	}
}

// ----- HashPassword -----

func TestHashPasswordRejectsEmptyPassword(t *testing.T) {
	_, err := HashPassword("")
	if err == nil || !strings.Contains(err.Error(), "auth: empty password") {
		t.Fatalf("HashPassword(\"\") err = %v, want empty password error", err)
	}
}

// ----- VerifyPassword error branches -----

func TestVerifyPassword_WrongPartCount(t *testing.T) {
	if err := VerifyPassword("pw", "$a$b$c$d"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

func TestVerifyPassword_WrongAlgorithm(t *testing.T) {
	if err := VerifyPassword("pw", "$notargon$v=19$m=65536,t=3,p=4$c2FsdA$aGFzaA"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

func TestVerifyPassword_BadVersionScan(t *testing.T) {
	if err := VerifyPassword("pw", "$argon2id$v=bad$m=65536,t=3,p=4$c2FsdA$aGFzaA"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

func TestVerifyPassword_WrongVersion(t *testing.T) {
	if err := VerifyPassword("pw", "$argon2id$v=18$m=65536,t=3,p=4$c2FsdA$aGFzaA"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

func TestVerifyPassword_BadParamScan(t *testing.T) {
	if err := VerifyPassword("pw", "$argon2id$v=19$badparams$c2FsdA$aGFzaA"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

func TestVerifyPassword_BadSaltBase64(t *testing.T) {
	if err := VerifyPassword("pw", "$argon2id$v=19$m=65536,t=3,p=4$!!!$aGFzaA"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

func TestVerifyPassword_ZeroMemory(t *testing.T) {
	if err := VerifyPassword("pw", "$argon2id$v=19$m=0,t=3,p=4$c2FsdA$aGFzaA"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

func TestVerifyPassword_ZeroTime(t *testing.T) {
	if err := VerifyPassword("pw", "$argon2id$v=19$m=65536,t=0,p=4$c2FsdA$aGFzaA"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("err = %v, want ErrInvalidHash", err)
	}
}

// ----- NeedsRehash -----

func TestNeedsRehash_Malformed(t *testing.T) {
	if !NeedsRehash("notahash") {
		t.Error("malformed string should need rehash")
	}
}

func TestNeedsRehash_WrongAlgorithm(t *testing.T) {
	if !NeedsRehash("$notargon$v=19$m=65536,t=3,p=4$s$h") {
		t.Error("wrong algorithm should need rehash")
	}
}

func TestNeedsRehash_BadParamFormat(t *testing.T) {
	if !NeedsRehash("$argon2id$v=19$badparams$s$h") {
		t.Error("bad param format should need rehash")
	}
}

func TestNeedsRehash_WeakerMemory(t *testing.T) {
	if !NeedsRehash("$argon2id$v=19$m=32768,t=3,p=4$s$h") {
		t.Error("weaker memory should need rehash")
	}
}

func TestNeedsRehash_WeakerTime(t *testing.T) {
	if !NeedsRehash("$argon2id$v=19$m=65536,t=1,p=4$s$h") {
		t.Error("weaker time should need rehash")
	}
}

func TestNeedsRehash_WeakerThreads(t *testing.T) {
	if !NeedsRehash("$argon2id$v=19$m=65536,t=3,p=2$s$h") {
		t.Error("weaker threads should need rehash")
	}
}

func TestNeedsRehash_CurrentParams(t *testing.T) {
	if NeedsRehash("$argon2id$v=19$m=65536,t=3,p=4$s$h") {
		t.Error("current params should not need rehash")
	}
}

func TestNeedsRehash_StrongerParams(t *testing.T) {
	if NeedsRehash("$argon2id$v=19$m=131072,t=4,p=8$s$h") {
		t.Error("stronger params should not need rehash")
	}
}

// ----- HashPassword + VerifyPassword round-trip -----

func TestHashVerifyPassword_RoundTrip(t *testing.T) {
	const password = "correct-horse-battery-staple"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if err := VerifyPassword(password, hash); err != nil {
		t.Fatalf("VerifyPassword correct: %v", err)
	}
	if err := VerifyPassword("wrong-password", hash); !errors.Is(err, ErrMismatch) {
		t.Fatalf("VerifyPassword wrong: err = %v, want ErrMismatch", err)
	}
}

// Frozen before the x/crypto upgrade, so verification cannot depend on the
// candidate version generating the same format as itself.
func TestVerifyPasswordAcceptsPersistedV058Hash(t *testing.T) {
	const encoded = "$argon2id$v=19$m=65536,t=3,p=4$ws57/FXLG/e9EwgGNzb6Hg$6lEbjlLe8PzzfaBwXclK3kc3cq1ir0LZMl8wr+Q8kWo"
	if err := VerifyPassword("gopmgr-compatibility-test-only", encoded); err != nil {
		t.Fatalf("verify persisted password: %v", err)
	}
	if err := VerifyPassword("incorrect-password", encoded); !errors.Is(err, ErrMismatch) {
		t.Fatalf("wrong password: got %v, want mismatch", err)
	}
}

// The unknown-account hash must cost what a current hash costs: the same
// parameters, and a value VerifyPassword accepts as a hash (a malformed one
// would return ErrInvalidHash before any Argon2id work).
func TestUnknownAccountHashUsesTheCurrentParameters(t *testing.T) {
	stored, err := HashPassword("valid password")
	if err != nil {
		t.Fatal(err)
	}
	params := func(encoded string) string {
		parts := strings.Split(encoded, "$")
		if len(parts) != 6 {
			t.Fatalf("hash %q has %d parts, want 6", encoded, len(parts))
		}
		return strings.Join(parts[1:4], "$")
	}
	if got, want := params(unknownAccountHash), params(stored); got != want {
		t.Fatalf("unknown-account parameters = %s, want %s (those HashPassword uses)", got, want)
	}
	for _, password := range []string{"", "valid password"} {
		if err := VerifyPassword(password, unknownAccountHash); !errors.Is(err, ErrMismatch) {
			t.Fatalf("VerifyPassword(%q, unknownAccountHash) = %v, want ErrMismatch", password, err)
		}
	}
}

// VerifyUnknownAccount must do one Argon2id derivation at the current
// parameters; an empty body would let unknown names fail fast again.
func TestVerifyUnknownAccountDoesTheWork(t *testing.T) {
	type call struct{ time, memory uint32 }
	var calls []call
	old := deriveKey
	deriveKey = func(password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte {
		calls = append(calls, call{time, memory})
		return old(password, salt, time, memory, threads, keyLen)
	}
	t.Cleanup(func() { deriveKey = old })

	VerifyUnknownAccount("any password")
	if want := []call{{pwTime, pwMemory}}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("derivations = %v, want %v", calls, want)
	}
}
