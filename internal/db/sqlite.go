// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package db is GoPMgr's persistence kernel. It wraps a single SQLite
// file (a ".gopmgr" project, or ".pmforge" for one created before the
// 2026-08-04 rename) with WAL journaling, foreign-key enforcement, and
// self-healing helpers.
//
// All multi-statement migrations live in Migrate(); call it once after
// InitDB to bring an existing file up to the current schema.
package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gopmgr/internal/sqlitedriver"
)

// Database is the canonical handle passed to every service. Keep it
// small; per-domain logic lives in sibling files (settings.go, repair.go,
// backup.go, audit.go).
type Database struct {
	Conn *sql.DB
	Path string
}

// InitDB opens (or creates) a SQLite file at `path`, applies the
// GoPMgr-standard pragmas, and runs Migrate. The returned Database is
// safe for concurrent use by multiple goroutines because *sql.DB is
// already a connection pool.
//
// A path containing '?' is refused before anything is created: the driver
// reads everything after the first '?' as connection options, so the path
// could open a different file or weaken its settings. A '#' is ordinary
// here, unlike in the encrypted path's URI, so existing plaintext projects
// named with one still open.
func InitDB(path string) (*Database, error) {
	if strings.Contains(path, "?") {
		return nil, fmt.Errorf("db: database path contains an illegal character: %q", path)
	}
	return initDBWithDSN(path, path)
}

func initDBWithDSN(path, dsn string) (*Database, error) {
	conn, err := sql.Open(sqlitedriver.Name, withConnPragmas(dsn))
	if err != nil {
		return nil, fmt.Errorf("sql.Open: %w", err)
	}

	if err := applyStandardPragmas(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}

	db := &Database{Conn: conn, Path: path}
	if err := db.Migrate(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := ensurePrivateSQLiteFiles(path); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("private database file: %w", err)
	}
	return db, nil
}

// restoreForeignKeys turns foreign keys back on for conn after a migration
// that switched them off, and reads the setting back: SQLite ignores the
// pragma, without an error, inside an open transaction. If they are not
// on, conn is discarded rather than returned to the pool, where it would
// serve later queries without enforcement (see withConnPragmas).
func restoreForeignKeys(ctx context.Context, conn *sql.Conn) error {
	_, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON")
	if err == nil {
		var on int
		err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&on)
		if err == nil && on != 1 {
			err = errors.New("they are still off")
		}
	}
	if err == nil {
		return nil
	}
	// Returning driver.ErrBadConn from Raw makes database/sql close the
	// connection instead of pooling it.
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	return fmt.Errorf("restore foreign keys after migration (connection discarded): %w", err)
}

// withConnPragmas appends the per-connection pragmas as DSN options so
// EVERY connection the *sql.DB pool opens gets them. A plain
// conn.Exec("PRAGMA foreign_keys = ON") binds only to the one physical
// connection that happens to serve that Exec; with the default unbounded
// pool, a second connection opened under concurrent Wails calls would
// silently run with foreign keys OFF. journal_mode is also included even
// though WAL persists in the file, so brand-new files are WAL from the
// first connection regardless of which one touches them first.
//
// _txlock=immediate makes every transaction take the write lock when it
// begins. Almost all of them read before they write, and SQLite applies its
// busy timeout only while no transaction is open: a transaction that has
// read and then writes while another connection writes fails at once with
// "database is locked". Taking the lock first, it waits its turn, and what it
// read still holds when it writes. The few transactions that only read wait
// too; plain queries never do.
//
// _busy_timeout is how long, in milliseconds, a write waits for its turn. It
// must outlast the writes ahead of it: on the minimum computer, updating a
// chart of about the most that the window can send (64 MiB) kept a project
// locked for up to 10 s, and two such updates can be ahead (MI-8).
func withConnPragmas(dsn string) string {
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return dsn + sep + "_foreign_keys=on&_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=30000&_txlock=immediate"
}

// applyStandardPragmas applies the pragmas that have no DSN form.
// temp_store is a per-connection performance hint only — correctness
// never depends on it — so best-effort application to the first pooled
// connection is acceptable. It also serves as an early connectivity
// probe (a bad key or unreadable file fails here, before Migrate).
func applyStandardPragmas(conn *sql.DB) error {
	if _, err := conn.Exec("PRAGMA temp_store = MEMORY;"); err != nil {
		return fmt.Errorf("pragma temp_store: %w", err)
	}
	return nil
}

