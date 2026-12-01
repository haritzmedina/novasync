package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"novasync/internal/config"
	"novasync/internal/store"
)

func requireRcloneBinary(t *testing.T) string {
	t.Helper()
	p, err := config.ResolveRclonePath("")
	if err != nil {
		t.Skipf("rclone binary not available: %v", err)
	}
	return p
}

func TestBuildRemoteSpecAllProtocols(t *testing.T) {
	ctx := context.Background()
	mockObscure := func(_ context.Context, plain string) (string, error) {
		return "OBS(" + plain + ")", nil
	}

	tests := []struct {
		name     string
		ep       EndpointSpec
		wantSpec string
		wantEnv  []string
	}{
		{
			name: "local",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnLocal, BasePath: `C:\Data`},
				SubPath:    "music",
			},
			wantSpec: filepath.Join(`C:\Data`, "music"),
			wantEnv:  nil,
		},
		{
			name: "nfs_mount",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnNFS, BasePath: `\\nas\nfs_share`},
				Extra:      store.ConnectionExtra{NFSMode: "mount"},
				SubPath:    "archive",
			},
			wantSpec: filepath.Join(`\\nas\nfs_share`, "archive"),
			wantEnv:  nil,
		},
		{
			name: "nfs_sftp",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnNFS, Host: "nas.local", Port: 22, Username: "nfsuser", BasePath: "/export/media"},
				Secret:     store.ConnectionSecret{Password: "nfspass"},
				Extra:      store.ConnectionExtra{NFSMode: "sftp"},
				SubPath:    "flac",
			},
			wantSpec: "NS_TEST:/export/media/flac",
			wantEnv: []string{
				"RCLONE_CONFIG_NS_TEST_TYPE=sftp",
				"RCLONE_CONFIG_NS_TEST_HOST=nas.local",
				"RCLONE_CONFIG_NS_TEST_PORT=22",
				"RCLONE_CONFIG_NS_TEST_USER=nfsuser",
				"RCLONE_CONFIG_NS_TEST_PASS=OBS(nfspass)",
			},
		},
		{
			name: "smb",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnSMB, Host: "datastore", Port: 445, Username: "alice", BasePath: "Musica"},
				Secret:     store.ConnectionSecret{Password: "smbsecret"},
				Extra:      store.ConnectionExtra{Domain: "WORKGROUP"},
				SubPath:    "Rock",
			},
			wantSpec: "NS_TEST:Musica/Rock",
			wantEnv: []string{
				"RCLONE_CONFIG_NS_TEST_TYPE=smb",
				"RCLONE_CONFIG_NS_TEST_HOST=datastore",
				"RCLONE_CONFIG_NS_TEST_PORT=445",
				"RCLONE_CONFIG_NS_TEST_USER=alice",
				"RCLONE_CONFIG_NS_TEST_PASS=OBS(smbsecret)",
				"RCLONE_CONFIG_NS_TEST_DOMAIN=WORKGROUP",
			},
		},
		{
			name: "sftp",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnSFTP, Host: "sftp.example", Port: 2222, Username: "deploy", BasePath: "/srv/sync"},
				Secret:     store.ConnectionSecret{SSHKeyFile: `C:\keys\id_ed25519`, SSHKeyPass: "keypass"},
			},
			wantSpec: "NS_TEST:/srv/sync",
			wantEnv: []string{
				"RCLONE_CONFIG_NS_TEST_TYPE=sftp",
				"RCLONE_CONFIG_NS_TEST_HOST=sftp.example",
				"RCLONE_CONFIG_NS_TEST_PORT=2222",
				"RCLONE_CONFIG_NS_TEST_USER=deploy",
				"RCLONE_CONFIG_NS_TEST_KEY_FILE=C:\\keys\\id_ed25519",
				"RCLONE_CONFIG_NS_TEST_KEY_FILE_PASS=OBS(keypass)",
			},
		},
		{
			name: "ftp_explicit_tls",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnFTP, Host: "ftp.example", Port: 21, Username: "ftpu", BasePath: "uploads"},
				Secret:     store.ConnectionSecret{Password: "ftppw"},
				Extra:      store.ConnectionExtra{TLSMode: "explicit"},
			},
			wantSpec: "NS_TEST:uploads",
			wantEnv: []string{
				"RCLONE_CONFIG_NS_TEST_TYPE=ftp",
				"RCLONE_CONFIG_NS_TEST_HOST=ftp.example",
				"RCLONE_CONFIG_NS_TEST_PORT=21",
				"RCLONE_CONFIG_NS_TEST_USER=ftpu",
				"RCLONE_CONFIG_NS_TEST_PASS=OBS(ftppw)",
				"RCLONE_CONFIG_NS_TEST_EXPLICIT_TLS=true",
			},
		},
		{
			name: "ftp_implicit_tls",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnFTP, Host: "ftps.example", Port: 990, Username: "ftpu", BasePath: "backups"},
				Secret:     store.ConnectionSecret{Password: "ftppw"},
				Extra:      store.ConnectionExtra{TLSMode: "implicit"},
			},
			wantSpec: "NS_TEST:backups",
			wantEnv: []string{
				"RCLONE_CONFIG_NS_TEST_TYPE=ftp",
				"RCLONE_CONFIG_NS_TEST_HOST=ftps.example",
				"RCLONE_CONFIG_NS_TEST_PORT=990",
				"RCLONE_CONFIG_NS_TEST_USER=ftpu",
				"RCLONE_CONFIG_NS_TEST_PASS=OBS(ftppw)",
				"RCLONE_CONFIG_NS_TEST_TLS=true",
			},
		},
		{
			name: "s3",
			ep: EndpointSpec{
				Connection: store.Connection{Type: store.ConnS3, BasePath: "novasync-prefix"},
				Secret:     store.ConnectionSecret{S3AccessKeyID: "AKIA123", S3SecretKey: "RAW_SECRET_KEY"},
				Extra:      store.ConnectionExtra{Provider: "Minio", Region: "us-east-1", Endpoint: "http://127.0.0.1:9000", Bucket: "mybucket"},
				SubPath:    "daily",
			},
			wantSpec: "NS_TEST:mybucket/novasync-prefix/daily",
			wantEnv: []string{
				"RCLONE_CONFIG_NS_TEST_TYPE=s3",
				"RCLONE_CONFIG_NS_TEST_PROVIDER=Minio",
				"RCLONE_CONFIG_NS_TEST_ACCESS_KEY_ID=AKIA123",
				"RCLONE_CONFIG_NS_TEST_SECRET_ACCESS_KEY=RAW_SECRET_KEY",
				"RCLONE_CONFIG_NS_TEST_REGION=us-east-1",
				"RCLONE_CONFIG_NS_TEST_ENDPOINT=http://127.0.0.1:9000",
				"RCLONE_CONFIG_NS_TEST_ENV_AUTH=false",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotSpec, gotEnv, err := BuildRemoteSpec(ctx, "NS_TEST", tc.ep, mockObscure)
			if err != nil {
				t.Fatalf("BuildRemoteSpec error: %v", err)
			}
			if gotSpec != tc.wantSpec {
				t.Fatalf("spec = %q, want %q", gotSpec, tc.wantSpec)
			}
			if !slices.Equal(gotEnv, tc.wantEnv) {
				t.Fatalf("env = %v, want %v", gotEnv, tc.wantEnv)
			}
		})
	}
}

