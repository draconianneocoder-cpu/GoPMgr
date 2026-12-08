## What changes


## Pre-PR checks
From `AGENTS.md`. Run them on the exact source submitted, and again after later changes.

- [ ] `git diff --check && git diff --cached --check`
- [ ] Inspected the affected coverage evidence and `docs/TEST_COVERAGE_LEDGER.md`; corrected stale entries against measured results
- [ ] `make coverage-ledger-current`
- [ ] `make coverage-ledger-drift`
- [ ] Files under `docs/` added, moved, merged or removed have their `docs/ledger.json` entry updated (`make docs-ledger`)
- [ ] `make docs-ledger-history` (needs full history)
- [ ] The title and body do not address the owner by personal name

## Evidence
- Commands run:
- Source revision:
- Platform:
- Blocked or not verified (include a coverage baseline that could not be checked):