// Migrate creates every table GoPMgr needs if it does not already exist.
// The schema is intentionally additive: never DROP or ALTER a column in a
// migration that ships to users; introduce a new column with a default.
//
// Tables, grouped by concern:
//
//   - settings, tasks, command_log, audit_log  (V1)
//   - project, charts, documents, templates    (V2 — multi-entity model)
//
// V2 tables are the foundation for the 22 chart types and 25 document
// types: rather than one table per kind, every chart lives in `charts`
// with a `kind` discriminator and a JSON `data` blob whose shape
// depends on the kind. The same pattern applies to documents.
func (db *Database) Migrate() error {
	schema := `
	-- ===========================================================
	-- V1 tables
	-- ===========================================================

	CREATE TABLE IF NOT EXISTS settings (
		id                INTEGER PRIMARY KEY CHECK (id = 1),
		default_password  TEXT NOT NULL DEFAULT '',
		export_theme      TEXT NOT NULL DEFAULT 'modern',
		auto_repair       INTEGER NOT NULL DEFAULT 1,
		cert_path         TEXT NOT NULL DEFAULT '',
		signature_enabled INTEGER NOT NULL DEFAULT 0,
		signature_method  TEXT NOT NULL DEFAULT '',
		gpg_key_id        TEXT NOT NULL DEFAULT '',
		timestamp_enabled INTEGER NOT NULL DEFAULT 0,
		tsa_endpoint      TEXT NOT NULL DEFAULT '',
		tsa_policy_oid    TEXT NOT NULL DEFAULT '',
		tsa_root_cert_path TEXT NOT NULL DEFAULT '',
		default_font      TEXT NOT NULL DEFAULT '',
		compliance_mode   INTEGER NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS tasks (
		id          TEXT PRIMARY KEY,
		title       TEXT NOT NULL,
		duration    REAL NOT NULL DEFAULT 0,
		precedents  TEXT NOT NULL DEFAULT '[]',
		created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);

	CREATE TABLE IF NOT EXISTS command_log (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		ts          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		actor       TEXT NOT NULL,
		command     TEXT NOT NULL,
		payload     TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS audit_log (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		ts          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		actor       TEXT NOT NULL,
		action      TEXT NOT NULL,
		target_id   TEXT NOT NULL,
		details     TEXT NOT NULL DEFAULT ''
	);

	CREATE INDEX IF NOT EXISTS idx_audit_target ON audit_log(target_id);
	CREATE INDEX IF NOT EXISTS idx_audit_ts     ON audit_log(ts);

	CREATE TABLE IF NOT EXISTS audit_events (
		id                       TEXT PRIMARY KEY,
		project_id               TEXT NOT NULL,
		sequence_number          INTEGER NOT NULL,
		previous_event_hash      TEXT NOT NULL DEFAULT '',
		event_hash               TEXT NOT NULL,
		event_type               TEXT NOT NULL,
		entity_type              TEXT NOT NULL,
		entity_id                TEXT NOT NULL DEFAULT '',
		before_canonical_json    TEXT NOT NULL DEFAULT 'null',
		after_canonical_json     TEXT NOT NULL DEFAULT 'null',
		user_id                  TEXT NOT NULL DEFAULT '',
		session_id               TEXT NOT NULL DEFAULT '',
		timestamp_utc            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		signature_status         TEXT NOT NULL DEFAULT 'unsigned',
		signature_blob_optional  TEXT NOT NULL DEFAULT '',
		UNIQUE(project_id, sequence_number)
	);

	CREATE INDEX IF NOT EXISTS idx_audit_events_project_seq ON audit_events(project_id, sequence_number);
	CREATE INDEX IF NOT EXISTS idx_audit_events_hash ON audit_events(project_id, event_hash);

	CREATE TABLE IF NOT EXISTS cost_types (
		id TEXT PRIMARY KEY, project_id TEXT NOT NULL, code TEXT NOT NULL, name TEXT NOT NULL,
		attribution TEXT NOT NULL CHECK(attribution IN ('direct','indirect')),
		behavior TEXT NOT NULL CHECK(behavior IN ('fixed','variable')),
		treatment TEXT NOT NULL CHECK(treatment IN ('capex','opex','not_applicable')),
		active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
		UNIQUE(project_id, code), FOREIGN KEY(project_id) REFERENCES project(id) ON DELETE CASCADE
	);
	CREATE TABLE IF NOT EXISTS cost_entries (
		id TEXT PRIMARY KEY, project_id TEXT NOT NULL, cost_type_id TEXT NOT NULL,
		kind TEXT NOT NULL CHECK(kind IN ('planned','commitment','actual')),
		amount_minor_units INTEGER NOT NULL, cost_date TEXT NOT NULL, description TEXT NOT NULL,
		-- Procurement detail (roadmap: project-cost-ledger-scope.md item 3). All
		-- optional and immutable once written (cost_entries is insert-only);
		-- these are display-value SNAPSHOTS copied from the user-private
		-- catalog at entry time, never a live reference into that separate
		-- SQLCipher database. Never populate supplier address/contact fields
		-- here -- see the scope doc's export/audit boundary.
		quantity_milli_units INTEGER NOT NULL DEFAULT 0,
		unit TEXT NOT NULL DEFAULT '',
		item_name TEXT NOT NULL DEFAULT '',
		sku TEXT NOT NULL DEFAULT '',
		supplier_name TEXT NOT NULL DEFAULT '',
		invoice_reference TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		FOREIGN KEY(project_id) REFERENCES project(id) ON DELETE CASCADE,
		FOREIGN KEY(cost_type_id) REFERENCES cost_types(id) ON DELETE RESTRICT
	);
	CREATE INDEX IF NOT EXISTS idx_cost_entries_project_date ON cost_entries(project_id, cost_date);
	-- idx_cost_entries_project_item_unit is created in migrateLegacyColumns,
	-- not here: on a pre-existing (pre-procurement-columns) database this
	-- Exec runs against the OLD cost_entries shape (CREATE TABLE IF NOT
	-- EXISTS is a no-op), so an index referencing item_name here would fail
	-- with "no such column" before the ALTER TABLE migration below adds it.

	-- Bounded, SQLCipher-encrypted-at-rest attachment BLOBs (roadmap:
	-- project-cost-ledger-scope.md item 3). Confidentiality relies entirely
	-- on the project database's existing SQLCipher encryption -- the same
	-- guarantee every other project table already has -- so no second
	-- application-layer encryption pass is added here. Size and per-entry
	-- count are bounded in Go (see maxAttachmentBytes / maxAttachmentsPerEntry
	-- / maxAttachmentTotalBytesPerProject in cost_control_attachments.go) to
	-- bound the growth attributable to attachments.
	CREATE TABLE IF NOT EXISTS cost_entry_attachments (
		id TEXT PRIMARY KEY, project_id TEXT NOT NULL, cost_entry_id TEXT NOT NULL,
		filename TEXT NOT NULL, content_type TEXT NOT NULL DEFAULT '',
		size_bytes INTEGER NOT NULL, sha256 TEXT NOT NULL, blob BLOB NOT NULL,
		created_at TEXT NOT NULL,
		FOREIGN KEY(project_id) REFERENCES project(id) ON DELETE CASCADE,
		FOREIGN KEY(cost_entry_id) REFERENCES cost_entries(id) ON DELETE CASCADE
	);
	CREATE INDEX IF NOT EXISTS idx_cost_entry_attachments_entry ON cost_entry_attachments(cost_entry_id);
	CREATE INDEX IF NOT EXISTS idx_cost_entry_attachments_project ON cost_entry_attachments(project_id);
	CREATE TABLE IF NOT EXISTS cost_reserves (
		id TEXT PRIMARY KEY, project_id TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('contingency','management')),
		amount_minor_units INTEGER NOT NULL CHECK(amount_minor_units >= 0), description TEXT NOT NULL,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(project_id, kind),
		FOREIGN KEY(project_id) REFERENCES project(id) ON DELETE CASCADE
	);
	CREATE TABLE IF NOT EXISTS cost_baseline_snapshots (
		id TEXT PRIMARY KEY, project_id TEXT NOT NULL, version INTEGER NOT NULL,
		currency_code TEXT NOT NULL, planned_minor_units INTEGER NOT NULL,
		contingency_minor_units INTEGER NOT NULL, management_reserve_minor_units INTEGER NOT NULL,
		approved_by TEXT NOT NULL, approval_note TEXT NOT NULL,
		approved_at TEXT NOT NULL, approved_at_unixnano INTEGER NOT NULL,
		UNIQUE(project_id, version), FOREIGN KEY(project_id) REFERENCES project(id) ON DELETE CASCADE
	);
	CREATE INDEX IF NOT EXISTS idx_cost_baselines_project_version ON cost_baseline_snapshots(project_id, version DESC);

	-- ===========================================================
	-- V2 tables: project lifecycle, charts, documents, templates
	-- ===========================================================

	-- A .pmforge file currently contains exactly ONE project, but the
	-- table is shaped to support multi-project files later.
	--
	-- Columns industry / sub_category / methodology / country_code
	-- were added in V2.x to support the Project Launchpad. They are
	-- optional (empty string defaults) so older .pmforge files open
	-- without migration. The Launchpad's seeding rules
	-- (internal/templates) read (industry, methodology).
	CREATE TABLE IF NOT EXISTS project (
		id            TEXT PRIMARY KEY,
		name          TEXT NOT NULL,
		description   TEXT NOT NULL DEFAULT '',
		status        TEXT NOT NULL DEFAULT 'planning',
		phase         TEXT NOT NULL DEFAULT 'initiation',
		start_date    TEXT NOT NULL DEFAULT '',
		end_date      TEXT NOT NULL DEFAULT '',
		budget        NUMERIC NOT NULL DEFAULT 0,
		budget_minor_units INTEGER NOT NULL DEFAULT 0,
		currency_code TEXT NOT NULL DEFAULT 'USD', -- locked Phase 1 project reporting currency
		owner         TEXT NOT NULL DEFAULT '',
		industry      TEXT NOT NULL DEFAULT '',
		sub_category  TEXT NOT NULL DEFAULT '',
		methodology   TEXT NOT NULL DEFAULT '',
		country_code  TEXT NOT NULL DEFAULT 'US',  -- ISO 3166-1 alpha-2 for rickar/cal holidays
		time_zone     TEXT NOT NULL DEFAULT 'America/New_York', -- IANA display/series context
		created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);

	-- For projects created before V2.x, ALTER columns into place.
	-- SQLite ignores duplicate ADD COLUMN; wrapping in idempotent
	-- pragmas keeps migration safe to re-run.
	-- (A writable open adds any of these columns that are missing.
	-- A read-only open does not. Defaults match the table definition above.)

	-- Charts table. ` + "`kind`" + ` is one of the 22 chart types defined in
	-- internal/charts/registry.go. ` + "`data`" + ` and ` + "`config`" + ` are JSON whose
	-- shape depends on kind.
	CREATE TABLE IF NOT EXISTS charts (
		id           TEXT PRIMARY KEY,
		project_id   TEXT NOT NULL,
		kind         TEXT NOT NULL,
		title        TEXT NOT NULL,
		data         TEXT NOT NULL DEFAULT '{}',
		config       TEXT NOT NULL DEFAULT '{}',
		template_id  TEXT NOT NULL DEFAULT '',
		created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_charts_project ON charts(project_id);
	CREATE INDEX IF NOT EXISTS idx_charts_kind    ON charts(kind);

	-- Schedule baselines (roadmap item 17). One row per snapshot of a
	-- CPM chart's scheduled task map (opaque JSON of kernel.Task keyed
	-- by task ID); used for planned-vs-baseline variance.
	CREATE TABLE IF NOT EXISTS baselines (
		id           TEXT PRIMARY KEY,
		project_id   TEXT NOT NULL,
		chart_id     TEXT NOT NULL,
		name         TEXT NOT NULL DEFAULT '',
		data         TEXT NOT NULL DEFAULT '{}',
		created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE,
		FOREIGN KEY (chart_id)   REFERENCES charts(id)  ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_baselines_chart ON baselines(chart_id);

	-- What-if scenario metadata. Scenario task/baseline branching is
	-- introduced in later slices; this table establishes the stable
	-- project-local identity and active-scenario contract.
	CREATE TABLE IF NOT EXISTS scenarios (
		id                 TEXT PRIMARY KEY,
		project_id         TEXT NOT NULL,
		name               TEXT NOT NULL,
		source_baseline_id TEXT NOT NULL DEFAULT '',
		description        TEXT NOT NULL DEFAULT '',
		is_active          INTEGER NOT NULL DEFAULT 0,
		created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_scenarios_project ON scenarios(project_id, created_at);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_scenarios_one_active ON scenarios(project_id) WHERE is_active = 1;

	CREATE TABLE IF NOT EXISTS scenario_charts (
		id                 TEXT PRIMARY KEY,
		scenario_id        TEXT NOT NULL,
		project_id         TEXT NOT NULL,
		source_chart_id    TEXT NOT NULL DEFAULT '',
		source_baseline_id TEXT NOT NULL DEFAULT '',
		kind               TEXT NOT NULL DEFAULT '',
		title              TEXT NOT NULL DEFAULT '',
		data               TEXT NOT NULL DEFAULT '{}',
		config             TEXT NOT NULL DEFAULT '{}',
		baseline_data      TEXT NOT NULL DEFAULT '{}',
		created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (scenario_id) REFERENCES scenarios(id) ON DELETE CASCADE,
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_scenario_charts_scenario ON scenario_charts(scenario_id, updated_at);
	CREATE INDEX IF NOT EXISTS idx_scenario_charts_source ON scenario_charts(project_id, source_chart_id);

	-- Documents table. ` + "`kind`" + ` is one of the 25 document types defined
	-- in internal/documents/registry.go. ` + "`content`" + ` is JSON keyed by the
	-- kind's schema.
	CREATE TABLE IF NOT EXISTS documents (
		id           TEXT PRIMARY KEY,
		project_id   TEXT NOT NULL,
		kind         TEXT NOT NULL,
		title        TEXT NOT NULL,
		content      TEXT NOT NULL DEFAULT '{}',
		template_id  TEXT NOT NULL DEFAULT '',
		version      INTEGER NOT NULL DEFAULT 1,
		status       TEXT NOT NULL DEFAULT 'draft',
		created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_documents_project ON documents(project_id);
	CREATE INDEX IF NOT EXISTS idx_documents_kind    ON documents(kind);

	-- User-defined templates. Built-in templates live in the binary
	-- (see internal/documents/templates.go and internal/charts/templates.go);
	-- this table stores templates a user has saved from a chart or
	-- document they themselves built. is_builtin=0 always.
	CREATE TABLE IF NOT EXISTS templates (
		id           TEXT PRIMARY KEY,
		scope        TEXT NOT NULL,            -- 'chart' or 'document'
		kind         TEXT NOT NULL,            -- the chart/doc kind it templates
		name         TEXT NOT NULL,
		description  TEXT NOT NULL DEFAULT '',
		defaults     TEXT NOT NULL DEFAULT '{}',
		is_builtin   INTEGER NOT NULL DEFAULT 0,
		created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);

	CREATE INDEX IF NOT EXISTS idx_templates_kind ON templates(scope, kind);

	-- ===========================================================
	-- Agile Pack tables (V2.x — Kanban, Sprints, DORA)
	-- ===========================================================

	CREATE TABLE IF NOT EXISTS agile_boards (
		id          TEXT PRIMARY KEY,
		project_id  TEXT NOT NULL,
		name        TEXT NOT NULL,
		is_default  INTEGER NOT NULL DEFAULT 0,
		created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS agile_columns (
		id         TEXT PRIMARY KEY,
		board_id   TEXT NOT NULL,
		name       TEXT NOT NULL,
		order_idx  INTEGER NOT NULL DEFAULT 0,
		wip_limit  INTEGER NOT NULL DEFAULT 0,
		FOREIGN KEY (board_id) REFERENCES agile_boards(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_columns_board ON agile_columns(board_id, order_idx);

	-- Work items move between columns (state == column id) and may
	-- belong to a sprint (sprint_id is FK or empty for backlog).
	CREATE TABLE IF NOT EXISTS agile_work_items (
		id          TEXT PRIMARY KEY,
		project_id  TEXT NOT NULL,
		type        TEXT NOT NULL DEFAULT 'story',
		title       TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		state       TEXT NOT NULL DEFAULT 'backlog',
		points      REAL NOT NULL DEFAULT 0,
		assignee    TEXT NOT NULL DEFAULT '',
		sprint_id   TEXT NOT NULL DEFAULT '',
		priority    TEXT NOT NULL DEFAULT 'medium',
		order_idx   INTEGER NOT NULL DEFAULT 0,
		created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		closed_at   TEXT NOT NULL DEFAULT '',
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_items_state    ON agile_work_items(project_id, state, order_idx);
	CREATE INDEX IF NOT EXISTS idx_items_sprint   ON agile_work_items(project_id, sprint_id);
	CREATE INDEX IF NOT EXISTS idx_items_assignee ON agile_work_items(project_id, assignee);

	CREATE TABLE IF NOT EXISTS agile_sprints (
		id          TEXT PRIMARY KEY,
		project_id  TEXT NOT NULL,
		name        TEXT NOT NULL,
		goal        TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'planning',
		start_date  TEXT NOT NULL DEFAULT '',
		end_date    TEXT NOT NULL DEFAULT '',
		capacity    REAL NOT NULL DEFAULT 0,
		created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_sprints_status ON agile_sprints(project_id, status);

	-- One row per production deployment, used to compute the four
	-- DORA metrics over a rolling window.
	CREATE TABLE IF NOT EXISTS agile_deployments (
		id                 TEXT PRIMARY KEY,
		project_id         TEXT NOT NULL,
		ts                 TEXT NOT NULL,
		version            TEXT NOT NULL DEFAULT '',
		successful         INTEGER NOT NULL DEFAULT 1,
		lead_time_hours    REAL NOT NULL DEFAULT 0,
		restore_time_hours REAL NOT NULL DEFAULT 0,
		notes              TEXT NOT NULL DEFAULT '',
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_deploys_ts ON agile_deployments(project_id, ts);

	-- Project-level stakeholder address book. Promoted from
	-- per-document strings (Charter, Stakeholder Analysis) to a
	-- shared project resource in V2.x so RACI rows, document fields,
	-- and the budget rollup can all reference the same record.
	CREATE TABLE IF NOT EXISTS stakeholders (
		id              TEXT PRIMARY KEY,
		project_id      TEXT NOT NULL,
		name            TEXT NOT NULL,
		role            TEXT NOT NULL DEFAULT '',
		organisation    TEXT NOT NULL DEFAULT '',
		email           TEXT NOT NULL DEFAULT '',
		phone           TEXT NOT NULL DEFAULT '',
		category        TEXT NOT NULL DEFAULT 'team',  -- team | vendor | sponsor | external
		hourly_rate     NUMERIC NOT NULL DEFAULT 0,
		hourly_rate_minor_units INTEGER NOT NULL DEFAULT 0,
		contract_value  NUMERIC NOT NULL DEFAULT 0,
		contract_value_minor_units INTEGER NOT NULL DEFAULT 0,
		availability    REAL NOT NULL DEFAULT 1, -- resource capacity in units (1 = full-time)
		notes           TEXT NOT NULL DEFAULT '',
		created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_stakeholders_project ON stakeholders(project_id);
	CREATE INDEX IF NOT EXISTS idx_stakeholders_cat     ON stakeholders(project_id, category);

	-- Named resource calendars hold per-resource capacity overrides
	-- for resource levelling and over-allocation checks. Capacity is
	-- stored in units (1.0 = full-time), not money.
	CREATE TABLE IF NOT EXISTS resource_calendars (
		id               TEXT PRIMARY KEY,
		project_id       TEXT NOT NULL,
		resource         TEXT NOT NULL DEFAULT '',
		name             TEXT NOT NULL DEFAULT '',
		default_capacity REAL NOT NULL DEFAULT 1,
		weekly_capacity  TEXT NOT NULL DEFAULT '{}',
		overrides        TEXT NOT NULL DEFAULT '{}',
		skill_tags       TEXT NOT NULL DEFAULT '[]',
		notes            TEXT NOT NULL DEFAULT '{}',
		created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_resource_calendars_project ON resource_calendars(project_id);
	CREATE INDEX IF NOT EXISTS idx_resource_calendars_resource ON resource_calendars(project_id, resource);

	-- Process Excellence Suite (Six Sigma) — MVP 1
	-- id is this Sigma project's own identity; project_id points at the
	-- single-row project table for the GoPMgr file it belongs to. A
	-- file may hold many sigma_projects rows (the Process Excellence
	-- Suite's workspace creates and lists several), so id must NOT be
	-- forced equal to project_id -- see migrateSigmaProjectsSchema for
	-- the table-rebuild that corrects files created before this shipped.
	CREATE TABLE IF NOT EXISTS sigma_projects (
		id             TEXT PRIMARY KEY,
		project_id     TEXT NOT NULL,
		title          TEXT NOT NULL,
		description    TEXT NOT NULL DEFAULT '',
		belt_level     TEXT NOT NULL DEFAULT 'green',
		phase          TEXT NOT NULL DEFAULT 'define',
		status         TEXT NOT NULL DEFAULT 'active',
		sponsor        TEXT NOT NULL DEFAULT '',
		process_owner  TEXT NOT NULL DEFAULT '',
		belt_lead      TEXT NOT NULL DEFAULT '',
		created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS sigma_charters (
		id               TEXT PRIMARY KEY,
		project_id       TEXT NOT NULL UNIQUE,
		problem_statement TEXT NOT NULL DEFAULT '',
		business_case    TEXT NOT NULL DEFAULT '',
		goal_statement   TEXT NOT NULL DEFAULT '',
		scope_in         TEXT NOT NULL DEFAULT '[]',
		scope_out        TEXT NOT NULL DEFAULT '[]',
		ctqs             TEXT NOT NULL DEFAULT '[]',
		sponsor          TEXT NOT NULL DEFAULT '',
		updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES sigma_projects(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_sigma_projects_phase ON sigma_projects(phase);
	CREATE INDEX IF NOT EXISTS idx_sigma_projects_status ON sigma_projects(status);
	-- idx_sigma_projects_project is NOT created here: on a file with the
	-- pre-project_id schema, this whole schema exec runs before
	-- migrateSigmaProjectsSchema adds that column, and CREATE INDEX
	-- (unlike CREATE TABLE IF NOT EXISTS) isn't gated on the table being
	-- newly created -- it would fail with "no such column: project_id".
	-- See Migrate() below, which creates it once project_id is guaranteed
	-- to exist either way.

	CREATE TABLE IF NOT EXISTS sigma_fishbones (
		id                TEXT PRIMARY KEY,
		project_id        TEXT NOT NULL UNIQUE,
		problem_statement TEXT NOT NULL DEFAULT '',
		data_json         TEXT NOT NULL DEFAULT '{"branches":[]}',
		updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES sigma_projects(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS sigma_solutions (
		id         TEXT PRIMARY KEY,
		project_id TEXT NOT NULL UNIQUE,
		data_json  TEXT NOT NULL DEFAULT '[]',
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES sigma_projects(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS sigma_control_plans (
		id         TEXT PRIMARY KEY,
		project_id TEXT NOT NULL UNIQUE,
		data_json  TEXT NOT NULL DEFAULT '[]',
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES sigma_projects(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS sigma_sipocs (
		id         TEXT PRIMARY KEY,
		project_id TEXT NOT NULL UNIQUE,
		data_json  TEXT NOT NULL DEFAULT '{"elements":[]}',
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES sigma_projects(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS sigma_voc (
		id         TEXT PRIMARY KEY,
		project_id TEXT NOT NULL UNIQUE,
		data_json  TEXT NOT NULL DEFAULT '{"entries":[]}',
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		FOREIGN KEY (project_id) REFERENCES sigma_projects(id) ON DELETE CASCADE
	);
	`
	if _, err := db.Conn.Exec(schema); err != nil {
		return err
	}
	if err := db.migrateSigmaProjectsSchema(); err != nil {
		return err
	}
	// project_id is now guaranteed to exist (fresh DBs got it directly
	// from the schema exec above; legacy files got it from the rebuild
	// just above), so this index is safe to create unconditionally here.
	if _, err := db.Conn.Exec("CREATE INDEX IF NOT EXISTS idx_sigma_projects_project ON sigma_projects(project_id)"); err != nil {
		return fmt.Errorf("create idx_sigma_projects_project: %w", err)
	}
	if err := db.migrateLegacyColumns(); err != nil {
		return err
	}
	return db.migrateChartVersion()
}

