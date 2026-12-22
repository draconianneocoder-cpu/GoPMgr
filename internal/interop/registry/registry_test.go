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
	writerManifest = `{
		"api_version": "gopmgr.plugin/v1",
		"id": "com.example.writer",
		"version": "0.9.0",
		"protocol": {"minimum": {"major": 1, "minor": 0}, "maximum": {"major": 1, "minor": 0}},
		"record_schemas": {"minimum": 1, "maximum": 3},
		"transports": {"linux": "uds"},
		"capabilities": [
			{"id": "schedule.inspect", "direction": "read", "formats": [{"id": "mspdi", "families": ["2019"]}]},
			{"id": "schedule.export", "direction": "write", "formats": [{"id": "mspdi", "families": ["2019"]}]}
		]
	}`
)

var (
	reader = Release{ID: "org.example.reader", Version: "1.2.0"}
	writer = Release{ID: "com.example.writer", Version: "0.9.0"}

	readMPP14    = Capability{"schedule.inspect", Read, "mpp", "mpp14"}
	readMSPDI    = Capability{"schedule.inspect", Read, "mspdi", "2019"}
	readOldMSPDI = Capability{"schedule.inspect", Read, "mspdi", "2003"}
	writeMPP14   = Capability{"schedule.export", Write, "mpp", "mpp14"}
	writeMSPDI   = Capability{"schedule.export", Write, "mspdi", "2019"}
)

func testHost() Host {
	return Host{
		Platform: "linux", Transport: "uds", MaximumMinor: 1,
		RecordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 2},
		Tested: map[Release][]Capability{
			reader: {readOldMSPDI, writeMPP14, readMPP14},
			writer: {writeMSPDI},
		},
	}
}

// Two workers share the claims to read and write MSPDI 2019, and each has
// evidence that the other lacks. Neither may use the other's.
func TestWorkersOfferOnlyWhatTheyClaimAndPassed(t *testing.T) {
	host := testHost()
	host.Tested[writer] = append(host.Tested[writer],
		readMPP14, // The other worker claims this one.
		Capability{"schedule.inspect", Write, "mspdi", "2019"}) // It claims only to read.
	host.Tested[Release{ID: reader.ID, Version: "1.1.0"}] = []Capability{readMSPDI} // Another version's evidence.

	got, err := Load(host, []byte(readerManifest), []byte(writerManifest))
	if err != nil {
		t.Fatal(err)
	}
	want := []Worker{
		{Release: writer, Capabilities: []Capability{writeMSPDI}},
		// It also claims to write MPP and has evidence for it. The host never does.
		{Release: reader, Capabilities: []Capability{readMPP14, readOldMSPDI}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("workers = %+v\nwant %+v", got, want)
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
			got, err := Load(testHost(), edited(t, edit), []byte(writerManifest))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 || got[1].ID != reader.ID || got[1].Incompatible == nil || got[1].Capabilities != nil {
				t.Fatalf("workers = %+v, want the reader last, incompatible and without capabilities", got)
			}
			if want := (Worker{Release: writer, Capabilities: []Capability{writeMSPDI}}); !reflect.DeepEqual(got[0], want) {
				t.Fatalf("other worker = %+v, want %+v", got[0], want)
			}
		})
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
		"ID already taken":      {`"id": "org.example.reader"`, `"id": "com.example.writer"`},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Load(testHost(), []byte(writerManifest), edited(t, edit)); err == nil {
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
