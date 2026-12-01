# Backlog — NovaSync

## M1 — Core CLI, SQLite Store & Sync Adapters
- [x] Initialize Go module (`go.mod`) and project layout (`cmd/novasync-cli`, `internal/store`, `internal/crypto`, `internal/engine`).
- [x] Implement SQLite schema & migrations at `%LOCALAPPDATA%\NovaSync\novasync.db` (`connections`, `jobs`, `runs`, `run_events`, `conflicts`).
- [x] Implement Windows DPAPI wrapper (`CryptProtectData` / `CryptUnprotectData`) for connection secrets.
- [x] Implement `rclone` adapter: dynamic env/ephemeral config for `local`, `smb`, `sftp`, `ftp`, `s3`, `nfs`; support `sync`, `copy`, `--dry-run`, `--max-delete`, and streaming `--use-json-log` parser.
- [x] Implement optional `robocopy` adapter for Local/UNC unidirectional jobs (`/MIR` / `/E` + `/L` dry-run).
- [x] Unit & integration tests against temporary sandbox folders (never touching real user data).

## M2 — Bidirectional Sync & Manual Conflict Engine
- [x] Implement `rclone bisync` runner with first-run `--resync` support and `bisync_initialized` state tracking.
- [x] Support all conflict policies (`newer`, `side1`, `side2`, `manual`).
- [x] Implement `.conflict1` / `.conflict2` detector and `conflicts` table indexer.
- [x] Implement conflict resolution actions (`Keep Side A`, `Keep Side B`, `Keep Both`) with safe atomic rename/cleanup.

## M3 — Windows Task Scheduler Integration
- [x] Implement `internal/scheduler` using Windows Task Scheduler (`schtasks` / XML task definitions) under `\NovaSync\<job_id>`.
- [x] Support periodic triggers (every N hours/minutes, daily) plus enable/disable/delete and last-run status inspection.
- [x] Optional Windows Toast notification when a scheduled run fails or flags pending manual conflicts.

## M4 — Minimalist Desktop GUI (Wails v2 / WebView2)
- [x] Scaffold Wails v2 app (`cmd/novasync` + `frontend/`).
- [x] **Connections view:** create/edit/delete Local, SMB, SFTP, NFS, FTP, S3 connections + **Test Connection** button.
- [x] **Jobs view:** configure Side A ↔ Side B, engine (`rclone` / `robocopy`), mode (bidirectional / unidirectional), delete propagation, conflict policy, `--max-delete`, filters, and Windows schedule.
- [x] **Run & Dry-Run view:** on-demand **Run Now** and **Dry-Run Preview** with live transfer progress.
- [x] **History & Logs view:** per-run summary (`transferred`, `deleted`, `bytes`, `duration`, errors).
- [x] **Conflicts view:** side-by-side comparison and manual resolution controls.

## M5 — Packaging & Migration
- [x] Build standalone `novasync.exe` + `novasync-cli.exe` release bundle (`D:\Installers\rclone.exe` detection or bundled path setting).
- [x] Add config export/import (excluding raw secrets or re-encrypted).
- [ ] Migrate existing `E:\Musica <-> datastore` SMB sync job from FolderSync with `--dry-run` verification first.
