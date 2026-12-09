// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package update

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// withRunningOS makes CheckLatest read version (or err) as this Mac's macOS
// version.
func withRunningOS(t *testing.T, version string, err error) {
	t.Helper()
	old := osProductVersion
	osProductVersion = func() (string, error) { return version, err }
	t.Cleanup(func() { osProductVersion = old })
}

// A build whose signed manifest names a newer macOS than this Mac runs is
// not offered: macOS would refuse to open it after it replaced the working
// build. Owner decision 2026-12-08.
func TestCheckLatestWithholdsABuildThisMacCannotOpen(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("minimum_os_version applies to macOS builds")
	}
	cases := []struct {
		name, minimum, running string
		readErr                error
		available              bool
		requires               string
		wantErr                string
	}{
		{name: "older macOS", minimum: "27.0.0", running: "26.4", requires: "27.0.0"},
		{name: "older major with higher minor", minimum: "27.0", running: "26.9.9", requires: "27.0"},
		{name: "the minimum itself", minimum: "27.0.0", running: "27.0", available: true},
		{name: "a later point release", minimum: "27.0.0", running: "27.2.1", available: true},
		{name: "compared as numbers", minimum: "9.0", running: "10.15", available: true},
		{name: "unreadable version", minimum: "27.0.0", readErr: errors.New("sysctl failed"), wantErr: "macOS version"},
		{name: "malformed version", minimum: "27.0.0", running: "27.beta", wantErr: "macOS version"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pub, priv, _ := ed25519.GenerateKey(nil)
			old := CurrentVersion
			CurrentVersion = "1.1.0"
			t.Cleanup(func() { CurrentVersion = old })
			srv, _ := selfHostedManifestServer(t, priv, "1.2.0", func(p *Payload) { p.MinimumOSVersion = c.minimum })
			withTestTransport(t, srv)
			withUpdateConfig(t, srv.URL, base64.StdEncoding.EncodeToString(pub))
			withRunningOS(t, c.running, c.readErr)

			st, err := CheckLatest(context.Background())
			if err != nil {
				t.Fatalf("CheckLatest: %v", err)
			}
			if st.UpdateAvailable != c.available {
				t.Errorf("UpdateAvailable = %v, want %v", st.UpdateAvailable, c.available)
			}
			if st.RequiresOS != c.requires {
				t.Errorf("RequiresOS = %q, want %q", st.RequiresOS, c.requires)
			}
			if c.requires != "" && (st.RunningOS != c.running || st.Latest != "1.2.0" || st.Error != "") {
				t.Errorf("withheld status = %+v, want running %q, latest 1.2.0 and no error", st, c.running)
			}
			if c.wantErr != "" && !strings.Contains(st.Error, c.wantErr) {
				t.Errorf("Error = %q, want it to mention %q", st.Error, c.wantErr)
			}
			if c.wantErr == "" && c.requires == "" && st.Error != "" {
				t.Errorf("unexpected error %q", st.Error)
			}
		})
	}
}

// The macOS version matters only when there is a build to offer: a Mac that
// is already up to date is told so even if its version cannot be read.
func TestCheckLatestSkipsTheOSCheckWhenNothingNewer(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("minimum_os_version applies to macOS builds")
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	old := CurrentVersion
	CurrentVersion = "1.2.0"
	t.Cleanup(func() { CurrentVersion = old })
	srv, _ := selfHostedManifestServer(t, priv, "1.2.0", func(p *Payload) { p.MinimumOSVersion = "27.0.0" })
	withTestTransport(t, srv)
	withUpdateConfig(t, srv.URL, base64.StdEncoding.EncodeToString(pub))
	withRunningOS(t, "", errors.New("sysctl failed"))

	st, err := CheckLatest(context.Background())
	if err != nil {
		t.Fatalf("CheckLatest: %v", err)
	}
	if st.Error != "" || st.UpdateAvailable || st.RequiresOS != "" {
		t.Fatalf("status = %+v, want up to date with no error", st)
	}
}

// A malformed minimum is refused, as any other malformed signed field is,
// rather than read as no minimum.
func TestValidatePayloadRejectsAMalformedMinimumOSVersion(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("minimum_os_version applies to macOS builds")
	}
	for _, v := range []string{"27.x", "27.", ".27", "27.0.0.0", " 27.0", "v27"} {
		p := validPayload("1.2.0")
		p.MinimumOSVersion = v
		if err := validatePayload(p, "updates.example.test"); err == nil {
			t.Errorf("minimum %q accepted", v)
		}
	}
}

// The field names a macOS version, so a manifest for another platform that
// carries one is refused instead of being compared with nothing.
func TestValidatePayloadRejectsAMinimumOSVersionOffMacOS(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("needs a platform other than macOS")
	}
	p := validPayload("1.2.0")
	p.MinimumOSVersion = "27.0"
	if err := validatePayload(p, "updates.example.test"); err == nil {
		t.Fatalf("minimum_os_version accepted on %s", runtime.GOOS)
	}
}

// The real reading of this Mac's version, which the comparison depends on.
func TestOSProductVersionReadsThisMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("reads the macOS product version")
	}
	v, err := osProductVersion()
	if err != nil {
		t.Fatalf("osProductVersion: %v", err)
	}
	if !regexp.MustCompile(`^\d+(\.\d+){0,2}$`).MatchString(v) {
		t.Fatalf("osProductVersion = %q, want a macOS version such as 27.2.1", v)
	}
}