func TestParseRcloneLogLine(t *testing.T) {
	logs := strings.Join([]string{
		`{"level":"info","msg":"Copied (new)","object":"album/track1.flac","size":2048,"time":"2026-11-27T12:00:00Z"}`,
		`{"level":"info","msg":"Deleted","object":"album/old.flac","size":512,"time":"2026-11-27T12:00:01Z"}`,
		`{"level":"notice","msg":"Skipped copy as --dry-run is set (size 1.000Ki)","object":"album/preview.flac","size":1024,"time":"2026-11-27T12:00:02Z"}`,
		`{"level":"notice","msg":"Skipped delete as --dry-run is set (size 500)","object":"album/stale.flac","size":500,"time":"2026-11-27T12:00:03Z"}`,
		`{"level":"error","msg":"Not deleting files as IO errors or max delete limit reached","time":"2026-11-27T12:00:04Z"}`,
		`{"level":"notice","msg":"","stats":{"bytes":2048,"transfers":1,"deletes":1,"errors":0},"time":"2026-11-27T12:00:05Z"}`,
	}, "\n")

	var actions []string
	summary := StreamRcloneLogs(strings.NewReader(logs), func(ev ProgressEvent) {
		actions = append(actions, ev.Action)
	})

	wantActions := []string{"copied", "deleted", "skipped_copy", "skipped_delete", "error", "stats"}
	if !slices.Equal(actions, wantActions) {
		t.Fatalf("actions = %v, want %v", actions, wantActions)
	}
	if !summary.MaxDeleteTriggered {
		t.Fatalf("expected MaxDeleteTriggered=true")
	}
	if summary.DryRunCopies != 1 || summary.DryRunDeletes != 1 || summary.DryRunBytes != 1024 {
		t.Fatalf("unexpected dry-run summary: %+v", summary)
	}
	if summary.FilesTransferred != 1 || summary.FilesDeleted != 1 || summary.BytesTransferred != 2048 {
		t.Fatalf("unexpected stats summary: %+v", summary)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", path, err)
	}
}

