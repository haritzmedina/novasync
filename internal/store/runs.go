package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const runColumns = `id, job_id, trigger, status, started_at, finished_at, files_transferred, files_deleted, bytes_transferred, conflict_count, error_summary, acknowledged`

func scanRun(sc rowScanner) (Run, error) {
	var r Run
	var trigger, status string
	var ack int
	err := sc.Scan(
		&r.ID,
		&r.JobID,
		&trigger,
		&status,
		&r.StartedAt,
		&r.FinishedAt,
		&r.FilesTransferred,
		&r.FilesDeleted,
		&r.BytesTransferred,
		&r.ConflictCount,
		&r.ErrorSummary,
		&ack,
	)
	if err != nil {
		return Run{}, err
	}
	r.Trigger = RunTrigger(trigger)
	r.Status = RunStatus(status)
	r.Acknowledged = ack != 0
	return r, nil
}

// CreateRun inserts a new run record (typically with StatusRunning).
func (s *Store) CreateRun(r Run) (Run, error) {
	if r.JobID == "" {
		return Run{}, fmt.Errorf("job_id is required")
	}
	if !r.Trigger.Valid() {
		return Run{}, fmt.Errorf("invalid run trigger %q", r.Trigger)
	}
	if r.Status == "" {
		r.Status = StatusRunning
	}
	if !r.Status.Valid() {
		return Run{}, fmt.Errorf("invalid run status %q", r.Status)
	}
	if r.ID == "" {
		r.ID = NewID()
	}
	if r.StartedAt == "" {
		r.StartedAt = NowUTC()
	}

	_, err := s.db.Exec(
		`INSERT INTO runs (`+runColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.JobID, string(r.Trigger), string(r.Status), r.StartedAt, r.FinishedAt,
		r.FilesTransferred, r.FilesDeleted, r.BytesTransferred, r.ConflictCount, r.ErrorSummary, boolToInt(r.Acknowledged),
	)
	if err != nil {
		return Run{}, fmt.Errorf("create run: %w", err)
	}
	return r, nil
}

