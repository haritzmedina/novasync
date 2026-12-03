package scheduler

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"novasync/internal/store"
)

func decodeUTF16LE(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		b = b[2:]
	}
	u16 := make([]uint16, len(b)/2)
	for i := range u16 {
		u16[i] = uint16(b[i*2]) | uint16(b[i*2+1])<<8
	}
	return string(utf16.Decode(u16))
}

func TestParseScheduleLegacyAndMultiTrigger(t *testing.T) {
	// Empty / manual
	for _, raw := range []string{"", "none", "manual"} {
		s, err := ParseSchedule(raw)
		if err != nil || !s.IsManual() || s.String() != "" {
			t.Fatalf("ParseSchedule(%q) = (%+v, %v), want manual", raw, s, err)
		}
	}

	// Legacy strings stay backward compatible
	sMin, err := ParseSchedule("every:15m")
	if err != nil || len(sMin.Triggers) != 1 || sMin.Triggers[0].Kind != TriggerIntervalMinutes || sMin.Triggers[0].Interval != 15 {
		t.Fatalf("legacy every:15m mismatch: %+v err=%v", sMin, err)
	}
	sHr, err := ParseSchedule("every:4h")
	if err != nil || len(sHr.Triggers) != 1 || sHr.Triggers[0].Kind != TriggerIntervalHours || sHr.Triggers[0].Interval != 4 {
		t.Fatalf("legacy every:4h mismatch: %+v err=%v", sHr, err)
	}
	sDaily, err := ParseSchedule("daily:03:30")
	if err != nil || len(sDaily.Triggers) != 1 || sDaily.Triggers[0].Kind != TriggerDaily || sDaily.Triggers[0].StartTime != "03:30" {
		t.Fatalf("legacy daily mismatch: %+v err=%v", sDaily, err)
	}

	// Multi-trigger JSON round-trip with normalization
	orig := Schedule{
		Triggers: []Trigger{
			{Kind: TriggerLogon, DelaySeconds: 30},
			{Kind: TriggerIntervalMinutes, Interval: 7, StartTime: "8:5"},
			{Kind: TriggerWeekly, StartTime: "22:30", DaysOfWeek: []string{"fri", "mon", "fri"}},
		},
	}
	if err := orig.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if orig.Triggers[1].StartTime != "08:05" {
		t.Fatalf("expected normalized 08:05, got %q", orig.Triggers[1].StartTime)
	}
	if !slices.Equal(orig.Triggers[2].DaysOfWeek, []string{"mon", "fri"}) {
		t.Fatalf("expected sorted deduplicated weekdays [mon fri], got %v", orig.Triggers[2].DaysOfWeek)
	}

	parsed, err := ParseSchedule(orig.String())
	if err != nil || len(parsed.Triggers) != 3 {
		t.Fatalf("round-trip ParseSchedule failed: %+v err=%v", parsed, err)
	}

	for _, bad := range []string{"every:0m", "every:25h", "daily:25:00", "cron:* * * * *", `{"triggers":[{"kind":"weekly","start_time":"10:00"}]}`} {
		if _, err := ParseSchedule(bad); err == nil {
			t.Fatalf("expected error for invalid schedule %q", bad)
		}
	}
}

