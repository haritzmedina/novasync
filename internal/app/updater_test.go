package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestIsNewerSemver(t *testing.T) {
	if !isNewerSemver("1.0.0", "1.0.1") {
		t.Fatalf("expected 1.0.1 > 1.0.0")
	}
	if !isNewerSemver("1.0.0", "v1.2.0") {
		t.Fatalf("expected v1.2.0 > 1.0.0")
	}
	if isNewerSemver("1.2.0", "1.2.0") {
		t.Fatalf("expected equal versions not newer")
	}
	if isNewerSemver("1.2.0", "1.1.9") {
		t.Fatalf("expected 1.1.9 not newer than 1.2.0")
	}
}

func TestCheckForUpdatesAndDownloadVerification(t *testing.T) {
	payload := []byte("fake-novasync-setup-binary")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + GitHubRepo + "/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.2.0",
				"html_url": "https://github.com/" + GitHubRepo + "/releases/tag/v1.2.0",
				"body":     "Mejoras de sincronización",
				"assets": []map[string]any{
					{"name": "NovaSync-Setup-1.2.0.exe", "browser_download_url": srv.URL + "/download/NovaSync-Setup-1.2.0.exe"},
					{"name": "SHA256SUMS.txt", "browser_download_url": srv.URL + "/download/SHA256SUMS.txt"},
				},
			})
		case "/download/SHA256SUMS.txt":
			_, _ = w.Write([]byte(hexSum + "  NovaSync-Setup-1.2.0.exe\n"))
		case "/download/NovaSync-Setup-1.2.0.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &Service{}
	info, err := svc.checkForUpdatesFrom(context.Background(), srv.URL, "1.0.0")
	if err != nil {
		t.Fatalf("checkForUpdatesFrom failed: %v", err)
	}
	if !info.UpdateAvailable || info.LatestVersion != "1.2.0" || info.ExpectedSHA256 != hexSum {
		t.Fatalf("unexpected UpdateInfoDTO: %+v", info)
	}

	destDir := t.TempDir()
	path, err := downloadUpdateInstaller(context.Background(), info.DownloadURL, info.ExpectedSHA256, destDir, true)
	if err != nil {
		t.Fatalf("downloadUpdateInstaller failed: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded file mismatch: got=%q err=%v", string(got), err)
	}

	// Bad checksum must fail and clean up.
	if _, err := downloadUpdateInstaller(context.Background(), info.DownloadURL, strings.Repeat("0", 64), destDir, true); err == nil {
		t.Fatalf("expected SHA256 mismatch error")
	}
}
