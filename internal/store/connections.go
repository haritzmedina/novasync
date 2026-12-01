package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type rowScanner interface {
	Scan(dest ...any) error
}

func scanConnection(sc rowScanner) (Connection, error) {
	var c Connection
	var connType string
	err := sc.Scan(
		&c.ID,
		&c.Name,
		&connType,
		&c.Host,
		&c.Port,
		&c.Username,
		&c.SecretDPAPI,
		&c.BasePath,
		&c.ExtraJSON,
		&c.CreatedAt,
		&c.UpdatedAt,
	)
	if err != nil {
		return Connection{}, err
	}
	c.Type = ConnectionType(connType)
	return c, nil
}

const connectionColumns = `id, name, type, host, port, username, secret_dpapi, base_path, extra_json, created_at, updated_at`

// CreateConnection inserts a new connection and returns the persisted record.
func (s *Store) CreateConnection(c Connection) (Connection, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return Connection{}, fmt.Errorf("connection name is required")
	}
	if !c.Type.Valid() {
		return Connection{}, fmt.Errorf("invalid connection type %q", c.Type)
	}
	if c.ID == "" {
		c.ID = NewID()
	}
	if c.ExtraJSON == "" {
		c.ExtraJSON = "{}"
	}
	now := NowUTC()
	if c.CreatedAt == "" {
		c.CreatedAt = now
	}
	c.UpdatedAt = now

	_, err := s.db.Exec(
		`INSERT INTO connections (`+connectionColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, string(c.Type), c.Host, c.Port, c.Username, c.SecretDPAPI, c.BasePath, c.ExtraJSON, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return Connection{}, fmt.Errorf("create connection %q: %w", c.Name, err)
	}
	return c, nil
}

// UpdateConnection updates an existing connection by ID.
func (s *Store) UpdateConnection(c Connection) (Connection, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.ID == "" {
		return Connection{}, fmt.Errorf("connection id is required")
	}
	if c.Name == "" {
		return Connection{}, fmt.Errorf("connection name is required")
	}
	if !c.Type.Valid() {
		return Connection{}, fmt.Errorf("invalid connection type %q", c.Type)
	}
	if c.ExtraJSON == "" {
		c.ExtraJSON = "{}"
	}
	c.UpdatedAt = NowUTC()

	res, err := s.db.Exec(
		`UPDATE connections SET name=?, type=?, host=?, port=?, username=?, secret_dpapi=?, base_path=?, extra_json=?, updated_at=? WHERE id=?`,
		c.Name, string(c.Type), c.Host, c.Port, c.Username, c.SecretDPAPI, c.BasePath, c.ExtraJSON, c.UpdatedAt, c.ID,
	)
	if err != nil {
		return Connection{}, fmt.Errorf("update connection %q: %w", c.ID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Connection{}, ErrNotFound
	}
	return s.GetConnection(c.ID)
}

// GetConnection returns a connection by ID.
func (s *Store) GetConnection(id string) (Connection, error) {
	return s.getConnectionWhere("id = ?", id)
}

// GetConnectionByName returns a connection by unique name.
func (s *Store) GetConnectionByName(name string) (Connection, error) {
	return s.getConnectionWhere("name = ?", name)
}

// ResolveConnection finds a connection by ID first, then by exact name.
func (s *Store) ResolveConnection(idOrName string) (Connection, error) {
	c, err := s.GetConnection(idOrName)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Connection{}, err
	}
	return s.GetConnectionByName(idOrName)
}

func (s *Store) getConnectionWhere(where string, arg any) (Connection, error) {
	row := s.db.QueryRow(`SELECT `+connectionColumns+` FROM connections WHERE `+where, arg)
	c, err := scanConnection(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Connection{}, ErrNotFound
	}
	if err != nil {
		return Connection{}, err
	}
	return c, nil
}

// ListConnections returns all configured connections ordered by name.
func (s *Store) ListConnections() ([]Connection, error) {
	rows, err := s.db.Query(`SELECT ` + connectionColumns + ` FROM connections ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	defer rows.Close()

	var out []Connection
	for rows.Next() {
		c, err := scanConnection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteConnection deletes a connection by ID.
func (s *Store) DeleteConnection(id string) error {
	res, err := s.db.Exec(`DELETE FROM connections WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete connection %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
