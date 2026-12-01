package store

import (
	"database/sql"
	"errors"
	"fmt"
)

const conflictColumns = `id, job_id, run_id, kind, rel_path, detail, side1_path, side1_size, side1_mtime, side2_path, side2_size, side2_mtime, status, resolved_at`

func scanConflict(sc rowScanner) (Conflict, error) {
	var c Conflict
	var kind, status string
	err := sc.Scan(
		&c.ID,
		&c.JobID,
		&c.RunID,
		&kind,
		&c.RelPath,
		&c.Detail,
		&c.Side1Path,
		&c.Side1Size,
		&c.Side1Mtime,
		&c.Side2Path,
		&c.Side2Size,
		&c.Side2Mtime,
		&status,
		&c.ResolvedAt,
	)
	if err != nil {
		return Conflict{}, err
	}
	c.Kind = ConflictKind(kind)
	c.Status = ConflictStatus(status)
	return c, nil
}

// CreateConflict inserts a new conflict or safety-brake record.
func (s *Store) CreateConflict(c Conflict) (Conflict, error) {
	if c.JobID == "" || c.RunID == "" || c.RelPath == "" {
		return Conflict{}, fmt.Errorf("job_id, run_id, and rel_path are required")
	}
	if c.ID == "" {
		c.ID = NewID()
	}
	if c.Kind == "" {
		c.Kind = ConflictKindFile
	}
	if !c.Kind.Valid() {
		return Conflict{}, fmt.Errorf("invalid conflict kind %q", c.Kind)
	}
	if c.Status == "" {
		c.Status = ConflictPending
	}
	if !c.Status.Valid() {
		return Conflict{}, fmt.Errorf("invalid conflict status %q", c.Status)
	}

	_, err := s.db.Exec(
		`INSERT INTO conflicts (`+conflictColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.JobID, c.RunID, string(c.Kind), c.RelPath, c.Detail,
		c.Side1Path, c.Side1Size, c.Side1Mtime,
		c.Side2Path, c.Side2Size, c.Side2Mtime, string(c.Status), c.ResolvedAt,
	)
	if err != nil {
		return Conflict{}, fmt.Errorf("create conflict: %w", err)
	}
	return c, nil
}

// GetConflict returns a single conflict by ID.
func (s *Store) GetConflict(id string) (Conflict, error) {
	row := s.db.QueryRow(`SELECT `+conflictColumns+` FROM conflicts WHERE id = ?`, id)
	c, err := scanConflict(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Conflict{}, ErrNotFound
	}
	if err != nil {
		return Conflict{}, err
	}
	return c, nil
}

// ListConflicts lists conflicts filtered optionally by jobID and status.
func (s *Store) ListConflicts(jobID string, status ConflictStatus) ([]Conflict, error) {
	query := `SELECT ` + conflictColumns + ` FROM conflicts WHERE 1=1`
	var args []any
	if jobID != "" {
		query += ` AND job_id = ?`
		args = append(args, jobID)
	}
	if status != "" {
		if !status.Valid() {
			return nil, fmt.Errorf("invalid conflict status %q", status)
		}
		query += ` AND status = ?`
		args = append(args, string(status))
	}
	query += ` ORDER BY rel_path ASC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list conflicts: %w", err)
	}
	defer rows.Close()

	var out []Conflict
	for rows.Next() {
		c, err := scanConflict(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ResolveConflict marks a conflict with a resolved status and timestamp.
func (s *Store) ResolveConflict(id string, status ConflictStatus) error {
	if status == ConflictPending || !status.Valid() {
		return fmt.Errorf("invalid resolved status %q", status)
	}
	res, err := s.db.Exec(
		`UPDATE conflicts SET status = ?, resolved_at = ? WHERE id = ?`,
		string(status), NowUTC(), id,
	)
	if err != nil {
		return fmt.Errorf("resolve conflict %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
