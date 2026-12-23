// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// recordPath is the reviewed record, relative to the repository root.
const recordPath = "tools/engine-advisories/reviewed.json"

// sbomPath holds the SBOM's reviewed metadata, whose native entries for
// engineModule must name the same components, versions and CPEs as the
// record.
const sbomPath = "tools/sbom/components.json"

// engineDir holds the vendored engine.
const engineDir = "third_party/go-sqlcipher"

// engineModule is the module engineDir holds, and the parent_module of its
// components in the SBOM.
const engineModule = "github.com/mutecomm/go-sqlcipher/v4"

// engineComponent is a project whose code engineFiles holds, and the product
// NVD lists its CVEs under.
type engineComponent struct{ name, cpeVendor, cpeProduct string }

func (c engineComponent) String() string {
	return fmt.Sprintf("%s (%s:%s)", c.name, c.cpeVendor, c.cpeProduct)
}

// engineComponents are the components the review must cover, no more and no
// fewer: the scan reads NVD's lists only for the components in the record.
// checkSBOM also compares the record with the SBOM, but passes when both lose
// a component or give it another product's CPE name.
var engineComponents = []engineComponent{
	{"SQLite", "sqlite", "sqlite"},
	{"SQLCipher", "zetetic", "sqlcipher"},
	{"LibTomCrypt", "libtom", "libtomcrypt"},
}

// engineFiles are the vendored files that make up the compiled engine: the
// SQLite/SQLCipher amalgamation and its header, the build flags, GoPMgr's
// random source (internal/sqlitedriver/provenance_test.go pins their
// provenance), every LibTomCrypt source and header SQLCipher uses for its
// crypto, and the bindings' one C file. The review must cover each of them,
// and checkAgainstTree fails on any other file in engineDir that cgo would
// compile or include (see cgoSource).
var engineFiles = []string{
	"third_party/go-sqlcipher/flags.go",
	"third_party/go-sqlcipher/aes.c",
	"third_party/go-sqlcipher/aes_tab.h",
	"third_party/go-sqlcipher/burn_stack.c",
	"third_party/go-sqlcipher/cbc_decrypt.c",
	"third_party/go-sqlcipher/cbc_done.c",
	"third_party/go-sqlcipher/cbc_encrypt.c",
	"third_party/go-sqlcipher/cbc_start.c",
	"third_party/go-sqlcipher/compare_testvector.c",
	"third_party/go-sqlcipher/crypt_argchk.c",
	"third_party/go-sqlcipher/crypt_cipher_descriptor.c",
	"third_party/go-sqlcipher/crypt_cipher_is_valid.c",
	"third_party/go-sqlcipher/crypt_find_cipher.c",
	"third_party/go-sqlcipher/crypt_find_hash.c",
	"third_party/go-sqlcipher/crypt_hash_descriptor.c",
	"third_party/go-sqlcipher/crypt_hash_is_valid.c",
	"third_party/go-sqlcipher/crypt_prng_descriptor.c",
	"third_party/go-sqlcipher/crypt_register_cipher.c",
	"third_party/go-sqlcipher/crypt_register_hash.c",
	"third_party/go-sqlcipher/crypt_register_prng.c",
	"third_party/go-sqlcipher/fortuna.c",
	"third_party/go-sqlcipher/gopmgr_rng.c",
	"third_party/go-sqlcipher/hash_memory.c",
	"third_party/go-sqlcipher/hmac_done.c",
	"third_party/go-sqlcipher/hmac_init.c",
	"third_party/go-sqlcipher/hmac_memory.c",
	"third_party/go-sqlcipher/hmac_process.c",
	"third_party/go-sqlcipher/pkcs_5_2.c",
	"third_party/go-sqlcipher/sha1.c",
	"third_party/go-sqlcipher/sha256.c",
	"third_party/go-sqlcipher/sha512.c",
	"third_party/go-sqlcipher/sqlite3.c",
	"third_party/go-sqlcipher/sqlite3.h",
	"third_party/go-sqlcipher/sqlite3_opt_unlock_notify.c",
	"third_party/go-sqlcipher/tomcrypt.h",
	"third_party/go-sqlcipher/tomcrypt_argchk.h",
	"third_party/go-sqlcipher/tomcrypt_cfg.h",
	"third_party/go-sqlcipher/tomcrypt_cipher.h",
	"third_party/go-sqlcipher/tomcrypt_custom.h",
	"third_party/go-sqlcipher/tomcrypt_hash.h",
	"third_party/go-sqlcipher/tomcrypt_mac.h",
	"third_party/go-sqlcipher/tomcrypt_macros.h",
	"third_party/go-sqlcipher/tomcrypt_math.h",
	"third_party/go-sqlcipher/tomcrypt_misc.h",
	"third_party/go-sqlcipher/tomcrypt_pk.h",
	"third_party/go-sqlcipher/tomcrypt_pkcs.h",
	"third_party/go-sqlcipher/tomcrypt_private.h",
	"third_party/go-sqlcipher/tomcrypt_prng.h",
	"third_party/go-sqlcipher/zeromem.c",
}

