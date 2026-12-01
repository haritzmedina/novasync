package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"novasync/internal/version"
)

const defaultGitHubAPIBase = "https://api.github.com"
const GitHubRepo = "haritzmedina/novasync"

// UpdateInfoDTO describes the latest GitHub release compared against the running NovaSync version.
type UpdateInfoDTO struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl"`
	DownloadURL     string `json:"downloadUrl"`
	AssetName       string `json:"assetName"`
	ReleaseNotes    string `json:"releaseNotes"`
	ExpectedSHA256  string `json:"expectedSha256"`
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Body    string `json:"body"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func parseSemver(v string) ([3]int, bool) {
	clean := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(clean, "-+"); idx != -1 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

func isNewerSemver(current, latest string) bool {
	c, okC := parseSemver(current)
	l, okL := parseSemver(latest)
	if !okC || !okL {
		return false
	}
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func parseChecksumForAsset(body, assetName string) string {
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.EqualFold(filepath.Base(fields[1]), assetName) && len(fields[0]) == 64 {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

func (s *Service) checkForUpdatesFrom(ctx context.Context, apiBase, currentVer string) (UpdateInfoDTO, error) {
	endpoint := strings.TrimRight(apiBase, "/") + "/repos/" + GitHubRepo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return UpdateInfoDTO{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "NovaSync/"+currentVer)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return UpdateInfoDTO{}, fmt.Errorf("consultar GitHub Releases: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return UpdateInfoDTO{
			CurrentVersion:  currentVer,
			LatestVersion:   currentVer,
			UpdateAvailable: false,
			ReleaseURL:      "https://github.com/" + GitHubRepo + "/releases",
		}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return UpdateInfoDTO{}, fmt.Errorf("GitHub API respondió HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return UpdateInfoDTO{}, fmt.Errorf("leer respuesta de GitHub: %w", err)
	}

	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	info := UpdateInfoDTO{
		CurrentVersion:  currentVer,
		LatestVersion:   latest,
		UpdateAvailable: isNewerSemver(currentVer, latest),
		ReleaseURL:      rel.HTMLURL,
		ReleaseNotes:    strings.TrimSpace(rel.Body),
	}

	var checksumURL string
	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		if strings.HasPrefix(lower, "novasync-setup-") && strings.HasSuffix(lower, ".exe") {
			info.DownloadURL = a.BrowserDownloadURL
			info.AssetName = a.Name
		}
		if lower == "sha256sums.txt" {
			checksumURL = a.BrowserDownloadURL
		}
	}

	if checksumURL != "" && info.AssetName != "" {
		if cReq, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil); err == nil {
			cReq.Header.Set("User-Agent", "NovaSync/"+currentVer)
			if cResp, err := client.Do(cReq); err == nil {
				if cResp.StatusCode == http.StatusOK {
					if raw, rErr := io.ReadAll(io.LimitReader(cResp.Body, 64*1024)); rErr == nil {
						info.ExpectedSHA256 = parseChecksumForAsset(string(raw), info.AssetName)
					}
				}
				_ = cResp.Body.Close()
			}
		}
	}

	return info, nil
}

// CheckForUpdates queries GitHub Releases for a newer NovaSync version.
func (s *Service) CheckForUpdates() (UpdateInfoDTO, error) {
	return s.checkForUpdatesFrom(s.bgCtx(), defaultGitHubAPIBase, version.Version)
}

func downloadUpdateInstaller(ctx context.Context, downloadURL, expectedSHA256, destDir string, allowLocalhost bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(downloadURL))
	if err != nil {
		return "", fmt.Errorf("URL de descarga inválida: %w", err)
	}
	host := strings.ToLower(parsed.Hostname())
	isGitHub := parsed.Scheme == "https" && (host == "github.com" || strings.HasSuffix(host, ".githubusercontent.com"))
	isLocal := allowLocalhost && (host == "127.0.0.1" || host == "localhost")
	if !isGitHub && !isLocal {
		return "", fmt.Errorf("host de actualización no permitido: %q", parsed.Host)
	}

	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return "", fmt.Errorf("crear carpeta temporal de actualización: %w", err)
	}

	fileName := filepath.Base(parsed.Path)
	if !strings.HasSuffix(strings.ToLower(fileName), ".exe") {
		fileName = "NovaSync-Setup-update.exe"
	}
	destPath := filepath.Join(destDir, fileName)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "NovaSync/"+version.Version)

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("descargar actualización: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("descarga falló con HTTP %d", resp.StatusCode)
	}

	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return "", fmt.Errorf("crear instalador temporal: %w", err)
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hasher), resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(destPath)
		return "", fmt.Errorf("guardar instalador: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(destPath)
		return "", err
	}

	gotHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	if exp := strings.ToLower(strings.TrimSpace(expectedSHA256)); exp != "" && gotHash != exp {
		_ = os.Remove(destPath)
		return "", fmt.Errorf("verificación SHA256 fallida: esperado %s, recibido %s", exp, gotHash)
	}
	return destPath, nil
}

// InstallUpdate downloads the GitHub Release installer, verifies its SHA256 if provided,
// launches it silently with auto-close, and quits the current GUI so the upgrade completes.
func (s *Service) InstallUpdate(downloadURL, expectedSHA256 string) error {
	destDir := filepath.Join(os.TempDir(), "NovaSync-Update")
	installerPath, err := downloadUpdateInstaller(s.bgCtx(), downloadURL, expectedSHA256, destDir, false)
	if err != nil {
		return err
	}

	cmd := exec.Command(installerPath, "/SILENT", "/CLOSEAPPLICATIONS", "/FORCECLOSEAPPLICATIONS", "/NORESTART")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("iniciar instalador de actualización: %w", err)
	}

	if s.ctx != nil {
		go func() {
			time.Sleep(400 * time.Millisecond)
			wailsruntime.Quit(s.ctx)
		}()
	}
	return nil
}
