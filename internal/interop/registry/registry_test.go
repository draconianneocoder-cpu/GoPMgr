// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package registry

import (
	"reflect"
	"strings"
	"testing"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

const (
	readerManifest = `{
		"api_version": "gopmgr.plugin/v1",
		"id": "org.example.reader",
		"version": "1.2.0",
		"protocol": {"minimum": {"major": 1, "minor": 0}, "maximum": {"major": 1, "minor": 2}},
		"record_schemas": {"minimum": 1, "maximum": 1},
		"transports": {"linux": "uds", "windows": "npipe-async"},
		"capabilities": [
			{"id": "schedule.inspect", "direction": "read", "formats": [
				{"id": "mpp", "families": ["mpp14", "mpp12"]},
				{"id": "mspdi", "families": ["2019", "2003"]}]},
			{"id": "schedule.export", "direction": "write", "formats": [
				{"id": "mpp", "families": ["mpp14"]},
				{"id": "mspdi", "families": ["2019"]}]}
		]
	}`
	importerManifest = `{
		"api_version": "gopmgr.plugin/v1",
		"id": "com.example.importer",
		"version": "0.9.0",
		"protocol": {"minimum": {"major": 1, "minor": 0}, "maximum": {"major": 1, "minor": 0}},
		"record_schemas": {"minimum": 1, "maximum": 3},
		"transports": {"linux": "uds"},
		"capabilities": [
			{"id": "schedule.inspect", "direction": "read", "formats": [{"id": "mspdi", "families": ["2019"]}]},
			{"id": "schedule.import", "direction": "read", "formats": [{"id": "mspdi", "families": ["2019"]}]}
		]
	}`
)

var (
	reader   = Release{ID: "org.example.reader", Version: "1.2.0"}
	importer = Release{ID: "com.example.importer", Version: "0.9.0"}

	inspectMPP14    = Capability{"schedule.inspect", Read, "mpp", "mpp14"}
	inspectMSPDI    = Capability{"schedule.inspect", Read, "mspdi", "2019"}
	inspectOldMSPDI = Capability{"schedule.inspect", Read, "mspdi", "2003"}
	importMSPDI     = Capability{"schedule.import", Read, "mspdi", "2019"}
	exportMPP14     = Capability{"schedule.export", Write, "mpp", "mpp14"}
	exportMSPDI     = Capability{"schedule.export", Write, "mspdi", "2019"}

	readerLimits   = Limits{Memory: 1 << 20, Scratch: 2 << 20}
	importerLimits = Limits{Memory: 3 << 20, Scratch: 4 << 20}
)

func testHost() Host {
	return Host{
		Platform: "linux", Transport: "uds", MaximumMinor: 1,
		RecordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 2},
		Releases: map[Release]Policy{
			reader:   {StageImport, readerLimits, []Capability{inspectOldMSPDI, exportMPP14, inspectMPP14}},
			importer: {StageImport, importerLimits, []Capability{importMSPDI}},
		},
	}
}

// Two workers share the claim to inspect MSPDI 2019, and each has evidence
// that the other lacks. Neither may use the other's evidence or limits.
func TestWorkersOfferOnlyWhatTheyClaimAndPassed(t *testing.T) {
	host := testHost()
	host.Releases[importer] = Policy{StageImport, importerLimits, []Capability{importMSPDI,
		inspectMPP14, // The other worker claims this one.
		{"schedule.import", Read, "mspdi", "2003"}}} // No worker claims this one.
	host.Releases[Release{ID: reader.ID, Version: "1.1.0"}] = Policy{StageImport, importerLimits,
		[]Capability{inspectMSPDI}} // Another version's evidence.
	// It passed this only as a reader, but claims it as a writer.
	claimsToWrite := strings.Replace(readerManifest, `"id": "schedule.export"`, `"id": "schedule.import"`, 1)
	policy := host.Releases[reader]
	policy.Tested = append(policy.Tested, importMSPDI)
	host.Releases[reader] = policy

	got, err := Load(host, []byte(claimsToWrite), []byte(importerManifest))
	if err != nil {
		t.Fatal(err)
	}
	want := []Worker{
		{Release: importer, Stage: StageImport, Limits: importerLimits, Capabilities: []Capability{importMSPDI}},
		{Release: reader, Stage: StageImport, Limits: readerLimits, Capabilities: []Capability{inspectMPP14, inspectOldMSPDI}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("workers = %+v\nwant %+v", got, want)
	}
}

// The release claims and passed everything here, so only its stage decides.
func TestStageDecidesWhatAReleaseOffers(t *testing.T) {
	claim := func(id string, direction Direction) string {
		return `{"id": "` + id + `", "direction": "` + string(direction) + `", "formats": [{"id": "mspdi", "families": ["2019"]}]},`
	}
	// The last two are not what any stage means by its operations.
	manifest := strings.Replace(readerManifest, `"capabilities": [`, `"capabilities": [`+
		claim("schedule.import", Read)+claim("schedule.import", Write)+claim("schedule.merge", Read), 1)
	tested := []Capability{inspectMSPDI, importMSPDI, exportMSPDI, exportMPP14,
		{"schedule.import", Write, "mspdi", "2019"}, {"schedule.merge", Read, "mspdi", "2019"}}
	for name, tc := range map[string]struct {
		releases map[Release]Policy
		want     []Capability
	}{
		"not listed":    {nil, nil},
		"no stage":      {map[Release]Policy{reader: {Tested: tested}}, nil},
		"inspect only":  {map[Release]Policy{reader: {Stage: StageInspect, Tested: tested}}, []Capability{inspectMSPDI}},
		"import":        {map[Release]Policy{reader: {Stage: StageImport, Tested: tested}}, []Capability{importMSPDI, inspectMSPDI}},
		"unknown stage": {map[Release]Policy{reader: {Stage: StageImport + 1, Tested: tested}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			host := testHost()
			host.Releases = tc.releases
			got, err := Load(host, []byte(manifest))
			if err != nil || len(got) != 1 {
				t.Fatalf("workers = %+v, %v", got, err)
			}
			if !reflect.DeepEqual(got[0].Capabilities, tc.want) {
				t.Fatalf("capabilities = %+v, want %+v", got[0].Capabilities, tc.want)
			}
		})
	}
}

func TestIncompatibleWorkerOffersNothing(t *testing.T) {
	for name, edit := range map[string][2]string{
		// A later schema may add members that this host does not know.
		"manifest schema": {`"api_version": "gopmgr.plugin/v1",`, `"api_version": "gopmgr.plugin/v2", "added": true,`},
		"protocol major":  {`"minimum": {"major": 1, "minor": 0}, "maximum": {"major": 1, "minor": 2}`, `"minimum": {"major": 2, "minor": 0}, "maximum": {"major": 2, "minor": 2}`},
		"protocol minor":  {`"minimum": {"major": 1, "minor": 0}`, `"minimum": {"major": 1, "minor": 2}`},
		"record schema":   {`{"minimum": 1, "maximum": 1}`, `{"minimum": 3, "maximum": 3}`},
		"platform":        {`"linux": "uds", `, ``},
		"transport":       {`"linux": "uds"`, `"linux": "tcp"`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Load(testHost(), edited(t, edit), []byte(importerManifest))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 || got[1].ID != reader.ID || got[1].Incompatible == nil || got[1].Capabilities != nil {
				t.Fatalf("workers = %+v, want the reader last, incompatible and without capabilities", got)
			}
			if want := (Worker{Release: importer, Stage: StageImport, Limits: importerLimits, Capabilities: []Capability{importMSPDI}}); !reflect.DeepEqual(got[0], want) {
				t.Fatalf("other worker = %+v, want %+v", got[0], want)
			}
		})
	}
}