// statusNotAffected is the only disposition. An advisory that affects the
// engine has none: it fails the scan until the engine is upgraded.
const statusNotAffected = "not_affected"

type record struct {
	SchemaVersion int               `json:"schema_version"`
	ReviewedOn    string            `json:"reviewed_on"`
	EngineFiles   map[string]string `json:"engine_files"`
	Components    []component       `json:"components"`
	Dispositions  []disposition     `json:"dispositions"`
}

type component struct {
	Name       string `json:"name"`
	CPEVendor  string `json:"cpe_vendor"`
	CPEProduct string `json:"cpe_product"`
	// Version is the dotted release version compared with NVD's version
	// bounds.
	Version string `json:"version"`
	// VersionLabel, when set, is the exact version text the source
	// defines and the SBOM states, for a copy taken after the release
	// Version names (LibTomCrypt's "1.18.2-develop"). It must be Version
	// followed by "-". The scan still compares Version: NVD's ranges give
	// release numbers, so a range through Version covers the copy.
	VersionLabel   string          `json:"version_label,omitempty"`
	VersionSources []versionSource `json:"version_sources"`
}

// statedVersion is the version text the source defines and the SBOM states.
func (c component) statedVersion() string {
	if c.VersionLabel != "" {
		return c.VersionLabel
	}
	return c.Version
}

type versionSource struct {
	File  string `json:"file"`
	Macro string `json:"macro"`
}

type disposition struct {
	ID        string   `json:"id"`
	Component string   `json:"component"`
	Status    string   `json:"status"`
	Reason    string   `json:"reason"`
	Evidence  []string `json:"evidence"`
}

// cpe is the CPE 2.3 name the SBOM gives the component's version.
func (c component) cpe() string {
	return fmt.Sprintf("cpe:2.3:a:%s:%s:%s:*:*:*:*:*:*:*", c.CPEVendor, c.CPEProduct, c.Version)
}

// reviewDate parses reviewed_on.
func (r record) reviewDate() (time.Time, error) {
	return time.Parse(time.DateOnly, r.ReviewedOn)
}

var cveID = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)

