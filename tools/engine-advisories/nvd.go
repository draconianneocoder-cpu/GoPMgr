// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// nvdAPI is NVD's CVE API 2.0. The scan relies on one behaviour of it,
// observed and not confirmed from its documentation: virtualMatchString with
// a CPE cut after the product returns every CVE whose configurations name
// that product, whatever the version. NVD is never asked about a version. It
// used to answer that with the version ranges covering it, and by 2026-12-22
// it answered with exact-version entries only, so advisories given as a
// range disappeared and the scan passed. docs/engineering/engine-advisories.md
// has the evidence.
const nvdAPI = "https://services.nvd.nist.gov/rest/json/cves/2.0"

const (
	maxResponseBytes = 32 << 20
	maxPages         = 20
	// rateWindow is the period NVD counts requests over; after a refusal the
	// client stays quiet for at least that long.
	rateWindow = 30 * time.Second
	// maxRetryAfter is the longest wait NVD may ask for before the scan
	// gives up instead.
	maxRetryAfter = 2 * time.Minute
	// maxClockGap is how far the time NVD puts on a page may be from this
	// computer's clock. An older page is a stale copy that may lack new CVEs.
	maxClockGap = 24 * time.Hour
)

// nvdTimeLayout is the form of the times NVD gives, in UTC. Parsing accepts
// the fraction NVD adds to the seconds.
const nvdTimeLayout = "2006-01-02T15:04:05"

// nvdClient queries NVD one request at a time. Without an API key NVD
// allows five requests in a rolling 30 seconds, so requests are spaced by
// delay.
type nvdClient struct {
	http    *http.Client
	baseURL string
	delay   time.Duration
	// backoff is the shortest wait before each retry; its length is the
	// number of retries after a retryError.
	backoff []time.Duration
	sleep   func(context.Context, time.Duration) error
	sent    bool
}