func TestRcloneIntegrationCopySyncDryRunFiltersMaxDelete(t *testing.T) {
	rcBin := requireRcloneBinary(t)
	adapter := NewRcloneAdapter(rcBin)
	ctx := context.Background()

	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeTestFile(t, filepath.Join(srcDir, "a.txt"), "alpha")
	writeTestFile(t, filepath.Join(srcDir, "sub", "b.txt"), "bravo-12345")
	writeTestFile(t, filepath.Join(srcDir, "skip.tmp"), "ignored")
	writeTestFile(t, filepath.Join(dstDir, "extra.txt"), "keep-in-copy")

	filtersJSON, _ := json.Marshal(store.Filters{Exclude: []string{"*.tmp"}})
	baseReq := func(propDel bool, maxDelPct int, dryRun bool) SyncRequest {
		return SyncRequest{
			Job: store.Job{
				Name:             "test-job",
				Engine:           store.EngineRclone,
				Mode:             store.ModeUnidirectional1To2,
				PropagateDeletes: propDel,
				MaxDeletePct:     maxDelPct,
				FiltersJSON:      string(filtersJSON),
			},
			Side1:  EndpointSpec{Connection: store.Connection{Type: store.ConnLocal, BasePath: srcDir}},
			Side2:  EndpointSpec{Connection: store.Connection{Type: store.ConnLocal, BasePath: dstDir}},
			DryRun: dryRun,
		}
	}

	// 1. Dry-run copy must not write files to dst.
	dryRes, err := adapter.Run(ctx, baseReq(false, 25, true))
	if err != nil {
		t.Fatalf("dry-run copy failed: %v", err)
	}
	if dryRes.FilesTransferred != 2 {
		t.Fatalf("dry-run FilesTransferred = %d, want 2 (excluding *.tmp)", dryRes.FilesTransferred)
	}
	if _, statErr := os.Stat(filepath.Join(dstDir, "a.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("dry-run should not have created a.txt in dst")
	}

	// 2. Real copy (propagate_deletes=false) copies filtered files and preserves extra.txt.
	copyRes, err := adapter.Run(ctx, baseReq(false, 25, false))
	if err != nil {
		t.Fatalf("real copy failed: %v", err)
	}
	if copyRes.FilesTransferred != 2 {
		t.Fatalf("copy FilesTransferred = %d, want 2", copyRes.FilesTransferred)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "extra.txt")); err != nil {
		t.Fatalf("expected extra.txt preserved in copy mode: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "skip.tmp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected skip.tmp excluded")
	}

	// 3. Sync within max-delete limit (1 out of 3 = 33%, allow 50%) deletes extra.txt.
	syncRes, err := adapter.Run(ctx, baseReq(true, 50, false))
	if err != nil {
		t.Fatalf("sync within max-delete failed: %v", err)
	}
	if syncRes.FilesDeleted != 1 {
		t.Fatalf("sync FilesDeleted = %d, want 1", syncRes.FilesDeleted)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "extra.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected extra.txt deleted in sync mode")
	}

	// 4. Safety brake: add 2 more files so dst has 4 files, delete 3 from src (75% > 25%).
	writeTestFile(t, filepath.Join(srcDir, "c.txt"), "charlie")
	writeTestFile(t, filepath.Join(srcDir, "d.txt"), "delta")
	if _, err := adapter.Run(ctx, baseReq(false, 25, false)); err != nil {
		t.Fatalf("seed c/d failed: %v", err)
	}
	_ = os.Remove(filepath.Join(srcDir, "a.txt"))
	_ = os.Remove(filepath.Join(srcDir, "c.txt"))
	_ = os.Remove(filepath.Join(srcDir, "d.txt"))

	_, brakeErr := adapter.Run(ctx, baseReq(true, 25, false))
	if !errors.Is(brakeErr, ErrSafetyBrake) {
		t.Fatalf("expected ErrSafetyBrake, got %v", brakeErr)
	}
	// Pre-check guarantees ALL 4 destination files remain untouched (0 deleted).
	for _, keep := range []string{"a.txt", "c.txt", "d.txt", filepath.Join("sub", "b.txt")} {
		if _, err := os.Stat(filepath.Join(dstDir, keep)); err != nil {
			t.Fatalf("expected %q preserved with zero deletions after safety brake: %v", keep, err)
		}
	}

	// 5. Pre-flight check failure when source does not exist.
	missingReq := baseReq(false, 25, false)
	missingReq.Side1.Connection.BasePath = filepath.Join(root, "does-not-exist")
	if _, err := adapter.Run(ctx, missingReq); !errors.Is(err, ErrPreFlightFailed) {
		t.Fatalf("expected ErrPreFlightFailed, got %v", err)
	}
}