// loadRecord reads the record strictly: unknown fields and trailing data
// are errors, so a misspelt key cannot silently drop a check.
func loadRecord(root string) (record, error) {
	var r record
	data, err := os.ReadFile(filepath.Join(root, recordPath))
	if err != nil {
		return r, fmt.Errorf("read %s: %w", recordPath, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, fmt.Errorf("parse %s: %w", recordPath, err)
	}
	if dec.More() {
		return r, fmt.Errorf("parse %s: trailing data after the record", recordPath)
	}
	return r, nil
}

// validate checks the record's own consistency.
func (r record) validate() error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if r.SchemaVersion != 1 {
		add("schema_version is %d, want 1", r.SchemaVersion)
	}
	if _, err := r.reviewDate(); err != nil {
		add("reviewed_on %q is not a YYYY-MM-DD date", r.ReviewedOn)
	}
	for _, file := range engineFiles {
		if _, ok := r.EngineFiles[file]; !ok {
			add("engine_files does not pin %s", file)
		}
	}
	known := map[string]bool{}
	for _, file := range engineFiles {
		known[file] = true
	}
	for file := range r.EngineFiles {
		if !known[file] {
			add("engine_files pins %s, which is not an engine file", file)
		}
	}
	for file, sum := range r.EngineFiles {
		if len(sum) != 64 || strings.Trim(sum, "0123456789abcdef") != "" {
			add("engine_files[%s] is not a lowercase SHA-256", file)
		}
	}
	reviewed := make([]engineComponent, len(r.Components))
	for i, c := range r.Components {
		reviewed[i] = engineComponent{c.Name, c.CPEVendor, c.CPEProduct}
		if !slices.Contains(engineComponents, reviewed[i]) {
			add("components has %s, which is not an engine component", reviewed[i])
		}
	}
	for _, c := range engineComponents {
		if !slices.Contains(reviewed, c) {
			add("components lacks %s, so the scan would not read its advisories", c)
		}
	}
	names := map[string]bool{}
	for _, c := range r.Components {
		if names[c.Name] {
			add("component %q is listed twice", c.Name)
		}
		names[c.Name] = true
		if _, err := parseVersion(c.Version); err != nil {
			add("component %q: %v", c.Name, err)
		}
		if c.VersionLabel != "" && (!strings.HasPrefix(c.VersionLabel, c.Version+"-") || len(c.VersionLabel) == len(c.Version)+1) {
			add("component %q: version_label %q must be its version %s followed by \"-\" and a suffix", c.Name, c.VersionLabel, c.Version)
		}
		if len(c.VersionSources) == 0 {
			add("component %q has no version_sources", c.Name)
		}
		for _, s := range c.VersionSources {
			if _, ok := r.EngineFiles[s.File]; !ok {
				add("component %q reads its version from %s, which engine_files does not pin", c.Name, s.File)
			}
			if s.Macro == "" {
				add("component %q has a version source without a macro", c.Name)
			}
		}
	}
	ids := map[string]bool{}
	for i, d := range r.Dispositions {
		if !cveID.MatchString(d.ID) {
			add("dispositions[%d]: id %q is not a CVE ID", i, d.ID)
		}
		if ids[d.ID] {
			add("%s has two dispositions", d.ID)
		}
		ids[d.ID] = true
		if !names[d.Component] {
			add("%s names unknown component %q", d.ID, d.Component)
		}
		if d.Status != statusNotAffected {
			add("%s: status %q; the only disposition is %q, and an advisory that affects the engine needs an upgrade instead", d.ID, d.Status, statusNotAffected)
		}
		if strings.TrimSpace(d.Reason) == "" {
			add("%s has no reason", d.ID)
		}
		if len(d.Evidence) == 0 {
			add("%s has no evidence", d.ID)
		}
		for _, e := range d.Evidence {
			if strings.TrimSpace(e) == "" {
				add("%s has an empty evidence entry", d.ID)
			}
		}
	}
	return joinProblems(recordPath, problems)
}

// checkAgainstTree fails when the vendored engine is not the reviewed one:
// a pinned file changed (even at the same version), a version macro
// disagrees with the record, or the SBOM names other components, versions or
// CPEs.
func (r record) checkAgainstTree(root string) error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	files := make([]string, 0, len(r.EngineFiles))
	for file := range r.EngineFiles {
		files = append(files, file)
	}
	sort.Strings(files)
	contents := map[string][]byte{}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			add("read %s: %v", file, err)
			continue
		}
		contents[file] = data
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != r.EngineFiles[file] {
			add("%s changed since the review (SHA-256 %s, reviewed %s): review the engine's advisories again", file, got, r.EngineFiles[file])
		}
	}
	for _, c := range r.Components {
		for _, s := range c.VersionSources {
			data, ok := contents[s.File]
			if !ok {
				continue
			}
			got, err := macroVersion(data, s.Macro)
			if err != nil {
				add("%s: %v", s.File, err)
				continue
			}
			if got != c.statedVersion() {
				add("%s defines %s as %s, but the review is of %s %s", s.File, s.Macro, got, c.Name, c.statedVersion())
			}
		}
	}
	unpinned, dirs, err := unpinnedSources(root, r.EngineFiles)
	if err != nil {
		add("%v", err)
	}
	for _, file := range unpinned {
		add("%s is compiled or included by cgo but not covered by the review: pin it and review the engine's advisories again", file)
	}
	for _, dir := range dirs {
		add("%s is a directory the review does not cover: the engine's sources must sit directly in %s", dir, engineDir)
	}
	if err := r.checkSBOM(root); err != nil {
		add("%v", err)
	}
	return joinProblems("the vendored engine is not the reviewed one", problems)
}

