package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"novasync/internal/config"
	"novasync/internal/store"
)

func requireRobocopyBinary(t *testing.T) string {
	t.Helper()
	p, err := config.ResolveRobocopyPath("")
	if err != nil {
		t.Skipf("robocopy binary not available: %v", err)
	}
	return p
}

func TestParseRobocopySummaryEnglishAndSpanish(t *testing.T) {
	english := `
               Total    Copied   Skipped  Mismatch    FAILED    Extras
    Dirs :         2         0         2         0         0         0
   Files :        10         3         7         0         1         2
   Bytes :     20480      4096     16384         0         0      1024
`
	copied, extras, bytesCopied, errs := ParseRobocopySummary(english)
	if copied != 3 || extras != 2 || bytesCopied != 4096 || errs != 1 {
		t.Fatalf("English parse mismatch: copied=%d extras=%d bytes=%d errs=%d", copied, extras, bytesCopied, errs)
	}

	spanish := `
               Total    Copiado   Omitido  No coinc.   ERROR    Extras
   Dirs. :         1         0         1         0         0         0
Archivos :         5         2         3         0         0         4
   Bytes :     10240      2048      8192         0         0       512
`
	copied, extras, bytesCopied, errs = ParseRobocopySummary(spanish)
	if copied != 2 || extras != 4 || bytesCopied != 2048 || errs != 0 {
		t.Fatalf("Spanish parse mismatch: copied=%d extras=%d bytes=%d errs=%d", copied, extras, bytesCopied, errs)
	}
}

func TestRobocopyIntegrationModesAndSafetyBrake(t *testing.T) {
	rbBin := requireRobocopyBinary(t)
	adapter := NewRobocopyAdapter(rbBin)
	ctx := context.Background()

	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	writeTestFile(t, filepath.Join(srcDir, "one.txt"), "111")
	writeTestFile(t, filepath.Join(srcDir, "two.txt"), "222")
	writeTestFile(t, filepath.Join(dstDir, "extra.txt"), "keep")

	req := func(propDel bool, maxDelPct int, dryRun bool) SyncRequest {
		return SyncRequest{
			Job: store.Job{
				Name:             "robo-job",
				Engine:           store.EngineRobocopy,
				Mode:             store.ModeUnidirectional1To2,
				PropagateDeletes: propDel,
				MaxDeletePct:     maxDelPct,
			},
			Side1:  EndpointSpec{Connection: store.Connection{Type: store.ConnLocal, BasePath: srcDir}},
			Side2:  EndpointSpec{Connection: store.Connection{Type: store.ConnLocal, BasePath: dstDir}},
			DryRun: dryRun,
		}
	}

	// 1. Dry-run (/L) must not copy one.txt or two.txt.
	if _, err := adapter.Run(ctx, req(false, 25, true)); err != nil {
		t.Fatalf("robocopy dry-run failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "one.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run should not copy one.txt")
	}

	// 2. /E mode copies files and preserves extra.txt.
	res, err := adapter.Run(ctx, req(false, 25, false))
	if err != nil {
		t.Fatalf("robocopy /E failed: %v", err)
	}
	if res.FilesTransferred != 2 {
		t.Fatalf("expected 2 transferred, got %d", res.FilesTransferred)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "extra.txt")); err != nil {
		t.Fatalf("expected extra.txt preserved in /E mode: %v", err)
	}

	// 3. /MIR mode deletes extra.txt when within 50% threshold (1 of 3 = 33%).
	mirRes, err := adapter.Run(ctx, req(true, 50, false))
	if err != nil {
		t.Fatalf("robocopy /MIR failed: %v", err)
	}
	if mirRes.FilesDeleted != 1 {
		t.Fatalf("expected 1 deleted, got %d", mirRes.FilesDeleted)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "extra.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected extra.txt deleted in /MIR mode")
	}

	// 4. Safety brake: add two more files (4 total in dst), remove 3 from src (75% > 25%).
	writeTestFile(t, filepath.Join(srcDir, "three.txt"), "333")
	writeTestFile(t, filepath.Join(srcDir, "four.txt"), "444")
	if _, err := adapter.Run(ctx, req(false, 25, false)); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(srcDir, "one.txt"))
	_ = os.Remove(filepath.Join(srcDir, "three.txt"))
	_ = os.Remove(filepath.Join(srcDir, "four.txt"))

	if _, err := adapter.Run(ctx, req(true, 25, false)); !errors.Is(err, ErrSafetyBrake) {
		t.Fatalf("expected ErrSafetyBrake, got %v", err)
	}
	for _, keep := range []string{"one.txt", "two.txt", "three.txt", "four.txt"} {
		if _, err := os.Stat(filepath.Join(dstDir, keep)); err != nil {
			t.Fatalf("expected %q preserved after robocopy safety brake: %v", keep, err)
		}
	}
}
