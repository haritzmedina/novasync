package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"novasync/internal/config"
	"novasync/internal/engine"
	"novasync/internal/scheduler"
	"novasync/internal/store"
)

func TestServiceConnectionsJobsAndSecretPreservation(t *testing.T) {
	rcBin, err := config.ResolveRclonePath("")
	if err != nil {
		t.Skipf("rclone not found: %v", err)
	}

	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	runner := engine.NewRunner(st, engine.NewRcloneAdapter(rcBin), nil)
	svc := NewService(st, runner, nil, filepath.Join(root, "app.db"), rcBin, "")

	// Create SMB connection with password -> verify DPAPI encrypted & secret not leaked in DTO.
	c1, err := svc.SaveConnection(SaveConnectionRequest{
		Name:     "nas",
		Type:     store.ConnSMB,
		Host:     "192.168.1.50",
		Port:     445,
		Username: "syncuser",
		Password: "secret-password",
		BasePath: "music",
		Extra:    store.ConnectionExtra{Domain: "WORKGROUP"},
	})
	if err != nil {
		t.Fatalf("SaveConnection create: %v", err)
	}
	if !c1.HasSecret {
		t.Fatalf("expected HasSecret=true")
	}

	// Edit host with blank password -> must preserve existing DPAPI secret.
	c1Updated, err := svc.SaveConnection(SaveConnectionRequest{
		ID:       c1.ID,
		Name:     "nas",
		Type:     store.ConnSMB,
		Host:     "192.168.1.51",
		Port:     445,
		Username: "syncuser",
		BasePath: "music",
		Extra:    store.ConnectionExtra{Domain: "WORKGROUP"},
	})
	if err != nil || !c1Updated.HasSecret || c1Updated.Host != "192.168.1.51" {
		t.Fatalf("SaveConnection update mismatch: %+v err=%v", c1Updated, err)
	}

	localDir := filepath.Join(root, "local")
	c2, err := svc.SaveConnection(SaveConnectionRequest{
		Name:     "local-dir",
		Type:     store.ConnLocal,
		BasePath: localDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	jobDTO, err := svc.SaveJob(SaveJobRequest{
		Name:             "nas-sync",
		Side1ConnID:      c2.ID,
		Side2ConnID:      c1.ID,
		Engine:           store.EngineRclone,
		Mode:             store.ModeBidirectional,
		PropagateDeletes: true,
		ConflictPolicy:   store.PolicyManual,
		MaxDeletePct:     25,
		Schedule:         "every:2h",
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("SaveJob: %v", err)
	}
	if jobDTO.ScheduleLabel != "Cada 2 h (desde 00:00)" {
		t.Fatalf("unexpected ScheduleLabel %q", jobDTO.ScheduleLabel)
	}

	// Update job with multiple triggers (logon + interval_minutes + weekly)
	jobMulti, err := svc.SaveJob(SaveJobRequest{
		ID:               jobDTO.ID,
		Name:             "nas-sync",
		Side1ConnID:      c2.ID,
		Side2ConnID:      c1.ID,
		Engine:           store.EngineRclone,
		Mode:             store.ModeBidirectional,
		PropagateDeletes: true,
		ConflictPolicy:   store.PolicyManual,
		MaxDeletePct:     25,
		Enabled:          true,
		Triggers: []scheduler.Trigger{
			{Kind: scheduler.TriggerLogon, DelaySeconds: 30},
			{Kind: scheduler.TriggerIntervalMinutes, Interval: 7, StartTime: "08:15"},
			{Kind: scheduler.TriggerWeekly, StartTime: "22:00", DaysOfWeek: []string{"mon", "fri"}},
		},
	})
	if err != nil || len(jobMulti.Triggers) != 3 {
		t.Fatalf("SaveJob multi-trigger failed: %+v err=%v", jobMulti, err)
	}

	// Clearing triggers sets job back to manual-only
	jobManual, err := svc.SaveJob(SaveJobRequest{
		ID:               jobDTO.ID,
		Name:             "nas-sync",
		Side1ConnID:      c2.ID,
		Side2ConnID:      c1.ID,
		Engine:           store.EngineRclone,
		Mode:             store.ModeBidirectional,
		PropagateDeletes: true,
		ConflictPolicy:   store.PolicyManual,
		MaxDeletePct:     25,
		Enabled:          true,
		Triggers:         []scheduler.Trigger{},
	})
	if err != nil || len(jobManual.Triggers) != 0 || jobManual.ScheduleLabel != "Solo manual" {
		t.Fatalf("SaveJob manual failed: %+v err=%v", jobManual, err)
	}

	// Restore scheduled trigger so dashboard count test below stays 1
	jobDTO, err = svc.SaveJob(SaveJobRequest{
		ID:               jobDTO.ID,
		Name:             "nas-sync",
		Side1ConnID:      c2.ID,
		Side2ConnID:      c1.ID,
		Engine:           store.EngineRclone,
		Mode:             store.ModeBidirectional,
		PropagateDeletes: true,
		ConflictPolicy:   store.PolicyManual,
		MaxDeletePct:     25,
		Schedule:         "every:2h",
		Enabled:          true,
	})
	if err != nil {
		t.Fatal(err)
	}

	dash, err := svc.GetDashboard()
	if err != nil || dash.ConnectionCount != 2 || dash.JobCount != 1 || dash.ScheduledCount != 1 {
		t.Fatalf("GetDashboard mismatch: %+v err=%v", dash, err)
	}

	exported, err := svc.ExportConfig()
	if err != nil || strings.Contains(exported, "secret-password") {
		t.Fatalf("ExportConfig leaked secret or failed: %v", err)
	}

	// Verify BrowseConnection & BrowseConnectionDraft on isolated temp folders.
	_ = os.MkdirAll(filepath.Join(localDir, "Musica", "Rock"), 0o755)
	_ = os.MkdirAll(filepath.Join(localDir, "Fotos"), 0o755)

	savedDirs, err := svc.BrowseConnection(c2.ID, "")
	if err != nil || len(savedDirs) != 2 {
		t.Fatalf("BrowseConnection root = %+v, err=%v", savedDirs, err)
	}
	subDirs, err := svc.BrowseConnection(c2.ID, "Musica")
	if err != nil || len(subDirs) != 1 || subDirs[0].Path != "Musica/Rock" {
		t.Fatalf("BrowseConnection sub = %+v, err=%v", subDirs, err)
	}
	draftDirs, err := svc.BrowseConnectionDraft(SaveConnectionRequest{Type: store.ConnLocal}, localDir)
	if err != nil || len(draftDirs) != 2 {
		t.Fatalf("BrowseConnectionDraft = %+v, err=%v", draftDirs, err)
	}

	// Verify GetDataVersion changes and GetDashboard surfaces failed runs & errors.
	v1, err := svc.GetDataVersion()
	if err != nil || v1 == "" {
		t.Fatalf("GetDataVersion failed: %v", err)
	}
	failRun, _ := st.CreateRun(store.Run{JobID: jobDTO.ID, Trigger: store.TriggerScheduled, Status: store.StatusRunning})
	_, _ = st.FinishRun(store.Run{ID: failRun.ID, Status: store.StatusFailed, ErrorSummary: "red desconectada"})

	v2, err := svc.GetDataVersion()
	if err != nil || v2 == v1 {
		t.Fatalf("expected GetDataVersion to change after failed run: v1=%q v2=%q err=%v", v1, v2, err)
	}

	dashErr, err := svc.GetDashboard()
	if err != nil || dashErr.FailedJobsCount != 1 || len(dashErr.RecentErrors) != 1 {
		t.Fatalf("expected FailedJobsCount=1 & 1 RecentError, got %+v err=%v", dashErr, err)
	}

	// Acknowledge error clears it from Dashboard while preserving history
	if err := svc.AcknowledgeRunError(failRun.ID); err != nil {
		t.Fatalf("AcknowledgeRunError: %v", err)
	}
	dashAck, _ := svc.GetDashboard()
	if dashAck.FailedJobsCount != 0 || len(dashAck.RecentErrors) != 0 {
		t.Fatalf("expected 0 active errors after acknowledge, got %+v", dashAck)
	}

	// A new failed run followed by a successful run also clears active errors automatically
	failRun2, _ := st.CreateRun(store.Run{JobID: jobDTO.ID, Trigger: store.TriggerScheduled, Status: store.StatusRunning})
	_, _ = st.FinishRun(store.Run{ID: failRun2.ID, Status: store.StatusFailed, ErrorSummary: "err2"})
	okRun, _ := st.CreateRun(store.Run{
		JobID:     jobDTO.ID,
		Trigger:   store.TriggerScheduled,
		Status:    store.StatusRunning,
		StartedAt: time.Now().UTC().Add(time.Second).Format(time.RFC3339Nano),
	})
	_, _ = st.FinishRun(store.Run{ID: okRun.ID, Status: store.StatusSuccess})
	dashOk, _ := svc.GetDashboard()
	if dashOk.FailedJobsCount != 0 || len(dashOk.RecentErrors) != 0 {
		t.Fatalf("expected 0 active errors after subsequent success, got %+v", dashOk)
	}

	// Verify ResolveMaxDeleteConflict dismisses cleanly
	runRec, _ := st.CreateRun(store.Run{JobID: jobDTO.ID, Trigger: store.TriggerManual, Status: store.StatusFailed})
	mdConf, err := st.CreateConflict(store.Conflict{
		JobID:   jobDTO.ID,
		RunID:   runRec.ID,
		Kind:    store.ConflictKindMaxDelete,
		RelPath: "Freno de borrado masivo (--max-delete)",
		Detail:  "Se bloquearon 3 borrados",
		Status:  store.ConflictPending,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ResolveMaxDeleteConflict(mdConf.ID, false); err != nil {
		t.Fatalf("ResolveMaxDeleteConflict dismiss failed: %v", err)
	}
	rem, _ := st.ListConflicts(jobDTO.ID, store.ConflictPending)
	if len(rem) != 0 {
		t.Fatalf("expected 0 pending conflicts after dismiss, got %d", len(rem))
	}
}

func TestSaveConnectionResetsBisyncInitialized(t *testing.T) {
	rcBin, err := config.ResolveRclonePath("")
	if err != nil {
		t.Skipf("rclone not found: %v", err)
	}

	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := NewService(st, engine.NewRunner(st, engine.NewRcloneAdapter(rcBin), nil), nil, filepath.Join(root, "app.db"), rcBin, "")

	d1 := filepath.Join(root, "d1")
	d2 := filepath.Join(root, "d2")
	d3 := filepath.Join(root, "d3")
	d4 := filepath.Join(root, "d4")
	for _, d := range []string{d1, d2, d3, d4} {
		_ = os.MkdirAll(d, 0o755)
	}

	c1, _ := svc.SaveConnection(SaveConnectionRequest{Name: "c1", Type: store.ConnLocal, BasePath: d1})
	c2, _ := svc.SaveConnection(SaveConnectionRequest{Name: "c2", Type: store.ConnLocal, BasePath: d2})
	c3, _ := svc.SaveConnection(SaveConnectionRequest{Name: "c3", Type: store.ConnLocal, BasePath: d3})

	affected, _ := svc.SaveJob(SaveJobRequest{
		Name: "affected", Side1ConnID: c1.ID, Side2ConnID: c2.ID,
		Engine: store.EngineRclone, Mode: store.ModeBidirectional, PropagateDeletes: true,
		ConflictPolicy: store.PolicyManual, MaxDeletePct: 75, Enabled: true,
	})
	unaffected, _ := svc.SaveJob(SaveJobRequest{
		Name: "unaffected", Side1ConnID: c2.ID, Side2ConnID: c3.ID,
		Engine: store.EngineRclone, Mode: store.ModeBidirectional, PropagateDeletes: true,
		ConflictPolicy: store.PolicyManual, MaxDeletePct: 75, Enabled: true,
	})
	_ = st.SetBisyncInitialized(affected.ID, true)
	_ = st.SetBisyncInitialized(unaffected.ID, true)

	// Changing c1.BasePath must reset affected job but keep unaffected job initialized.
	if _, err := svc.SaveConnection(SaveConnectionRequest{
		ID: c1.ID, Name: "c1", Type: store.ConnLocal, BasePath: d4,
	}); err != nil {
		t.Fatalf("SaveConnection update: %v", err)
	}

	gotAff, _ := st.GetJob(affected.ID)
	gotUnaff, _ := st.GetJob(unaffected.ID)
	if gotAff.BisyncInitialized {
		t.Fatalf("expected affected job BisyncInitialized=false after BasePath change")
	}
	if !gotUnaff.BisyncInitialized {
		t.Fatalf("expected unaffected job BisyncInitialized=true")
	}
}