func TestBuildTaskXMLMultiTriggerUTF16LE(t *testing.T) {
	job := store.Job{
		ID:      "job-123",
		Name:    "Música NAS",
		Enabled: true,
	}

	sched := Schedule{
		Triggers: []Trigger{
			{Kind: TriggerLogon, DelaySeconds: 45},
			{Kind: TriggerBoot, DelaySeconds: 15},
			{Kind: TriggerIntervalMinutes, Interval: 7, StartTime: "08:15"},
			{Kind: TriggerIntervalHours, Interval: 3, StartTime: "09:00"},
			{Kind: TriggerDaily, StartTime: "02:30"},
			{Kind: TriggerWeekly, StartTime: "21:45", DaysOfWeek: []string{"mon", "wed", "fri"}},
		},
	}

	xmlBytes, err := BuildTaskXML(job, sched, `C:\Program Files\NovaSync\novasync-cli.exe`, `C:\Data\novasync.db`)
	if err != nil {
		t.Fatalf("BuildTaskXML: %v", err)
	}
	if len(xmlBytes) < 2 || xmlBytes[0] != 0xFF || xmlBytes[1] != 0xFE {
		t.Fatalf("expected UTF-16LE BOM")
	}
	txt := decodeUTF16LE(xmlBytes)
	for _, want := range []string{
		`<LogonTrigger>`,
		`<Delay>PT45S</Delay>`,
		`<BootTrigger>`,
		`<Delay>PT15S</Delay>`,
		`<Interval>PT7M</Interval>`,
		`<Duration>P1D</Duration>`,
		`T08:15:00</StartBoundary>`,
		`<Interval>PT3H</Interval>`,
		`T09:00:00</StartBoundary>`,
		`T02:30:00</StartBoundary>`,
		`<ScheduleByWeek>`,
		`<Monday />`,
		`<Wednesday />`,
		`<Friday />`,
		`T21:45:00</StartBoundary>`,
		`<LogonType>InteractiveToken</LogonType>`,
		`<StartWhenAvailable>false</StartWhenAvailable>`,
		`<Hidden>false</Hidden>`,
		`<Command>C:\Program Files\NovaSync\novasync-cli.exe</Command>`,
		`--db &#34;C:\Data\novasync.db&#34; run --job job-123 --trigger scheduled`,
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("expected XML to contain %q, got:\n%s", want, txt)
		}
	}
}

func TestListAllSmoke(t *testing.T) {
	m := NewManager("", "")
	tasks, err := m.ListAll(context.Background())
	if err != nil {
		t.Fatalf("ListAll via Task Scheduler COM failed: %v", err)
	}
	if tasks == nil {
		t.Fatalf("expected non-nil task map")
	}
}

func TestTaskSchedulerCOMLifecycle(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only COM Task Scheduler test")
	}
	tmpCLI := filepath.Join(t.TempDir(), "novasync-cli.exe")
	if err := os.WriteFile(tmpCLI, []byte("stub"), 0o600); err != nil {
		t.Fatalf("write stub cli: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "novasync.db")
	m := NewManager(tmpCLI, dbPath)

	testJobID := "novasync-test-com-lifecycle"
	t.Cleanup(func() { _ = m.DeleteJob(context.Background(), testJobID) })

	sched := Schedule{
		Triggers: []Trigger{
			{Kind: TriggerIntervalMinutes, Interval: 15, StartTime: "00:00"},
		},
	}
	job := store.Job{
		ID:                     testJobID,
		Name:                   "NovaSync COM Lifecycle Test",
		Enabled:                true,
		ScheduleCronOrInterval: sched.String(),
	}

	ctx := context.Background()
	if err := m.SyncJob(ctx, job); err != nil {
		t.Fatalf("SyncJob failed: %v", err)
	}
	st, err := m.QueryJob(ctx, testJobID)
	if err != nil {
		t.Fatalf("QueryJob after SyncJob failed: %v", err)
	}
	if !st.Exists || !st.Enabled {
		t.Fatalf("expected Exists=true & Enabled=true, got %+v", st)
	}

	if err := m.DeleteJob(ctx, testJobID); err != nil {
		t.Fatalf("DeleteJob failed: %v", err)
	}
	after, err := m.QueryJob(ctx, testJobID)
	if err != nil {
		t.Fatalf("QueryJob after DeleteJob failed: %v", err)
	}
	if after.Exists {
		t.Fatalf("expected task deleted, still got %+v", after)
	}
}

func TestTaskShortNameAndExtractJobID(t *testing.T) {
	job := store.Job{ID: "2c1dae68-de33-4381-bc63-9ea76a5067d7", Name: `SMB: Musica / EPlayer*Nova`}
	short := TaskShortName(job)
	if short != "SMB Musica EPlayer Nova - 2c1dae68-de33-4381-bc63-9ea76a5067d7" {
		t.Fatalf("unexpected TaskShortName: %q", short)
	}
	if got := extractJobID(short); got != job.ID {
		t.Fatalf("extractJobID(%q) = %q, want %q", short, got, job.ID)
	}
	if got := extractJobID(job.ID); got != job.ID {
		t.Fatalf("legacy extractJobID = %q, want %q", got, job.ID)
	}
}
