# AGENTS.md — NovaSync

## First Read
Before writing code or changing architecture, read [`ARCHITECTURE.md`](ARCHITECTURE.md) and [`BACKLOG.md`](BACKLOG.md).

## Core Project Rules
1. **Headless vs GUI separation:** All sync execution, scheduling invocation, DPAPI secret handling, and conflict indexing live in shared `internal/` packages invoked by `novasync-cli`. Scheduled runs must work headless with **0 MB RAM** used when idle.
2. **No plaintext secrets:** Never commit `rclone.conf`, `.env`, passwords, tokens, or SSH keys. Runtime secrets are encrypted with Windows DPAPI and injected into `rclone` via process environment variables or short-lived ephemeral files.
3. **Safety first on user data:**
   - Never run destructive sync tests against `E:\Musica` or real SMB/SFTP/S3 endpoints without `--dry-run` verification and explicit user confirmation.
   - All automated tests must run inside isolated temporary directories (`t.TempDir()`).
   - Preserve `--max-delete` safety checks on bidirectional and delete-propagating jobs.
4. **No push / release without explicit user authorization.**
5. **Release & Antivirus Hygiene Gate:** Keep zero `powershell.exe` / `schtasks.exe` subprocesses in Go code, embed Windows PE resources, Authenticode-sign all release binaries, and verify **0 threats** with local Windows Defender (`MpCmdRun.exe -Scan -ScanType 3`) on `novasync.exe`, `novasync-cli.exe`, and `NovaSync-Setup-*.exe` for every compilation, reinstallation, or new version per [`DEPLOYMENT.md`](DEPLOYMENT.md).

## Verified Host Toolchain
- `rclone`: `v1.67.0` (`D:\Installers\rclone.exe`)
- `robocopy`: `C:\Windows\System32\Robocopy.exe`
- `go`: `go1.27.0 windows/amd64`
- `rustc`: `1.95.0`
- `node`: `v22.12.0`
- `git`: `2.43.0`