// cgoSource reports whether the go command compiles, includes or links a
// file with this name when it sits in a Go package directory: C, C++,
// Objective-C, assembly and Fortran sources, C and C++ headers, SWIG
// interfaces and prebuilt .syso objects (go doc cmd/cgo, go help c,
// go/build.Package). C written in a .go file's cgo preamble is not
// covered; only flags.go among the .go files is pinned. A not_affected
// disposition that says code is absent relies on this: a vendored file of
// these kinds that arrives later fails the check until it is reviewed.
func cgoSource(name string) bool {
	switch filepath.Ext(name) {
	case ".c", ".s", ".S", ".sx", ".cc", ".cpp", ".cxx", ".m", ".f", ".F", ".for", ".f90",
		".h", ".hh", ".hpp", ".hxx", ".swig", ".swigcxx", ".syso":
		return true
	}
	return false
}

// unpinnedSources lists the cgo sources in engineDir that pinned does not
// cover, and the subdirectories of engineDir. None is reviewed: a
// subdirectory may hold headers reached through an include path, or a
// package of its own. Only files present are judged, so a missing pinned
// file is left to the hash check.
func unpinnedSources(root string, pinned map[string]string) (files, dirs []string, err error) {
	entries, err := os.ReadDir(filepath.Join(root, engineDir))
	if err != nil {
		return nil, nil, fmt.Errorf("list %s: %w", engineDir, err)
	}
	for _, e := range entries {
		name := engineDir + "/" + e.Name()
		if e.IsDir() {
			dirs = append(dirs, name)
			continue
		}
		if !cgoSource(e.Name()) {
			continue
		}
		if _, ok := pinned[name]; !ok {
			files = append(files, name)
		}
	}
	return files, dirs, nil
}

type sbomNative struct {
	ParentModule string `json:"parent_module"`
	Name         string `json:"name"`
	Version      string `json:"version"`
	CPE          string `json:"cpe"`
}

// checkSBOM fails unless the SBOM's native entries for engineModule and the
// record's components are the same.
func (r record) checkSBOM(root string) error {
	data, err := os.ReadFile(filepath.Join(root, sbomPath))
	if err != nil {
		return fmt.Errorf("read %s: %w", sbomPath, err)
	}
	var sbom struct {
		Native []sbomNative `json:"native"`
	}
	if err := json.Unmarshal(data, &sbom); err != nil {
		return fmt.Errorf("parse %s: %w", sbomPath, err)
	}
	var problems []string
	for _, c := range r.Components {
		found := false
		for _, n := range sbom.Native {
			if n.ParentModule != engineModule || n.Name != c.Name {
				continue
			}
			found = true
			if n.Version != c.statedVersion() || n.CPE != c.cpe() {
				problems = append(problems, fmt.Sprintf("%s lists %s %s (%s); the review is of %s (%s)", sbomPath, n.Name, n.Version, n.CPE, c.statedVersion(), c.cpe()))
			}
		}
		if !found {
			problems = append(problems, fmt.Sprintf("%s has no native entry named %s with parent_module %s", sbomPath, c.Name, engineModule))
		}
	}
	for _, n := range sbom.Native {
		if n.ParentModule == engineModule && !slices.ContainsFunc(r.Components, func(c component) bool { return c.Name == n.Name }) {
			problems = append(problems, fmt.Sprintf("%s lists %s in the vendored engine, but the review does not cover it", sbomPath, n.Name))
		}
	}
	return joinProblems("SBOM", problems)
}

// macroVersion returns the value of `#define <macro> <value>`: dotted
// numbers, bare or quoted, or quoted with a "-" suffix ("1.18.2-develop").
// Every definition in the file must agree.
func macroVersion(source []byte, macro string) (string, error) {
	pattern := regexp.MustCompile(`(?m)^#define[ \t]+` + regexp.QuoteMeta(macro) + `[ \t]+(?:([0-9][0-9.]*)|"([0-9][0-9.]*(?:-[0-9A-Za-z.]+)?)")[ \t]*$`)
	matches := pattern.FindAllSubmatch(source, -1)
	if len(matches) == 0 {
		return "", fmt.Errorf("no #define %s with a version", macro)
	}
	text := func(m [][]byte) string { return string(m[1]) + string(m[2]) }
	value := text(matches[0])
	for _, m := range matches[1:] {
		if text(m) != value {
			return "", fmt.Errorf("#define %s has two values, %s and %s", macro, value, text(m))
		}
	}
	return value, nil
}

func joinProblems(context string, problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return errors.New(context + ":\n  - " + strings.Join(problems, "\n  - "))
}
