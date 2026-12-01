export type ConnectionType = 'local' | 'smb' | 'sftp' | 'ftp' | 's3' | 'nfs'
export type EngineType = 'rclone' | 'robocopy'
export type SyncMode = 'bidirectional' | 'unidirectional_1to2' | 'unidirectional_2to1'
export type ConflictPolicy = 'newer' | 'side1' | 'side2' | 'manual'
export type RunStatus = 'running' | 'success' | 'partial_conflicts' | 'failed'
export type TriggerKind =
  | 'logon'
  | 'boot'
  | 'interval_minutes'
  | 'interval_hours'
  | 'daily'
  | 'weekly'

export interface ScheduleTrigger {
  kind: TriggerKind
  interval?: number
  start_time?: string
  days_of_week?: string[]
  delay_seconds?: number
}

export interface ConnectionExtra {
  domain?: string
  tls_mode?: string
  provider?: string
  region?: string
  endpoint?: string
  bucket?: string
  nfs_mode?: string
}

export interface ConnectionDTO {
  id: string
  name: string
  type: ConnectionType
  host: string
  port: number
  username: string
  basePath: string
  extra: ConnectionExtra
  hasSecret: boolean
  hasSshKey: boolean
  s3AccessKey: string
  sshKeyFile: string
  createdAt: string
  updatedAt: string
}

export interface SaveConnectionRequest {
  id?: string
  name: string
  type: ConnectionType
  host: string
  port: number
  username: string
  basePath: string
  extra: ConnectionExtra
  password?: string
  sshKeyPem?: string
  sshKeyFile?: string
  sshKeyPass?: string
  s3AccessKeyId?: string
  s3SecretKey?: string
  clearSecret?: boolean
}

export interface Filters {
  include?: string[]
  exclude?: string[]
  ignore_case?: boolean
}

export interface TaskStatus {
  exists: boolean
  enabled: boolean
  state: string
  last_run_time: string
  next_run_time: string
  last_task_result: number
}

export interface RunDTO {
  id: string
  jobId: string
  jobName: string
  trigger: 'manual' | 'scheduled' | 'dry_run'
  status: RunStatus
  startedAt: string
  finishedAt: string
  filesTransferred: number
  filesDeleted: number
  bytesTransferred: number
  conflictCount: number
  errorSummary: string
  acknowledged: boolean
}

export interface RunEventDTO {
  id: number
  runId: string
  ts: string
  level: string
  action: string
  relPath: string
  detail: string
}

export interface JobDTO {
  id: string
  name: string
  side1ConnId: string
  side1ConnName: string
  side1ConnType: ConnectionType
  side1Path: string
  side2ConnId: string
  side2ConnName: string
  side2ConnType: ConnectionType
  side2Path: string
  engine: EngineType
  mode: SyncMode
  propagateDeletes: boolean
  conflictPolicy: ConflictPolicy
  maxDeletePct: number
  filters: Filters
  schedule: string
  scheduleLabel: string
  triggers: ScheduleTrigger[]
  enabled: boolean
  notifyOnError: boolean
  bisyncInitialized: boolean
  running: boolean
  pendingConflicts: number
  lastRun?: RunDTO
  taskStatus: TaskStatus
  createdAt: string
  updatedAt: string
}

export interface SaveJobRequest {
  id?: string
  name: string
  side1ConnId: string
  side1Path: string
  side2ConnId: string
  side2Path: string
  engine: EngineType
  mode: SyncMode
  propagateDeletes: boolean
  conflictPolicy: ConflictPolicy
  maxDeletePct: number
  filters: Filters
  schedule: string
  triggers?: ScheduleTrigger[]
  enabled: boolean
  notifyOnError: boolean
}

export interface ConflictDTO {
  id: string
  jobId: string
  jobName: string
  runId: string
  kind: 'file_conflict' | 'max_delete_blocked'
  relPath: string
  detail: string
  side1Path: string
  side1Size: number
  side1Mtime: string
  side2Path: string
  side2Size: number
  side2Mtime: string
  status: string
  resolvedAt: string
}

export interface DashboardDTO {
  connectionCount: number
  jobCount: number
  scheduledCount: number
  failedJobsCount: number
  pendingConflicts: number
  recentRuns: RunDTO[]
  recentErrors: RunDTO[]
}

export interface HealthCheckDTO {
  ok: boolean
  rcloneReady: boolean
  dbReady: boolean
  dpapiReady: boolean
  schedulerReady: boolean
  issues: string[]
}

export interface AppInfoDTO {
  version: string
  dbPath: string
  rclonePath: string
  rcloneVersion: string
  robocopyPath: string
  cliPath: string
  health?: HealthCheckDTO
}

