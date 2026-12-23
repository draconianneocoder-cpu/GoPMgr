// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// version is a dotted numeric version. Missing parts compare as zero, so
// 3.54 equals 3.54.0 and is less than 3.54.1; 3.54.1.1 is greater than
// 3.54.1.
type version []int

func parseVersion(s string) (version, error) {
	if s == "" {
		return nil, fmt.Errorf("empty version")
	}
	parts := strings.Split(s, ".")
	v := make(version, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p == "" || (len(p) > 1 && p[0] == '0') {
			return nil, fmt.Errorf("version %q is not dotted decimal numbers", s)
		}
		v[i] = n
	}
	return v, nil
}

func (v version) compare(o version) int {
	for i := 0; i < len(v) || i < len(o); i++ {
		a, b := 0, 0
		if i < len(v) {
			a = v[i]
		}
		if i < len(o) {
			b = o[i]
		}
		if a != b {
			if a < b {
				return -1
			}
			return 1
		}
	}
	return 0
}

// The parts of NVD's CVE API 2.0 response that decide applicability. Only
// these fields are read; the rest of the response is ignored.
type nvdCVE struct {
	ID             string             `json:"id"`
	VulnStatus     string             `json:"vulnStatus"`
	LastModified   string             `json:"lastModified"`
	Configurations []nvdConfiguration `json:"configurations"`
}

type nvdConfiguration struct {
	Operator string    `json:"operator"`
	Negate   bool      `json:"negate"`
	Nodes    []nvdNode `json:"nodes"`
}

type nvdNode struct {
	Operator string        `json:"operator"`
	Negate   bool          `json:"negate"`
	CPEMatch []nvdCPEMatch `json:"cpeMatch"`
}

type nvdCPEMatch struct {
	// Vulnerable is a pointer so that a missing field reads as vulnerable,
	// not as "a platform only".
	Vulnerable            *bool  `json:"vulnerable"`
	Criteria              string `json:"criteria"`
	VersionStartIncluding string `json:"versionStartIncluding"`
	VersionStartExcluding string `json:"versionStartExcluding"`
	VersionEndIncluding   string `json:"versionEndIncluding"`
	VersionEndExcluding   string `json:"versionEndExcluding"`
}

// verdict is what NVD's configurations say about one CVE and one component.
type verdict int

const (
	notApplicable verdict = iota
	applicable
	// incomparable: NVD gives a version or name this program cannot read,
	// and nothing it can read shows that the CVE applies.
	incomparable
)

// applies decides whether a CVE NVD lists for c's product applies to c's
// version, and why. When NVD gives too little to decide by, it says the CVE
// applies:
//
//   - no configurations, or none that names c's vendor and product (NVD
//     returned it for a reason it does not show);
//   - a negated configuration or node.
//
// Otherwise it applies when some cpeMatch for c's vendor and product is
// vulnerable and covers c's version. Whether that match is AND-ed with a
// platform is ignored: it can only add false positives, never hide a CVE.
// An entry for c that is not vulnerable (c as a platform of another
// product's bug) does not apply. A criteria, version or bound that does not
// parse makes the CVE incomparable, unless another match already applies.
func applies(cve nvdCVE, c component) (verdict, string) {
	ours, err := parseVersion(c.Version)
	if err != nil {
		return incomparable, err.Error()
	}
	if len(cve.Configurations) == 0 {
		return applicable, "NVD gives no configurations to decide by"
	}
	named := false
	unreadable := ""
	for _, cfg := range cve.Configurations {
		if cfg.Negate {
			return applicable, "a configuration is negated"
		}
		for _, node := range cfg.Nodes {
			if node.Negate {
				return applicable, "a configuration node is negated"
			}
			for _, m := range node.CPEMatch {
				part, vendor, product, exact, err := splitCPE(m.Criteria)
				if err != nil {
					unreadable = fmt.Sprintf("criteria %q: %v", m.Criteria, err)
					continue
				}
				if part != "a" || !strings.EqualFold(vendor, c.CPEVendor) || !strings.EqualFold(product, c.CPEProduct) {
					continue
				}
				named = true
				if m.Vulnerable != nil && !*m.Vulnerable {
					continue
				}
				covered, why, err := covers(ours, exact, m)
				if err != nil {
					unreadable = err.Error()
					continue
				}
				if covered {
					return applicable, why
				}
			}
		}
	}
	if unreadable != "" {
		return incomparable, unreadable
	}
	if !named {
		return applicable, "no configuration names " + c.CPEVendor + ":" + c.CPEProduct
	}
	return notApplicable, "no vulnerable configuration covers " + c.Version
}

// covers reports whether a vulnerable cpeMatch covers ours: the criteria's
// version is any ("*"), not applicable ("-", read as any) or equal to ours,
// and every bound given holds. One that parses and excludes ours settles
// it; otherwise a version or bound that does not parse is an error.
func covers(ours version, exact string, m nvdCPEMatch) (bool, string, error) {
	limits := []struct {
		value string
		ok    func(c int) bool
		text  string
	}{
		{exact, func(c int) bool { return c == 0 }, "at %s"},
		{m.VersionStartIncluding, func(c int) bool { return c >= 0 }, "from %s"},
		{m.VersionStartExcluding, func(c int) bool { return c > 0 }, "after %s"},
		{m.VersionEndIncluding, func(c int) bool { return c <= 0 }, "through %s"},
		{m.VersionEndExcluding, func(c int) bool { return c < 0 }, "before %s"},
	}
	switch exact {
	case "*", "-":
		limits = limits[1:]
	case "":
		return false, "", errors.New("criteria without a version")
	}
	var described []string
	var unreadable error
	for _, l := range limits {
		if l.value == "" {
			continue
		}
		limit, err := parseVersion(l.value)
		if err != nil {
			unreadable = err
			continue
		}
		if !l.ok(ours.compare(limit)) {
			return false, "", nil
		}
		described = append(described, fmt.Sprintf(l.text, l.value))
	}
	if unreadable != nil {
		return false, "", unreadable
	}
	if len(described) == 0 {
		return true, "vulnerable at any version", nil
	}
	return true, "vulnerable " + strings.Join(described, ", "), nil
}

// splitCPE returns the part, vendor, product and version of a CPE 2.3
// formatted string. Backslash escapes are kept as written; a vendor or
// product that needs one does not equal the plain names in the record.
func splitCPE(s string) (part, vendor, product, version string, err error) {
	var fields []string
	var cur strings.Builder
	escaped := false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			cur.WriteRune(r)
			escaped = true
		case r == ':':
			fields = append(fields, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	fields = append(fields, cur.String())
	if len(fields) != 13 || fields[0] != "cpe" || fields[1] != "2.3" {
		return "", "", "", "", fmt.Errorf("not a CPE 2.3 formatted string")
	}
	return fields[2], fields[3], fields[4], fields[5], nil
}
