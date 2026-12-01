# Architecture — NovaSync

## 1. Stack Choice: Go + Wails v2 (Recommended) vs Rust + Tauri v2

**Recommended:** **Go + Wails v2 (WebView2)**
- `rclone` already performs the heavy protocol I/O, hashing, and encryption in Go; NovaSync acts as a lightweight control plane, scheduler orchestrator, and conflict UI.
- Go compiles in ~2 seconds, handles `os/exec` + streaming `--use-json-log` output cleanly via goroutines, integrates pure-Go SQLite (`modernc.org/sqlite`) without CGO headaches, and calls Windows DPAPI / Task Scheduler cleanly.

**Viable Alternative:** **Rust + Tauri v2**
- Produces slightly smaller binaries and fits if you want the Tauri/Rust ecosystem, at the cost of slower compile times and heavier async boilerplate for subprocess + SQLite glue. (Switchable before Milestone M1 begins.)

---

## 2. Two-Mode Runtime Architecture

```text
  Windows Task Scheduler (every N hours) ──┐
                                           ▼
                                  [ novasync-cli ]  ──► rclone / robocopy
                                           ▲             (0 MB RAM when idle)
  Minimalist Desktop GUI (Wails v2) ───────┴──► [ SQLite: novasync.db ]
   (opened only on demand)                       [ DPAPI encrypted secrets ]
```

1. **`novasync-cli` (Headless Runner):**
   - Invoked by **Windows Task Scheduler** (`novasync-cli run --job <id>`) or spawned by the GUI for on-demand runs.
   - Consumes **0 MB RAM** between scheduled runs.
   - Reads job & connection config from SQLite, decrypts credentials in memory via DPAPI, runs `rclone` or `robocopy`, streams structured events to `runs` / `run_events` / `conflicts`, and exits with a deterministic exit code.
2. **`novasync` (Minimalist GUI — Wails v2 / WebView2):**
   - Only runs when the user opens it (or optionally sits in tray only if desired later).
   - Manages connections (with **Test Connection**), jobs, sync policies, Windows schedules, live progress / dry-run preview, run history/logs, and **manual conflict resolution**.

---

## 3. Sync Engines & Policies

| Engine | Use Cases | Bidirectional | Unidirectional | Notes |
|---|---|---|---|---|
| **`rclone`** (`D:\Installers\rclone.exe`, v1.67.0) | SMB, SFTP/SSH, FTP/FTPS, S3, Local, mounted NFS | `rclone bisync` | `rclone sync` (with deletes) / `rclone copy` (no deletes) | Primary engine; supports `--use-json-log`, `--max-delete`, `--dry-run`, filters |
| **`robocopy`** (`C:\Windows\System32\Robocopy.exe`) | Local ↔ Local / UNC SMB | N/A | `/MIR` (with deletes) or `/E` (no deletes) | Optional fast native Windows engine for unidirectional SMB/local jobs |

### Conflict Resolution (`rclone bisync`)

Per job, the user selects:
- **`newer`:** `--conflict-resolve newer` (most recent mtime wins).
- **`side1` / `side2`:** `--conflict-resolve path1` or `path2` (designated authoritative side always wins).
- **`manual`:** `--conflict-resolve none --conflict-loser pathname` — `rclone bisync` preserves both versions on disk as `.conflict1` / `.conflict2` and NovaSync indexes every conflict into the SQLite `conflicts` table.

### Manual Conflict Resolution Workflow

1. After a `bisync` run reports conflicts, `novasync-cli` parses the JSON log / scans `.conflict1` & `.conflict2` suffixes and inserts rows in `conflicts` (`job_id`, `rel_path`, `side1_meta`, `side2_meta`, `status='pending'`).
2. In the GUI **Conflicts** tab, each item displays Side A vs Side B metadata (size, mtime, path) with one-click actions:
   - **Keep Side A** (promotes Side A, deletes Side B `.conflict*`, marks resolved).
   - **Keep Side B** (promotes Side B, deletes Side A `.conflict*`, marks resolved).
   - **Keep Both** (renames loser with explicit timestamp suffix, marks resolved).
   - **Open Folder** (opens Explorer at the containing directory).

### Safety Brakes

- **`--max-delete N%` (default e.g. `25%` or configurable count):** prevents wiping a local folder if an SMB/NFS/SFTP mount appears empty due to a network drop.
- **Pre-flight reachability check:** verifies both Side A and Side B roots are accessible before invoking `bisync` / `sync`.

---

## 4. Credential Security

- Connection secrets (passwords, S3 secret keys, SSH key passphrases) are encrypted at rest using **Windows DPAPI** (`CryptProtectData` / `CryptUnprotectData` scoped to the current Windows user) and stored as blobs in SQLite.
- At runtime, `novasync-cli` passes `rclone` configuration via process environment variables (`RCLONE_CONFIG_<REMOTE>_*`) or an ephemeral temp config file deleted immediately on exit — **no plaintext `rclone.conf` is ever persisted in the repository or user folder**.

---

## 5. SQLite Data Model (`%LOCALAPPDATA%\NovaSync\novasync.db`)

- `connections`: `id`, `name`, `type` (`local|smb|sftp|ftp|s3|nfs`), `host`, `port`, `username`, `secret_dpapi`, `base_path`, `extra_json`, `created_at`, `updated_at`.
- `jobs`: `id`, `name`, `side1_conn_id`, `side1_path`, `side2_conn_id`, `side2_path`, `engine` (`rclone|robocopy`), `mode` (`bidirectional|unidirectional_1to2|unidirectional_2to1`), `propagate_deletes` (`bool`), `conflict_policy` (`newer|side1|side2|manual`), `max_delete_pct`, `filters_json`, `schedule_cron_or_interval`, `enabled`, `bisync_initialized` (`bool`), `created_at`, `updated_at`.
- `runs`: `id`, `job_id`, `trigger` (`manual|scheduled|dry_run`), `status` (`running|success|partial_conflicts|failed`), `started_at`, `finished_at`, `files_transferred`, `files_deleted`, `bytes_transferred`, `conflict_count`, `error_summary`.
- `run_events`: `id`, `run_id`, `ts`, `level`, `action`, `rel_path`, `detail`.
- `conflicts`: `id`, `job_id`, `run_id`, `rel_path`, `side1_path`, `side1_size`, `side1_mtime`, `side2_path`, `side2_size`, `side2_mtime`, `status` (`pending|resolved_side1|resolved_side2|resolved_both`), `resolved_at`.

---

## 6. Target Repository Layout

```text
NovaSync/
  cmd/
    novasync/          # Wails v2 GUI entrypoint
    novasync-cli/      # Headless runner for Task Scheduler & CLI
  internal/
    crypto/            # Windows DPAPI secret encrypt/decrypt
    engine/            # rclone (bisync/sync/copy) & robocopy adapters + JSON log parser
    scheduler/         # Windows Task Scheduler create/update/delete/query
    store/             # SQLite migrations & repositories (modernc.org/sqlite)
    conflicts/         # Conflict detection & resolution actions
  frontend/            # Minimalist UI (HTML/TS or Svelte/React via Wails v2)
  README.md
  ARCHITECTURE.md
  BACKLOG.md
  AGENTS.md
```
