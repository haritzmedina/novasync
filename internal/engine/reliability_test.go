package engine

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"novasync/internal/crypto"
	"novasync/internal/store"
)

func TestParseRcloneLogLineNormalizesInfoLevel(t *testing.T) {
	betaLine := `{"level":"warning","msg":"bisync is IN BETA. Don't use in production!","time":"2026-11-28T10:00:00Z"}`
	ev, _, ok := ParseRcloneLogLine(betaLine)
	if !ok {
		t.Fatalf("expected beta line to parse")
	}
	if ev.Level != "info" {
		t.Fatalf("expected bisync beta notice normalized to info, got %q", ev.Level)
	}

	statsLine := `{"level":"warning","msg":"Transferred: 0 B","stats":{"bytes":0,"transfers":0,"deletes":0,"errors":0,"checks":5,"elapsedTime":0.2}}`
	evStats, stats, ok := ParseRcloneLogLine(statsLine)
	if !ok || stats == nil {
		t.Fatalf("expected stats line to parse")
	}
	if evStats.Level != "info" || evStats.Action != "stats" {
		t.Fatalf("expected stats normalized to info/stats, got level=%q action=%q", evStats.Level, evStats.Action)
	}
}

func TestJobLockPreventsConcurrentRun(t *testing.T) {
	lockDir := t.TempDir()
	lock1, err := acquireJobLock(lockDir, "job-lock-1")
	if err != nil {
		t.Fatalf("first acquireJobLock failed: %v", err)
	}

	if _, err := acquireJobLock(lockDir, "job-lock-1"); !errors.Is(err, ErrJobAlreadyRunning) {
		lock1.release()
		t.Fatalf("expected ErrJobAlreadyRunning on second lock attempt, got %v", err)
	}

	lock1.release()

	lock2, err := acquireJobLock(lockDir, "job-lock-1")
	if err != nil {
		t.Fatalf("re-acquire after release failed: %v", err)
	}
	lock2.release()
}

func TestPreFlightAbortsOnUnreachableRemoteWithoutDeletingLocal(t *testing.T) {
	rclonePath := requireRcloneBinary(t)

	// Bind and close an ephemeral localhost port so connection fails fast without touching external hosts.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	st, _ := store.Open(filepath.Join(t.TempDir(), "novasync.db"))
	t.Cleanup(func() { _ = st.Close() })

	localDir := t.TempDir()
	keepFile := filepath.Join(localDir, "important.flac")
	if err := os.WriteFile(keepFile, []byte("precious-audio"), 0o600); err != nil {
		t.Fatalf("write local fixture: %v", err)
	}

	c1, err := st.CreateConnection(store.Connection{
		Name:     "local-src",
		Type:     store.ConnLocal,
		BasePath: localDir,
	})
	if err != nil {
		t.Fatalf("CreateConnection local: %v", err)
	}

	encSecret, err := crypto.EncryptJSON(store.ConnectionSecret{Password: "unused"})
	if err != nil {
		t.Fatalf("EncryptJSON: %v", err)
	}
	c2, err := st.CreateConnection(store.Connection{
		Name:        "dead-ftp",
		Type:        store.ConnFTP,
		Host:        "127.0.0.1",
		Port:        port,
		Username:    "nobody",
		BasePath:    "sync",
		SecretDPAPI: encSecret,
	})
	if err != nil {
		t.Fatalf("CreateConnection ftp: %v", err)
	}

	job, err := st.CreateJob(store.Job{
		Name:             "offline-abort-test",
		Side1ConnID:      c1.ID,
		Side2ConnID:      c2.ID,
		Engine:           store.EngineRclone,
		Mode:             store.ModeUnidirectional2To1,
		PropagateDeletes: true,
		MaxDeletePct:     75,
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	runner := NewRunner(st, NewRcloneAdapter(rclonePath), nil)
	runner.LockDir = t.TempDir()

	run, runErr := runner.RunJob(t.Context(), job.ID, store.TriggerScheduled, false, nil)
	if !errors.Is(runErr, ErrPreFlightFailed) {
		t.Fatalf("expected ErrPreFlightFailed, got run=%+v err=%v", run, runErr)
	}
	if run.Status != store.StatusFailed {
		t.Fatalf("expected failed run status, got %q", run.Status)
	}
	data, err := os.ReadFile(keepFile)
	if err != nil || string(data) != "precious-audio" {
		t.Fatalf("expected local file untouched after pre-flight abort, got data=%q err=%v", string(data), err)
	}
}
