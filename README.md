# NovaSync

Lightweight Windows desktop and scheduled file synchronizer designed to replace heavy tools like FolderSync. Pairs a minimalist desktop GUI with a zero-RAM headless runner backed by **`rclone`**, **`robocopy`**, and **Windows Task Scheduler**.

## Core Capabilities

- **Connections:** Local folders, **SMB**, **SSH / SFTP**, **NFS** (mounted UNC/drive or via SFTP), **FTP / FTPS**, and **S3** (AWS & S3-compatible).
- **Sync Modes:**
  - **Bidirectional** (`rclone bisync`) with incremental state tracking.
  - **Unidirectional** (`rclone sync` / `rclone copy` / `robocopy`).
- **Sync Policies & Safety:**
  - Toggle delete propagation (`sync` vs `copy`, or `bisync`).
  - Conflict resolution per job: **keep newer**, **keep Side A**, **keep Side B**, or **manual resolution** directly in the GUI.
  - `--max-delete` safety brake to abort sync if a disconnected share looks empty.
  - Dry-run preview, include/exclude filters, and per-run JSON logs.
- **Execution Modes:**
  - **Scheduled (0 MB RAM when idle):** native Windows Task Scheduler jobs every N hours/minutes.
  - **On-demand:** trigger any job directly from the minimalist GUI or CLI (`novasync-cli run <job>`).

## Recommended Stack

- **Primary recommendation:** **Go (`1.27.0`) + Wails v2 (WebView2)** — fast compile (~2 s), native subprocess/JSON-stream orchestration over `rclone` (`v1.67.0` at `D:\Installers\rclone.exe`), pure-Go SQLite (`modernc.org/sqlite`), and direct Windows DPAPI + Task Scheduler integration.
- **Alternative (if preferred before M1):** **Rust (`1.95.0`) + Tauri v2** — also viable before implementation begins.

## Documentation

- Architecture & data model: [`ARCHITECTURE.md`](ARCHITECTURE.md)
- Roadmap & milestones: [`BACKLOG.md`](BACKLOG.md)
- Deployment, signing & VirusTotal release gate: [`DEPLOYMENT.md`](DEPLOYMENT.md)
- GitHub Pages site: [`docs/`](docs/index.html)
- CI / Pages workflows: [`.github/workflows/`](.github/workflows/ci.yml)
- Legal: [`LICENSE`](LICENSE) & [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)
- Agent rules & local toolchain: [`AGENTS.md`](AGENTS.md)
