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
	localApp := t.TempDir()
	t.Setenv("LOCALAPPDATA", localApp)
	wantDefault := filepath.Join(localApp, "NovaSync", "novasync.db")
	if got := DefaultDBPath(); got != wantDefault {
		t.Fatalf("DefaultDBPath with LOCALAPPDATA=%q: got %q, want %q", localApp, got, wantDefault)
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