// newNVDClient is the client for NVD itself. It does not follow a redirect:
// the answer must come from the address the output names.
func newNVDClient() *nvdClient {
	return &nvdClient{
		http: &http.Client{
			Timeout:       90 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		baseURL: nvdAPI,
		delay:   7 * time.Second,
		backoff: []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second},
		sleep:   sleepContext,
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// errNoVerdict marks an answer from NVD that is missing or incomplete. It is
// not a finding, but may be joined with one.
var errNoVerdict = errors.New("no verdict: NVD gave no complete answer")

// nvdPage is one response page. The counts are pointers so that a missing
// field is told apart from zero: a body that is not a CVE API page, such as
// an error or maintenance reply that still parses as JSON, must give no
// verdict, never "no CVEs".
type nvdPage struct {
	Format          string `json:"format"`
	Version         string `json:"version"`
	ResultsPerPage  *int   `json:"resultsPerPage"`
	StartIndex      *int   `json:"startIndex"`
	TotalResults    *int   `json:"totalResults"`
	Timestamp       string `json:"timestamp"`
	Vulnerabilities []struct {
		CVE nvdCVE `json:"cve"`
	} `json:"vulnerabilities"`
}

// check rejects a page that is not a CVE API 2.0 page starting at start and
// written within maxClockGap of now.
func (p nvdPage) check(start int, now time.Time) error {
	switch {
	case p.Format != "NVD_CVE" || p.Version != "2.0":
		return fmt.Errorf("response is not an NVD CVE API 2.0 page (format %q, version %q)", p.Format, p.Version)
	case p.ResultsPerPage == nil || p.StartIndex == nil || p.TotalResults == nil || p.Timestamp == "":
		return errors.New("response lacks resultsPerPage, startIndex, totalResults or timestamp")
	case *p.StartIndex != start:
		return fmt.Errorf("page starts at %d, asked for %d", *p.StartIndex, start)
	case *p.TotalResults < 0 || *p.ResultsPerPage < 0 || len(p.Vulnerabilities) > *p.ResultsPerPage ||
		start+len(p.Vulnerabilities) > *p.TotalResults:
		return fmt.Errorf("page counts do not add up (start %d, %d results of %d per page, total %d)",
			start, len(p.Vulnerabilities), *p.ResultsPerPage, *p.TotalResults)
	}
	written, err := time.Parse(nvdTimeLayout, p.Timestamp)
	if err != nil {
		return fmt.Errorf("page time %q does not parse", p.Timestamp)
	}
	if gap := now.Sub(written).Abs(); gap > maxClockGap {
		return fmt.Errorf("page time %s UTC is %s from this computer's clock, more than the %s allowed", p.Timestamp, gap.Round(time.Minute), maxClockGap)
	}
	return nil
}

// listing is every CVE NVD lists for one product at any version, and the
// requests that produced it.
type listing struct {
	URLs      []string
	Timestamp string
	CVEs      []nvdCVE
}

// list returns every CVE NVD lists for vendor:product, reading all pages. A
// product NVD lists nothing for gives no verdict: its CPE name is probably
// wrong. So does a list seen to change while it was read: pages are cut by
// position, so an entry added or removed in between can push another across
// a page boundary, unseen. A changed total or a repeated CVE shows it; one
// entry removed and another added between two pages would not. On
// 2026-12-23 each product's list came in one page.
func (n *nvdClient) list(ctx context.Context, vendor, product string, now func() time.Time) (listing, error) {
	var l listing
	name := vendor + ":" + product
	seen := map[string]bool{}
	total := 0
	for page := 0; page < maxPages; page++ {
		start := len(l.CVEs)
		params := url.Values{"virtualMatchString": {"cpe:2.3:a:" + name}}
		if start > 0 {
			params.Set("startIndex", strconv.Itoa(start))
		}
		u := n.baseURL + "?" + params.Encode()
		l.URLs = append(l.URLs, u)
		p, err := n.get(ctx, u)
		if err != nil {
			return l, err
		}
		if err := p.check(start, now()); err != nil {
			return l, fmt.Errorf("%w: %s: %w", errNoVerdict, u, err)
		}
		if page == 0 {
			total, l.Timestamp = *p.TotalResults, p.Timestamp
		}
		switch {
		case total == 0:
			return l, fmt.Errorf("%w: NVD lists no CVE for %s at any version; check the CPE name", errNoVerdict, name)
		case *p.TotalResults != total:
			return l, fmt.Errorf("%w: the list for %s changed from %d to %d CVEs while it was read; run the scan again", errNoVerdict, name, total, *p.TotalResults)
		case len(p.Vulnerabilities) == 0:
			return l, fmt.Errorf("%w: empty page at %d of %d for %s", errNoVerdict, start, total, name)
		}
		for _, v := range p.Vulnerabilities {
			if v.CVE.ID == "" {
				return l, fmt.Errorf("%w: a result for %s has no CVE ID", errNoVerdict, name)
			}
			if seen[v.CVE.ID] {
				return l, fmt.Errorf("%w: the list for %s repeats %s, so another entry may be missing; run the scan again", errNoVerdict, name, v.CVE.ID)
			}
			seen[v.CVE.ID] = true
			l.CVEs = append(l.CVEs, v.CVE)
		}
		if len(l.CVEs) == total {
			return l, nil
		}
	}
	return l, fmt.Errorf("%w: more than %d pages for %s", errNoVerdict, maxPages, name)
}

// retryError marks a failed request worth sending again, after at least
// the given wait.
type retryError struct {
	err   error
	after time.Duration
}

func (e *retryError) Error() string { return e.err.Error() }
func (e *retryError) Unwrap() error { return e.err }

// get fetches one page, waiting delay after any earlier request. It sends a
// request again after a failed connection, a 5xx response, or 403 or 429
// (NVD's rate limit), and gives no verdict once backoff is used up. Any
// other failure ends it at once.
func (n *nvdClient) get(ctx context.Context, u string) (nvdPage, error) {
	wait := n.delay
	for attempt := 0; ; attempt++ {
		if n.sent {
			if err := n.sleep(ctx, wait); err != nil {
				return nvdPage{}, fmt.Errorf("%w: %w", errNoVerdict, err)
			}
		}
		n.sent = true
		p, err := n.fetch(ctx, u)
		if err == nil {
			return p, nil
		}
		var again *retryError
		if !errors.As(err, &again) || attempt == len(n.backoff) {
			return nvdPage{}, fmt.Errorf("%w: %w", errNoVerdict, err)
		}
		wait = max(n.backoff[attempt], again.after)
	}
}

func (n *nvdClient) fetch(ctx context.Context, u string) (page nvdPage, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return page, err
	}
	resp, err := n.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return page, err
		}
		return page, &retryError{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return page, statusError(u, resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return page, &retryError{err: fmt.Errorf("GET %s: %w", u, err)}
	}
	if len(body) > maxResponseBytes {
		return page, fmt.Errorf("GET %s: response larger than %d bytes", u, maxResponseBytes)
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return page, fmt.Errorf("GET %s: %w", u, err)
	}
	return page, nil
}

// statusError is the error for a response other than 200. A rate-limited
// client waits out NVD's window, or longer if Retry-After gives more
// seconds; a Retry-After in another form is ignored.
func statusError(u string, resp *http.Response) error {
	err := fmt.Errorf("GET %s: %s", u, resp.Status)
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		after := rateWindow
		if s, convErr := strconv.Atoi(resp.Header.Get("Retry-After")); convErr == nil {
			if s > int(maxRetryAfter/time.Second) {
				return fmt.Errorf("%w: NVD asks to wait %d s, more than the %s allowed", err, s, maxRetryAfter)
			}
			after = max(after, time.Duration(s)*time.Second)
		}
		return &retryError{err: err, after: after}
	case resp.StatusCode >= 500:
		return &retryError{err: err}
	}
	return err
}
