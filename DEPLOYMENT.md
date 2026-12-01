# Deployment & Release Guide — NovaSync

Every build, local reinstallation, and public release of NovaSync **must** pass the security, signing, and local Windows Defender verification checklist below.

---

## Mandatory Release & Deployment Checklist

### 1. Code & Antivirus Hygiene
- **Zero hidden shell subprocesses:** Keep zero `powershell.exe` and `schtasks.exe` invocations in Go code (`internal/` and `cmd/`).
  - Scheduled tasks use Windows Task Scheduler 2.0 COM (`Schedule.Service` via `github.com/go-ole/go-ole`).
  - Desktop notifications use native Win32 `Shell_NotifyIconW`.
- **Do not strip symbols (`-s -w`):** Stripped unsigned Go binaries trigger ML antivirus heuristics (`Bearfoos.A!ml` / `Wacatac`). Preserve normal Go debug metadata.
- **Embed Windows PE resources:** `scripts/build-release.ps1` generates `.syso` files via `go-winres` from [`build/windows/winres.json`](build/windows/winres.json) and [`build/windows/winres-cli.json`](build/windows/winres-cli.json) (`asInvoker` manifest, app icon, and `RT_VERSION` metadata).

### 2. Static Audit & Automated Tests
Run inside the repository root before building:
```powershell
$hits = Get-ChildItem -Recurse -Include *.go .\internal, .\cmd | Select-String -Pattern 'powershell\.exe|schtasks\.exe|"powershell"|"schtasks"'
if ($hits) { throw "Forbidden subprocess reference detected" }
go mod tidy
go vet ./...
go test -count=1 ./...
cd frontend && npm test && npm run build
```
All automated tests must pass in isolated `t.TempDir()` workspaces (never touch `E:\Musica` or live remotes).

### 3. Build, Authenticode Sign & Local Windows Defender Gate
```powershell
# Default (local self-signed CN=NovaSync in Cert:\CurrentUser\My)
.\scripts\build-release.ps1

# Public release (using a CA / SignPath Code Signing certificate thumbprint)
.\scripts\build-release.ps1 -CertThumbprint "<THUMBPRINT>"
```
`build-release.ps1` automatically:
1. Compiles `bin\novasync-cli.exe`, `bin\novasync.exe`, and `dist\NovaSync-Setup-<version>.exe`.
2. Signs all three binaries with Authenticode SHA256.
3. Runs Windows Defender (`MpCmdRun.exe -Scan -ScanType 3`) on all three binaries and aborts if any threat is detected.
4. Writes `dist\SHA256SUMS.txt` for release verification and in-app updates.

### 4. Automated GitHub Releases & Distribution
- **GitHub Release CI:** Pushing a tag `vX.Y.Z` triggers [`.github/workflows/release.yml`](.github/workflows/release.yml) on `windows-latest`, which tests, builds, scans with Windows Defender, and publishes `NovaSync-Setup-X.Y.Z.exe` + `SHA256SUMS.txt` to `https://github.com/haritzmedina/novasync/releases`.
- **Windows Sandbox validation:** Run `.\scripts\test-sandbox.ps1` to test clean installation, CLI execution, and uninstallation inside Windows Sandbox.
- **Winget:** Run `.\scripts\update-winget-manifest.ps1` after a release and submit the updated manifests in `packaging/winget/` to `microsoft/winget-pkgs`.
- **Microsoft Store (MSIX):** Fill in your Partner Center Publisher & Identity in `packaging/msix/AppxManifest.xml` and run `.\scripts\build-msix.ps1`.
