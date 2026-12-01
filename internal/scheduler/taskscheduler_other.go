//go:build !windows

package scheduler

import (
	"context"
	"errors"

	"novasync/internal/store"
)

const TaskFolder = `\NovaSync`

type TaskStatus struct {
	Exists         bool   `json:"exists"`
	Enabled        bool   `json:"enabled"`
	State          string `json:"state"`
	LastRunTime    string `json:"last_run_time"`
	NextRunTime    string `json:"next_run_time"`
	LastTaskResult int    `json:"last_task_result"`
}

type Manager struct {
	CLIPath string
	DBPath  string
}

func NewManager(cliPath, dbPath string) *Manager {
	return &Manager{CLIPath: cliPath, DBPath: dbPath}
}

func TaskName(jobID string) string {
	return TaskFolder + `\` + jobID
}

var errUnsupportedOS = errors.New("windows task scheduler is only supported on Windows")

func (m *Manager) SyncJob(_ context.Context, _ store.Job) error       { return errUnsupportedOS }
func (m *Manager) DeleteJob(_ context.Context, _ string) error       { return errUnsupportedOS }
func (m *Manager) DeleteAll(_ context.Context) error                 { return errUnsupportedOS }
func (m *Manager) QueryJob(_ context.Context, _ string) (TaskStatus, error) {
	return TaskStatus{}, errUnsupportedOS
}
func (m *Manager) ListAll(_ context.Context) (map[string]TaskStatus, error) {
	return map[string]TaskStatus{}, errUnsupportedOS
}
