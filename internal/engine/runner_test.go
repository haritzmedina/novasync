package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"novasync/internal/crypto"
	"novasync/internal/notify"
	"novasync/internal/store"
)

type spyNotifier struct {
	items []notify.Notification
}

func (s *spyNotifier) Notify(n notify.Notification) error {
	s.items = append(s.items, n)
	return nil
}

func TestRunnerEndToEndWithStoreAndDPAPI(t *testing.T) {
	rcBin := requireRcloneBinary(t)
	rbBin := requireRobocopyBinary(t)

	root := t.TempDir()
	dbPath := filepath.Join(root, "novasync.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)
	writeTestFile(t, filepath.Join(srcDir, "song.flac"), "flac-data-123456")

	// Encrypt dummy secret with DPAPI to verify Runner decrypts secret blobs cleanly.
	blob, err := crypto.EncryptJSON(store.ConnectionSecret{Password: "unused-local-secret"})
	if err != nil {
		t.Fatalf("EncryptJSON: %v", err)
	}

	c1, err := st.CreateConnection(store.Connection{
		Name:        "local-a",
		Type:        store.ConnLocal,
		BasePath:    srcDir,
		SecretDPAPI: blob,
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := st.CreateConnection(store.Connection{
		Name:     "local-b",
		Type:     store.ConnLocal,
		BasePath: dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	jobRclone, err := st.CreateJob(store.Job{
		Name:             "rclone-e2e",
		Side1ConnID:      c1.ID,
		Side2ConnID:      c2.ID,
		Engine:           store.EngineRclone,
		Mode:             store.ModeUnidirectional1To2,
		PropagateDeletes: true,
		MaxDeletePct:     25,
		Enabled:          true,
	})
	if err != nil {
		t.Fatal(err)
	}

	runner := NewRunner(st, NewRcloneAdapter(rcBin), NewRobocopyAdapter(rbBin))
	ctx := context.Background()

	if err := runner.TestConnection(ctx, "local-a"); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}

	dryRun, err := runner.RunJob(ctx, jobRclone.Name, store.TriggerManual, true, nil)
	if err != nil {
		t.Fatalf("RunJob dry-run: %v", err)
	}
	if dryRun.Trigger != store.TriggerDryRun || dryRun.Status != store.StatusSuccess || dryRun.FilesTransferred != 1 {
		t.Fatalf("unexpected dryRun record: %+v", dryRun)
	}

	realRun, err := runner.RunJob(ctx, jobRclone.ID, store.TriggerScheduled, false, nil)
	if err != nil {
		t.Fatalf("RunJob real: %v", err)
	}
	if realRun.Status != store.StatusSuccess || realRun.FilesTransferred != 1 {
		t.Fatalf("unexpected realRun record: %+v", realRun)
	}

	events, err := st.ListRunEvents(realRun.ID, 50)
	if err != nil || len(events) == 0 {
		t.Fatalf("expected persisted run_events, got %d (err=%v)", len(events), err)
	}

	// Verify robocopy job also executes and persists summary via Runner.
	writeTestFile(t, filepath.Join(srcDir, "song2.flac"), "more-data")
	jobRobo, err := st.CreateJob(store.Job{
		Name:             "robo-e2e",
		Side1ConnID:      c1.ID,
		Side2ConnID:      c2.ID,
		Engine:           store.EngineRobocopy,
		Mode:             store.ModeUnidirectional1To2,
		PropagateDeletes: false,
		MaxDeletePct:     25,
		Enabled:          true,
	})
	if err != nil {
		t.Fatal(err)
	}
	roboRun, err := runner.RunJob(ctx, jobRobo.Name, store.TriggerManual, false, nil)
	if err != nil {
		t.Fatalf("RunJob robocopy: %v", err)
	}
	if roboRun.Status != store.StatusSuccess || roboRun.FilesTransferred != 1 {
		t.Fatalf("unexpected roboRun record: %+v", roboRun)
	}

	// Verify safety brake records ConflictKindMaxDelete, sends notification when NotifyOnError=true,
	// rejects scheduled bypass, and allows manual bypass.
	spy := &spyNotifier{}
	runner.Notifier = spy

	writeTestFile(t, filepath.Join(srcDir, "extra1.txt"), "1")
	writeTestFile(t, filepath.Join(srcDir, "extra2.txt"), "2")
	jobSafe, err := st.CreateJob(store.Job{
		Name:             "safe-job",
		Side1ConnID:      c1.ID,
		Side2ConnID:      c2.ID,
		Engine:           store.EngineRclone,
		Mode:             store.ModeUnidirectional1To2,
		PropagateDeletes: true,
		MaxDeletePct:     25,
		Enabled:          true,
		NotifyOnError:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunJob(ctx, jobSafe.ID, store.TriggerManual, false, nil); err != nil {
		t.Fatal(err)
	}

	// Remove 3 of 4 files in src (75% > 25%) -> must fail with ErrSafetyBrake and create conflict.
	_ = os.Remove(filepath.Join(srcDir, "song.flac"))
	_ = os.Remove(filepath.Join(srcDir, "extra1.txt"))
	_ = os.Remove(filepath.Join(srcDir, "extra2.txt"))

	blockedRun, brakeErr := runner.RunJob(ctx, jobSafe.ID, store.TriggerScheduled, false, nil)
	if !errors.Is(brakeErr, ErrSafetyBrake) {
		t.Fatalf("expected ErrSafetyBrake, got %v", brakeErr)
	}
	if blockedRun.ConflictCount != 1 {
		t.Fatalf("expected ConflictCount=1, got %d", blockedRun.ConflictCount)
	}
	if len(spy.items) != 1 || spy.items[0].Level != "error" {
		t.Fatalf("expected 1 error notification, got %+v", spy.items)
	}

	pending, err := st.ListConflicts(jobSafe.ID, store.ConflictPending)
	if err != nil || len(pending) != 1 || pending[0].Kind != store.ConflictKindMaxDelete {
		t.Fatalf("expected 1 max_delete_blocked pending conflict, got %+v err=%v", pending, err)
	}

	// Second scheduled hit while max_delete_blocked is already pending must NOT spam notifications.
	if _, err := runner.RunJob(ctx, jobSafe.ID, store.TriggerScheduled, false, nil); !errors.Is(err, ErrSafetyBrake) {
		t.Fatalf("expected ErrSafetyBrake on repeat run, got %v", err)
	}
	if len(spy.items) != 1 {
		t.Fatalf("expected no duplicate toast notification while max_delete_blocked is pending, got %d", len(spy.items))
	}

	// Scheduled bypass MUST be rejected.
	if _, err := runner.RunJobWithOptions(ctx, jobSafe.ID, RunOptions{
		Trigger:         store.TriggerScheduled,
		BypassMaxDelete: true,
	}, nil); err == nil {
		t.Fatalf("expected BypassMaxDelete on scheduled trigger to be rejected")
	}

	// Manual bypass succeeds and performs the deletions.
	manualRes, err := runner.RunJobWithOptions(ctx, jobSafe.ID, RunOptions{
		Trigger:         store.TriggerManual,
		BypassMaxDelete: true,
	}, nil)
	if err != nil || manualRes.Status != store.StatusSuccess {
		t.Fatalf("manual bypass run failed: %+v err=%v", manualRes, err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "extra1.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected extra1.txt deleted after manual bypass")
	}

	// Disabled NotifyOnError must suppress Toast notification on errors.
	spy.items = nil
	jobSilent, _ := st.CreateJob(store.Job{
		Name:          "silent-job",
		Side1ConnID:   c1.ID,
		Side2ConnID:   c2.ID,
		Engine:        store.EngineRclone,
		Mode:          store.ModeUnidirectional1To2,
		Side1Path:     "missing-subfolder",
		NotifyOnError: false,
	})
	if _, err := runner.RunJob(ctx, jobSilent.ID, store.TriggerManual, false, nil); err == nil {
		t.Fatalf("expected pre-flight error on missing-subfolder")
	}
	if len(spy.items) != 0 {
		t.Fatalf("expected 0 notifications when NotifyOnError=false, got %+v", spy.items)
	}
}