export interface SyncEventPayload {
  jobId: string
  jobName: string
  level: string
  action: string
  relPath: string
  size: number
  detail: string
  time: string
}

export interface SyncFinishedPayload {
  jobId: string
  run: RunDTO
  error?: string
}

export interface DirEntry {
  name: string
  path: string
}

declare global {
  interface Window {
    go?: {
      app?: {
        Service?: Record<string, (...args: unknown[]) => Promise<unknown>>
      }
    }
    runtime?: {
      EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => () => void
    }
  }
}

function svc() {
  const s = window.go?.app?.Service
  if (!s) {
    throw new Error('Backend Wails no disponible (ejecuta la app desde novasync.exe)')
  }
  return s
}

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  const fn = svc()[method]
  if (typeof fn !== 'function') {
    throw new Error(`Método backend no encontrado: ${method}`)
  }
  return (await fn(...args)) as T
}

export const api = {
  getAppInfo: () => call<AppInfoDTO>('GetAppInfo'),
  getDataVersion: () => call<string>('GetDataVersion'),
  getDashboard: () => call<DashboardDTO>('GetDashboard'),
  listConnections: () => call<ConnectionDTO[]>('ListConnections'),
  saveConnection: (req: SaveConnectionRequest) => call<ConnectionDTO>('SaveConnection', req),
  deleteConnection: (id: string) => call<void>('DeleteConnection', id),
  testConnection: (id: string) => call<void>('TestConnection', id),
  testConnectionDraft: (req: SaveConnectionRequest) => call<void>('TestConnectionDraft', req),
  browseConnection: (connId: string, relPath: string) => call<DirEntry[]>('BrowseConnection', connId, relPath),
  browseConnectionDraft: (req: SaveConnectionRequest, relPath: string) =>
    call<DirEntry[]>('BrowseConnectionDraft', req, relPath),
  listJobs: () => call<JobDTO[]>('ListJobs'),
  saveJob: (req: SaveJobRequest) => call<JobDTO>('SaveJob', req),
  toggleJobEnabled: (id: string, enabled: boolean) => call<JobDTO>('ToggleJobEnabled', id, enabled),
  deleteJob: (id: string) => call<void>('DeleteJob', id),
  runJob: (id: string, dryRun: boolean) => call<string>('RunJob', id, dryRun),
  listRuns: (jobId: string, limit: number) => call<RunDTO[]>('ListRuns', jobId, limit),
  listRunEvents: (runId: string, limit: number) => call<RunEventDTO[]>('ListRunEvents', runId, limit),
  acknowledgeRunError: (runId: string) => call<void>('AcknowledgeRunError', runId),
  acknowledgeAllErrors: () => call<void>('AcknowledgeAllErrors'),
  listConflicts: (jobId: string) => call<ConflictDTO[]>('ListConflicts', jobId),
  resolveConflict: (conflictId: string, action: string) => call<void>('ResolveConflict', conflictId, action),
  resolveMaxDeleteConflict: (conflictId: string, forceDelete: boolean) =>
    call<void>('ResolveMaxDeleteConflict', conflictId, forceDelete),
  openConflictFolder: (filePath: string) => call<void>('OpenConflictFolder', filePath),
  pickDirectory: (title: string) => call<string>('PickDirectory', title),
  pickFile: (title: string) => call<string>('PickFile', title),
  exportConfig: () => call<string>('ExportConfig'),
  checkForUpdates: () => call<UpdateInfoDTO>('CheckForUpdates'),
  installUpdate: (downloadUrl: string, expectedSha256: string) =>
    call<void>('InstallUpdate', downloadUrl, expectedSha256)
}

export interface UpdateInfoDTO {
  currentVersion: string
  latestVersion: string
  updateAvailable: boolean
  releaseUrl: string
  downloadUrl: string
  assetName: string
  releaseNotes: string
  expectedSha256: string
}

export function eventsOn<T>(eventName: string, cb: (payload: T) => void): () => void {
  if (window.runtime?.EventsOn) {
    return window.runtime.EventsOn(eventName, (data: unknown) => cb(data as T))
  }
  return () => {}
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / Math.pow(1024, idx)
  return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`
}

export function formatDate(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('es-ES', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  })
}

export const PROTOCOL_LABELS: Record<ConnectionType, string> = {
  local: 'Carpeta Local / UNC',
  smb: 'SMB / CIFS',
  sftp: 'SSH / SFTP',
  nfs: 'NFS',
  ftp: 'FTP / FTPS',
  s3: 'Amazon S3 / Compatible'
}

export const POLICY_LABELS: Record<ConflictPolicy, string> = {
  newer: 'Más reciente',
  side1: 'Prevalece Lado A',
  side2: 'Prevalece Lado B',
  manual: 'Resolución manual'
}
