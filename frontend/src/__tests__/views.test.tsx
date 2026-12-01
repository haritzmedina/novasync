import React from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { DashboardView } from '../views/DashboardView'
import { ConflictsView } from '../views/ConflictsView'
import { ConnectionsView } from '../views/ConnectionsView'
import { JobModal } from '../components/JobModal'
import type { ConflictDTO, ConnectionDTO, DashboardDTO, JobDTO } from '../api'

const mockApi = vi.hoisted(() => ({
  resolveConflict: vi.fn(),
  resolveMaxDeleteConflict: vi.fn(),
  testConnection: vi.fn(),
  saveJob: vi.fn(),
  browseConnection: vi.fn()
}))

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      ...mockApi
    }
  }
})

const sampleConnections: ConnectionDTO[] = [
  {
    id: 'conn-1',
    name: 'Local E',
    type: 'local',
    host: '',
    port: 0,
    username: '',
    basePath: 'E:\\SyncTest',
    extra: {},
    hasSecret: false,
    hasSshKey: false,
    s3AccessKey: '',
    sshKeyFile: '',
    createdAt: '2026-11-28T10:00:00Z',
    updatedAt: '2026-11-28T10:00:00Z'
  },
  {
    id: 'conn-2',
    name: 'NAS SMB',
    type: 'smb',
    host: 'datastore',
    port: 445,
    username: 'sync',
    basePath: 'Musica',
    extra: {},
    hasSecret: true,
    hasSshKey: false,
    s3AccessKey: '',
    sshKeyFile: '',
    createdAt: '2026-11-28T10:00:00Z',
    updatedAt: '2026-11-28T10:00:00Z'
  }
]

const sampleJob: JobDTO = {
  id: 'job-1',
  name: 'Musica Sync',
  side1ConnId: 'conn-1',
  side1Name: 'Local E',
  side1Type: 'local',
  side1Path: '',
  side2ConnId: 'conn-2',
  side2Name: 'NAS SMB',
  side2Type: 'smb',
  side2Path: '',
  engine: 'rclone',
  mode: 'bidirectional',
  propagateDeletes: true,
  conflictPolicy: 'manual',
  maxDeletePct: 75,
  filters: {},
  schedule: '',
  triggers: [{ kind: 'interval_minutes', interval: 1, start_time: '00:00' }],
  enabled: true,
  notifyOnError: true,
  bisyncInitialized: true,
  running: false,
  createdAt: '2026-11-28T10:00:00Z',
  updatedAt: '2026-11-28T10:00:00Z'
}

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

beforeEach(() => {
  mockApi.resolveConflict.mockResolvedValue(undefined)
  mockApi.resolveMaxDeleteConflict.mockResolvedValue(undefined)
  mockApi.testConnection.mockResolvedValue(undefined)
  mockApi.saveJob.mockResolvedValue(sampleJob)
})

describe('DashboardView', () => {
  it('renders KPI counts and active error dismissal controls', () => {
    const dashboard: DashboardDTO = {
      connectionCount: 2,
      jobCount: 1,
      scheduledCount: 1,
      pendingConflicts: 1,
      failedJobsCount: 1,
      recentRuns: [],
      recentErrors: [
        {
          id: 'run-err-1',
          jobId: 'job-1',
          jobName: 'Musica Sync',
          trigger: 'scheduled',
          status: 'failed',
          startedAt: '2026-11-28T10:01:00Z',
          finishedAt: '2026-11-28T10:01:02Z',
          filesTransferred: 0,
          filesDeleted: 0,
          bytesTransferred: 0,
          conflictCount: 0,
          errorSummary: 'pre-flight reachability check failed',
          acknowledged: false
        }
      ]
    }
    const onDismissError = vi.fn()
    const onDismissAllErrors = vi.fn()

    render(
      <DashboardView
        dashboard={dashboard}
        jobs={[sampleJob]}
        onRunJob={vi.fn()}
        onNavigate={vi.fn()}
        onDismissError={onDismissError}
        onDismissAllErrors={onDismissAllErrors}
      />
    )

    expect(screen.getByText('Errores de sincronización activos')).toBeInTheDocument()
    expect(screen.getByText('pre-flight reachability check failed')).toBeInTheDocument()

    fireEvent.click(screen.getByTitle('Limpiar aviso del resumen'))
    expect(onDismissError).toHaveBeenCalledWith('run-err-1')

    fireEvent.click(screen.getByText('Limpiar todos'))
    expect(onDismissAllErrors).toHaveBeenCalledTimes(1)
  })
})

describe('ConflictsView', () => {
  it('requires two-step confirmation before forcing massive deletes', async () => {
    const conflict: ConflictDTO = {
      id: 'conf-1',
      jobId: 'job-1',
      jobName: 'Musica Sync',
      runId: 'run-1',
      kind: 'max_delete_blocked',
      relPath: 'Freno de borrado masivo (--max-delete)',
      detail: 'too many deletes (>75%, 80 of 100)',
      side1Path: '',
      side1Size: 0,
      side1Mtime: '',
      side2Path: '',
      side2Size: 0,
      side2Mtime: '',
      status: 'pending',
      resolvedAt: ''
    }
    const onResolved = vi.fn()

    render(<ConflictsView conflicts={[conflict]} onResolved={onResolved} onError={vi.fn()} />)

    fireEvent.click(screen.getByText('Permitir borrados y sincronizar ahora'))
    expect(mockApi.resolveMaxDeleteConflict).not.toHaveBeenCalled()

    fireEvent.click(screen.getByText('Sí, borrar todos y sincronizar'))
    await waitFor(() => {
      expect(mockApi.resolveMaxDeleteConflict).toHaveBeenCalledWith('conf-1', true)
      expect(onResolved).toHaveBeenCalledTimes(1)
    })
  })
})

describe('JobModal', () => {
  it('keeps advanced options collapsed by default and toggles --max-delete help tooltip', () => {
    render(
      <JobModal
        connections={sampleConnections}
        onClose={vi.fn()}
        onSaved={vi.fn()}
      />
    )

    expect(screen.queryByText('Freno --max-delete')).not.toBeInTheDocument()

    fireEvent.click(screen.getByText('Opciones avanzadas'))
    expect(screen.getByText('Freno --max-delete')).toBeInTheDocument()
    expect(screen.getByText('75%')).toBeInTheDocument()

    fireEvent.click(screen.getByTitle('¿Cómo funciona ante caídas de red o carpetas vacías?'))
    expect(screen.getByText(/1\. Red caída:/)).toBeInTheDocument()
  })
})

describe('ConnectionsView', () => {
  it('tests a connection and reports ok state', async () => {
    render(
      <ConnectionsView
        connections={sampleConnections}
        onCreate={vi.fn()}
        onEdit={vi.fn()}
        onDelete={vi.fn()}
      />
    )

    const testButtons = screen.getAllByText('Probar conexión')
    fireEvent.click(testButtons[0])

    await waitFor(() => {
      expect(mockApi.testConnection).toHaveBeenCalledWith('conn-1')
      expect(screen.getByText('Conectado')).toBeInTheDocument()
    })
  })
})
