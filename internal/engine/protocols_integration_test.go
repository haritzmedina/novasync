package engine

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"novasync/internal/crypto"
	"novasync/internal/store"
)

func freeTCPAddr(t *testing.T) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve free TCP port: %v", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	port := addr.Port
	_ = ln.Close()
	return fmt.Sprintf("127.0.0.1:%d", port), port
}

func waitTCPReady(t *testing.T, addr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("mock server %s did not become ready within %v", addr, timeout)
}

func startRcloneServe(t *testing.T, rcBin string, args ...string) string {
	t.Helper()
	addr, _ := freeTCPAddr(t)
	fullArgs := append([]string{"--config", os.DevNull, "serve"}, args...)
	fullArgs = append(fullArgs, "--addr", addr)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, rcBin, fullArgs...)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start rclone serve %v: %v", args, err)
	}
	t.Cleanup(func() {
		cancel()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	waitTCPReady(t, addr, 10*time.Second)
	return addr
}

func TestProtocolsEndToEndSFTPNFSFTPS3(t *testing.T) {
	rcBin := requireRcloneBinary(t)
	ctx := context.Background()

	t.Run("sftp_and_nfs_over_sftp", func(t *testing.T) {
		root := t.TempDir()
		localSrc := filepath.Join(root, "local_src")
		sftpRoot := filepath.Join(root, "sftp_root")
		_ = os.MkdirAll(localSrc, 0o755)
		_ = os.MkdirAll(sftpRoot, 0o755)
		writeTestFile(t, filepath.Join(localSrc, "song1.mp3"), "sftp-audio-data")

		addr := startRcloneServe(t, rcBin, "sftp", sftpRoot, "--user", "nsuser", "--pass", "nspass123")
		_, portStr, _ := net.SplitHostPort(addr)
		var port int
		_, _ = fmt.Sscanf(portStr, "%d", &port)

		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		sec, err := crypto.EncryptJSON(store.ConnectionSecret{Password: "nspass123"})
		if err != nil {
			t.Fatal(err)
		}

		cLocal, _ := st.CreateConnection(store.Connection{Name: "local", Type: store.ConnLocal, BasePath: localSrc})
		cSFTP, _ := st.CreateConnection(store.Connection{
			Name: "mock-sftp", Type: store.ConnSFTP, Host: "127.0.0.1", Port: port,
			Username: "nsuser", BasePath: "/", SecretDPAPI: sec,
		})
		cNFSSFTP, _ := st.CreateConnection(store.Connection{
			Name: "mock-nfs-sftp", Type: store.ConnNFS, Host: "127.0.0.1", Port: port,
			Username: "nsuser", BasePath: "/", ExtraJSON: `{"nfs_mode":"sftp"}`, SecretDPAPI: sec,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.LockDir = filepath.Join(root, "locks")

		if err := runner.TestConnection(ctx, cSFTP.ID); err != nil {
			t.Fatalf("SFTP TestConnection failed: %v", err)
		}
		if err := runner.TestConnection(ctx, cNFSSFTP.ID); err != nil {
			t.Fatalf("NFS(sftp) TestConnection failed: %v", err)
		}

		job, _ := st.CreateJob(store.Job{
			Name: "sftp-sync", Side1ConnID: cLocal.ID, Side2ConnID: cSFTP.ID,
			Engine: store.EngineRclone, Mode: store.ModeUnidirectional1To2,
			PropagateDeletes: true, MaxDeletePct: 75, Enabled: true,
		})
		run, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if err != nil || run.Status != store.StatusSuccess || run.FilesTransferred != 1 {
			t.Fatalf("SFTP sync failed: run=%+v err=%v", run, err)
		}
		if _, err := os.Stat(filepath.Join(sftpRoot, "song1.mp3")); err != nil {
			t.Fatalf("expected song1.mp3 on SFTP server: %v", err)
		}

		// Also verify NFS mount mode (local/UNC path)
		nfsMountDir := filepath.Join(root, "nfs_mount")
		_ = os.MkdirAll(nfsMountDir, 0o755)
		cNFSMount, _ := st.CreateConnection(store.Connection{
			Name: "mock-nfs-mount", Type: store.ConnNFS, BasePath: nfsMountDir, ExtraJSON: `{"nfs_mode":"mount"}`,
		})
		nfsJob, _ := st.CreateJob(store.Job{
			Name: "nfs-mount-sync", Side1ConnID: cLocal.ID, Side2ConnID: cNFSMount.ID,
			Engine: store.EngineRclone, Mode: store.ModeUnidirectional1To2,
			PropagateDeletes: true, MaxDeletePct: 75, Enabled: true,
		})
		nfsRun, err := runner.RunJob(ctx, nfsJob.ID, store.TriggerManual, false, nil)
		if err != nil || nfsRun.Status != store.StatusSuccess {
			t.Fatalf("NFS mount sync failed: run=%+v err=%v", nfsRun, err)
		}
		if _, err := os.Stat(filepath.Join(nfsMountDir, "song1.mp3")); err != nil {
			t.Fatalf("expected song1.mp3 in NFS mount dir: %v", err)
		}
	})

	t.Run("ftp_sync", func(t *testing.T) {
		root := t.TempDir()
		localDst := filepath.Join(root, "local_dst")
		ftpRoot := filepath.Join(root, "ftp_root")
		_ = os.MkdirAll(localDst, 0o755)
		_ = os.MkdirAll(ftpRoot, 0o755)
		writeTestFile(t, filepath.Join(ftpRoot, "track_ftp.mp3"), "ftp-audio-data")

		addr := startRcloneServe(t, rcBin, "ftp", ftpRoot, "--user", "ftpuser", "--pass", "ftppass123")
		_, portStr, _ := net.SplitHostPort(addr)
		var port int
		_, _ = fmt.Sscanf(portStr, "%d", &port)

		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		sec, _ := crypto.EncryptJSON(store.ConnectionSecret{Password: "ftppass123"})
		cLocal, _ := st.CreateConnection(store.Connection{Name: "local", Type: store.ConnLocal, BasePath: localDst})
		cFTP, _ := st.CreateConnection(store.Connection{
			Name: "mock-ftp", Type: store.ConnFTP, Host: "127.0.0.1", Port: port,
			Username: "ftpuser", BasePath: "/", SecretDPAPI: sec,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.LockDir = filepath.Join(root, "locks")

		if err := runner.TestConnection(ctx, cFTP.ID); err != nil {
			t.Fatalf("FTP TestConnection failed: %v", err)
		}

		job, _ := st.CreateJob(store.Job{
			Name: "ftp-sync", Side1ConnID: cLocal.ID, Side2ConnID: cFTP.ID,
			Engine: store.EngineRclone, Mode: store.ModeUnidirectional2To1,
			PropagateDeletes: true, MaxDeletePct: 75, Enabled: true,
		})
		run, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if err != nil || run.Status != store.StatusSuccess || run.FilesTransferred != 1 {
			t.Fatalf("FTP sync failed: run=%+v err=%v", run, err)
		}
		if _, err := os.Stat(filepath.Join(localDst, "track_ftp.mp3")); err != nil {
			t.Fatalf("expected track_ftp.mp3 synced from FTP server: %v", err)
		}
	})

	t.Run("s3_sync", func(t *testing.T) {
		root := t.TempDir()
		localSrc := filepath.Join(root, "local_src")
		s3Root := filepath.Join(root, "s3_root")
		_ = os.MkdirAll(localSrc, 0o755)
		_ = os.MkdirAll(filepath.Join(s3Root, "mybucket"), 0o755)
		writeTestFile(t, filepath.Join(localSrc, "track_s3.mp3"), "s3-audio-data")

		addr := startRcloneServe(t, rcBin, "s3", s3Root, "--auth-key", "nskey,nssecret123")
		endpoint := "http://" + addr

		st, err := store.Open(filepath.Join(root, "novasync.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		sec, _ := crypto.EncryptJSON(store.ConnectionSecret{S3AccessKeyID: "nskey", S3SecretKey: "nssecret123"})
		cLocal, _ := st.CreateConnection(store.Connection{Name: "local", Type: store.ConnLocal, BasePath: localSrc})
		cS3, _ := st.CreateConnection(store.Connection{
			Name: "mock-s3", Type: store.ConnS3, BasePath: "",
			ExtraJSON:   fmt.Sprintf(`{"provider":"Other","region":"us-east-1","endpoint":%q,"bucket":"mybucket"}`, endpoint),
			SecretDPAPI: sec,
		})

		runner := NewRunner(st, NewRcloneAdapter(rcBin), nil)
		runner.LockDir = filepath.Join(root, "locks")

		if err := runner.TestConnection(ctx, cS3.ID); err != nil {
			t.Fatalf("S3 TestConnection failed: %v", err)
		}

		job, _ := st.CreateJob(store.Job{
			Name: "s3-sync", Side1ConnID: cLocal.ID, Side2ConnID: cS3.ID,
			Engine: store.EngineRclone, Mode: store.ModeUnidirectional1To2,
			PropagateDeletes: true, MaxDeletePct: 75, Enabled: true,
		})
		run, err := runner.RunJob(ctx, job.ID, store.TriggerManual, false, nil)
		if err != nil || run.Status != store.StatusSuccess || run.FilesTransferred != 1 {
			t.Fatalf("S3 sync failed: run=%+v err=%v", run, err)
		}
		if _, err := os.Stat(filepath.Join(s3Root, "mybucket", "track_s3.mp3")); err != nil {
			t.Fatalf("expected track_s3.mp3 in S3 bucket: %v", err)
		}
	})
}
