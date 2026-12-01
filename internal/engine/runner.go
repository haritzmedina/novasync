package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"novasync/internal/conflicts"
	"novasync/internal/crypto"
	"novasync/internal/notify"
	"novasync/internal/store"
)

// RunOptions controls how Runner executes a job.
type RunOptions struct {
	Trigger         store.RunTrigger
	DryRun          bool
	BypassMaxDelete bool
}

// Runner orchestrates SQLite persistence, DPAPI decryption, sync Engine execution,
// post-run conflict indexing, and Windows Toast notifications.
type Runner struct {
	Store         *store.Store
	Rclone        *RcloneAdapter
	Robocopy      *RobocopyAdapter
	Notifier      notify.Notifier
	BisyncWorkdir string
	LockDir       string
}

// NewRunner constructs a Runner wired with store and engine adapters.
func NewRunner(st *store.Store, rclone *RcloneAdapter, robocopy *RobocopyAdapter) *Runner {
	return &Runner{
		Store:    st,
		Rclone:   rclone,
		Robocopy: robocopy,
	}
}

func (r *Runner) loadEndpoint(connID, subPath string) (EndpointSpec, error) {
	conn, err := r.Store.GetConnection(connID)
	if err != nil {
		return EndpointSpec{}, fmt.Errorf("load connection %q: %w", connID, err)
	}
	secret, err := crypto.DecryptJSON[store.ConnectionSecret](conn.SecretDPAPI)
	if err != nil {
		return EndpointSpec{}, fmt.Errorf("decrypt secret for connection %q: %w", conn.Name, err)
	}
	extra, err := conn.ParseExtra()
	if err != nil {
		return EndpointSpec{}, fmt.Errorf("parse extra for connection %q: %w", conn.Name, err)
	}
	return EndpointSpec{
		Connection: conn,
		Secret:     secret,
		Extra:      extra,
		SubPath:    subPath,
	}, nil
}

// TestConnection resolves a connection by ID or name, decrypts its DPAPI secret in memory,
// and verifies reachability using the rclone adapter.
func (r *Runner) TestConnection(ctx context.Context, connIDOrName string) error {
	conn, err := r.Store.ResolveConnection(connIDOrName)
	if err != nil {
		return err
	}
	ep, err := r.loadEndpoint(conn.ID, "")
	if err != nil {
		return err
	}
	if r.Rclone == nil {
		return fmt.Errorf("rclone adapter is not configured")
	}
	return r.Rclone.TestConnection(ctx, ep)
}

// RunJob executes a stored job with standard safety brakes enabled.
func (r *Runner) RunJob(ctx context.Context, jobIDOrName string, trigger store.RunTrigger, dryRun bool, onEvent func(ProgressEvent)) (store.Run, error) {
	return r.RunJobWithOptions(ctx, jobIDOrName, RunOptions{
		Trigger: trigger,
		DryRun:  dryRun,
	}, onEvent)
}

