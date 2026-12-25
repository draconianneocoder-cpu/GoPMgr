// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package recordid

import (
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func fixEntropy(t *testing.T, entropy string) {
	t.Helper()
	original := rand.Reader
	rand.Reader = strings.NewReader(entropy)
	t.Cleanup(func() { rand.Reader = original })
}

// The expected IDs are worked out by hand from RFC 9562, section 5.7: 48 bits
// of Unix milliseconds, version 7, 12 random bits, variant 10, 62 random bits.
// A synctest clock starts at 2000-01-01T00:00:00Z, which is 946684800000 ms
// or 0x00dc6acfac00.
func TestNewIsPrefixedUUIDv7(t *testing.T) {
	for name, tc := range map[string]struct {
		wait    time.Duration
		entropy string
		want    string
	}{
		"clock and random bits in place": {0, "0123456789abcdef", "prj_00dc6acfac007637b839616263646566"},
		"every random bit set":           {0, strings.Repeat("\xff", 16), "prj_00dc6acfac007fffbfffffffffffffff"},
		"no random bit set":              {0, strings.Repeat("\x00", 16), "prj_00dc6acfac0070008000000000000000"},
		"one millisecond later":          {time.Millisecond, "0123456789abcdef", "prj_00dc6acfac017637b839616263646566"},
		// 9000 days are 777600000000 ms; the sum is 0x019177620c00.
		"a clock value above 40 bits": {9000 * 24 * time.Hour, "0123456789abcdef", "prj_019177620c007637b839616263646566"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fixEntropy(t, tc.entropy)
				time.Sleep(tc.wait)
				got, err := New("prj")
				if err != nil || got != tc.want {
					t.Fatalf("New = %q, %v; want %q", got, err, tc.want)
				}
			})
		})
	}
}

func TestNewReturnsNoIDWithoutFullEntropy(t *testing.T) {
	fixEntropy(t, "0123456789abcde")
	if got, err := New("prj"); got != "" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("New = %q, %v; want no ID and the incomplete entropy error", got, err)
	}
}
