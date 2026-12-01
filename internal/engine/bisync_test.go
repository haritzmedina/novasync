package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"novasync/internal/conflicts"
	"novasync/internal/store"
)

func TestRcloneBisyncIncrementalAndConflictPolicies(t *testing.T) {
	rcBin := requireRcloneBinary(t)
	ctx := context.Background()

	t.Run("resync_two_way_and_max_delete", func(t *testing.T) {
		root := t.TempDir()
		dbPath := filepath.Join(root, "novasync.db")
		st, err := store.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		s1 := filepath.Join(root, "s1")
		s2 := filepath.Join(root, "s2")
		_ = os.MkdirAll(s1, 0o755)
		_ = os.MkdirAll(s2, 0o755)

		writeTestFile(t, filepath.Join(s1, "a.txt"), "alpha")
		writeTestFile(t, filepath.Join(s1, "b.txt"), "bravo")
		writeTestFile(t, filepath.Join(s1, "c.txt"), "charlie")
		writeTestFile(t, filepath.Join(s2, "d.txt"), "delta")

		c1, _ := st.CreateConnection(store.Connection{Name: "s1", Type: store.ConnLocal, BasePath: s1})
		c2, _ := st.CreateConnection(store.Connection{Name: "s2", Type: store.ConnLocal, BasePath: s2})
		job, err := st.CreateJob(store.Job{
			Name:             "bi-newer",
			Side1ConnID:      c1.ID,
			Side2ConnID:      c2.ID,
			Engine:           store.EngineRclone,
			Mode:             store.ModeBidirectional,
			PropagateDeletes: true,
			ConflictPolicy:   store.PolicyNewer,
			MaxDeletePct:     25,
			Enabled:          true,
		})
		if err != nil {
			t.Fatal(err)
		}

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.BisyncWorkdir = filepath.Join(root, "bisync_work")

		// 1. Initial --resync run initializes bisync state and merges both sides.
		run1, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if err != nil {
			t.Fatalf("initial bisync failed: %v", err)
		}
		if run1.Status != store.StatusSuccess {
			t.Fatalf("expected StatusSuccess, got %s", run1.Status)
		}
		gotJob, _ := st.GetJob(job.ID)
		if !gotJob.BisyncInitialized {
			t.Fatalf("expected BisyncInitialized=true after initial run")
		}
		for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
			if _, err := os.Stat(filepath.Join(s1, name)); err != nil {
				t.Fatalf("s1 missing %s: %v", name, err)
			}
			if _, err := os.Stat(filepath.Join(s2, name)); err != nil {
				t.Fatalf("s2 missing %s: %v", name, err)
			}
		}

		// 2. Incremental edit on both sides (new file on s1, new file on s2, delete 1 of 4 = 25% <= 25%).
		writeTestFile(t, filepath.Join(s1, "from1.txt"), "111")
		writeTestFile(t, filepath.Join(s2, "from2.txt"), "222")
		_ = os.Remove(filepath.Join(s2, "d.txt"))

		run2, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if err != nil || run2.Status != store.StatusSuccess {
			t.Fatalf("incremental bisync failed: %v (status=%s)", err, run2.Status)
		}
		if _, err := os.Stat(filepath.Join(s2, "from1.txt")); err != nil {
			t.Fatalf("expected from1.txt synced to s2")
		}
		if _, err := os.Stat(filepath.Join(s1, "from2.txt")); err != nil {
			t.Fatalf("expected from2.txt synced to s1")
		}
		if _, err := os.Stat(filepath.Join(s1, "d.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected d.txt deleted from s1")
		}

		// 3. Safety brake: delete 3 out of 5 files on s1 (60% > 25%) -> must abort with ErrSafetyBrake.
		_ = os.Remove(filepath.Join(s1, "a.txt"))
		_ = os.Remove(filepath.Join(s1, "b.txt"))
		_ = os.Remove(filepath.Join(s1, "c.txt"))
		_, brakeErr := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if !errors.Is(brakeErr, ErrSafetyBrake) {
			t.Fatalf("expected ErrSafetyBrake on bisync >25%% deletes, got %v", brakeErr)
		}
		for _, keep := range []string{"a.txt", "b.txt", "c.txt"} {
			if _, err := os.Stat(filepath.Join(s2, keep)); err != nil {
				t.Fatalf("expected %s preserved on s2 after bisync safety brake", keep)
			}
		}
	})

	t.Run("manual_conflict_indexing_and_resolution", func(t *testing.T) {
		root := t.TempDir()
		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		s1 := filepath.Join(root, "s1")
		s2 := filepath.Join(root, "s2")
		_ = os.MkdirAll(s1, 0o755)
		_ = os.MkdirAll(s2, 0o755)
		writeTestFile(t, filepath.Join(s1, "keep1.txt"), "k1")
		writeTestFile(t, filepath.Join(s1, "keep2.txt"), "k2")
		writeTestFile(t, filepath.Join(s1, "shared.txt"), "base")

		c1, _ := st.CreateConnection(store.Connection{Name: "s1", Type: store.ConnLocal, BasePath: s1})
		c2, _ := st.CreateConnection(store.Connection{Name: "s2", Type: store.ConnLocal, BasePath: s2})
		job, _ := st.CreateJob(store.Job{
			Name:             "bi-manual",
			Side1ConnID:      c1.ID,
			Side2ConnID:      c2.ID,
			Engine:           store.EngineRclone,
			Mode:             store.ModeBidirectional,
			PropagateDeletes: true,
			ConflictPolicy:   store.PolicyManual,
			MaxDeletePct:     25,
			Enabled:          true,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.BisyncWorkdir = filepath.Join(root, "bisync_work")

		if _, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil); err != nil {
			t.Fatalf("initial resync failed: %v", err)
		}

		// Modify shared.txt differently on both sides with distinct timestamps.
		time.Sleep(50 * time.Millisecond)
		writeTestFile(t, filepath.Join(s1, "shared.txt"), "edit-from-side-1")
		time.Sleep(50 * time.Millisecond)
		writeTestFile(t, filepath.Join(s2, "shared.txt"), "edit-from-side-2-longer")

		run2, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if err != nil {
			t.Fatalf("conflict run failed: %v", err)
		}
		if run2.Status != store.StatusPartialConflicts || run2.ConflictCount != 1 {
			t.Fatalf("expected partial_conflicts with count=1, got status=%s count=%d", run2.Status, run2.ConflictCount)
		}

		pending, err := st.ListConflicts(job.ID, store.ConflictPending)
		if err != nil || len(pending) != 1 {
			t.Fatalf("expected 1 pending conflict, got %d (err=%v)", len(pending), err)
		}

		if err := conflicts.ResolveConflict(st, pending[0].ID, store.ConflictResolvedSide1, s1, s2); err != nil {
			t.Fatalf("ResolveConflict failed: %v", err)
		}
		b1, _ := os.ReadFile(filepath.Join(s1, "shared.txt"))
		b2, _ := os.ReadFile(filepath.Join(s2, "shared.txt"))
		if string(b1) != "edit-from-side-1" || string(b2) != "edit-from-side-1" {
			t.Fatalf("expected side1 promoted on both sides, got %q / %q", b1, b2)
		}
	})

	t.Run("bidirectional_no_delete_additive_copy", func(t *testing.T) {
		root := t.TempDir()
		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		s1 := filepath.Join(root, "s1")
		s2 := filepath.Join(root, "s2")
		_ = os.MkdirAll(s1, 0o755)
		_ = os.MkdirAll(s2, 0o755)
		writeTestFile(t, filepath.Join(s1, "only1.txt"), "from1")
		writeTestFile(t, filepath.Join(s2, "only2.txt"), "from2")

		c1, _ := st.CreateConnection(store.Connection{Name: "s1", Type: store.ConnLocal, BasePath: s1})
		c2, _ := st.CreateConnection(store.Connection{Name: "s2", Type: store.ConnLocal, BasePath: s2})
		job, _ := st.CreateJob(store.Job{
			Name:             "bi-additive",
			Side1ConnID:      c1.ID,
			Side2ConnID:      c2.ID,
			Engine:           store.EngineRclone,
			Mode:             store.ModeBidirectional,
			PropagateDeletes: false,
			ConflictPolicy:   store.PolicySide1,
			Enabled:          true,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		run, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if err != nil || run.Status != store.StatusSuccess {
			t.Fatalf("additive bidirectional copy failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(s1, "only2.txt")); err != nil {
			t.Fatalf("expected only2.txt copied to s1")
		}
		if _, err := os.Stat(filepath.Join(s2, "only1.txt")); err != nil {
			t.Fatalf("expected only1.txt copied to s2")
		}
	})

	t.Run("empty_folder_initial_resync_then_add_file", func(t *testing.T) {
		root := t.TempDir()
		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		s1 := filepath.Join(root, "s1")
		s2 := filepath.Join(root, "s2")
		_ = os.MkdirAll(s1, 0o755)
		_ = os.MkdirAll(s2, 0o755)

		c1, _ := st.CreateConnection(store.Connection{Name: "s1", Type: store.ConnLocal, BasePath: s1})
		c2, _ := st.CreateConnection(store.Connection{Name: "s2", Type: store.ConnLocal, BasePath: s2})
		job, _ := st.CreateJob(store.Job{
			Name:             "bi-empty",
			Side1ConnID:      c1.ID,
			Side2ConnID:      c2.ID,
			Engine:           store.EngineRclone,
			Mode:             store.ModeBidirectional,
			PropagateDeletes: true,
			ConflictPolicy:   store.PolicyManual,
			MaxDeletePct:     25,
			Enabled:          true,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.BisyncWorkdir = filepath.Join(root, "bisync_work")

		// Run 1 on two empty directories sets BisyncInitialized=true with 0-byte .lst files.
		if _, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil); err != nil {
			t.Fatalf("empty run 1 failed: %v", err)
		}

		// Add a file to s1 and run again — must NOT fail with "empty prior Path1 listing".
		writeTestFile(t, filepath.Join(s1, "nuevo.txt"), "hola")
		run2, err := runner.RunJob(ctx, job.ID, store.TriggerScheduled, false, nil)
		if err != nil || run2.Status != store.StatusSuccess {
			t.Fatalf("run 2 after empty baseline failed: %+v err=%v", run2, err)
		}
		if _, err := os.Stat(filepath.Join(s2, "nuevo.txt")); err != nil {
			t.Fatalf("expected nuevo.txt synced to s2: %v", err)
		}
	})

	t.Run("dry_run_after_changing_connection_basepath", func(t *testing.T) {
		root := t.TempDir()
		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		a1 := filepath.Join(root, "a1")
		b1 := filepath.Join(root, "b1")
		a2 := filepath.Join(root, "a2")
		b2 := filepath.Join(root, "b2")
		for _, d := range []string{a1, b1, a2, b2} {
			_ = os.MkdirAll(d, 0o755)
		}
		writeTestFile(t, filepath.Join(a1, "old1.txt"), "old1")
		writeTestFile(t, filepath.Join(a2, "newA.txt"), "newA")
		writeTestFile(t, filepath.Join(b2, "newB.txt"), "newB")

		c1, _ := st.CreateConnection(store.Connection{Name: "c1", Type: store.ConnLocal, BasePath: a1})
		c2, _ := st.CreateConnection(store.Connection{Name: "c2", Type: store.ConnLocal, BasePath: b1})
		job, _ := st.CreateJob(store.Job{
			Name:             "bi-retargeted",
			Side1ConnID:      c1.ID,
			Side2ConnID:      c2.ID,
			Engine:           store.EngineRclone,
			Mode:             store.ModeBidirectional,
			PropagateDeletes: true,
			ConflictPolicy:   store.PolicyManual,
			MaxDeletePct:     75,
			Enabled:          true,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.BisyncWorkdir = filepath.Join(root, "bisync_work")

		// Establish baseline for a1 <-> b1 so bisync_initialized = true.
		if _, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil); err != nil {
			t.Fatalf("initial run failed: %v", err)
		}

		// Retarget connections directly in store (simulating user editing connection paths without resetting job).
		c1.BasePath = a2
		c2.BasePath = b2
		if _, err := st.UpdateConnection(c1); err != nil {
			t.Fatal(err)
		}
		if _, err := st.UpdateConnection(c2); err != nil {
			t.Fatal(err)
		}

		// Dry-run against the new folders must auto-add --resync and succeed without touching files.
		dryRes, dryErr := runner.RunJob(ctx, job.ID, store.TriggerDryRun, true, nil)
		if dryErr != nil || dryRes.Status != store.StatusSuccess {
			t.Fatalf("expected dry-run after path change to succeed, got run=%+v err=%v", dryRes, dryErr)
		}
		if _, err := os.Stat(filepath.Join(b2, "newA.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry-run must not copy newA.txt into b2")
		}
		if _, err := os.Stat(filepath.Join(a2, "newB.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry-run must not copy newB.txt into a2")
		}
	})

	t.Run("subsecond_mtime_difference_skipped", func(t *testing.T) {
		root := t.TempDir()
		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		s1 := filepath.Join(root, "s1")
		s2 := filepath.Join(root, "s2")
		_ = os.MkdirAll(s1, 0o755)
		_ = os.MkdirAll(s2, 0o755)

		f1 := filepath.Join(s1, "track.mp3")
		f2 := filepath.Join(s2, "track.mp3")
		writeTestFile(t, f1, "same-size-audio")
		writeTestFile(t, f2, "same-size-audio")

		baseTime := time.Date(2025, 9, 10, 20, 45, 39, 0, time.UTC)
		_ = os.Chtimes(f1, baseTime.Add(600*time.Millisecond), baseTime.Add(600*time.Millisecond))
		_ = os.Chtimes(f2, baseTime, baseTime)

		c1, _ := st.CreateConnection(store.Connection{Name: "s1", Type: store.ConnLocal, BasePath: s1})
		c2, _ := st.CreateConnection(store.Connection{Name: "s2", Type: store.ConnLocal, BasePath: s2})
		job, _ := st.CreateJob(store.Job{
			Name:             "bi-subsecond",
			Side1ConnID:      c1.ID,
			Side2ConnID:      c2.ID,
			Engine:           store.EngineRclone,
			Mode:             store.ModeBidirectional,
			PropagateDeletes: true,
			ConflictPolicy:   store.PolicyManual,
			MaxDeletePct:     75,
			Enabled:          true,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.BisyncWorkdir = filepath.Join(root, "bisync_work")

		dryRes, dryErr := runner.RunJob(ctx, job.ID, store.TriggerDryRun, true, nil)
		if dryErr != nil || dryRes.Status != store.StatusSuccess {
			t.Fatalf("subsecond dry-run failed: run=%+v err=%v", dryRes, dryErr)
		}
		if dryRes.FilesTransferred != 0 || dryRes.FilesDeleted != 0 {
			t.Fatalf("expected 0 transfers/deletes for 600ms mtime diff, got transferred=%d deleted=%d", dryRes.FilesTransferred, dryRes.FilesDeleted)
		}
	})
}