// RunJobWithOptions executes a stored job with explicit RunOptions.
// BypassMaxDelete is strictly forbidden for scheduled runs.
func (r *Runner) RunJobWithOptions(ctx context.Context, jobIDOrName string, opts RunOptions, onEvent func(ProgressEvent)) (store.Run, error) {
	trigger := opts.Trigger
	if opts.DryRun {
		trigger = store.TriggerDryRun
	} else if trigger == "" {
		trigger = store.TriggerManual
	}
	if opts.BypassMaxDelete && trigger == store.TriggerScheduled {
		return store.Run{}, fmt.Errorf("bypassing --max-delete is forbidden for scheduled runs")
	}

	job, err := r.Store.ResolveJob(jobIDOrName)
	if err != nil {
		return store.Run{}, err
	}

	side1, err := r.loadEndpoint(job.Side1ConnID, job.Side1Path)
	if err != nil {
		return store.Run{}, err
	}
	side2, err := r.loadEndpoint(job.Side2ConnID, job.Side2Path)
	if err != nil {
		return store.Run{}, err
	}

	adapter, err := r.selectEngine(job.Engine)
	if err != nil {
		return store.Run{}, err
	}

	if !opts.DryRun {
		lockDir := strings.TrimSpace(r.LockDir)
		if lockDir == "" && strings.TrimSpace(r.BisyncWorkdir) != "" {
			lockDir = filepath.Join(filepath.Dir(r.BisyncWorkdir), "locks")
		}
		if lockDir == "" {
			lockDir = filepath.Join(os.TempDir(), "novasync-locks")
		}
		lock, lErr := acquireJobLock(lockDir, job.ID)
		if lErr != nil {
			return store.Run{}, lErr
		}
		defer lock.release()
	}

	run, err := r.Store.CreateRun(store.Run{
		JobID:   job.ID,
		Trigger: trigger,
		Status:  store.StatusRunning,
	})
	if err != nil {
		return store.Run{}, err
	}

	eventHandler := func(ev ProgressEvent) {
		if shouldPersistEvent(ev) {
			_, _ = r.Store.AddRunEvent(store.RunEvent{
				RunID:   run.ID,
				TS:      ev.Time.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
				Level:   ev.Level,
				Action:  ev.Action,
				RelPath: ev.RelPath,
				Detail:  ev.Detail,
			})
		}
		if onEvent != nil {
			onEvent(ev)
		}
	}

	bisyncWorkdir := ""
	if strings.TrimSpace(r.BisyncWorkdir) != "" {
		bisyncWorkdir = filepath.Join(r.BisyncWorkdir, job.ID)
	}

	res, runErr := adapter.Run(ctx, SyncRequest{
		Job:             job,
		Side1:           side1,
		Side2:           side2,
		DryRun:          opts.DryRun,
		BypassMaxDelete: opts.BypassMaxDelete,
		BisyncWorkdir:   bisyncWorkdir,
		OnEvent:         eventHandler,
	})

	finalStatus := store.StatusSuccess
	errSummary := res.ErrorSummary
	conflictCount := res.ConflictCount
	isDuplicateMaxDelete := false

	if runErr != nil {
		finalStatus = store.StatusFailed
		if errSummary == "" {
			errSummary = runErr.Error()
		}
		if errors.Is(runErr, ErrSafetyBrake) && !opts.DryRun {
			if created := r.recordMaxDeleteConflict(job.ID, run.ID, errSummary); created {
				conflictCount = 1
			} else {
				isDuplicateMaxDelete = true
			}
		}
	} else if !opts.DryRun && job.Mode == store.ModeBidirectional && job.PropagateDeletes {
		_ = r.Store.SetBisyncInitialized(job.ID, true)
		if job.ConflictPolicy == store.PolicyManual {
			var s1Root, s2Root string
			if isLocalFilesystemEndpoint(side1) {
				s1Root = joinLocalPath(side1.Connection.BasePath, side1.SubPath)
			}
			if isLocalFilesystemEndpoint(side2) {
				s2Root = joinLocalPath(side2.Connection.BasePath, side2.SubPath)
			}
			if s1Root != "" || s2Root != "" {
				if indexed, idxErr := conflicts.IndexConflicts(r.Store, job, run.ID, s1Root, s2Root); idxErr == nil && indexed > 0 {
					conflictCount = int64(indexed)
					finalStatus = store.StatusPartialConflicts
				}
			}
		}
	}

	finished, finishErr := r.Store.FinishRun(store.Run{
		ID:               run.ID,
		Status:           finalStatus,
		FilesTransferred: res.FilesTransferred,
		FilesDeleted:     res.FilesDeleted,
		BytesTransferred: res.BytesTransferred,
		ConflictCount:    conflictCount,
		ErrorSummary:     errSummary,
	})

	if !opts.DryRun {
		if pruned, pErr := r.Store.PruneJobHistory(job.ID, 500, 30*24*time.Hour); pErr == nil && pruned > 0 {
			_ = r.Store.Checkpoint()
		}
	}

	if r.Notifier != nil && job.NotifyOnError && !opts.DryRun && !isDuplicateMaxDelete {
		if runErr != nil {
			_ = r.Notifier.Notify(notify.Notification{
				Title: fmt.Sprintf("NovaSync: error en %s", job.Name),
				Body:  errSummary,
				JobID: job.ID,
				Level: "error",
			})
		} else if finalStatus == store.StatusPartialConflicts {
			_ = r.Notifier.Notify(notify.Notification{
				Title: fmt.Sprintf("NovaSync: conflictos en %s", job.Name),
				Body:  fmt.Sprintf("Se detectaron %d conflicto(s) pendiente(s) de resolución manual.", conflictCount),
				JobID: job.ID,
				Level: "warning",
			})
		}
	}

	if finishErr != nil {
		if runErr != nil {
			return run, fmt.Errorf("%w (also failed to update run record: %v)", runErr, finishErr)
		}
		return run, finishErr
	}
	return finished, runErr
}

func (r *Runner) recordMaxDeleteConflict(jobID, runID, detail string) bool {
	existing, err := r.Store.ListConflicts(jobID, store.ConflictPending)
	if err == nil {
		for _, c := range existing {
			if c.Kind == store.ConflictKindMaxDelete {
				return false
			}
		}
	}
	_, err = r.Store.CreateConflict(store.Conflict{
		JobID:   jobID,
		RunID:   runID,
		Kind:    store.ConflictKindMaxDelete,
		RelPath: "Freno de borrado masivo (--max-delete)",
		Detail:  detail,
		Status:  store.ConflictPending,
	})
	return err == nil
}

func (r *Runner) selectEngine(engineType store.EngineType) (Engine, error) {
	switch engineType {
	case "", store.EngineRclone:
		if r.Rclone == nil {
			return nil, fmt.Errorf("rclone adapter is not configured")
		}
		return r.Rclone, nil
	case store.EngineRobocopy:
		if r.Robocopy == nil {
			return nil, fmt.Errorf("robocopy adapter is not configured")
		}
		return r.Robocopy, nil
	default:
		return nil, fmt.Errorf("%w: unknown engine %q", ErrUnsupportedEngineConfig, engineType)
	}
}

func shouldPersistEvent(ev ProgressEvent) bool {
	switch ev.Action {
	case "copied", "deleted", "skipped_copy", "skipped_delete", "error", "stats", "summary", "dry_run_summary":
		return true
	default:
		return ev.Level == "error" || ev.Level == "warning"
	}
}
