package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultPathsAndBisyncWorkdir(t *testing.T) {
	customDB := filepath.Join(t.TempDir(), "custom", "novasync.db")
	t.Setenv("NOVASYNC_DB", customDB)
	if got := DefaultDBPath(); got != customDB {
		t.Fatalf("DefaultDBPath with NOVASYNC_DB=%q: got %q", customDB, got)
	}

	gotWorkdir := DefaultBisyncWorkdir("job-abc")
	wantWorkdir := filepath.Join(filepath.Dir(customDB), "bisync", "job-abc")
	if gotWorkdir != wantWorkdir {
		t.Fatalf("DefaultBisyncWorkdir: got %q, want %q", gotWorkdir, wantWorkdir)
	}

	t.Setenv("NOVASYNC_DB", "")
	homeDir := t.TempDir()
	localApp := t.TempDir()
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("LOCALAPPDATA", localApp)

	// Seed legacy %LOCALAPPDATA%\NovaSync data to verify transparent migration.
	legacyDir := filepath.Join(localApp, "NovaSync")
	legacyBisync := filepath.Join(legacyDir, "bisync", "job1")
	if err := os.MkdirAll(legacyBisync, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "novasync.db"), []byte("legacy-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyBisync, "state.path1.lst"), []byte("entry"), 0o600); err != nil {
		t.Fatal(err)
	}

	wantDefault := filepath.Join(homeDir, ".novasync", "novasync.db")
	if got := DefaultDBPath(); got != wantDefault {
		t.Fatalf("DefaultDBPath with USERPROFILE=%q: got %q, want %q", homeDir, got, wantDefault)
	}
	gotDB, err := os.ReadFile(wantDefault)
	if err != nil || string(gotDB) != "legacy-db" {
		t.Fatalf("expected migrated DB at %q, got %q err=%v", wantDefault, string(gotDB), err)
	}
	gotLst, err := os.ReadFile(filepath.Join(homeDir, ".novasync", "bisync", "job1", "state.path1.lst"))
	if err != nil || string(gotLst) != "entry" {
		t.Fatalf("expected migrated bisync listing, got %q err=%v", string(gotLst), err)
	}
}

func TestResolveBinariesWithTempOverrides(t *testing.T) {
	dir := t.TempDir()
	fakeRclone := filepath.Join(dir, "rclone.exe")
	fakeRobocopy := filepath.Join(dir, "robocopy.exe")
	fakeCLI := filepath.Join(dir, "novasync-cli.exe")
	fakeRunner := filepath.Join(dir, "novasync.exe")

	for _, p := range []string{fakeRclone, fakeRobocopy, fakeCLI, fakeRunner} {
		if err := os.WriteFile(p, []byte("stub"), 0o600); err != nil {
			t.Fatalf("write stub %q: %v", p, err)
		}
	}

	if got, err := ResolveRclonePath(fakeRclone); err != nil || got != fakeRclone {
		t.Fatalf("ResolveRclonePath(override) = (%q, %v)", got, err)
	}
	t.Setenv("NOVASYNC_RCLONE", fakeRclone)
	if got, err := ResolveRclonePath(""); err != nil || got != fakeRclone {
		t.Fatalf("ResolveRclonePath(env) = (%q, %v)", got, err)
	}
	if _, err := ResolveRclonePath(filepath.Join(dir, "missing.exe")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected missing override error, got %v", err)
	}

	if got, err := ResolveRobocopyPath(fakeRobocopy); err != nil || got != fakeRobocopy {
		t.Fatalf("ResolveRobocopyPath(override) = (%q, %v)", got, err)
	}
	if got, err := ResolveCLIPath(fakeCLI); err != nil || got != fakeCLI {
		t.Fatalf("ResolveCLIPath(override) = (%q, %v)", got, err)
	}
	if got, err := ResolveRunnerPath(fakeRunner); err != nil || got != fakeRunner {
		t.Fatalf("ResolveRunnerPath(override) = (%q, %v)", got, err)
	}
}
