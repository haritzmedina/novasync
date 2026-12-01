import React, { useCallback, useEffect, useRef, useState } from 'react'
import {
  AlertTriangle,
  CheckCircle2,
  FolderSync,
  History,
  LayoutDashboard,
  Loader2,
  Moon,
  Network,
  RefreshCw,
  Settings,
  ShieldCheck,
  Sun,
  Terminal,
  X
} from 'lucide-react'
import {
  api,
  AppInfoDTO,
  ConflictDTO,
  ConnectionDTO,
  DashboardDTO,
  eventsOn,
  JobDTO,
  SyncEventPayload,
  SyncFinishedPayload
} from './api'
import { ConnectionModal } from './components/ConnectionModal'
import { JobModal } from './components/JobModal'
import { ConnectionsView } from './views/ConnectionsView'
import { ConflictsView } from './views/ConflictsView'
import { DashboardView } from './views/DashboardView'
import { HistoryView } from './views/HistoryView'
import { JobsView } from './views/JobsView'
import { SettingsView } from './views/SettingsView'

type Tab = 'dashboard' | 'jobs' | 'connections' | 'conflicts' | 'history' | 'settings'

interface Toast {
  id: number
  kind: 'ok' | 'warn' | 'err'
  text: string
}

export default function App() {
  const [tab, setTab] = useState<Tab>('dashboard')
  const [darkMode, setDarkMode] = useState(true)

  const [appInfo, setAppInfo] = useState<AppInfoDTO | null>(null)
  const [dashboard, setDashboard] = useState<DashboardDTO | null>(null)
  const [connections, setConnections] = useState<ConnectionDTO[]>([])
  const [jobs, setJobs] = useState<JobDTO[]>([])
  const [conflicts, setConflicts] = useState<ConflictDTO[]>([])

  const [connModal, setConnModal] = useState<{ open: boolean; item?: ConnectionDTO | null }>({ open: false })
  const [jobModal, setJobModal] = useState<{ open: boolean; item?: JobDTO | null }>({ open: false })

  const [liveEvents, setLiveEvents] = useState<SyncEventPayload[]>([])
  const [showLiveDrawer, setShowLiveDrawer] = useState(false)
  const [drawerHeight, setDrawerHeight] = useState(180)
  const [toasts, setToasts] = useState<Toast[]>([])
  const [refreshKey, setRefreshKey] = useState(0)
  const [historyStatusFilter, setHistoryStatusFilter] = useState('')
  const dataVersionRef = useRef('')

  const startDrawerResize = (e: React.MouseEvent) => {
    e.preventDefault()
    const startY = e.clientY
    const startH = drawerHeight
    const minH = 116 // header + ~3 console lines
    const maxH = Math.max(240, Math.min(520, Math.floor(window.innerHeight * 0.55)))

    const onMove = (ev: MouseEvent) => {
      const next = Math.min(maxH, Math.max(minH, startH + (startY - ev.clientY)))
      setDrawerHeight(next)
    }
    const onUp = () => {
      window.removeEventListener('mousemove', onMove)
      window.removeEventListener('mouseup', onUp)
    }
    window.addEventListener('mousemove', onMove)
    window.addEventListener('mouseup', onUp)
  }

  const notify = useCallback((kind: Toast['kind'], text: string) => {
    const id = Date.now() + Math.random()
    setToasts((prev) => [...prev.slice(-3), { id, kind, text }])
    setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id))
    }, 5000)
  }, [])

  const refreshAll = useCallback(async () => {
    try {
      const [ver, dash, conns, jobList, confList] = await Promise.all([
        api.getDataVersion(),
        api.getDashboard(),
        api.listConnections(),
        api.listJobs(),
        api.listConflicts('')
      ])
      dataVersionRef.current = ver
      setDashboard(dash)
      setConnections(conns)
      setJobs(jobList)
      setConflicts(confList)
      setRefreshKey((k) => k + 1)
    } catch (e) {
      notify('err', e instanceof Error ? e.message : String(e))
    }
  }, [notify])

  useEffect(() => {
    void api.getAppInfo().then(setAppInfo).catch(() => {})
  }, [])

  useEffect(() => {
    document.documentElement.classList.toggle('dark', darkMode)
  }, [darkMode])

  useEffect(() => {
    void refreshAll()

    const offEvent = eventsOn<SyncEventPayload>('sync:event', (ev) => {
      if (ev.action === 'stats') return
      setLiveEvents((prev) => [...prev.slice(-99), ev])
    })

    const offFinished = eventsOn<SyncFinishedPayload>('sync:finished', (res) => {
      void refreshAll()
      if (res.error) {
        notify('err', `${res.run.jobName || 'Sincronización'}: ${res.error}`)
      } else if (res.run.status === 'partial_conflicts') {
        notify('warn', `${res.run.jobName}: completado con ${res.run.conflictCount} conflicto(s) pendiente(s)`)
      } else {
        notify(
          'ok',
          `${res.run.jobName}: +${res.run.filesTransferred} copiados, -${res.run.filesDeleted} borrados`
        )
      }
    })

    const checkBackgroundUpdates = async () => {
      try {
        const ver = await api.getDataVersion()
        if (ver && ver !== dataVersionRef.current) {
          await refreshAll()
        }
      } catch {
        /* ignore transient poll error */
      }
    }

    const pollId = window.setInterval(() => {
      void checkBackgroundUpdates()
    }, 2500)
    const onFocus = () => {
      void checkBackgroundUpdates()
    }
    window.addEventListener('focus', onFocus)

    return () => {
      offEvent()
      offFinished()
      window.clearInterval(pollId)
      window.removeEventListener('focus', onFocus)
    }
  }, [refreshAll, notify])

  useEffect(() => {
    void refreshAll()
  }, [tab, refreshAll])

  const handleDismissError = async (runId: string) => {
    try {
      await api.acknowledgeRunError(runId)
      await refreshAll()
    } catch (e) {
      notify('err', e instanceof Error ? e.message : String(e))
    }
  }

  const handleDismissAllErrors = async () => {
    try {
      await api.acknowledgeAllErrors()
      await refreshAll()
    } catch (e) {
      notify('err', e instanceof Error ? e.message : String(e))
    }
  }

  const handleRunJob = async (jobId: string, dryRun: boolean) => {
    try {
      setShowLiveDrawer(true)
      setLiveEvents([])
      await api.runJob(jobId, dryRun)
      await refreshAll()
    } catch (e) {
      notify('err', e instanceof Error ? e.message : String(e))
    }
  }

  const handleDeleteConn = async (c: ConnectionDTO) => {
    if (!window.confirm(`¿Eliminar la conexión "${c.name}"?`)) return
    try {
      await api.deleteConnection(c.id)
      notify('ok', `Conexión "${c.name}" eliminada`)
      await refreshAll()
    } catch (e) {
      notify('err', e instanceof Error ? e.message : String(e))
    }
  }

  const handleDeleteJob = async (j: JobDTO) => {
    if (!window.confirm(`¿Eliminar la tarea "${j.name}" y su tarea programada en Windows?`)) return
    try {
      await api.deleteJob(j.id)
      notify('ok', `Tarea "${j.name}" eliminada`)
      await refreshAll()
    } catch (e) {
      notify('err', e instanceof Error ? e.message : String(e))
    }
  }

  const handleToggleJob = async (j: JobDTO) => {
    try {
      await api.toggleJobEnabled(j.id, !j.enabled)
      await refreshAll()
    } catch (e) {
      notify('err', e instanceof Error ? e.message : String(e))
    }
  }

  const runningCount = jobs.filter((j) => j.running).length
  const navItems: { id: Tab; label: string; icon: React.ComponentType<{ className?: string }>; badge?: number }[] = [
    { id: 'dashboard', label: 'Resumen', icon: LayoutDashboard },
    { id: 'jobs', label: 'Sincronizaciones', icon: FolderSync },
    { id: 'connections', label: 'Conexiones', icon: Network },
    { id: 'conflicts', label: 'Conflictos', icon: AlertTriangle, badge: conflicts.length },
    { id: 'history', label: 'Historial', icon: History },
    { id: 'settings', label: 'Ajustes', icon: Settings }
  ]

  return (
    <div className="h-screen flex bg-slate-100 dark:bg-slate-950 text-slate-900 dark:text-slate-100">
      {/* Sidebar */}
      <aside className="w-56 shrink-0 border-r border-slate-200 dark:border-slate-800/80 bg-white dark:bg-slate-900/90 flex flex-col justify-between p-3.5">
        <div className="space-y-6">
          <div className="flex items-center gap-3 px-2 pt-1">
            <div className="w-9 h-9 rounded-xl bg-gradient-to-br from-indigo-500 to-cyan-500 flex items-center justify-center shadow-lg shadow-indigo-500/25">
              <RefreshCw className="w-5 h-5 text-white" />
            </div>
            <div>
              <div className="text-base font-bold tracking-tight text-slate-900 dark:text-white">NovaSync</div>
            </div>
          </div>

          <nav className="space-y-1">
            {navItems.map((item) => {
              const Icon = item.icon
              const active = tab === item.id
              return (
                <button
                  key={item.id}
                  onClick={() => {
                    if (item.id === 'history') {
                      setHistoryStatusFilter('')
                    }
                    setTab(item.id)
                  }}
                  className={`w-full flex items-center justify-between px-3 py-2.5 rounded-xl text-sm font-medium transition-all ${
                    active
                      ? 'bg-indigo-600 text-white shadow-md shadow-indigo-600/20'
                      : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800/70'
                  }`}
                >
                  <span className="flex items-center gap-3">
                    <Icon className="w-4 h-4" />
                    {item.label}
                  </span>
                  {item.badge !== undefined && item.badge > 0 && (
                    <span
                      className={`px-2 py-0.5 rounded-full text-xs font-bold ${
                        active ? 'bg-white/20 text-white' : 'bg-amber-500/20 text-amber-400'
                      }`}
                    >
                      {item.badge}
                    </span>
                  )}
                </button>
              )
            })}
          </nav>
        </div>

        <div className="space-y-2 pt-4 border-t border-slate-200 dark:border-slate-800">
          {runningCount > 0 && (
            <button
              onClick={() => setShowLiveDrawer((v) => !v)}
              className="w-full flex items-center gap-2 px-3 py-2 rounded-xl bg-indigo-500/15 text-indigo-400 text-xs font-semibold"
            >
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
              {runningCount} sincronización activa
            </button>
          )}
          <div className="flex items-center justify-between px-2 text-xs text-slate-500 dark:text-slate-400">
            <span
              className="inline-flex items-center gap-1.5"
              title={
                appInfo?.health && !appInfo.health.ok
                  ? appInfo.health.issues.join(' · ')
                  : 'Instalación verificada: motor, base de datos y seguridad listos'
              }
            >
              {appInfo?.health && !appInfo.health.ok ? (
                <>
                  <AlertTriangle className="w-3.5 h-3.5 text-amber-500" />
                  <span className="text-amber-500 font-medium">Revisar entorno</span>
                </>
              ) : (
                <>
                  <ShieldCheck className="w-3.5 h-3.5 text-emerald-500" />
                  <span>Sistema listo</span>
                </>
              )}
            </span>
            <div className="flex items-center gap-1">
              <button
                onClick={() => void refreshAll()}
                title="Recargar datos de pantalla"
                className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                <RefreshCw className="w-3.5 h-3.5" />
              </button>
              <button
                onClick={() => setShowLiveDrawer((v) => !v)}
                title="Consola en vivo"
                className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                <Terminal className="w-3.5 h-3.5" />
              </button>
              <button
                onClick={() => setDarkMode((d) => !d)}
                title="Cambiar tema"
                className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                {darkMode ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
              </button>
            </div>
          </div>
        </div>
      </aside>

      {/* Main Content */}
      <div className="flex-1 flex flex-col min-w-0">
        {appInfo?.health && !appInfo.health.ok && (
          <div className="px-7 py-2.5 bg-amber-500/15 border-b border-amber-500/30 text-amber-300 text-xs flex items-center gap-2">
            <AlertTriangle className="w-4 h-4 shrink-0" />
            <span>
              <strong>Comprobación de inicio:</strong> {appInfo.health.issues.join(' · ')}
            </span>
          </div>
        )}
        <main className="flex-1 overflow-y-auto p-7">
          {tab === 'dashboard' && (
            <DashboardView
              dashboard={dashboard}
              jobs={jobs}
              onRunJob={handleRunJob}
              onDismissError={(runId) => void handleDismissError(runId)}
              onDismissAllErrors={() => void handleDismissAllErrors()}
              onNavigate={(t, status) => {
                if (t === 'history') {
                  setHistoryStatusFilter(status ?? '')
                }
                setTab(t)
              }}
            />
          )}
          {tab === 'jobs' && (
            <JobsView
              jobs={jobs}
              connections={connections}
              onCreate={() => setJobModal({ open: true, item: null })}
              onEdit={(j) => setJobModal({ open: true, item: j })}
              onDelete={handleDeleteJob}
              onToggleEnabled={handleToggleJob}
              onRun={handleRunJob}
            />
          )}
          {tab === 'connections' && (
            <ConnectionsView
              connections={connections}
              onCreate={() => setConnModal({ open: true, item: null })}
              onEdit={(c) => setConnModal({ open: true, item: c })}
              onDelete={handleDeleteConn}
            />
          )}
          {tab === 'conflicts' && (
            <ConflictsView
              conflicts={conflicts}
              onResolved={() => {
                notify('ok', 'Conflicto resuelto correctamente')
                void refreshAll()
              }}
              onError={(msg) => notify('err', msg)}
            />
          )}
          {tab === 'history' && (
            <HistoryView
              jobs={jobs}
              refreshKey={refreshKey}
              initialStatusFilter={historyStatusFilter}
              onClearStatusFilter={() => setHistoryStatusFilter('')}
            />
          )}
          {tab === 'settings' && (
            <SettingsView
              appInfo={appInfo}
              darkMode={darkMode}
              onToggleTheme={() => setDarkMode((d) => !d)}
            />
          )}
        </main>

        {/* Live Runner Drawer */}
        {showLiveDrawer && (
          <div
            style={{ height: `${drawerHeight}px` }}
            className="shrink-0 border-t border-slate-200 dark:border-slate-800 bg-slate-950 text-slate-200 flex flex-col"
          >
            <div
              onMouseDown={startDrawerResize}
              title="Arrastra arriba o abajo para redimensionar"
              className="h-2.5 flex items-center justify-center cursor-ns-resize hover:bg-indigo-500/20 transition-colors select-none"
            >
              <div className="w-10 h-1 rounded-full bg-slate-700" />
            </div>
            <div className="flex items-center justify-between px-4 py-1 border-b border-slate-800 text-xs">
              <span className="font-semibold flex items-center gap-2 text-indigo-400">
                <Terminal className="w-3.5 h-3.5" />
                Actividad en vivo
              </span>
              <button onClick={() => setShowLiveDrawer(false)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="flex-1 overflow-y-auto px-4 py-2 font-mono text-xs space-y-1">
              {liveEvents.length === 0 ? (
                <div className="text-slate-500">Esperando eventos de rclone / robocopy...</div>
              ) : (
                liveEvents.map((ev, i) => (
                  <div key={i} className="flex gap-2">
                    <span className="text-slate-500 shrink-0">{ev.time}</span>
                    <span className="text-cyan-400 shrink-0">[{ev.jobName}]</span>
                    <span
                      className={`shrink-0 ${
                        ev.level === 'error'
                          ? 'text-rose-400'
                          : ev.action === 'deleted'
                            ? 'text-amber-400'
                            : 'text-emerald-400'
                      }`}
                    >
                      {ev.action}
                    </span>
                    <span className="break-all">
                      {ev.relPath && ev.detail ? `${ev.relPath}: ${ev.detail}` : ev.relPath || ev.detail}
                    </span>
                  </div>
                ))
              )}
            </div>
          </div>
        )}
      </div>

      {/* Modals */}
      {connModal.open && (
        <ConnectionModal
          initial={connModal.item}
          onClose={() => setConnModal({ open: false })}
          onSaved={() => {
            setConnModal({ open: false })
            notify('ok', 'Conexión guardada')
            void refreshAll()
          }}
        />
      )}
      {jobModal.open && (
        <JobModal
          initial={jobModal.item}
          connections={connections}
          onClose={() => setJobModal({ open: false })}
          onSaved={() => {
            setJobModal({ open: false })
            notify('ok', 'Tarea guardada y sincronizada con Windows Task Scheduler')
            void refreshAll()
          }}
        />
      )}

      {/* Toasts */}
      <div className="fixed bottom-4 right-4 z-50 space-y-2 max-w-md">
        {toasts.map((t) => (
          <div
            key={t.id}
            className={`flex items-center gap-2.5 px-4 py-3 rounded-xl shadow-xl border text-sm font-medium ${
              t.kind === 'ok'
                ? 'bg-emerald-950/95 border-emerald-500/40 text-emerald-200'
                : t.kind === 'warn'
                  ? 'bg-amber-950/95 border-amber-500/40 text-amber-200'
                  : 'bg-rose-950/95 border-rose-500/40 text-rose-200'
            }`}
          >
            {t.kind === 'ok' ? (
              <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0" />
            ) : (
              <AlertTriangle className="w-4 h-4 shrink-0" />
            )}
            <span>{t.text}</span>
          </div>
        ))}
      </div>
    </div>
  )
}
