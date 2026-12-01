# Backlog — NovaSync

## M1 — Core CLI, SQLite Store & Sync Adapters
- [ ] Initialize Go module (`go.mod`) and project layout (`cmd/novasync-cli`, `internal/store`, `internal/crypto`, `internal/engine`).
- [ ] Implement SQLite schema & migrations at `%LOCALAPPDATA%\NovaSync\novasync.db` (`connections`, `jobs`, `runs`, `run_events`, `conflicts`).
- [ ] Implement Windows DPAPI wrapper (`CryptProtectData` / `CryptUnprotectData`) for connection secrets.
- [ ] Implement `rclone` adapter: dynamic env/ephemeral config for `local`, `smb`, `sftp`, `ftp`, `s3`, `nfs`; support `sync`, `copy`, `--dry-run`, `--max-delete`, and streaming `--use-json-log` parser.
- [ ] Implement optional `robocopy` adapter for Local/UNC unidirectional jobs (`/MIR` / `/E` + `/L` dry-run).
- [ ] Unit & integration tests against temporary sandbox folders (never touching real user data).

## M2 — Bidirectional Sync & Manual Conflict Engine
- [ ] Implement `rclone bisync` runner with first-run `--resync` support and `bisync_initialized` state tracking.
- [ ] Support all conflict policies (`newer`, `side1`, `side2`, `manual`).
- [ ] Implement `.conflict1` / `.conflict2` detector and `conflicts` table indexer.
- [ ] Implement conflict resolution actions (`Keep Side A`, `Keep Side B`, `Keep Both`) with safe atomic rename/cleanup.

## M3 — Windows Task Scheduler Integration
- [ ] Implement `internal/scheduler` using Windows Task Scheduler (`schtasks` / XML task definitions) under `\NovaSync\<job_id>`.
- [ ] Support periodic triggers (every N hours/minutes, daily) plus enable/disable/delete and last-run status inspection.
- [ ] Optional Windows Toast notification when a scheduled run fails or flags pending manual conflicts.

## M4 — Minimalist Desktop GUI (Wails v2 / WebView2)
- [ ] Scaffold Wails v2 app (`cmd/novasync` + `frontend/`).
- [ ] **Connections view:** create/edit/delete Local, SMB, SFTP, NFS, FTP, S3 connections + **Test Connection** button.
- [ ] **Jobs view:** configure Side A ↔ Side B, engine (`rclone` / `robocopy`), mode (bidirectional / unidirectional), delete propagation, conflict policy, `--max-delete`, filters, and Windows schedule.
- [ ] **Run & Dry-Run view:** on-demand **Run Now** and **Dry-Run Preview** with live transfer progress.
- [ ] **History & Logs view:** per-run summary (`transferred`, `deleted`, `bytes`, `duration`, errors).
- [ ] **Conflicts view:** side-by-side comparison and manual resolution controls.

## M5 — Packaging & Migration
- [ ] Build standalone `novasync.exe` + `novasync-cli.exe` release bundle (`D:\Installers\rclone.exe` detection or bundled path setting).
- [ ] Add config export/import (excluding raw secrets or re-encrypted).
- [ ] Migrate existing `E:\Musica <-> datastore` SMB sync job from FolderSync with `--dry-run` verification first.
