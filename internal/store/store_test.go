package store

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "nested", "novasync.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", dbPath, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, dbPath
}

func TestMigrationsIdempotent(t *testing.T) {
	st, dbPath := openTestStore(t)
	if err := st.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("re-open failed: %v", err)
	}
	defer st2.Close()

	var count int
	if err := st2.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if count != len(migrations) {
		t.Fatalf("expected %d migrations, got %d", len(migrations), count)
	}
}

func TestConnectionsJobsRunsConflictsCRUDAndCascade(t *testing.T) {
	st, _ := openTestStore(t)

	secretBlob := []byte{1, 2, 3, 4, 5}
	c1, err := st.CreateConnection(Connection{
		Name:        "local-src",
		Type:        ConnLocal,
		BasePath:    `C:\Temp\Src`,
		SecretDPAPI: secretBlob,
	})
	if err != nil {
		t.Fatalf("CreateConnection c1: %v", err)
	}
	c2, err := st.CreateConnection(Connection{
		Name:     "nas-smb",
		Type:     ConnSMB,
		Host:     "nas.local",
		Port:     445,
		Username: "syncuser",
		BasePath: "music",
	})
	if err != nil {
		t.Fatalf("CreateConnection c2: %v", err)
	}

	gotC1, err := st.ResolveConnection("local-src")
	if err != nil {
		t.Fatalf("ResolveConnection: %v", err)
	}
	if !bytes.Equal(gotC1.SecretDPAPI, secretBlob) {
		t.Fatalf("SecretDPAPI mismatch: got %v, want %v", gotC1.SecretDPAPI, secretBlob)
	}

	listC, err := st.ListConnections()
	if err != nil || len(listC) != 2 {
		t.Fatalf("ListConnections got %d, err=%v", len(listC), err)
	}

	// Foreign key prevents creating job with missing connection.
	if _, err := st.CreateJob(Job{
		Name:        "bad-job",
		Side1ConnID: "nonexistent",
		Side2ConnID: c2.ID,
		Engine:      EngineRclone,
		Mode:        ModeUnidirectional1To2,
	}); err == nil {
		t.Fatalf("expected FK failure creating job with missing connection")
	}

	job, err := st.CreateJob(Job{
		Name:             "music-sync",
		Side1ConnID:      c1.ID,
		Side2ConnID:      c2.ID,
		Engine:           EngineRclone,
		Mode:             ModeUnidirectional1To2,
		PropagateDeletes: true,
		ConflictPolicy:   PolicyManual,
		MaxDeletePct:     25,
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	if err := st.SetBisyncInitialized(job.ID, true); err != nil {
		t.Fatalf("SetBisyncInitialized: %v", err)
	}
	gotJob, err := st.ResolveJob("music-sync")
	if err != nil || !gotJob.BisyncInitialized {
		t.Fatalf("ResolveJob got %+v, err=%v", gotJob, err)
	}

	run, err := st.CreateRun(Run{
		JobID:   job.ID,
		Trigger: TriggerManual,
		Status:  StatusRunning,
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, err := st.AddRunEvent(RunEvent{
		RunID:   run.ID,
		Level:   "info",
		Action:  "copied",
		RelPath: "track.flac",
		Detail:  "Copied",
	}); err != nil {
		t.Fatalf("AddRunEvent: %v", err)
	}
	finished, err := st.FinishRun(Run{
		ID:               run.ID,
		Status:           StatusSuccess,
		FilesTransferred: 1,
		BytesTransferred: 1024,
	})
	if err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	if finished.Status != StatusSuccess || finished.FilesTransferred != 1 {
		t.Fatalf("unexpected finished run: %+v", finished)
	}

	failRun, err := st.CreateRun(Run{JobID: job.ID, Trigger: TriggerScheduled, Status: StatusFailed, ErrorSummary: "boom"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AcknowledgeRun(failRun.ID); err != nil {
		t.Fatalf("AcknowledgeRun: %v", err)
	}
	gotFail, _ := st.GetRun(failRun.ID)
	if !gotFail.Acknowledged {
		t.Fatalf("expected Acknowledged=true")
	}

	conflict, err := st.CreateConflict(Conflict{
		JobID:     job.ID,
		RunID:     run.ID,
		Kind:      ConflictKindMaxDelete,
		RelPath:   "Freno de borrado masivo",
		Detail:    "Se superarían los borrados permitidos",
		Side1Path: "notes.txt.conflict1",
		Side2Path: "notes.txt.conflict2",
	})
	if err != nil {
		t.Fatalf("CreateConflict: %v", err)
	}
	gotConf, err := st.GetConflict(conflict.ID)
	if err != nil || gotConf.Kind != ConflictKindMaxDelete || gotConf.Detail == "" {
		t.Fatalf("GetConflict mismatch: %+v err=%v", gotConf, err)
	}
	if err := st.ResolveConflict(conflict.ID, ConflictResolvedForceDelete); err != nil {
		t.Fatalf("ResolveConflict: %v", err)
	}

	// Deleting job cascades to runs, run_events, and conflicts.
	if err := st.DeleteJob(job.ID); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	if _, err := st.GetRun(run.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected run to be cascade-deleted, got err=%v", err)
	}
	events, err := st.ListRunEvents(run.ID, 10)
	if err != nil || len(events) != 0 {
		t.Fatalf("expected 0 run_events after cascade delete, got %d (err=%v)", len(events), err)
	}
	conflicts, err := st.ListConflicts(job.ID, "")
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("expected 0 conflicts after cascade delete, got %d (err=%v)", len(conflicts), err)
	}
}

func TestPruneJobHistoryAndCheckpoint(t *testing.T) {
	st, _ := openTestStore(t)

	c1, _ := st.CreateConnection(Connection{Name: "src", Type: ConnLocal, BasePath: `C:\A`})
	c2, _ := st.CreateConnection(Connection{Name: "dst", Type: ConnLocal, BasePath: `C:\B`})
	job, err := st.CreateJob(Job{
		Name:        "prune-job",
		Side1ConnID: c1.ID,
		Side2ConnID: c2.ID,
		Engine:      EngineRclone,
		Mode:        ModeUnidirectional1To2,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	now := time.Now().UTC()
	var oldConflictRunID string
	for i := 0; i < 8; i++ {
		started := now.Add(-time.Duration(10-i) * time.Minute).Format(time.RFC3339Nano)
		if i == 0 || i == 1 {
			started = now.Add(-45 * 24 * time.Hour).Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano)
		}
		r, err := st.CreateRun(Run{
			JobID:     job.ID,
			Trigger:   TriggerScheduled,
			Status:    StatusSuccess,
			StartedAt: started,
		})
		if err != nil {
			t.Fatalf("CreateRun #%d: %v", i, err)
		}
		_, _ = st.AddRunEvent(RunEvent{RunID: r.ID, Level: "info", Action: "stats", Detail: fmt.Sprintf("run-%d", i)})
		if i == 0 {
			oldConflictRunID = r.ID
		}
	}

	// Attach a pending conflict to the oldest run so retention must preserve it.
	if _, err := st.CreateConflict(Conflict{
		JobID:   job.ID,
		RunID:   oldConflictRunID,
		Kind:    ConflictKindFile,
		RelPath: "keep-me.txt",
		Status:  ConflictPending,
	}); err != nil {
		t.Fatalf("CreateConflict: %v", err)
	}

	// Keep an active running row which must never be pruned.
	activeRun, err := st.CreateRun(Run{
		JobID:     job.ID,
		Trigger:   TriggerManual,
		Status:    StatusRunning,
		StartedAt: now.Add(-60 * 24 * time.Hour).Format(time.RFC3339Nano),
	})
	if err != nil {
		t.Fatalf("CreateRun active: %v", err)
	}

	deleted, err := st.PruneJobHistory(job.ID, 3, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("PruneJobHistory: %v", err)
	}
	if deleted != 4 {
		t.Fatalf("expected 4 deleted runs (1 expired + 3 excess), got %d", deleted)
	}

	remaining, err := st.ListRuns(job.ID, 50)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	// Remaining should be: 3 newest finished + 1 old pending-conflict run + 1 running = 5.
	if len(remaining) != 5 {
		t.Fatalf("expected 5 remaining runs, got %d", len(remaining))
	}
	if _, err := st.GetRun(oldConflictRunID); err != nil {
		t.Fatalf("expected conflict-linked run to survive pruning, got err=%v", err)
	}
	if _, err := st.GetRun(activeRun.ID); err != nil {
		t.Fatalf("expected running row to survive pruning, got err=%v", err)
	}
	if err := st.Checkpoint(); err != nil {
		t.Fatalf("Checkpoint failed: %v", err)
	}
}
