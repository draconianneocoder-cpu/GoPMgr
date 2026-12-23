// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recordedNVD answers with what NVD sent on 2026-12-23 (UTC), cut to the
// fields the scan reads, keyed by virtualMatchString. It holds NVD's answers
// for each product and for each reviewed version: the version answers lack
// every advisory given as a range.
func recordedNVD(t *testing.T) http.Handler {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "nvd-2026-12-23.json"))
	if err != nil {
		t.Fatal(err)
	}
	var answers map[string]json.RawMessage
	if err := json.Unmarshal(data, &answers); err != nil {
		t.Fatal(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer, ok := answers[r.URL.Query().Get("virtualMatchString")]
		if !ok || r.URL.Query().Has("startIndex") {
			http.Error(w, "not recorded: "+r.URL.RawQuery, http.StatusNotFound)
			return
		}
		_, _ = w.Write(answer)
	})
}

// testReviewDay is testReview's reviewed_on.
var testReviewDay = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

// testReview has the components and dispositions reviewed.json had when NVD's
// answers were recorded. The scan tests use it instead of reviewed.json, so
// that a new review, a new disposition or an engine upgrade does not break
// them.
func testReview() record {
	return record{
		ReviewedOn: "2026-12-07",
		Components: []component{
			{Name: "SQLite", CPEVendor: "sqlite", CPEProduct: "sqlite", Version: "3.54.1"},
			{Name: "SQLCipher", CPEVendor: "zetetic", CPEProduct: "sqlcipher", Version: "4.21.0"},
			{Name: "LibTomCrypt", CPEVendor: "libtom", CPEProduct: "libtomcrypt", Version: "1.18.2", VersionLabel: "1.18.2-develop"},
		},
		Dispositions: []disposition{
			{ID: "CVE-2026-119586", Component: "SQLite", Status: statusNotAffected},
			{ID: "CVE-2019-17362", Component: "LibTomCrypt", Status: statusNotAffected},
		},
	}
}

// On 2026-12-22 the scan reported a clean result while two advisories
// covered the engine by version range. Against the answers NVD gave hours
// later it must name both as reviewed, and fail on exactly those two when
// the review has no disposition for them.
func TestScanFindsAdvisoriesGivenAsRanges(t *testing.T) {
	srv := httptest.NewServer(recordedNVD(t))
	t.Cleanup(srv.Close)
	scanned := func(r record) (string, error) {
		var out bytes.Buffer
		err := scan(context.Background(), r, testClient(srv, nil), &out, func() time.Time { return time.Date(2026, 12, 23, 0, 26, 0, 0, time.UTC) })
		return out.String(), err
	}

	r := testReview()
	out, err := scanned(r)
	if err != nil {
		t.Fatalf("scan: %v\n%s", err, out)
	}
	for _, want := range []string{
		"CVE-2026-119586 (Analyzed): applies (vulnerable through 3.54.1); disposition not_affected",
		"CVE-2019-17362 (Modified): applies (vulnerable through 1.18.2); disposition not_affected",
		"Applies by version, reviewed as not_affected: SQLite CVE-2026-119586, LibTomCrypt CVE-2019-17362\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	r.Dispositions = nil
	const both = "2 advisories apply to the vendored engine without a disposition: [SQLite CVE-2026-119586 LibTomCrypt CVE-2019-17362]"
	if out, err := scanned(r); err == nil || !strings.Contains(err.Error(), both) {
		t.Fatalf("scan without dispositions = %v, want %q\n%s", err, both, out)
	}
}
