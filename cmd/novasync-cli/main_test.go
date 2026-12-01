package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"novasync/internal/config"
	"novasync/internal/version"
)

func TestCLIEndToEndIsolatedTempDir(t *testing.T) {
	rcBin, err := config.ResolveRclonePath("")
	if err != nil {
		t.Skipf("rclone not available: %v", err)
	}

	root := t.TempDir()
	dbPath := filepath.Join(root, "novasync.db")
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello novasync"), 0o644); err != nil {
		t.Fatal(err)
	}

	execCLI := func(stdin string, args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		fullArgs := append([]string{"--db", dbPath, "--rclone", rcBin}, args...)
		code := runCLI(fullArgs, strings.NewReader(stdin), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	if code, out, errOut := execCLI("", "version"); code != exitOK || !strings.Contains(out, version.Version) {
		t.Fatalf("version failed code=%d out=%q err=%q", code, out, errOut)
	}

	if code, _, errOut := execCLI("", "conn", "add", "--name", "src", "--type", "local", "--base-path", srcDir); code != exitOK {
		t.Fatalf("conn add src failed code=%d err=%q", code, errOut)
	}
	if code, _, errOut := execCLI("secret-pass\n", "conn", "add", "--name", "dst", "--type", "local", "--base-path", dstDir, "--password-stdin"); code != exitOK {
		t.Fatalf("conn add dst failed code=%d err=%q", code, errOut)
	}
	if code, out, errOut := execCLI("", "conn", "test", "src"); code != exitOK || !strings.Contains(out, "OK") {
		t.Fatalf("conn test src failed code=%d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := execCLI("", "job", "add", "--name", "sync1", "--side1", "src", "--side2", "dst", "--engine", "rclone", "--mode", "unidirectional_1to2"); code != exitOK {
		t.Fatalf("job add failed code=%d err=%q", code, errOut)
	}

	// Dry-run first
	if code, out, errOut := execCLI("", "run", "--job", "sync1", "--dry-run"); code != exitOK || !strings.Contains(out, "status=success") {
		t.Fatalf("dry-run failed code=%d out=%q err=%q", code, out, errOut)
	}
	if _, statErr := os.Stat(filepath.Join(dstDir, "hello.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run should not write hello.txt")
	}

	// Real run
	if code, out, errOut := execCLI("", "run", "--job", "sync1"); code != exitOK || !strings.Contains(out, "transferred=1") {
		t.Fatalf("real run failed code=%d out=%q err=%q", code, out, errOut)
	}
	got, err := os.ReadFile(filepath.Join(dstDir, "hello.txt"))
	if err != nil || string(got) != "hello novasync" {
		t.Fatalf("expected synced file content, got %q err=%v", string(got), err)
	}

	// History check
	if code, out, errOut := execCLI("", "history", "--job", "sync1"); code != exitOK || !strings.Contains(out, "dry_run") || !strings.Contains(out, "manual") {
		t.Fatalf("history failed code=%d out=%q err=%q", code, out, errOut)
	}
}