// FinishRun updates final metrics, status, finished_at timestamp, and error summary for a run.
func (s *Store) FinishRun(r Run) (Run, error) {
	if r.ID == "" {
		return Run{}, fmt.Errorf("run id is required")
	}
	if !r.Status.Valid() {
		return Run{}, fmt.Errorf("invalid run status %q", r.Status)
	}
	if r.FinishedAt == "" {
		r.FinishedAt = NowUTC()
	}

	res, err := s.db.Exec(
		`UPDATE runs SET status=?, finished_at=?, files_transferred=?, files_deleted=?, bytes_transferred=?, conflict_count=?, error_summary=? WHERE id=?`,
		string(r.Status), r.FinishedAt, r.FilesTransferred, r.FilesDeleted, r.BytesTransferred, r.ConflictCount, r.ErrorSummary, r.ID,
	)
	if err != nil {
		return Run{}, fmt.Errorf("finish run %q: %w", r.ID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Run{}, ErrNotFound
	}
	return s.GetRun(r.ID)
}

// GetRun returns a single run by ID.
func (s *Store) GetRun(id string) (Run, error) {
	row := s.db.QueryRow(`SELECT `+runColumns+` FROM runs WHERE id = ?`, id)
	r, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	return r, nil
}

// ListRuns returns recent runs for a job (or all jobs when jobID is empty).
func (s *Store) ListRuns(jobID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if jobID != "" {
		rows, err = s.db.Query(
			`SELECT `+runColumns+` FROM runs WHERE job_id = ? ORDER BY started_at DESC LIMIT ?`,
			jobID, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT `+runColumns+` FROM runs ORDER BY started_at DESC LIMIT ?`,
			limit,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()

	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddRunEvent appends a structured event to run_events.
func (s *Store) AddRunEvent(ev RunEvent) (RunEvent, error) {
	if ev.RunID == "" {
		return RunEvent{}, fmt.Errorf("run_id is required")
	}
	if ev.TS == "" {
		ev.TS = NowUTC()
	}
	if ev.Level == "" {
		ev.Level = "info"
	}
	res, err := s.db.Exec(
		`INSERT INTO run_events (run_id, ts, level, action, rel_path, detail) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.RunID, ev.TS, ev.Level, ev.Action, ev.RelPath, ev.Detail,
	)
	if err != nil {
		return RunEvent{}, fmt.Errorf("add run_event: %w", err)
	}
	id, _ := res.LastInsertId()
	ev.ID = id
	return ev, nil
}

// ListRunEvents returns ordered events for a run.
func (s *Store) ListRunEvents(runID string, limit int) ([]RunEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.db.Query(
		`SELECT id, run_id, ts, level, action, rel_path, detail FROM run_events WHERE run_id = ? ORDER BY id ASC LIMIT ?`,
		runID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list run_events: %w", err)
	}
	defer rows.Close()

	var out []RunEvent
	for rows.Next() {
		var ev RunEvent
		if err := rows.Scan(&ev.ID, &ev.RunID, &ev.TS, &ev.Level, &ev.Action, &ev.RelPath, &ev.Detail); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// DataVersion returns a lightweight composite fingerprint of runs, conflicts, and jobs
// so the GUI can detect background Task Scheduler updates without polling PowerShell.
func (s *Store) DataVersion() (string, error) {
	var runsCount int64
	var runsLatestStart, runsLatestFinish string
	var activeOrErrorRuns int64
	err := s.db.QueryRow(`
		SELECT
			COUNT(*),
			COALESCE(MAX(started_at), ''),
			COALESCE(MAX(finished_at), ''),
			COALESCE(SUM(CASE WHEN status IN ('running', 'failed', 'partial_conflicts') AND acknowledged = 0 THEN 1 ELSE 0 END), 0)
		FROM runs
	`).Scan(&runsCount, &runsLatestStart, &runsLatestFinish, &activeOrErrorRuns)
	if err != nil {
		return "", fmt.Errorf("query runs version: %w", err)
	}

	var pendingConflicts int64
	var latestResolved string
	err = s.db.QueryRow(`
		SELECT COUNT(*), COALESCE(MAX(resolved_at), '')
		FROM conflicts
	`).Scan(&pendingConflicts, &latestResolved)
	if err != nil {
		return "", fmt.Errorf("query conflicts version: %w", err)
	}

	var jobsCount int64
	var jobsUpdated string
	err = s.db.QueryRow(`
		SELECT COUNT(*), COALESCE(MAX(updated_at), '')
		FROM jobs
	`).Scan(&jobsCount, &jobsUpdated)
	if err != nil {
		return "", fmt.Errorf("query jobs version: %w", err)
	}

	return fmt.Sprintf("r:%d:%s:%s:%d|c:%d:%s|j:%d:%s",
		runsCount, runsLatestStart, runsLatestFinish, activeOrErrorRuns,
		pendingConflicts, latestResolved,
		jobsCount, jobsUpdated,
	), nil
}

// AcknowledgeRun marks a single run error as acknowledged so it no longer shows on Dashboard.
func (s *Store) AcknowledgeRun(runID string) error {
	res, err := s.db.Exec(`UPDATE runs SET acknowledged = 1 WHERE id = ?`, runID)
	if err != nil {
		return fmt.Errorf("acknowledge run %q: %w", runID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AcknowledgeJobErrors marks all failed runs for jobID as acknowledged.
func (s *Store) AcknowledgeJobErrors(jobID string) error {
	_, err := s.db.Exec(`UPDATE runs SET acknowledged = 1 WHERE job_id = ? AND status = 'failed'`, jobID)
	if err != nil {
		return fmt.Errorf("acknowledge job errors %q: %w", jobID, err)
	}
	return nil
}

// AcknowledgeAllErrors marks all failed runs across all jobs as acknowledged.
func (s *Store) AcknowledgeAllErrors() error {
	_, err := s.db.Exec(`UPDATE runs SET acknowledged = 1 WHERE status = 'failed'`)
	if err != nil {
		return fmt.Errorf("acknowledge all errors: %w", err)
	}
	return nil
}

// PruneJobHistory deletes finished runs for jobID exceeding keepLatest or older than maxAge,
// preserving active running runs and any run still linked to a pending conflict.
func (s *Store) PruneJobHistory(jobID string, keepLatest int, maxAge time.Duration) (int64, error) {
	if jobID == "" {
		return 0, fmt.Errorf("job_id is required")
	}
	var total int64

	if maxAge > 0 {
		cutoff := time.Now().UTC().Add(-maxAge).Format(time.RFC3339Nano)
		res, err := s.db.Exec(`
			DELETE FROM runs
			WHERE job_id = ?
			  AND status != 'running'
			  AND started_at < ?
			  AND id NOT IN (SELECT run_id FROM conflicts WHERE status = 'pending')
		`, jobID, cutoff)
		if err != nil {
			return total, fmt.Errorf("prune old runs for %q: %w", jobID, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total += n
		}
	}

	if keepLatest > 0 {
		res, err := s.db.Exec(`
			DELETE FROM runs
			WHERE job_id = ?
			  AND status != 'running'
			  AND id NOT IN (SELECT run_id FROM conflicts WHERE status = 'pending')
			  AND id NOT IN (
				SELECT id FROM runs
				WHERE job_id = ? AND status != 'running'
				ORDER BY started_at DESC
				LIMIT ?
			  )
		`, jobID, jobID, keepLatest)
		if err != nil {
			return total, fmt.Errorf("prune excess runs for %q: %w", jobID, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total += n
		}
	}

	return total, nil
}
