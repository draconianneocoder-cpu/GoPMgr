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

// On 2026-12-22 the scan reported a clean result while two advisories
// covered the engine by version range. Against NVD's answers of that day it
// must name both as reviewed, and fail on exactly those two when the record
// has no disposition for them.
func TestScanFindsAdvisoriesGivenAsRanges(t *testing.T) {
	srv := httptest.NewServer(recordedNVD(t))
	t.Cleanup(srv.Close)
	scan := func(root string) (string, error) {
		day := reviewDay(t, root)
		var out bytes.Buffer
		err := run(context.Background(), []string{"scan", "-root", root}, &out, testClient(srv, nil), func() time.Time { return day })
		return out.String(), err
	}

	out, err := scan(repoRoot)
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

	root := writeTree(t)
	editFile(t, root, recordPath, func(s string) string {
		var r map[string]any
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			t.Fatal(err)
		}
		r["dispositions"] = []any{}
		edited, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(edited)
	})
	const both = "2 advisories apply to the vendored engine without a disposition: [SQLite CVE-2026-119586 LibTomCrypt CVE-2019-17362]"
	if out, err := scan(root); err == nil || !strings.Contains(err.Error(), both) {
		t.Fatalf("scan without dispositions = %v, want %q\n%s", err, both, out)
	}
}