// migrateChartVersion adds charts.version (REL-04, owner decision
// 2026-11-30): every existing chart starts at version 1.
func (db *Database) migrateChartVersion() error {
	present, err := db.columnSet("charts")
	if err != nil {
		return err
	}
	if _, ok := present["version"]; ok {
		return nil
	}
	if _, err := db.Conn.Exec(`ALTER TABLE charts ADD COLUMN version INTEGER NOT NULL DEFAULT 1`); err != nil {
		return fmt.Errorf("add charts.version column: %w", err)
	}
	return nil
}

// migrateSigmaProjectsSchema rebuilds sigma_projects for files created
// before it gained its own project_id column. The original schema
// declared sigma_projects.id itself as the foreign key to project(id)
// -- which, combined with id being the primary key, capped every file
// at exactly one Sigma project row. That contradicts the Process
// Excellence Suite's workspace UI (a project grid backed by
// SigmaListProjects), which every insert through that UI has always
// failed against with a foreign-key error since the feature shipped.
//
// SQLite cannot ALTER a PRIMARY KEY or FOREIGN KEY in place, so this
// performs the standard SQLite table-rebuild: disable FK enforcement,
// recreate the table with an independent id plus a project_id column,
// copy any existing rows, swap the table in, re-enable FK enforcement,
// and verify with PRAGMA foreign_key_check.
//
// Idempotent: probes for the project_id column first and no-ops if
// it's already present (including brand-new files, whose CREATE TABLE
// IF NOT EXISTS above already has the corrected shape) or if the table
// doesn't exist yet at all.
func (db *Database) migrateSigmaProjectsSchema() error {
	cols, err := db.columnSet("sigma_projects")
	if err != nil {
		return err
	}
	if len(cols) == 0 {
		// Defensive only: Migrate() always execs the static schema (whose
		// CREATE TABLE IF NOT EXISTS sigma_projects already has the
		// corrected shape) before calling this function, so the table is
		// guaranteed to exist by this point on every real path today.
		// Guards against that ordering changing later, not a live branch.
		return nil
	}
	if _, ok := cols["project_id"]; ok {
		return nil // already migrated
	}

	ctx := context.Background()

	// PRAGMA foreign_keys can only be toggled outside a transaction, and
	// must run on the same physical connection as the rebuild below --
	// see withConnPragmas' comment above on why a bare db.Conn.Exec
	// would be unsafe under the pool (a second pooled connection could
	// silently run the rebuild with foreign keys still on).
	conn, err := db.Conn.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reserve connection for sigma_projects migration: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("disable foreign keys for sigma_projects migration: %w", err)
	}
	restoreFK := func() error { return restoreForeignKeys(ctx, conn) }

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return errors.Join(fmt.Errorf("begin sigma_projects migration: %w", err), restoreFK())
	}

	stmts := []string{
		`CREATE TABLE sigma_projects_new (
			id             TEXT PRIMARY KEY,
			project_id     TEXT NOT NULL,
			title          TEXT NOT NULL,
			description    TEXT NOT NULL DEFAULT '',
			belt_level     TEXT NOT NULL DEFAULT 'green',
			phase          TEXT NOT NULL DEFAULT 'define',
			status         TEXT NOT NULL DEFAULT 'active',
			sponsor        TEXT NOT NULL DEFAULT '',
			process_owner  TEXT NOT NULL DEFAULT '',
			belt_lead      TEXT NOT NULL DEFAULT '',
			created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
			updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
			FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
		)`,
		// The schema being replaced forced sigma_projects.id to equal the
		// single project row's id (enforced by the very FK this migration
		// removes), so joining on that equality recovers project_id for
		// any row that exists. ON DELETE CASCADE on that same old FK also
		// means no sigma_projects row can have outlived its project row,
		// so this join cannot silently drop a row.
		`INSERT INTO sigma_projects_new (id, project_id, title, description, belt_level, phase, status, sponsor, process_owner, belt_lead, created_at, updated_at)
		 SELECT sp.id, p.id, sp.title, sp.description, sp.belt_level, sp.phase, sp.status, sp.sponsor, sp.process_owner, sp.belt_lead, sp.created_at, sp.updated_at
		 FROM sigma_projects sp JOIN project p ON p.id = sp.id`,
		`DROP TABLE sigma_projects`,
		`ALTER TABLE sigma_projects_new RENAME TO sigma_projects`,
		`CREATE INDEX IF NOT EXISTS idx_sigma_projects_phase ON sigma_projects(phase)`,
		`CREATE INDEX IF NOT EXISTS idx_sigma_projects_status ON sigma_projects(status)`,
		`CREATE INDEX IF NOT EXISTS idx_sigma_projects_project ON sigma_projects(project_id)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			_ = tx.Rollback()
			return errors.Join(fmt.Errorf("rebuild sigma_projects: %w", err), restoreFK())
		}
	}
	if err := tx.Commit(); err != nil {
		return errors.Join(fmt.Errorf("commit sigma_projects migration: %w", err), restoreFK())
	}
	if err := restoreFK(); err != nil {
		return err
	}

	rows, err := conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign_key_check after sigma_projects migration: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		return fmt.Errorf("sigma_projects migration left foreign-key violations")
	}
	return rows.Err()
}

// migrateLegacyColumns folds the V2.x project columns (industry,
// sub_category, methodology, country_code) onto .pmforge files
// created before the Launchpad shipped. SQLite's ALTER TABLE ADD
// COLUMN errors if the column already exists, so we probe first and
// only run the ADD when missing.
//
// All new columns are nullable-with-default at the schema level, so
// once they exist, every row already satisfies them.
func (db *Database) migrateLegacyColumns() error {
	type col struct {
		name string
		ddl  string
	}
	wanted := []col{
		{"industry", "ALTER TABLE project ADD COLUMN industry TEXT NOT NULL DEFAULT ''"},
		{"sub_category", "ALTER TABLE project ADD COLUMN sub_category TEXT NOT NULL DEFAULT ''"},
		{"methodology", "ALTER TABLE project ADD COLUMN methodology TEXT NOT NULL DEFAULT ''"},
		{"country_code", "ALTER TABLE project ADD COLUMN country_code TEXT NOT NULL DEFAULT 'US'"},
		{"time_zone", "ALTER TABLE project ADD COLUMN time_zone TEXT NOT NULL DEFAULT 'America/New_York'"},
		{"budget_minor_units", "ALTER TABLE project ADD COLUMN budget_minor_units INTEGER NOT NULL DEFAULT 0"},
		{"currency_code", "ALTER TABLE project ADD COLUMN currency_code TEXT NOT NULL DEFAULT 'USD'"},
	}
	existing, err := db.columnSet("project")
	if err != nil {
		return err
	}
	for _, c := range wanted {
		if _, ok := existing[c.name]; ok {
			continue
		}
		if _, err := db.Conn.Exec(c.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", c.name, err)
		}
		if c.name == "budget_minor_units" {
			if _, err := db.Conn.Exec(
				`UPDATE project
				 SET budget_minor_units = CAST(ROUND(budget * 100) AS INTEGER)
				 WHERE budget_minor_units = 0 AND budget != 0`,
			); err != nil {
				return fmt.Errorf("backfill budget_minor_units: %w", err)
			}
		}
	}

	// settings columns added after the initial schema shipped.
	settingsCols, err := db.columnSet("settings")
	if err != nil {
		return err
	}
	settingsMigrations := []struct {
		name string
		ddl  string
	}{
		{"default_font", "ALTER TABLE settings ADD COLUMN default_font TEXT NOT NULL DEFAULT ''"},
		{"agile_enabled", "ALTER TABLE settings ADD COLUMN agile_enabled INTEGER NOT NULL DEFAULT 0"},
		{"compliance_mode", "ALTER TABLE settings ADD COLUMN compliance_mode INTEGER NOT NULL DEFAULT 0"},
		{"signature_method", "ALTER TABLE settings ADD COLUMN signature_method TEXT NOT NULL DEFAULT ''"},
		{"gpg_key_id", "ALTER TABLE settings ADD COLUMN gpg_key_id TEXT NOT NULL DEFAULT ''"},
		{"timestamp_enabled", "ALTER TABLE settings ADD COLUMN timestamp_enabled INTEGER NOT NULL DEFAULT 0"},
		{"tsa_endpoint", "ALTER TABLE settings ADD COLUMN tsa_endpoint TEXT NOT NULL DEFAULT ''"},
		{"tsa_policy_oid", "ALTER TABLE settings ADD COLUMN tsa_policy_oid TEXT NOT NULL DEFAULT ''"},
		{"tsa_root_cert_path", "ALTER TABLE settings ADD COLUMN tsa_root_cert_path TEXT NOT NULL DEFAULT ''"},
	}
	for _, m := range settingsMigrations {
		if _, ok := settingsCols[m.name]; ok {
			continue
		}
		if _, err := db.Conn.Exec(m.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", m.name, err)
		}
	}

	// stakeholders columns added after the initial schema shipped
	// (roadmap item 19: availability = resource capacity in units).
	stakeholderCols, err := db.columnSet("stakeholders")
	if err != nil {
		return err
	}
	if _, ok := stakeholderCols["availability"]; !ok {
		if _, err := db.Conn.Exec(
			"ALTER TABLE stakeholders ADD COLUMN availability REAL NOT NULL DEFAULT 1",
		); err != nil {
			return fmt.Errorf("add column availability: %w", err)
		}
	}
	stakeholderMoneyMigrations := []struct {
		name     string
		ddl      string
		backfill string
	}{
		{
			name:     "hourly_rate_minor_units",
			ddl:      "ALTER TABLE stakeholders ADD COLUMN hourly_rate_minor_units INTEGER NOT NULL DEFAULT 0",
			backfill: `UPDATE stakeholders SET hourly_rate_minor_units = CAST(ROUND(hourly_rate * 100) AS INTEGER) WHERE hourly_rate_minor_units = 0 AND hourly_rate != 0`,
		},
		{
			name:     "contract_value_minor_units",
			ddl:      "ALTER TABLE stakeholders ADD COLUMN contract_value_minor_units INTEGER NOT NULL DEFAULT 0",
			backfill: `UPDATE stakeholders SET contract_value_minor_units = CAST(ROUND(contract_value * 100) AS INTEGER) WHERE contract_value_minor_units = 0 AND contract_value != 0`,
		},
	}
	for _, m := range stakeholderMoneyMigrations {
		if _, ok := stakeholderCols[m.name]; ok {
			continue
		}
		if _, err := db.Conn.Exec(m.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", m.name, err)
		}
		if _, err := db.Conn.Exec(m.backfill); err != nil {
			return fmt.Errorf("backfill %s: %w", m.name, err)
		}
	}

	// cost_entries procurement-detail columns added after Cost Control
	// shipped (project-cost-ledger-scope.md item 3). All are optional with
	// zero-value defaults, so every existing row already satisfies them
	// once the columns exist -- no backfill needed.
	costEntryCols, err := db.columnSet("cost_entries")
	if err != nil {
		return err
	}
	costEntryMigrations := []struct{ name, ddl string }{
		{"quantity_milli_units", "ALTER TABLE cost_entries ADD COLUMN quantity_milli_units INTEGER NOT NULL DEFAULT 0"},
		{"unit", "ALTER TABLE cost_entries ADD COLUMN unit TEXT NOT NULL DEFAULT ''"},
		{"item_name", "ALTER TABLE cost_entries ADD COLUMN item_name TEXT NOT NULL DEFAULT ''"},
		{"sku", "ALTER TABLE cost_entries ADD COLUMN sku TEXT NOT NULL DEFAULT ''"},
		{"supplier_name", "ALTER TABLE cost_entries ADD COLUMN supplier_name TEXT NOT NULL DEFAULT ''"},
		{"invoice_reference", "ALTER TABLE cost_entries ADD COLUMN invoice_reference TEXT NOT NULL DEFAULT ''"},
	}
	for _, m := range costEntryMigrations {
		if _, ok := costEntryCols[m.name]; ok {
			continue
		}
		if _, err := db.Conn.Exec(m.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", m.name, err)
		}
	}
	// Safe to run unconditionally and every open: item_name now exists
	// either way (fresh CREATE TABLE above, or the ALTER loop just above),
	// and CREATE INDEX IF NOT EXISTS is naturally idempotent.
	if _, err := db.Conn.Exec(`CREATE INDEX IF NOT EXISTS idx_cost_entries_project_item_unit ON cost_entries(project_id, item_name, unit)`); err != nil {
		return fmt.Errorf("create cost_entries item/unit index: %w", err)
	}

	if err := db.retrofitTimestampFormat(); err != nil {
		return fmt.Errorf("retrofit timestamp format: %w", err)
	}
	if err := db.retrofitTimestampUnixNano(); err != nil {
		return fmt.Errorf("retrofit timestamp unixnano: %w", err)
	}
	return nil
}

// columnSet returns the column names of a given table as a set.
// Used by migrateLegacyColumns to make ADD COLUMN idempotent.
func (db *Database) columnSet(table string) (map[string]struct{}, error) {
	rows, err := db.Conn.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]struct{})
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		out[name] = struct{}{}
	}
	return out, rows.Err()
}

// CheckIntegrity runs SQLite's PRAGMA integrity_check. Returns true only
// if the engine reports "ok" verbatim. Any other value indicates the
// file is at least partially corrupt and InformativeSelfHeal should run.
func (db *Database) CheckIntegrity() (bool, error) {
	var result string
	err := db.Conn.QueryRow("PRAGMA integrity_check;").Scan(&result)
	if err != nil {
		return false, err
	}
	return result == "ok", nil
}

// CreateSnapshot uses VACUUM INTO to copy the live database to a new
// file in a transactionally-consistent way. This is the preferred way to
// take a backup while the application is running.
//
// NOTE: VACUUM INTO is rejected if targetPath already exists. Callers
// should remove or rename existing files first.
func (db *Database) CreateSnapshot(targetPath string) error {
	_, err := db.Conn.Exec("VACUUM INTO ?", targetPath)
	return err
}

// Vacuum reclaims free pages in the live database.
func (db *Database) Vacuum() error {
	_, err := db.Conn.Exec("VACUUM;")
	return err
}

// Close releases the underlying connection pool.
func (db *Database) Close() error {
	if db == nil || db.Conn == nil {
		return nil
	}
	return db.Conn.Close()
}

// CloseAndWait closes db and waits until the work that was under way on it
// has ended, so that nothing reaches the file through db afterwards. Close
// alone does not wait: a save that has started, or is waiting for its turn,
// still goes into the file.
func (db *Database) CloseAndWait(ctx context.Context) error {
	if err := db.Close(); err != nil {
		return err
	}
	for db.Conn.Stats().OpenConnections > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	return nil
}

func ensurePrivateSQLiteFiles(path string) error {
	if err := os.Chmod(path, 0o600); err != nil {
		return err
	}
	for _, sidecar := range []string{path + "-wal", path + "-shm"} {
		if err := os.Chmod(sidecar, 0o600); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
