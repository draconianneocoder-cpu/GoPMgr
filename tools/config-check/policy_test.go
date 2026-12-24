// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// replaceIn returns a fixture mutation that edits one file. A replacement
// that no longer matches leaves the fixture valid, which fails the case.
func replaceIn(path, old, replacement string) func(map[string][]byte, *[]string) {
	return func(files map[string][]byte, _ *[]string) {
		files[path] = []byte(strings.Replace(string(files[path]), old, replacement, 1))
	}
}

// The tools-install step of the fixture's jobs, as the token cases rewrite it.
const toolsTokenStep = "        env:\n          GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}\n        run: make tools-install\n"

func setFile(path, content string) func(map[string][]byte, *[]string) {
	return func(files map[string][]byte, _ *[]string) {
		files[path] = []byte(content)
	}
}

// Each case goes through validateRepositoryConfigs, so it also proves the
// file is routed to the validator that owns the rule: every expected error
// starts with the file's path.
func TestValidateRepositoryConfigsEnforcesEachPolicyRule(t *testing.T) {
	const ci = ".github/workflows/ci.yml"
	const release = ".github/workflows/release.yml"
	tests := []struct {
		name        string
		mutate      func(map[string][]byte, *[]string)
		wantErrText string // empty: the mutation must be accepted
	}{
		// Parsing and inventory.
		{"rejects a YAML sequence root", setFile("Taskfile.yml", "- build\n"), "Taskfile.yml: decode YAML mapping"},
		{"rejects a null YAML document", setFile("Taskfile.yml", "~\n"), "Taskfile.yml: configuration root must be a mapping"},
		{"rejects a malformed second YAML document", setFile("Taskfile.yml", "version: '3'\n---\n[\n"), "Taskfile.yml: parse YAML"},
		{"rejects a non-scalar mapping key", setFile("Taskfile.yml", "? [a]\n: 1\n"), "Taskfile.yml: mapping keys must be scalar values"},
		{
			name: "rejects a tracked configuration that could not be read",
			mutate: func(files map[string][]byte, _ *[]string) {
				delete(files, ".gitleaks.toml")
			},
			wantErrText: ".gitleaks.toml: tracked configuration could not be read",
		},

		// Wails build metadata.
		{"rejects a Wails build version other than 3", replaceIn("build/config.yml", "version: '3'", "version: '2'"), "build/config.yml: expected Wails build version 3"},
		{"rejects non-mapping Wails info", setFile("build/config.yml", "version: '3'\ninfo: GoPMgr\n"), "build/config.yml: info must be a mapping"},

		// Dependabot.
		{"rejects Dependabot version 1", replaceIn(".github/dependabot.yml", "version: 2", "version: 1"), ".github/dependabot.yml: expected version 2"},
		{"rejects a quoted Dependabot version", replaceIn(".github/dependabot.yml", "version: 2", `version: "2"`), ".github/dependabot.yml: expected version 2"},
		{"rejects Dependabot without ecosystems", setFile(".github/dependabot.yml", "version: 2\nupdates: []\n"), ".github/dependabot.yml: updates must contain at least one ecosystem"},

		// Every workflow.
		{"rejects an unnamed workflow", replaceIn(release, "name: Release", "name: ' '"), release + ": name must be a non-empty string"},
		{"rejects a workflow without a trigger", replaceIn(release, "on:\n  push:\n    tags: [\"v*\"]\n", ""), release + ": on trigger is required"},
		{"rejects a workflow without jobs", setFile(release, "name: Release\non: push\njobs: {}\n"), release + ": jobs must contain at least one job"},

		// The CI assurance job.
		{"rejects CI without an assurance job", replaceIn(ci, "  assurance:\n", "  assured:\n"), ci + ": jobs.assurance is required"},
		{"rejects a non-mapping assurance job", setFile(ci, "name: CI\non: push\njobs:\n  verify: {}\n  assurance: xcode-27\n"), ci + ": jobs.assurance must be a mapping"},
		{"rejects an assurance job that never runs", replaceIn(ci, "    if: github.event_name == 'push'\n", "    if: false\n"), ci + ": jobs.assurance must run on every push and on nothing else"},
		{"rejects an assurance job on pull requests", replaceIn(ci, "    if: github.event_name == 'push'\n", ""), ci + ": jobs.assurance must run on every push and on nothing else"},
		{"rejects CI that does not run on pushes to main", replaceIn(ci, "  push:\n    branches: [main, master]\n", "  push:\n    branches: [main, release]\n"), ci + ": push trigger must cover main and master without other filters"},
		{"rejects CI that skips some pushes to main", replaceIn(ci, "  push:\n    branches: [main, master]\n", "  push:\n    branches: [main, master]\n    paths-ignore: [docs/**]\n"), ci + ": push trigger must cover main and master without other filters"},
		{"rejects a push that cancels the run of an earlier push", replaceIn(ci, "ci-${{ github.event_name == 'pull_request' && github.ref || github.run_id }}", "ci-${{ github.ref }}"), ci + ": concurrency.group must give every push a run of its own"},
		{"accepts an explicit continue-on-error false", replaceIn(ci, "    name: Assurance checks\n", "    name: Assurance checks\n    continue-on-error: false\n"), ""},
		{"rejects an assurance job without steps", setFile(ci, "name: CI\non: push\njobs:\n  assurance:\n    runs-on: xcode-27\n    steps: []\n"), ci + ": jobs.assurance.steps must contain at least one step"},
		{"rejects a non-mapping assurance step", replaceIn(ci, "    runs-on: xcode-27\n    steps:\n", "    runs-on: xcode-27\n    steps:\n      - make coverage-ledger-drift\n"), ci + ": jobs.assurance.steps[0] must be a mapping"},
		{"rejects a continue-on-error assurance step", replaceIn(ci, "        run: make coverage-ledger-drift\n", "        run: make coverage-ledger-drift\n        continue-on-error: true\n"), ci + ": jobs.assurance steps continue-on-error must be absent or false"},
		{"rejects a workflow that lets old pull request runs continue", replaceIn(ci, "  cancel-in-progress: true\n", "  cancel-in-progress: false\n"), ci + ": concurrency.cancel-in-progress must be true"},
		{"rejects an assurance job that a later push can cancel", replaceIn(ci, "    runs-on: xcode-27\n", "    runs-on: xcode-27\n    concurrency: {group: assurance, cancel-in-progress: true}\n"), ci + ": jobs.assurance must not define concurrency"},
		{"rejects make flags on the assurance job", replaceIn(ci, "    runs-on: xcode-27\n", "    runs-on: xcode-27\n    env: {MAKEFLAGS: -i}\n"), ci + ": jobs.assurance must not set MAKEFLAGS"},
		{"rejects a coverage gate run from a subdirectory", replaceIn(ci, "        run: make coverage-ledger-drift\n", "        working-directory: frontend\n        run: make coverage-ledger-drift\n"), ci + ": jobs.assurance must have an exact make coverage-ledger-drift step"},
		{"accepts workflow defaults without a run section", replaceIn(ci, "name: CI\non:\n", "name: CI\ndefaults: {}\non:\n"), ""},
		{"accepts workflow run defaults without a shell", replaceIn(ci, "name: CI\non:\n", "name: CI\ndefaults:\n  run:\n    working-directory: .\non:\n"), ""},
		{"rejects a frontend install that is not npm ci", replaceIn(ci, "run: npm ci", "run: npm install"), ci + ": jobs.assurance must have an exact frontend npm ci step"},
		{"rejects a frontend build outside frontend/", replaceIn(ci, "        working-directory: frontend\n        run: npm run build\n", "        run: npm run build\n"), ci + ": jobs.assurance must have an exact frontend npm run build step"},
		{"rejects an assurance job without Go", replaceIn(ci, "actions/setup-go@v7", "example/setup-go@v7"), ci + ": jobs.assurance must set up Go"},
		{"rejects an assurance job without Node", replaceIn(ci, "actions/setup-node@v7", "example/setup-node@v7"), ci + ": jobs.assurance must set up Node"},

		// The license job runs on every pull request.
		{"rejects CI without a license job", replaceIn(ci, "  license:\n", "  licensed:\n"), ci + ": jobs.license is required"},
		{"rejects a conditional license job", replaceIn(ci, "    name: License check\n", "    name: License check\n    if: github.event_name == 'push'\n"), ci + ": jobs.license must not define if"},
		{"rejects a license job dependency that can propagate a skip", replaceIn(ci, "    name: License check\n", "    name: License check\n    needs: verify\n"), ci + ": jobs.license must not define needs"},
		{"rejects a tolerated license job", replaceIn(ci, "    name: License check\n", "    name: License check\n    continue-on-error: true\n"), ci + ": jobs.license continue-on-error must be absent or false"},
		{"rejects a license job default shell", replaceIn(ci, "    name: License check\n", "    name: License check\n    defaults:\n      run:\n        shell: echo {0}\n"), ci + ": jobs.license defaults.run.shell must not be defined"},
		{"rejects a license job on macOS", replaceIn(ci, "    name: License check\n    runs-on: ubuntu-26.04\n", "    name: License check\n    runs-on: xcode-27\n"), ci + ": jobs.license must run on ubuntu-26.04"},
		{"rejects make flags on the license check", replaceIn(ci, "        run: make license-check\n", "        run: make license-check\n        env: {MAKEFLAGS: -i}\n"), ci + ": jobs.license must not set MAKEFLAGS"},
		{"rejects a tolerated license check", replaceIn(ci, "        run: make license-check\n", "        run: make license-check\n        continue-on-error: true\n"), ci + ": jobs.license license-check step continue-on-error must be absent or false"},
		{"rejects a license gate run from a subdirectory", replaceIn(ci, "        run: make license-check\n", "        working-directory: frontend\n        run: make license-check\n"), ci + ": jobs.license must have an exact make license-check step"},
		{"rejects a REUSE install that does not reach PATH", replaceIn(ci, "          pipx environment --value PIPX_BIN_DIR >> \"$GITHUB_PATH\"\n", ""), ci + ": jobs.license must add the pinned REUSE binary path"},

		// The CI memory-scan job fails when the scan fails.
		{"rejects CI without a security job", replaceIn(ci, "  security:\n", "  secured:\n"), ci + ": jobs.security is required"},
		{"rejects a conditional security job", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    if: false\n"), ci + ": jobs.security must not define if"},
		{"rejects a security job dependency that can propagate a skip", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    needs: verify\n"), ci + ": jobs.security must not define needs"},
		{"rejects a non-blocking security job", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    continue-on-error: true\n"), ci + ": jobs.security continue-on-error must be absent or false"},
		{"accepts an explicit security continue-on-error false", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    continue-on-error: false\n"), ""},
		{"rejects a security job shell that can discard the scan", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    defaults:\n      run:\n        shell: bash\n"), ci + ": jobs.security defaults.run.shell must not be defined"},
		{"rejects a non-blocking memory-scan step", replaceIn(ci, "        run: make memory-scan\n", "        run: make memory-scan\n        continue-on-error: true\n"), ci + ": jobs.security memory-scan step continue-on-error must be absent or false"},
		{"rejects a memory-scan command that discards its exit", replaceIn(ci, "        run: make memory-scan\n", "        run: make memory-scan || true\n"), ci + ": jobs.security must have an exact make memory-scan step"},
		{"rejects a memory-scan step outside the repository root", replaceIn(ci, "        run: make memory-scan\n", "        working-directory: frontend\n        run: make memory-scan\n"), ci + ": jobs.security must have an exact make memory-scan step"},
		{"rejects a skipped memory-scan step", replaceIn(ci, "        run: make memory-scan\n", "        if: false\n        run: make memory-scan\n"), ci + ": jobs.security memory-scan step must not define if"},
		{"rejects a memory-scan step with a custom shell", replaceIn(ci, "        run: make memory-scan\n", "        run: make memory-scan\n        shell: bash\n"), ci + ": jobs.security memory-scan step must use the default shell"},

		// The CI shell and workflow job fails when any ADR-013 check fails.
		{"rejects CI without a shell-workflow job", replaceIn(ci, "  shell-workflow:\n", "  shell-workflows:\n"), ci + ": jobs.shell-workflow is required"},
		{"rejects a conditional shell-workflow job", replaceIn(ci, "    name: Shell and workflow checks\n", "    name: Shell and workflow checks\n    if: false\n"), ci + ": jobs.shell-workflow must not define if"},
		{"rejects a shell-workflow job dependency that can propagate a skip", replaceIn(ci, "    name: Shell and workflow checks\n", "    name: Shell and workflow checks\n    needs: verify\n"), ci + ": jobs.shell-workflow must not define needs"},
		{"rejects a non-blocking shell-workflow job", replaceIn(ci, "    name: Shell and workflow checks\n", "    name: Shell and workflow checks\n    continue-on-error: true\n"), ci + ": jobs.shell-workflow continue-on-error must be absent or false"},
		{"accepts an explicit shell-workflow continue-on-error false", replaceIn(ci, "    name: Shell and workflow checks\n", "    name: Shell and workflow checks\n    continue-on-error: false\n"), ""},
		{"rejects a shell-workflow job shell that can discard a check", replaceIn(ci, "    name: Shell and workflow checks\n", "    name: Shell and workflow checks\n    defaults:\n      run:\n        shell: bash\n"), ci + ": jobs.shell-workflow defaults.run.shell must not be defined"},
		{"rejects a tool install that discards its exit", replaceIn(ci, "      - name: Install pinned ShellCheck, shfmt, actionlint and zizmor\n"+toolsTokenStep, "      - name: Install pinned ShellCheck, shfmt, actionlint and zizmor\n"+strings.Replace(toolsTokenStep, "make tools-install", "make tools-install || true", 1)), ci + ": jobs.shell-workflow must have an exact make tools-install step"},
		{"rejects a bootstrap that discards its exit", replaceIn(ci, "        run: make tools-bootstrap\n      - name: Install pinned ShellCheck", "        run: make tools-bootstrap || true\n      - name: Install pinned ShellCheck"), ci + ": jobs.shell-workflow must have an exact make tools-bootstrap step"},
		{"rejects a shell-workflow install without the scoped token", replaceIn(ci, "      - name: Install pinned ShellCheck, shfmt, actionlint and zizmor\n"+toolsTokenStep, "      - name: Install pinned ShellCheck, shfmt, actionlint and zizmor\n        run: make tools-install\n"), ci + ": jobs.shell-workflow tools-install step env must be exactly GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}"},
		{"rejects a shellcheck command that discards its exit", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck || true\n"), ci + ": jobs.shell-workflow must have an exact PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck step"},
		{"rejects a shfmt command that discards its exit", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shfmt-check\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shfmt-check || true\n"), ci + ": jobs.shell-workflow must have an exact PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shfmt-check step"},
		{"rejects a workflow-lint command that discards its exit", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make workflow-lint\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make workflow-lint || true\n"), ci + ": jobs.shell-workflow must have an exact PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make workflow-lint step"},
		{"rejects a workflow-security command that discards its exit", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make workflow-security\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make workflow-security || true\n"), ci + ": jobs.shell-workflow must have an exact PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make workflow-security step"},
		{"rejects a shellcheck step outside the repository root", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n", "        working-directory: frontend\n        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n"), ci + ": jobs.shell-workflow must have an exact PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck step"},
		{"rejects a non-blocking shellcheck step", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n        continue-on-error: true\n"), ci + ": jobs.shell-workflow shellcheck step continue-on-error must be absent or false"},
		{"rejects a skipped shellcheck step", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n", "        if: false\n        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n"), ci + ": jobs.shell-workflow shellcheck step must not define if"},
		{"rejects a shellcheck step with a custom shell", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make shellcheck\n        shell: bash\n"), ci + ": jobs.shell-workflow shellcheck step must use the default shell"},
		// The verify job fails when the pinned secret scan or the production npm audit fails.
		{"rejects CI without a verify job", replaceIn(ci, "  verify:\n", "  verifies:\n"), ci + ": jobs.verify is required"},
		{"rejects a conditional verify job", replaceIn(ci, "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n", "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n    if: false\n"), ci + ": jobs.verify must not define if"},
		{"rejects a verify job dependency that can propagate a skip", replaceIn(ci, "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n", "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n    needs: website\n"), ci + ": jobs.verify must not define needs"},
		{"rejects a non-blocking verify job", replaceIn(ci, "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n", "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n    continue-on-error: true\n"), ci + ": jobs.verify continue-on-error must be absent or false"},
		{"accepts an explicit verify continue-on-error false", replaceIn(ci, "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n", "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n    continue-on-error: false\n"), ""},
		{"rejects a verify job shell that can discard the secret scan", replaceIn(ci, "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n", "    name: Verify (config + Wails pin + code-map + Go tests + frontend checks)\n    defaults:\n      run:\n        shell: bash\n"), ci + ": jobs.verify defaults.run.shell must not be defined"},
		{"rejects a verify tool install that discards its exit", replaceIn(ci, toolsTokenStep, strings.Replace(toolsTokenStep, "make tools-install", "make tools-install || true", 1)), ci + ": jobs.verify must have an exact make tools-install step"},
		{"rejects a verify bootstrap that discards its exit", replaceIn(ci, "        run: make tools-bootstrap\n", "        run: make tools-bootstrap || true\n"), ci + ": jobs.verify must have an exact make tools-bootstrap step"},
		// The scoped tools token (owner decision 2026-12-09) reaches only the install step, and only as github.token.
		{"rejects an install without the scoped token", replaceIn(ci, toolsTokenStep, "        run: make tools-install\n"), ci + ": jobs.verify tools-install step env must be exactly GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}"},
		{"rejects a broader credential as the scoped token", replaceIn(ci, toolsTokenStep, strings.Replace(toolsTokenStep, "${{ github.token }}", "${{ secrets.RELEASE_PAT }}", 1)), ci + ": jobs.verify tools-install step env must be exactly GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}"},
		{"rejects another variable beside the scoped token", replaceIn(ci, toolsTokenStep, strings.Replace(toolsTokenStep, "        run:", "          GITHUB_TOKEN: ${{ github.token }}\n        run:", 1)), ci + ": jobs.verify tools-install step env must be exactly GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}"},
		{"rejects the scoped token on bootstrap", replaceIn(ci, "        run: make tools-bootstrap\n", "        env:\n          GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}\n        run: make tools-bootstrap\n"), ci + ": jobs.verify.steps[1].env.GOPMGR_TOOLS_GITHUB_TOKEN: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects the scoped token on a step of another job", replaceIn(ci, "        run: make memory-scan\n", "        env:\n          GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}\n        run: make memory-scan\n"), ci + ": jobs.security.steps[0].env.GOPMGR_TOOLS_GITHUB_TOKEN: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects the scoped token for another whole job", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    env:\n      GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}\n"), ci + ": jobs.security.env.GOPMGR_TOOLS_GITHUB_TOKEN: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects the scoped token for the whole workflow", replaceIn(ci, "  cancel-in-progress: true\njobs:\n", "  cancel-in-progress: true\nenv:\n  GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}\njobs:\n"), ci + ": env.GOPMGR_TOOLS_GITHUB_TOKEN: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects the scoped token set inline in a run", replaceIn(ci, "      - name: Memory-safety / vet scan\n", "      - name: Prepare\n        run: GOPMGR_TOOLS_GITHUB_TOKEN=${{ secrets.RELEASE_PAT }} make tools-install\n      - name: Memory-safety / vet scan\n"), ci + ": jobs.security.steps[0].run: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects the scoped token written to the job environment file", replaceIn(ci, "      - name: Memory-safety / vet scan\n", "      - name: Prepare\n        run: echo \"GOPMGR_TOOLS_GITHUB_TOKEN=${{ secrets.RELEASE_PAT }}\" >> \"$GITHUB_ENV\"\n      - name: Memory-safety / vet scan\n"), ci + ": jobs.security.steps[0].run: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects the scoped token in a job container", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    container:\n      image: ubuntu:26.04\n      env:\n        GOPMGR_TOOLS_GITHUB_TOKEN: ${{ secrets.RELEASE_PAT }}\n"), ci + ": jobs.security.container.env.GOPMGR_TOOLS_GITHUB_TOKEN: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects an env written as an expression", replaceIn(ci, "        run: make memory-scan\n", "        env: ${{ fromJSON(secrets.TOOL_ENV) }}\n        run: make memory-scan\n"), ci + ": jobs.security.steps[0] env must be a literal mapping with string keys"},
		{"rejects an env with a non-string key", replaceIn(ci, "        run: make memory-scan\n", "        env:\n          1: x\n        run: make memory-scan\n"), ci + ": jobs.security.steps[0] env must be a literal mapping with string keys"},
		{"rejects a workflow env written as an expression", replaceIn(ci, "  cancel-in-progress: true\njobs:\n", "  cancel-in-progress: true\nenv: ${{ fromJSON(vars.CI_ENV) }}\njobs:\n"), ci + ": workflow env must be a literal mapping with string keys"},
		{"rejects a job env written as an expression", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    env: ${{ fromJSON(secrets.TOOL_ENV) }}\n"), ci + ": jobs.security env must be a literal mapping with string keys"},
		{"rejects a job container env written as an expression", replaceIn(ci, "    name: Security scan\n", "    name: Security scan\n    container:\n      image: ubuntu:26.04\n      env: ${{ fromJSON(secrets.TOOL_ENV) }}\n"), ci + ": jobs.security container env must be a literal mapping with string keys"},
		{"rejects a broader credential on another job's tool install", replaceIn(ci, "      - name: Memory-safety / vet scan\n", "      - name: Install tools\n        env:\n          GOPMGR_TOOLS_GITHUB_TOKEN: ${{ secrets.RELEASE_PAT }}\n        run: make tools-install\n      - name: Memory-safety / vet scan\n"), ci + ": jobs.security tools-install step env must be exactly GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}"},
		{"rejects the scoped token hidden beside a non-string key in another workflow", replaceIn(release, "    steps: []\n", "    env:\n      1: x\n      GOPMGR_TOOLS_GITHUB_TOKEN: ${{ secrets.RELEASE_PAT }}\n    steps: []\n"), release + ": jobs.build.env.GOPMGR_TOOLS_GITHUB_TOKEN: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects the scoped token in another workflow", replaceIn(release, "    steps: []\n", "    env:\n      GOPMGR_TOOLS_GITHUB_TOKEN: ${{ github.token }}\n    steps: []\n"), release + ": jobs.build.env.GOPMGR_TOOLS_GITHUB_TOKEN: only a make tools-install step env may set GOPMGR_TOOLS_GITHUB_TOKEN"},
		{"rejects a secret-scan command that discards its exit", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan || true\n"), ci + ": jobs.verify must have an exact PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan step"},
		{"rejects a secret-scan step outside the repository root", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n", "        working-directory: frontend\n        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n"), ci + ": jobs.verify must have an exact PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan step"},
		{"rejects a non-blocking secret-scan step", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n        continue-on-error: true\n"), ci + ": jobs.verify secret-scan step continue-on-error must be absent or false"},
		{"rejects a skipped secret-scan step", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n", "        if: false\n        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n"), ci + ": jobs.verify secret-scan step must not define if"},
		{"rejects a secret-scan step with a custom shell", replaceIn(ci, "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n", "        run: PATH=\"$PWD/.tmp/engineering/bin:$PATH\" make secret-scan\n        shell: bash\n"), ci + ": jobs.verify secret-scan step must use the default shell"},
		{"rejects a frontend-audit command that discards its exit", replaceIn(ci, "        run: make frontend-audit\n", "        run: make frontend-audit || true\n"), ci + ": jobs.verify must have an exact make frontend-audit step"},
		{"rejects a frontend-audit step outside the repository root", replaceIn(ci, "        run: make frontend-audit\n", "        working-directory: frontend\n        run: make frontend-audit\n"), ci + ": jobs.verify must have an exact make frontend-audit step"},
		{"rejects a non-blocking frontend-audit step", replaceIn(ci, "        run: make frontend-audit\n", "        run: make frontend-audit\n        continue-on-error: true\n"), ci + ": jobs.verify frontend-audit step continue-on-error must be absent or false"},
		{"rejects a skipped frontend-audit step", replaceIn(ci, "        run: make frontend-audit\n", "        if: false\n        run: make frontend-audit\n"), ci + ": jobs.verify frontend-audit step must not define if"},
		{"rejects a frontend-audit step with a custom shell", replaceIn(ci, "        run: make frontend-audit\n", "        run: make frontend-audit\n        shell: bash\n"), ci + ": jobs.verify frontend-audit step must use the default shell"},
		{"rejects a shallow verify checkout", replaceIn(ci, "          # ledger with the one at the merge base (owner decision D8).\n          fetch-depth: 0\n", "          # ledger with the one at the merge base (owner decision D8).\n          fetch-depth: 1\n"), ci + ": jobs.verify checkout fetch-depth must be 0"},

		// golangci-lint.
		{"rejects non-mapping golangci linters", setFile(".golangci.yml", "version: \"2\"\nlinters: []\nformatters: {}\n"), ".golangci.yml: linters must be a mapping"},
		{"rejects golangci without formatters", setFile(".golangci.yml", "version: \"2\"\nlinters: {}\n"), ".golangci.yml: formatters must be a mapping"},

		// Linux packages.
		{"rejects an unnamed package", replaceIn("build/linux/nfpm.yaml", "name: gopmgr", "name: ''"), "build/linux/nfpm.yaml: name must be a non-empty string"},
		{"rejects a package without a version", replaceIn("build/linux/nfpm.yaml", "version: ${VERSION}\n", ""), "build/linux/nfpm.yaml: version must be a non-empty string"},
		{"rejects a package without contents", replaceIn("build/linux/nfpm.yaml", "contents:\n  - src: ./build/bin/gopmgr\n    dst: /usr/bin/gopmgr\n", "contents: []\n"), "build/linux/nfpm.yaml: contents must contain at least one package entry"},
		{"rejects a package without overrides", replaceIn("build/linux/nfpm.yaml", "overrides:\n  deb: {}\n  rpm: {}\n", ""), "build/linux/nfpm.yaml: overrides must be a mapping"},
		{"rejects a package without RPM overrides", replaceIn("build/linux/nfpm.yaml", "  rpm: {}\n", ""), "build/linux/nfpm.yaml: overrides.rpm is required"},

		// Secret scanning must keep gitleaks' default rules.
		{"rejects gitleaks without extend", setFile(".gitleaks.toml", "[allowlist]\npaths = []\n"), ".gitleaks.toml: extend must be a mapping"},
		{"rejects gitleaks default rules turned off", replaceIn(".gitleaks.toml", "useDefault = true", "useDefault = false"), ".gitleaks.toml: extend.useDefault must be true"},
		{"rejects a quoted gitleaks useDefault", replaceIn(".gitleaks.toml", "useDefault = true", `useDefault = "true"`), ".gitleaks.toml: extend.useDefault must be true"},

		// REUSE.
		{"rejects REUSE version 2", replaceIn("REUSE.toml", "version = 1", "version = 2"), "REUSE.toml: expected version 1"},
		{"rejects REUSE without annotations", setFile("REUSE.toml", "version = 1\n"), "REUSE.toml: annotations must contain at least one entry"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, tracked := validConfigFixture()
			tt.mutate(files, &tracked)
			errs := validateRepositoryConfigs(files, tracked)
			if tt.wantErrText == "" {
				if len(errs) != 0 {
					t.Fatalf("validateRepositoryConfigs() returned unexpected errors: %v", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), tt.wantErrText) {
				t.Fatalf("validateRepositoryConfigs() errors = %v, want exactly one containing %q", errs, tt.wantErrText)
			}
		})
	}
}

func TestParseConfigRejectsAnUnknownFormat(t *testing.T) {
	_, err := parseConfig(configSpec{path: "x.ini", format: "INI"}, []byte("a = 1\n"))
	if err == nil || !strings.Contains(err.Error(), `x.ini: unsupported config format "INI"`) {
		t.Fatalf("parseConfig() error = %v, want unsupported format", err)
	}
}

func TestIntegerValueAcceptsOnlyRepresentableIntegers(t *testing.T) {
	tests := []struct {
		name   string
		value  any
		want   int64
		wantOK bool
	}{
		{"int", 2, 2, true},
		{"int64", int64(-3), -3, true},
		{"uint64 at the int64 limit", uint64(math.MaxInt64), math.MaxInt64, true},
		{"uint64 above the int64 limit", uint64(math.MaxInt64) + 1, 0, false},
		{"float", 2.0, 0, false},
		{"string", "2", 0, false},
		{"missing", nil, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := integerValue(tt.value)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("integerValue(%#v) = %d, %v; want %d, %v", tt.value, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// writeFixtureRepository commits the valid fixture to a new git repository.
func writeFixtureRepository(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files, _ := validConfigFixture()
	runGit(t, root, "init", "-q")
	for path, data := range files {
		writeTestFile(t, root, path, string(data))
	}
	runGit(t, root, "add", ".")
	return root
}

func TestRunReportsSuccessAndEveryFailure(t *testing.T) {
	root := writeFixtureRepository(t)
	var stdout, stderr bytes.Buffer
	if status := run(root, &stdout, &stderr); status != 0 {
		t.Fatalf("run() = %d, stderr %q; want 0", status, stderr.String())
	}
	if !strings.Contains(stdout.String(), "tracked YAML/TOML configurations validated") || stderr.Len() != 0 {
		t.Fatalf("run() stdout %q, stderr %q; want only the success summary", stdout.String(), stderr.String())
	}

	writeTestFile(t, root, ".gitleaks.toml", "[extend]\nuseDefault = false\n")
	writeTestFile(t, root, "extra.yml", "a: 1\n")
	stdout.Reset()
	stderr.Reset()
	if status := run(root, &stdout, &stderr); status != 1 {
		t.Fatalf("run() = %d; want 1", status)
	}
	for _, want := range []string{
		"config-check: .gitleaks.toml: extend.useDefault must be true",
		"config-check: extra.yml: tracked YAML/TOML file is not classified",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("run() stderr %q; want %q", stderr.String(), want)
		}
	}
	if stdout.Len() != 0 {
		t.Fatalf("run() stdout %q on failure; want none", stdout.String())
	}
}

func TestRunFailsWhenItCannotReadTheInventory(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if status := run(t.TempDir(), &stdout, &stderr); status != 1 {
		t.Fatalf("run() outside a repository = %d; want 1", status)
	}
	if !strings.Contains(stderr.String(), "list tracked YAML/TOML files") {
		t.Fatalf("run() stderr %q; want the inventory error", stderr.String())
	}
}

func TestRunFailsWhenATrackedConfigurationIsUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits that make a file unreadable")
	}
	if os.Geteuid() == 0 {
		t.Skip("root can read a mode-000 file")
	}
	root := writeFixtureRepository(t)
	path := filepath.Join(root, ".gitleaks.toml")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	var stdout, stderr bytes.Buffer
	if status := run(root, &stdout, &stderr); status != 1 {
		t.Fatalf("run() = %d; want 1", status)
	}
	if !strings.Contains(stderr.String(), "config-check: read .gitleaks.toml:") {
		t.Fatalf("run() stderr %q; want the read error", stderr.String())
	}
}

func TestRepositoryRootFindsTheEnclosingRepository(t *testing.T) {
	root := writeFixtureRepository(t)
	nested := filepath.Join(root, "build", "linux")
	t.Chdir(nested)
	got, err := repositoryRoot()
	if err != nil {
		t.Fatalf("repositoryRoot() error = %v", err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, err = filepath.EvalSymlinks(got); err != nil || got != want {
		t.Fatalf("repositoryRoot() = %q, %v; want %q", got, err, want)
	}

	t.Chdir(t.TempDir())
	if _, err := repositoryRoot(); err == nil {
		t.Fatal("repositoryRoot() outside a repository succeeded")
	}
}

func TestRunReportsEveryMissingConfigurationInAnEmptyRepository(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	var stdout, stderr bytes.Buffer
	if status := run(root, &stdout, &stderr); status != 1 {
		t.Fatalf("run() = %d; want 1", status)
	}
	for _, spec := range supportedConfigs {
		if want := "config-check: " + spec.path + ": required configuration is not tracked"; !strings.Contains(stderr.String(), want) {
			t.Fatalf("run() stderr %q; want %q", stderr.String(), want)
		}
	}
}

func TestRunFailsWhenAConfigurationCannotBeInspected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits that make a folder unreadable")
	}
	if os.Geteuid() == 0 {
		t.Skip("root can search a mode-000 directory")
	}
	root := writeFixtureRepository(t)
	dir := filepath.Join(root, "build", "linux")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	var stdout, stderr bytes.Buffer
	if status := run(root, &stdout, &stderr); status != 1 {
		t.Fatalf("run() = %d; want 1", status)
	}
	if !strings.Contains(stderr.String(), "inspect config candidate build/linux/") {
		t.Fatalf("run() stderr %q; want the inspection error", stderr.String())
	}
}
