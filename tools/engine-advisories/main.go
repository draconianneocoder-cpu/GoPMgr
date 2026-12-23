// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Command engine-advisories checks the SQLite, SQLCipher and LibTomCrypt
// code vendored in third_party/go-sqlcipher against the review recorded in
// reviewed.json (SEC-06). govulncheck cannot see this C code. See
// docs/engineering/engine-advisories.md.
//
// From the repository root:
//
//	go run ./tools/engine-advisories check   # offline: the engine is the reviewed one
//	go run ./tools/engine-advisories scan    # online: NVD has no advisory without a disposition
//
// check fails when the record breaks its own rules, or the vendored sources,
// a version or the SBOM differ from it. scan runs check, then reads every CVE
// NVD lists for each component's product and compares the versions itself.
// What fails it is listed at scanNVD and checkReviewAge.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, newNVDClient(), time.Now); err != nil {
		fmt.Fprintln(os.Stderr, "engine-advisories:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer, nvd *nvdClient, now func() time.Time) error {
	fs := flag.NewFlagSet("engine-advisories", flag.ContinueOnError)
	fs.SetOutput(out)
	root := fs.String("root", ".", "repository root")
	if len(args) == 0 {
		return errors.New("usage: engine-advisories check|scan [-root dir]")
	}
	cmd := args[0]
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	r, err := loadRecord(*root)
	if err != nil {
		return err
	}
	if err := r.validate(); err != nil {
		return err
	}
	if err := r.checkAgainstTree(*root); err != nil {
		return err
	}
	switch cmd {
	case "check":
		_, _ = fmt.Fprintf(out, "engine-advisories: the vendored engine is the one reviewed on %s\n", r.ReviewedOn)
		return nil
	case "scan":
		return scan(ctx, r, nvd, out, now)
	default:
		return fmt.Errorf("unknown command %q; use check or scan", cmd)
	}
}

// maxReviewAgeDays is the oldest review the scan accepts (owner decision
// DEC-ADVISORY-SCAN, 2026-11-14): one more than 90 days old fails it. Only
// the online scan applies it, so the offline check run by make test never
// fails because time has passed.
const maxReviewAgeDays = 90

// errReviewAge marks a review too old for the scan, or dated in the future.
var errReviewAge = errors.New("the advisory review is out of date")

// reviewAgeDays is the number of whole UTC calendar days from reviewed (a
// UTC date at midnight) to now's UTC date. It is negative for a review
// dated after today.
func reviewAgeDays(reviewed, now time.Time) int {
	n := now.UTC()
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	return int(today.Sub(reviewed) / (24 * time.Hour))
}

// checkReviewAge fails a review older than maxReviewAgeDays, or dated
// after today.
func checkReviewAge(reviewedOn string, days int) error {
	switch {
	case days < 0:
		return fmt.Errorf("%w: reviewed_on %s is after today's UTC date; reviewed_on is a UTC date", errReviewAge, reviewedOn)
	case days > maxReviewAgeDays:
		return fmt.Errorf("%w: reviewed on %s, %d days ago, more than the %d days allowed; review the advisories above and set reviewed_on (docs/engineering/engine-advisories.md)",
			errReviewAge, reviewedOn, days, maxReviewAgeDays)
	}
	return nil
}

// scan reports every CVE NVD lists and fails as scanNVD does, or when the
// review is out of date (checkReviewAge). An out-of-date review still
// queries NVD, so the output is what the next review needs; its error is
// joined with any other. A dispositioned CVE that NVD changed on or after the
// review day is only a warning.
func scan(ctx context.Context, r record, nvd *nvdClient, out io.Writer, now func() time.Time) error {
	reviewed, err := r.reviewDate()
	if err != nil {
		return err
	}
	days := reviewAgeDays(reviewed, now())
	unit := "days"
	if days == 1 || days == -1 {
		unit = "day"
	}
	_, _ = fmt.Fprintf(out, "Review of %s, %d %s ago (UTC dates); the scan allows %d.\n", r.ReviewedOn, days, unit, maxReviewAgeDays)
	ageErr := checkReviewAge(r.ReviewedOn, days)
	if err := errors.Join(scanNVD(ctx, r, reviewed, nvd, out, now), ageErr); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, "No advisory applies without a disposition.")
	return nil
}