// Another version of the worker would not help while its release is off, so it
// must not be called incompatible.
func TestReleaseThatIsOffIsNotCalledIncompatible(t *testing.T) {
	unusable := map[string][]byte{
		"record schema": edited(t, [2]string{`{"minimum": 1, "maximum": 1}`, `{"minimum": 3, "maximum": 3}`}),
		"platform":      edited(t, [2]string{`{"linux": "uds", "windows": "npipe-async"}`, `{"windows": "npipe-async"}`}),
	}
	for name, policies := range map[string]map[Release]Policy{
		"not listed": nil,
		"off":        {reader: {StageOff, readerLimits, []Capability{inspectMPP14}}},
	} {
		for why, manifest := range unusable {
			t.Run(name+"/"+why, func(t *testing.T) {
				host := testHost()
				host.Releases = policies
				got, err := Load(host, manifest)
				if err != nil || len(got) != 1 {
					t.Fatalf("workers = %+v, %v", got, err)
				}
				if got[0].Stage != StageOff || got[0].Incompatible != nil {
					t.Fatalf("worker = %+v, want it off and not incompatible", got[0])
				}
			})
		}
	}
}

func TestMalformedManifestIsRefused(t *testing.T) {
	for name, edit := range map[string][2]string{
		"unknown member":        {`"version": "1.2.0",`, `"version": "1.2.0", "network": true,`},
		"duplicate member":      {`"version": "1.2.0",`, `"version": "1.2.0", "version": "1.2.1",`},
		"no schema":             {`"api_version": "gopmgr.plugin/v1",`, ``},
		"no version":            {`"version": "1.2.0",`, ``},
		"null minor":            {`"minimum": {"major": 1, "minor": 0}`, `"minimum": {"major": 1, "minor": null}`},
		"no protocol minimum":   {`"minimum": {"major": 1, "minor": 0}, `, ``},
		"no record schemas":     {`"record_schemas": {"minimum": 1, "maximum": 1},`, ``},
		"no transports":         {`"transports": {"linux": "uds", "windows": "npipe-async"},`, ``},
		"worker ID is a path":   {`"id": "org.example.reader"`, `"id": "../reader"`},
		"unknown direction":     {`"direction": "write"`, `"direction": "both"`},
		"capability no format":  {`"capabilities": [`, `"capabilities": [{"id": "schedule.extra", "direction": "read", "formats": []},`},
		"format in upper case":  {`{"id": "mpp", "families": ["mpp14"]}`, `{"id": "MPP", "families": ["mpp14"]}`},
		"format without family": {`{"id": "mpp", "families": ["mpp14"]}`, `{"id": "mpp"}`},
		"blank family":          {`"families": ["mpp14"]`, `"families": [""]`},
		"ID already taken":      {`"id": "org.example.reader"`, `"id": "com.example.importer"`},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Load(testHost(), []byte(importerManifest), edited(t, edit)); err == nil {
				t.Fatalf("workers = %+v, want an error", got)
			}
		})
	}
}

// The worker is not at fault here, so it must not be reported as incompatible.
func TestInvalidHostVersionsAreAnError(t *testing.T) {
	host := testHost()
	host.RecordSchemas = nil
	if got, err := Load(host, []byte(readerManifest)); err == nil {
		t.Fatalf("workers = %+v, want an error", got)
	}
}

func edited(t *testing.T, edit [2]string) []byte {
	t.Helper()
	if strings.Count(readerManifest, edit[0]) != 1 {
		t.Fatalf("%q must occur once in the manifest", edit[0])
	}
	return []byte(strings.Replace(readerManifest, edit[0], edit[1], 1))
}