func TestListDirsLocalAndSFTPRootSpec(t *testing.T) {
	rcBin := requireRcloneBinary(t)
	adapter := NewRcloneAdapter(rcBin)
	ctx := context.Background()

	// Verify SFTP leading slash preservation when BasePath is empty and SubPath is "/" or "/srv/media".
	sftpEP := EndpointSpec{
		Connection: store.Connection{Type: store.ConnSFTP, Host: "nas.local", Username: "u"},
		SubPath:    "/",
	}
	spec, _, err := BuildRemoteSpec(ctx, "NS_BROWSE", sftpEP, func(_ context.Context, s string) (string, error) { return s, nil })
	if err != nil || spec != "NS_BROWSE:/" {
		t.Fatalf("SFTP root spec = %q, err=%v", spec, err)
	}
	sftpEP.SubPath = "/srv/media"
	spec2, _, err := BuildRemoteSpec(ctx, "NS_BROWSE", sftpEP, func(_ context.Context, s string) (string, error) { return s, nil })
	if err != nil || spec2 != "NS_BROWSE:/srv/media" {
		t.Fatalf("SFTP subpath spec = %q, err=%v", spec2, err)
	}

	// Verify ListDirs on local filesystem (ignores regular files, returns sorted subpaths).
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "Zebra"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "Alpha", "Nested"), 0o755)
	writeTestFile(t, filepath.Join(root, "file.txt"), "ignored")

	localEP := EndpointSpec{Connection: store.Connection{Type: store.ConnLocal, BasePath: root}}
	dirs, err := adapter.ListDirs(ctx, localEP, "")
	if err != nil {
		t.Fatalf("ListDirs root: %v", err)
	}
	if len(dirs) != 2 || dirs[0].Name != "Alpha" || dirs[0].Path != "Alpha" || dirs[1].Name != "Zebra" {
		t.Fatalf("unexpected root dirs: %+v", dirs)
	}

	nested, err := adapter.ListDirs(ctx, localEP, "Alpha")
	if err != nil || len(nested) != 1 || nested[0].Path != "Alpha/Nested" {
		t.Fatalf("unexpected nested dirs: %+v err=%v", nested, err)
	}
}
