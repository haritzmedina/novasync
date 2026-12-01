import React from 'react'
import {
  Activity,
  AlertTriangle,
  CalendarClock,
  CheckCircle2,
  FolderSync,
  Loader2,
  Network,
  Play,
  X,
  XCircle
} from 'lucide-react'
import { DashboardDTO, formatBytes, formatDate, JobDTO } from '../api'

interface Props {
  dashboard: DashboardDTO | null
  jobs: JobDTO[]
  onRunJob: (jobId: string, dryRun: boolean) => void
  onNavigate: (tab: 'jobs' | 'connections' | 'conflicts' | 'history', historyStatus?: string) => void
  onDismissError: (runId: string) => void
  onDismissAllErrors: () => void
}

export const DashboardView: React.FC<Props> = ({
  dashboard,
  jobs,
  onRunJob,
  onNavigate,
  onDismissError,
  onDismissAllErrors
}) => {
  const failedCount = dashboard?.failedJobsCount ?? 0
  const pendingConflicts = dashboard?.pendingConflicts ?? 0

  const cards = [
    {
      label: 'Conexiones',
      value: dashboard?.connectionCount ?? 0,
      icon: Network,
      accent: 'text-cyan-400 bg-cyan-500/10',
      highlight: false,
      onClick: () => onNavigate('connections')
    },
    {
      label: 'Tareas',
      value: dashboard?.jobCount ?? 0,
      icon: FolderSync,
      accent: 'text-indigo-400 bg-indigo-500/10',
      highlight: false,
      onClick: () => onNavigate('jobs')
    },
    {
      label: 'Programadas',
      value: dashboard?.scheduledCount ?? 0,
      icon: CalendarClock,
      accent: 'text-emerald-400 bg-emerald-500/10',
      highlight: false,
      onClick: () => onNavigate('jobs')
    },
    {
      label: 'Errores activos',
      value: failedCount,
      icon: XCircle,
      accent: failedCount > 0 ? 'text-rose-400 bg-rose-500/15' : 'text-slate-400 bg-slate-500/10',
      highlight: failedCount > 0,
      onClick: () => onNavigate('history', 'failed')
    },
    {
      label: 'Conflictos',
      value: pendingConflicts,
      icon: AlertTriangle,
      accent: pendingConflicts > 0 ? 'text-amber-400 bg-amber-500/15' : 'text-slate-400 bg-slate-500/10',
      highlight: false,
      onClick: () => onNavigate('conflicts')
    }
  ]

  const recentErrors = dashboard?.recentErrors ?? []

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">Resumen</h1>
        <p className="text-sm text-slate-500 dark:text-slate-400 mt-0.5">
          Estado general de sincronizaciones, errores activos y programaciones de Windows
        </p>
      </div>

      {/* KPI Grid */}
      <div className="grid grid-cols-2 lg:grid-cols-5 gap-4">
        {cards.map((c) => {
          const Icon = c.icon
          return (
            <button
              key={c.label}
              onClick={c.onClick}
              className={`text-left p-4 rounded-2xl border bg-white dark:bg-slate-900/70 transition-all shadow-sm ${
                c.highlight
                  ? 'border-rose-500/40 hover:border-rose-500/70'
                  : 'border-slate-200 dark:border-slate-800/90 hover:border-indigo-500/40'
              }`}
            >
              <div className="flex items-center justify-between">
                <div className={`p-2.5 rounded-xl ${c.accent}`}>
                  <Icon className="w-5 h-5" />
                </div>
                <span className="text-3xl font-bold text-slate-900 dark:text-white">{c.value}</span>
              </div>
              <div className="mt-3 text-sm font-medium text-slate-600 dark:text-slate-300">{c.label}</div>
            </button>
          )
        })}
      </div>

      {/* Active Sync Errors Panel */}
      {recentErrors.length > 0 && (
        <div className="rounded-2xl border border-rose-500/35 bg-rose-500/5 dark:bg-rose-950/20 p-5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-base font-semibold text-rose-500 flex items-center gap-2">
              <XCircle className="w-4 h-4" />
              Errores de sincronización activos
            </h2>
            <div className="flex items-center gap-3">
              <button
                onClick={onDismissAllErrors}
                className="text-xs font-medium px-2.5 py-1 rounded-lg border border-rose-500/30 hover:bg-rose-500/15 text-rose-400"
              >
                Limpiar todos
              </button>
              <button
                onClick={() => onNavigate('history', 'failed')}
                className="text-xs font-medium text-rose-400 hover:text-rose-300"
              >
                Ver en Historial
              </button>
            </div>
          </div>
          <div className="space-y-2">
            {recentErrors.map((errRun) => {
              const jobObj = jobs.find((j) => j.id === errRun.jobId)
              return (
                <div
                  key={errRun.id}
                  className="flex items-start justify-between gap-4 p-3 rounded-xl border border-rose-500/25 bg-white dark:bg-slate-900/80"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="text-sm font-semibold text-slate-900 dark:text-white flex items-center gap-2">
                      <span>{errRun.jobName || errRun.jobId}</span>
                      <span className="text-[11px] font-medium px-2 py-0.5 rounded-full bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-300">
                        {errRun.trigger === 'scheduled' ? 'Programada' : 'Manual'}
                      </span>
                      <span className="text-xs font-normal text-slate-400">{formatDate(errRun.startedAt)}</span>
                    </div>
                    <p className="text-xs text-rose-500 dark:text-rose-400 break-all">
                      {errRun.errorSummary || 'Error durante la sincronización'}
                    </p>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    {jobObj && (
                      <button
                        disabled={jobObj.running}
                        onClick={() => onRunJob(jobObj.id, false)}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-rose-500/30 hover:bg-rose-500/15 text-rose-400 text-xs font-semibold disabled:opacity-50"
                      >
                        <Play className="w-3 h-3" />
                        Reintentar
                      </button>
                    )}
                    <button
                      onClick={() => onDismissError(errRun.id)}
                      title="Limpiar aviso del resumen"
                      className="p-1.5 rounded-lg text-slate-400 hover:text-slate-200 hover:bg-slate-800"
                    >
                      <X className="w-4 h-4" />
                    </button>
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      )}

      <div className="grid grid-cols-12 gap-5">
        {/* Quick Actions */}
        <div className="col-span-5 rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/70 p-5">
          <div className="flex items-center justify-between mb-4">
            <h2 className="text-base font-semibold text-slate-900 dark:text-white">Ejecución rápida</h2>
            <button
              onClick={() => onNavigate('jobs')}
              className="text-xs font-medium text-indigo-500 hover:text-indigo-400"
            >
              Ver todas
            </button>
          </div>
          {jobs.length === 0 ? (
            <div className="py-10 text-center text-sm text-slate-500 dark:text-slate-400">
              Aún no tienes tareas creadas. Crea primero tus conexiones y luego una sincronización.
            </div>
          ) : (
            <div className="space-y-2.5">
              {jobs.slice(0, 5).map((j) => (
                <div
                  key={j.id}
                  className="flex items-center justify-between p-3 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/60"
                >
                  <div className="min-w-0 pr-3">
                    <div className="text-sm font-semibold text-slate-900 dark:text-white truncate">{j.name}</div>
                    <div className="text-xs text-slate-500 dark:text-slate-400 truncate">
                      {j.side1ConnName} → {j.side2ConnName} · {j.scheduleLabel}
                    </div>
                  </div>
                  <button
                    disabled={j.running}
                    onClick={() => onRunJob(j.id, false)}
                    className="shrink-0 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-semibold disabled:opacity-50"
                  >
                    {j.running ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Play className="w-3.5 h-3.5" />}
                    {j.running ? 'En curso' : 'Sincronizar'}
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Recent Runs */}
        <div className="col-span-7 rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/70 p-5">
          <div className="flex items-center justify-between mb-4">
            <h2 className="text-base font-semibold text-slate-900 dark:text-white flex items-center gap-2">
              <Activity className="w-4 h-4 text-indigo-400" />
              Últimas ejecuciones
            </h2>
            <button
              onClick={() => onNavigate('history', '')}
              className="text-xs font-medium text-indigo-500 hover:text-indigo-400"
            >
              Historial completo
            </button>
          </div>
          {!dashboard?.recentRuns || dashboard.recentRuns.length === 0 ? (
            <div className="py-10 text-center text-sm text-slate-500 dark:text-slate-400">
              No hay ejecuciones registradas todavía.
            </div>
          ) : (
            <div className="space-y-2">
              {dashboard.recentRuns.map((r) => (
                <div
                  key={r.id}
                  className="flex items-center justify-between gap-3 p-3 rounded-xl border border-slate-200 dark:border-slate-800/80 text-sm"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    {r.status === 'running' ? (
                      <Loader2 className="w-4 h-4 text-indigo-400 animate-spin shrink-0" />
                    ) : r.status === 'success' ? (
                      <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0" />
                    ) : r.status === 'partial_conflicts' ? (
                      <AlertTriangle className="w-4 h-4 text-amber-500 shrink-0" />
                    ) : (
                      <XCircle className="w-4 h-4 text-rose-500 shrink-0" />
                    )}
                    <div className="min-w-0">
                      <div className="font-medium text-slate-900 dark:text-slate-100 truncate">
                        {r.jobName || r.jobId}
                        {r.trigger === 'dry_run' && (
                          <span className="ml-2 text-[11px] px-2 py-0.5 rounded-full bg-slate-200 dark:bg-slate-800 text-slate-600 dark:text-slate-300">
                            Simulación
                          </span>
                        )}
                        {r.trigger === 'scheduled' && (
                          <span className="ml-2 text-[11px] px-2 py-0.5 rounded-full bg-indigo-500/15 text-indigo-400">
                            Programada
                          </span>
                        )}
                      </div>
                      <div className="text-xs text-slate-500 dark:text-slate-400 truncate">
                        {formatDate(r.startedAt)}
                        {r.status === 'failed' && r.errorSummary && (
                          <span className="text-rose-400 ml-2">· {r.errorSummary}</span>
                        )}
                      </div>
                    </div>
                  </div>
                  <div className="text-right text-xs text-slate-500 dark:text-slate-400 shrink-0">
                    <div>
                      +{r.filesTransferred} / -{r.filesDeleted} fich.
                    </div>
                    <div>{formatBytes(r.bytesTransferred)}</div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
