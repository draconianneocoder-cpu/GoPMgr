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
		// ParseUint takes digits only: no sign, no empty part.
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil || (len(p) > 1 && p[0] == '0') {
			return nil, fmt.Errorf("version %q is not dotted decimal numbers", s)
		}
		v[i] = int(n)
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
	// incomparable: NVD's data is missing, contradicts itself or does not
	// parse, and nothing readable shows that the CVE applies.
	incomparable
)

// applies decides whether a CVE NVD lists for c's product applies to c's
// version, and why.
//
// It applies when some cpeMatch for c's vendor and product is vulnerable and
// covers c's version. Whether that match is AND-ed with a platform is
// ignored: it can only add false positives, never hide a CVE. An entry for c
// that is not vulnerable (c as a platform of another product's bug) does not
// apply. When a person has to judge, it says the CVE applies, which a
// disposition can answer: a configuration or node is negated, or nothing
// covers c's version but NVD has not finished its analysis.
//
// It is incomparable, which no disposition answers, when NVD's data is
// missing, contradicts itself or does not parse, unless another match
// applies: no configurations, or none that names c's product, though NVD
// listed the CVE for it; a configuration without nodes or a node without
// matches; or a criteria, version or bound that covers cannot use.
func applies(cve nvdCVE, c component) (verdict, string) {
	ours, err := parseVersion(c.Version)
	if err != nil {
		return incomparable, err.Error()
	}
	if len(cve.Configurations) == 0 {
		return incomparable, "NVD gives no configurations"
	}
	named := false
	unreadable := ""
	for _, cfg := range cve.Configurations {
		if cfg.Negate {
			return applicable, "a configuration is negated"
		}
		if len(cfg.Nodes) == 0 {
			unreadable = "a configuration has no nodes"
		}
		for _, node := range cfg.Nodes {
			if node.Negate {
				return applicable, "a configuration node is negated"
			}
			if len(node.CPEMatch) == 0 {
				unreadable = "a configuration node has no matches"
			}
			for _, m := range node.CPEMatch {
				ourProduct, exact, err := names(m.Criteria, c)
				if err != nil {
					unreadable = fmt.Sprintf("criteria %q: %v", m.Criteria, err)
					continue
				}
				if !ourProduct {
					continue
				}
				named = true
				if m.Vulnerable != nil && !*m.Vulnerable {
					continue
				}
				covered, why, err := covers(ours, c.VersionLabel != "", exact, m)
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
	switch {
	case unreadable != "":
		return incomparable, unreadable
	case !named:
		return incomparable, "no configuration names " + c.CPEVendor + ":" + c.CPEProduct
	case !analysed(cve.VulnStatus):
		return applicable, fmt.Sprintf("NVD's analysis is not finished (status %q), so its versions may change", cve.VulnStatus)
	}
	return notApplicable, "no vulnerable configuration covers " + c.Version
}

// analysed reports whether NVD has finished analysing a CVE with this
// status. Any other status, known or not, leaves the CVE for a person to
// judge.
func analysed(status string) bool {
	return status == "Analyzed" || status == "Modified"
}

// names reports whether a criteria names c's product, and the version it
// gives. A part, vendor or product of "*" is any, so it names c. One with a
// wildcard inside it is an error unless another field rules c out.
func names(criteria string, c component) (ours bool, version string, err error) {
	part, vendor, product, version, err := splitCPE(criteria)
	if err != nil {
		return false, "", err
	}
	var pattern error
	for _, f := range []struct{ got, want string }{{part, "a"}, {vendor, c.CPEVendor}, {product, c.CPEProduct}} {
		switch {
		case f.got == "*" || strings.EqualFold(f.got, f.want):
		case strings.ContainsAny(unescaped.Replace(f.got), "*?"):
			pattern = fmt.Errorf("%q is a wildcard pattern", f.got)
		default:
			return false, "", nil
		}
	}
	return pattern == nil, version, pattern
}

// unescaped drops the backslash escapes that make a wildcard literal.
var unescaped = strings.NewReplacer(`\\`, "", `\*`, "", `\?`, "")

// covers reports whether a vulnerable cpeMatch covers ours: the criteria's
// version is any ("*"), not applicable ("-", read as any) or equal to ours,
// and every bound given holds. One that parses and excludes ours settles
// it; otherwise a version or bound that does not parse is an error. So is a
// match that contradicts itself, whatever it excludes.
//
// later says that the copy was taken after the release ours names, at a
// point no release number gives. A bug that starts in a later release may
// then be in it, so a start or an exact version above ours covers it.
func covers(ours version, later bool, exact string, m nvdCPEMatch) (bool, string, error) {
	if err := m.contradiction(exact); err != nil {
		return false, "", err
	}
	limits := []struct {
		value string
		ok    func(c int) bool
		text  string
	}{
		{exact, func(c int) bool { return c == 0 || later && c < 0 }, "at %s"},
		{m.VersionStartIncluding, func(c int) bool { return c >= 0 || later }, "from %s"},
		{m.VersionStartExcluding, func(c int) bool { return c > 0 || later }, "after %s"},
		{m.VersionEndIncluding, func(c int) bool { return c <= 0 }, "through %s"},
		{m.VersionEndExcluding, func(c int) bool { return c < 0 }, "before %s"},
	}
	if anyVersion(exact) {
		limits = limits[1:]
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

// anyVersion reports whether a criteria's version leaves the range to the
// bounds.
func anyVersion(exact string) bool { return exact == "*" || exact == "-" }

// contradiction is an error when the match has no version, gives an exact
// version and a range, gives two starts or two ends, or gives a range that
// holds no version. Bounds that do not parse are left to covers.
func (m nvdCPEMatch) contradiction(exact string) error {
	start, end := m.VersionStartIncluding+m.VersionStartExcluding, m.VersionEndIncluding+m.VersionEndExcluding
	switch {
	case exact == "":
		return errors.New("criteria without a version")
	case !anyVersion(exact) && start+end != "":
		return fmt.Errorf("criteria gives version %s and a range", exact)
	case m.VersionStartIncluding != "" && m.VersionStartExcluding != "":
		return errors.New("the range has two starts")
	case m.VersionEndIncluding != "" && m.VersionEndExcluding != "":
		return errors.New("the range has two ends")
	}
	from, err := parseVersion(start)
	if err != nil {
		return nil
	}
	to, err := parseVersion(end)
	if err != nil {
		return nil
	}
	oneVersion := m.VersionStartIncluding != "" && m.VersionEndIncluding != ""
	if c := from.compare(to); c > 0 || c == 0 && !oneVersion {
		return fmt.Errorf("the range from %s to %s holds no version", start, end)
	}
	return nil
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
