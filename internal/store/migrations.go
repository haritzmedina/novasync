package store

import (
	"database/sql"
	"fmt"
)

type migration struct {
	version int
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE IF NOT EXISTS connections (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	type TEXT NOT NULL CHECK(type IN ('local', 'smb', 'sftp', 'ftp', 's3', 'nfs')),
	host TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 0,
	username TEXT NOT NULL DEFAULT '',
	secret_dpapi BLOB,
	base_path TEXT NOT NULL DEFAULT '',
	extra_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS jobs (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	side1_conn_id TEXT NOT NULL REFERENCES connections(id),
	side1_path TEXT NOT NULL DEFAULT '',
	side2_conn_id TEXT NOT NULL REFERENCES connections(id),
	side2_path TEXT NOT NULL DEFAULT '',
	engine TEXT NOT NULL CHECK(engine IN ('rclone', 'robocopy')),
	mode TEXT NOT NULL CHECK(mode IN ('bidirectional', 'unidirectional_1to2', 'unidirectional_2to1')),
	propagate_deletes INTEGER NOT NULL DEFAULT 1,
	conflict_policy TEXT NOT NULL DEFAULT 'manual' CHECK(conflict_policy IN ('newer', 'side1', 'side2', 'manual')),
	max_delete_pct INTEGER NOT NULL DEFAULT 25,
	filters_json TEXT NOT NULL DEFAULT '{}',
	schedule_cron_or_interval TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	bisync_initialized INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runs (
	id TEXT PRIMARY KEY,
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	trigger TEXT NOT NULL CHECK(trigger IN ('manual', 'scheduled', 'dry_run')),
	status TEXT NOT NULL CHECK(status IN ('running', 'success', 'partial_conflicts', 'failed')),
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	files_transferred INTEGER NOT NULL DEFAULT 0,
	files_deleted INTEGER NOT NULL DEFAULT 0,
	bytes_transferred INTEGER NOT NULL DEFAULT 0,
	conflict_count INTEGER NOT NULL DEFAULT 0,
	error_summary TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS run_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	ts TEXT NOT NULL,
	level TEXT NOT NULL,
	action TEXT NOT NULL,
	rel_path TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS conflicts (
	id TEXT PRIMARY KEY,
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	rel_path TEXT NOT NULL,
	side1_path TEXT NOT NULL DEFAULT '',
	side1_size INTEGER NOT NULL DEFAULT 0,
	side1_mtime TEXT NOT NULL DEFAULT '',
	side2_path TEXT NOT NULL DEFAULT '',
	side2_size INTEGER NOT NULL DEFAULT 0,
	side2_mtime TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'resolved_side1', 'resolved_side2', 'resolved_both')),
	resolved_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_runs_job_id ON runs(job_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_run_events_run_id ON run_events(run_id, id ASC);
CREATE INDEX IF NOT EXISTS idx_conflicts_job_status ON conflicts(job_id, status);
`,
	},
	{
		version: 2,
		sql: `
ALTER TABLE jobs ADD COLUMN notify_on_error INTEGER NOT NULL DEFAULT 1;

CREATE TABLE conflicts_new (
	id TEXT PRIMARY KEY,
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	kind TEXT NOT NULL DEFAULT 'file_conflict' CHECK(kind IN ('file_conflict', 'max_delete_blocked')),
	rel_path TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	side1_path TEXT NOT NULL DEFAULT '',
	side1_size INTEGER NOT NULL DEFAULT 0,
	side1_mtime TEXT NOT NULL DEFAULT '',
	side2_path TEXT NOT NULL DEFAULT '',
	side2_size INTEGER NOT NULL DEFAULT 0,
	side2_mtime TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'resolved_side1', 'resolved_side2', 'resolved_both', 'resolved_force_delete', 'dismissed')),
	resolved_at TEXT NOT NULL DEFAULT ''
);

INSERT INTO conflicts_new (
	id, job_id, run_id, rel_path,
	side1_path, side1_size, side1_mtime,
	side2_path, side2_size, side2_mtime,
	status, resolved_at
)
SELECT
	id, job_id, run_id, rel_path,
	side1_path, side1_size, side1_mtime,
	side2_path, side2_size, side2_mtime,
	status, resolved_at
FROM conflicts;

DROP TABLE conflicts;
ALTER TABLE conflicts_new RENAME TO conflicts;
CREATE INDEX IF NOT EXISTS idx_conflicts_job_status ON conflicts(job_id, status);
`,
	},
	{
		version: 3,
		sql: `
ALTER TABLE runs ADD COLUMN acknowledged INTEGER NOT NULL DEFAULT 0;
`,
	},
}

func applyMigrations(db *sql.DB) error {
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL
		);
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	for _, m := range migrations {
		var exists int
		err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, m.version).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration v%d: %w", m.version, err)
		}
		if exists > 0 {
			continue
		}

		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration v%d: %w", m.version, err)
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration v%d: %w", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`, m.version, NowUTC()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration v%d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration v%d: %w", m.version, err)
		}
	}
	return nil
}
