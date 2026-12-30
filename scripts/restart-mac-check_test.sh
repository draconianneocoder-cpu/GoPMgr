#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

# Prove restart-mac-check.sh restarts the macOS job only when GitHub had no Mac
# for it, and leaves every other result alone. The three answers below are what
# GitHub gave for run 52629733419 on 2026-12-29, cut to the fields the script
# reads. Each case changes one of them.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CHECK="$ROOT/scripts/restart-mac-check.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

RUNS='{"total_count":595,"workflow_runs":[{"id":52629733419,"event":"push","status":"completed","conclusion":"failure","run_attempt":2,"head_branch":"main","head_sha":"45119f26db7afa5f00ec0a9c13ab5115a5bbfabe"}]}'
JOBS='{"total_count":3,"jobs":[
 {"id":162873802516,"name":"Assurance checks (coverage ledger)","status":"completed","conclusion":"cancelled","runner_id":0,"steps":[]},
 {"id":162873877131,"name":"Lint","status":"completed","conclusion":"success","runner_id":1000016287,"steps":[{"name":"Set up job"}]},
 {"id":162873805161,"name":"License check (REUSE)","status":"completed","conclusion":"success","runner_id":1000016286,"steps":[{"name":"Set up job"}]}]}'
NOTES='[{"annotation_level":"failure","message":"The job was not acquired by Runner of type hosted even after multiple attempts"}]'

# The stand-in answers the calls the script makes and writes down a restart.
# Any other call fails the case.
mkdir "$TMP/bin"
cat >"$TMP/bin/gh" <<'STUB'
#!/bin/bash
set -euo pipefail
case "$*" in
"api repos/o/r/actions/workflows/ci.yml/runs?branch=main&event=push&per_page=1") cat "$CASE/runs" ;;
"api repos/o/r/actions/runs/52629733419/jobs?per_page=100") cat "$CASE/jobs" ;;
"api repos/o/r/check-runs/162873802516/annotations") cat "$CASE/notes" ;;
"api --method POST repos/o/r/actions/jobs/162873802516/rerun") echo restarted >>"$CASE/restarts" ;;
*)
	echo "unexpected call: gh $*" >&2
	exit 1
	;;
esac
STUB
chmod +x "$TMP/bin/gh"

failures=0
number=0

# expect WANT NAME RUNS JOBS NOTES
#   restart  the job is restarted once
#   leave    nothing is restarted, and that is no error
#   fail     nothing is restarted, and the script reports an error
expect() {
	local want="$1" name="$2" got status=0
	number=$((number + 1))
	export CASE="$TMP/case-$number"
	mkdir "$CASE"
	printf '%s' "$3" >"$CASE/runs"
	printf '%s' "$4" >"$CASE/jobs"
	printf '%s' "$5" >"$CASE/notes"
	PATH="$TMP/bin:$PATH" GITHUB_REPOSITORY=o/r bash "$CHECK" >"$CASE/log" 2>&1 || status=$?
	if [ -e "$CASE/restarts" ]; then
		got="restart"
		[ "$(wc -l <"$CASE/restarts" | tr -d ' ')" = 1 ] || got="several restarts"
		[ "$status" = 0 ] || got="restart, then status $status"
	elif [ "$status" = 0 ]; then
		got="leave"
	else
		got="fail"
	fi
	if [ "$got" != "$want" ]; then
		echo "FAIL: $name: wanted $want, got $got" >&2
		sed 's/^/    /' "$CASE/log" >&2
		failures=$((failures + 1))
	fi
}

change() { printf '%s' "$1" | jq -c "$2"; }

expect restart "no Mac was free" "$RUNS" "$JOBS" "$NOTES"
expect restart "a skipped job does not matter" "$RUNS" "$(change "$JOBS" '.jobs[1].conclusion = "skipped"')" "$NOTES"
expect restart "third attempt" "$(change "$RUNS" '.workflow_runs[0].run_attempt = 3')" "$JOBS" "$NOTES"
expect leave "three restarts are used up" "$(change "$RUNS" '.workflow_runs[0].run_attempt = 4')" "$JOBS" "$NOTES"
expect leave "the run is still going" "$(change "$RUNS" '.workflow_runs[0] |= (.status = "in_progress" | .conclusion = null)')" "$JOBS" "$NOTES"
expect leave "the run passed" "$(change "$RUNS" '.workflow_runs[0].conclusion = "success"')" "$(change "$JOBS" '.jobs[0].conclusion = "success"')" "$NOTES"
expect leave "there is no run" '{"total_count":0,"workflow_runs":[]}' "$JOBS" "$NOTES"
# A check that ran and failed has found something. A restart would hide it.
expect leave "the check ran and failed" "$RUNS" "$(change "$JOBS" '.jobs[0] |= (.conclusion = "failure" | .runner_id = 1000014433 | .steps = [{"name":"Set up job"}])')" "$NOTES"
expect leave "the check was canceled while it ran" "$RUNS" "$(change "$JOBS" '.jobs[0] |= (.runner_id = 1000014433 | .steps = [{"name":"Set up job"}])')" "$NOTES"
# Someone who cancels a waiting job leaves the same job record but no such note.
expect leave "someone canceled the waiting job" "$RUNS" "$JOBS" '[]'
expect leave "another job failed as well" "$RUNS" "$(change "$JOBS" '.jobs[1].conclusion = "failure"')" "$NOTES"
# What the script cannot read is an error, not a reason to stay quiet.
expect fail "the job was renamed" "$RUNS" "$(change "$JOBS" '.jobs[0].name = "Mac checks"')" "$NOTES"
expect fail "not every job is listed" "$RUNS" "$(change "$JOBS" '.total_count = 101')" "$NOTES"
expect fail "GitHub answers with something else" '{"message":"Bad credentials"}' "$JOBS" "$NOTES"

if [ "$failures" -ne 0 ]; then
	echo "restart-mac-check: $failures of $number cases failed" >&2
	exit 1
fi
echo "restart-mac-check: $number cases passed"