// scanNVD queries NVD for each component in turn and fails on the first
// component NVD gives no complete answer for. Once all are read it fails on
// any applicable advisory without a disposition, and on any whose versions it
// cannot compare, which a disposition does not settle.
//
// The engine files are pinned to the review, so a disposition that stops
// matching means NVD's data changed. It fails on one whose CVE is missing
// from the list, no longer applies, or has no readable change date.
func scanNVD(ctx context.Context, r record, reviewed time.Time, nvd *nvdClient, out io.Writer, now func() time.Time) error {
	byID := map[string]disposition{}
	for _, d := range r.Dispositions {
		byID[d.ID] = d
	}
	listed := map[string]bool{}
	var undisposed, incomparables, stale, undated, missing, reviewedIDs, warnings []string
	for _, c := range r.Components {
		l, err := nvd.list(ctx, c.CPEVendor, c.CPEProduct, now)
		for _, u := range l.URLs {
			_, _ = fmt.Fprintf(out, "GET %s\n", u)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		_, _ = fmt.Fprintf(out, "%s %s: NVD lists %d CVEs for %s:%s at any version (NVD time %s)\n", c.Name, c.Version, len(l.CVEs), c.CPEVendor, c.CPEProduct, l.Timestamp)
		for _, cve := range l.CVEs {
			result, why := applies(cve, c)
			d, disposed := byID[cve.ID]
			disposed = disposed && d.Component == c.Name
			if disposed {
				listed[cve.ID] = true
			}
			switch {
			case result == incomparable:
				_, _ = fmt.Fprintf(out, "  %s (%s): CANNOT COMPARE with %s: %s\n", cve.ID, cve.VulnStatus, c.Version, why)
				incomparables = append(incomparables, c.Name+" "+cve.ID)
			case result == notApplicable && disposed:
				_, _ = fmt.Fprintf(out, "  %s (%s): NO LONGER APPLIES, but has a disposition: %s\n", cve.ID, cve.VulnStatus, why)
				stale = append(stale, c.Name+" "+cve.ID)
			case result == notApplicable:
				_, _ = fmt.Fprintf(out, "  %s (%s): does not apply: %s\n", cve.ID, cve.VulnStatus, why)
			case disposed:
				_, _ = fmt.Fprintf(out, "  %s (%s): applies (%s); disposition %s\n", cve.ID, cve.VulnStatus, why, d.Status)
				reviewedIDs = append(reviewedIDs, c.Name+" "+cve.ID)
				// NVD's times are UTC. A change on the review day itself is
				// reported too: the review may have read the earlier entry.
				modified, err := time.Parse(nvdTimeLayout, cve.LastModified)
				switch {
				case err != nil:
					undated = append(undated, fmt.Sprintf("%s %s (%q)", c.Name, cve.ID, cve.LastModified))
				case !modified.Before(reviewed):
					warnings = append(warnings, fmt.Sprintf("%s changed at NVD on %s, on or after the review; check its disposition still holds", cve.ID, cve.LastModified))
				}
			default:
				_, _ = fmt.Fprintf(out, "  %s (%s): APPLIES (%s) and has no disposition\n", cve.ID, cve.VulnStatus, why)
				undisposed = append(undisposed, c.Name+" "+cve.ID)
			}
		}
	}
	for _, d := range r.Dispositions {
		if !listed[d.ID] {
			missing = append(missing, d.Component+" "+d.ID)
		}
	}
	for _, w := range warnings {
		_, _ = fmt.Fprintf(out, "warning: %s\n", w)
	}
	if len(reviewedIDs) > 0 {
		_, _ = fmt.Fprintf(out, "Applies by version, reviewed as %s: %s\n", statusNotAffected, strings.Join(reviewedIDs, ", "))
	}
	var problems []error
	for _, p := range []struct {
		advisories []string
		text       string
	}{
		{undisposed, "%d advisories apply to the vendored engine without a disposition: %v; see docs/engineering/engine-advisories.md"},
		{incomparables, "%d advisories give versions that cannot be compared: %v; see docs/engineering/engine-advisories.md"},
		{stale, "%d reviewed advisories no longer apply by version: %v; see docs/engineering/engine-advisories.md"},
		{undated, "%d reviewed advisories have no readable change date: %v; see docs/engineering/engine-advisories.md"},
	} {
		if len(p.advisories) > 0 {
			problems = append(problems, fmt.Errorf(p.text, len(p.advisories), p.advisories))
		}
	}
	if len(missing) > 0 {
		problems = append(problems, fmt.Errorf("%w: reviewed advisories missing from its list: %v; run the scan again, then see docs/engineering/engine-advisories.md", errNoVerdict, missing))
	}
	return errors.Join(problems...)
}
