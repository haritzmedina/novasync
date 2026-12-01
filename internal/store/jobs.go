package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const jobColumns = `id, name, side1_conn_id, side1_path, side2_conn_id, side2_path, engine, mode, propagate_deletes, conflict_policy, max_delete_pct, filters_json, schedule_cron_or_interval, enabled, bisync_initialized, notify_on_error, created_at, updated_at`

func scanJob(sc rowScanner) (Job, error) {
	var j Job
	var engine, mode, policy string
	var propDeletes, enabled, bisyncInit, notifyErr int
	err := sc.Scan(
		&j.ID,
		&j.Name,
		&j.Side1ConnID,
		&j.Side1Path,
		&j.Side2ConnID,
		&j.Side2Path,
		&engine,
		&mode,
		&propDeletes,
		&policy,
		&j.MaxDeletePct,
		&j.FiltersJSON,
		&j.ScheduleCronOrInterval,
		&enabled,
		&bisyncInit,
		&notifyErr,
		&j.CreatedAt,
		&j.UpdatedAt,
	)
	if err != nil {
		return Job{}, err
	}
	j.Engine = EngineType(engine)
	j.Mode = SyncMode(mode)
	j.ConflictPolicy = ConflictPolicy(policy)
	j.PropagateDeletes = propDeletes != 0
	j.Enabled = enabled != 0
	j.BisyncInitialized = bisyncInit != 0
	j.NotifyOnError = notifyErr != 0
	return j, nil
}

func validateJob(j *Job) error {
	j.Name = strings.TrimSpace(j.Name)
	if j.Name == "" {
		return fmt.Errorf("job name is required")
	}
	if j.Side1ConnID == "" || j.Side2ConnID == "" {
		return fmt.Errorf("side1_conn_id and side2_conn_id are required")
	}
	if j.Engine == "" {
		j.Engine = EngineRclone
	}
	if !j.Engine.Valid() {
		return fmt.Errorf("invalid engine %q", j.Engine)
	}
	if !j.Mode.Valid() {
		return fmt.Errorf("invalid sync mode %q", j.Mode)
	}
	if j.ConflictPolicy == "" {
		j.ConflictPolicy = PolicyManual
	}
	if !j.ConflictPolicy.Valid() {
		return fmt.Errorf("invalid conflict policy %q", j.ConflictPolicy)
	}
	if j.MaxDeletePct < 0 || j.MaxDeletePct > 100 {
		return fmt.Errorf("max_delete_pct must be between 0 and 100, got %d", j.MaxDeletePct)
	}
	if j.FiltersJSON == "" {
		j.FiltersJSON = "{}"
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CreateJob inserts a new sync job.
func (s *Store) CreateJob(j Job) (Job, error) {
	if err := validateJob(&j); err != nil {
		return Job{}, err
	}
	if j.ID == "" {
		j.ID = NewID()
	}
	now := NowUTC()
	if j.CreatedAt == "" {
		j.CreatedAt = now
	}
	j.UpdatedAt = now

	_, err := s.db.Exec(
		`INSERT INTO jobs (`+jobColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.Name, j.Side1ConnID, j.Side1Path, j.Side2ConnID, j.Side2Path,
		string(j.Engine), string(j.Mode), boolToInt(j.PropagateDeletes), string(j.ConflictPolicy),
		j.MaxDeletePct, j.FiltersJSON, j.ScheduleCronOrInterval, boolToInt(j.Enabled),
		boolToInt(j.BisyncInitialized), boolToInt(j.NotifyOnError), j.CreatedAt, j.UpdatedAt,
	)
	if err != nil {
		return Job{}, fmt.Errorf("create job %q: %w", j.Name, err)
	}
	return j, nil
}

// UpdateJob updates an existing sync job by ID.
func (s *Store) UpdateJob(j Job) (Job, error) {
	if j.ID == "" {
		return Job{}, fmt.Errorf("job id is required")
	}
	if err := validateJob(&j); err != nil {
		return Job{}, err
	}
	j.UpdatedAt = NowUTC()

	res, err := s.db.Exec(
		`UPDATE jobs SET name=?, side1_conn_id=?, side1_path=?, side2_conn_id=?, side2_path=?, engine=?, mode=?, propagate_deletes=?, conflict_policy=?, max_delete_pct=?, filters_json=?, schedule_cron_or_interval=?, enabled=?, bisync_initialized=?, notify_on_error=?, updated_at=? WHERE id=?`,
		j.Name, j.Side1ConnID, j.Side1Path, j.Side2ConnID, j.Side2Path,
		string(j.Engine), string(j.Mode), boolToInt(j.PropagateDeletes), string(j.ConflictPolicy),
		j.MaxDeletePct, j.FiltersJSON, j.ScheduleCronOrInterval, boolToInt(j.Enabled),
		boolToInt(j.BisyncInitialized), boolToInt(j.NotifyOnError), j.UpdatedAt, j.ID,
	)
	if err != nil {
		return Job{}, fmt.Errorf("update job %q: %w", j.ID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Job{}, ErrNotFound
	}
	return s.GetJob(j.ID)
}

// GetJob returns a job by ID.
func (s *Store) GetJob(id string) (Job, error) {
	return s.getJobWhere("id = ?", id)
}

// GetJobByName returns a job by unique name.
func (s *Store) GetJobByName(name string) (Job, error) {
	return s.getJobWhere("name = ?", name)
}

// ResolveJob finds a job by ID first, then by exact name.
func (s *Store) ResolveJob(idOrName string) (Job, error) {
	j, err := s.GetJob(idOrName)
	if err == nil {
		return j, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Job{}, err
	}
	return s.GetJobByName(idOrName)
}

func (s *Store) getJobWhere(where string, arg any) (Job, error) {
	row := s.db.QueryRow(`SELECT `+jobColumns+` FROM jobs WHERE `+where, arg)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return j, nil
}

// ListJobs returns all jobs ordered by name.
func (s *Store) ListJobs() ([]Job, error) {
	rows, err := s.db.Query(`SELECT ` + jobColumns + ` FROM jobs ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	defer rows.Close()

	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// DeleteJob deletes a job by ID (cascading to runs, run_events, and conflicts).
func (s *Store) DeleteJob(id string) error {
	res, err := s.db.Exec(`DELETE FROM jobs WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete job %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetBisyncInitialized updates the bisync initialization flag on a job.
func (s *Store) SetBisyncInitialized(id string, initialized bool) error {
	res, err := s.db.Exec(
		`UPDATE jobs SET bisync_initialized = ?, updated_at = ? WHERE id = ?`,
		boolToInt(initialized), NowUTC(), id,
	)
	if err != nil {
		return fmt.Errorf("set bisync_initialized on %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
