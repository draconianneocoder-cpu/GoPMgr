#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

# Restart the macOS check of the newest push to main if GitHub canceled it
# because it had no free Mac. It is restarted at most three times. A check that
# ran, a check that someone canceled and a run with another failed job are left
# as they are, since a restart would hide a result that a person must see.
#
# Needs GITHUB_REPOSITORY (owner/name), jq, and gh with a token that may restart
# jobs. `.github/workflows/restart-mac-check.yml` runs it.

set -euo pipefail

JOB_NAME="Assurance checks (coverage ledger)"
MAX_ATTEMPT=4
NO_MAC="The job was not acquired by Runner of type hosted"

: "${GITHUB_REPOSITORY:?set GITHUB_REPOSITORY to owner/name}"
api="repos/$GITHUB_REPOSITORY"

leave() {
	echo "restart-mac-check: $1; nothing to restart"
	exit 0
}

refuse() {
	echo "restart-mac-check: $1" >&2
	exit 1
}

runs="$(gh api "$api/actions/workflows/ci.yml/runs?branch=main&event=push&per_page=1")"
run="$(jq -er 'if (.workflow_runs | type) != "array" then error("no list of runs")
	elif .workflow_runs == [] then "none"
	else .workflow_runs[0] | [.id, .status, .run_attempt] | @tsv end' <<<"$runs")"
[ "$run" != none ] || leave "main has no run"
IFS=$'\t' read -r run_id status attempt <<<"$run"

[ "$status" = completed ] || leave "run $run_id is $status"
[ "$attempt" -lt "$MAX_ATTEMPT" ] || leave "run $run_id is at attempt $attempt"

jobs="$(gh api "$api/actions/runs/$run_id/jobs?per_page=100")"
jq -e '.total_count == (.jobs | length)' <<<"$jobs" >/dev/null ||
	refuse "GitHub did not list every job of run $run_id"
job="$(jq -r --arg name "$JOB_NAME" '[.jobs[] | select(.name == $name)] |
	if length == 1 then .[0] else empty end |
	[.id, .conclusion, .runner_id, (.steps | length)] | @tsv' <<<"$jobs")"
[ -n "$job" ] || refuse "run $run_id has no job named \"$JOB_NAME\""
IFS=$'\t' read -r job_id conclusion runner steps <<<"$job"

[ "$conclusion" = cancelled ] || leave "the macOS check of run $run_id ended with $conclusion"
{ [ "$runner" = 0 ] && [ "$steps" = 0 ]; } || leave "the macOS check of run $run_id was canceled while it ran"
others="$(jq -r --arg name "$JOB_NAME" '[.jobs[] |
	select(.name != $name and .conclusion != "success" and .conclusion != "skipped") | .name] |
	join(", ")' <<<"$jobs")"
[ -z "$others" ] || leave "run $run_id has other jobs that did not pass ($others)"

# GitHub leaves this note only when no machine took the job, not when a person
# canceled it.
notes="$(gh api "$api/check-runs/$job_id/annotations")"
no_mac="$(jq -r --arg text "$NO_MAC" 'any(.[]; .message | startswith($text))' <<<"$notes")"
[ "$no_mac" = true ] || leave "the macOS check of run $run_id was canceled for another reason"

gh api --method POST "$api/actions/jobs/$job_id/rerun" >/dev/null
echo "restart-mac-check: restarted the macOS check of run $run_id (attempt $((attempt + 1)) of $MAX_ATTEMPT)"
