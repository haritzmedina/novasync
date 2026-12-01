import React, { useEffect, useMemo, useState } from 'react'
import { AlertTriangle, CheckCircle2, ChevronDown, ChevronRight, Loader2, X, XCircle } from 'lucide-react'
import { api, formatBytes, formatDate, JobDTO, RunDTO, RunEventDTO } from '../api'

interface Props {
  jobs: JobDTO[]
  refreshKey: number
  initialStatusFilter?: string
  onClearStatusFilter?: () => void
}

function formatEventTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso.slice(11, 19)
  return d.toLocaleTimeString('es-ES', { hour12: false })
}

export const HistoryView: React.FC<Props> = ({
  jobs,
  refreshKey,
  initialStatusFilter = '',
  onClearStatusFilter
}) => {
  const [filterJobId, setFilterJobId] = useState('')
  const [filterStatus, setFilterStatus] = useState(initialStatusFilter)
  const [runs, setRuns] = useState<RunDTO[]>([])
  const [expandedRunId, setExpandedRunId] = useState<string | null>(null)
  const [eventsMap, setEventsMap] = useState<Record<string, RunEventDTO[]>>({})

  useEffect(() => {
    setFilterStatus(initialStatusFilter)
  }, [initialStatusFilter])

  useEffect(() => {
    void api.listRuns(filterJobId, 80).then(setRuns).catch(() => setRuns([]))
    if (expandedRunId) {
      void api
        .listRunEvents(expandedRunId, 200)
        .then((evs) => setEventsMap((prev) => ({ ...prev, [expandedRunId]: evs })))
        .catch(() => {})
    }
  }, [filterJobId, refreshKey, expandedRunId])

  const filteredRuns = useMemo(() => {
    if (!filterStatus) return runs
    return runs.filter((r) => r.status === filterStatus)
  }, [runs, filterStatus])

  const toggleExpand = async (runId: string) => {
    if (expandedRunId === runId) {
      setExpandedRunId(null)
      return
    }
    setExpandedRunId(runId)
    const evs = await api.listRunEvents(runId, 200)
    setEventsMap((prev) => ({ ...prev, [runId]: evs }))
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">Historial</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-0.5">
            Registro auditable de transferencias, borrados, errores y eventos detallados
          </p>
        </div>
        <div className="flex items-center gap-2">
          {filterStatus !== '' && (
            <button
              onClick={() => {
                setFilterStatus('')
                onClearStatusFilter?.()
              }}
              className="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl bg-indigo-500/15 text-indigo-400 text-xs font-semibold hover:bg-indigo-500/25"
            >
              <span>Mostrar todos</span>
              <X className="w-3.5 h-3.5" />
            </button>
          )}
          <select
            value={filterStatus}
            onChange={(e) => {
              const v = e.target.value
              setFilterStatus(v)
              if (v === '') onClearStatusFilter?.()
            }}
            className="rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2 text-sm"
          >
            <option value="">Todos los estados</option>
            <option value="failed">Solo errores</option>
            <option value="partial_conflicts">Con conflictos</option>
            <option value="success">Correctos</option>
          </select>
          <select
            value={filterJobId}
            onChange={(e) => setFilterJobId(e.target.value)}
            className="rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 px-3.5 py-2 text-sm"
          >
            <option value="">Todas las tareas</option>
            {jobs.map((j) => (
              <option key={j.id} value={j.id}>
                {j.name}
              </option>
            ))}
          </select>
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 overflow-hidden">
        {filteredRuns.length === 0 ? (
          <div className="p-10 text-center text-sm text-slate-500 dark:text-slate-400">
            No hay ejecuciones registradas para este filtro.
          </div>
        ) : (
          <div className="divide-y divide-slate-200 dark:divide-slate-800">
            {filteredRuns.map((r) => {
              const isOpen = expandedRunId === r.id
              const events = eventsMap[r.id] ?? []
              return (
                <div key={r.id}>
                  <button
                    onClick={() => toggleExpand(r.id)}
                    className="w-full text-left px-5 py-3.5 flex items-center justify-between hover:bg-slate-50 dark:hover:bg-slate-800/40 transition-colors"
                  >
                    <div className="flex items-center gap-3 min-w-0 pr-4">
                      {isOpen ? (
                        <ChevronDown className="w-4 h-4 text-slate-400 shrink-0" />
                      ) : (
                        <ChevronRight className="w-4 h-4 text-slate-400 shrink-0" />
                      )}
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
                        <div className="text-sm font-semibold text-slate-900 dark:text-white flex items-center gap-2">
                          <span>{r.jobName || r.jobId}</span>
                          <span className="text-[11px] font-medium px-2 py-0.5 rounded-full bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300">
                            {r.trigger}
                          </span>
                        </div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate">
                          Inicio: {formatDate(r.startedAt)}
                          {r.errorSummary && <span className="text-rose-400 ml-2">· {r.errorSummary}</span>}
                        </div>
                      </div>
                    </div>

                    <div className="text-right text-xs text-slate-500 dark:text-slate-400 shrink-0">
                      <div className="font-medium text-slate-700 dark:text-slate-200">
                        +{r.filesTransferred} copiados · -{r.filesDeleted} borrados
                      </div>
                      <div>{formatBytes(r.bytesTransferred)}</div>
                    </div>
                  </button>

                  {isOpen && (
                    <div className="bg-slate-50 dark:bg-slate-950/70 px-6 py-3 border-t border-slate-200 dark:border-slate-800 max-h-64 overflow-y-auto space-y-1 font-mono text-xs">
                      {events.length === 0 ? (
                        <div className="text-slate-500">Sin eventos individuales registrados.</div>
                      ) : (
                        events.map((ev) => (
                          <div key={ev.id} className="flex gap-2 text-slate-600 dark:text-slate-300">
                            <span className="text-slate-400 shrink-0">{formatEventTime(ev.ts)}</span>
                            <span
                              className={`shrink-0 uppercase font-semibold ${
                                ev.level === 'error'
                                  ? 'text-rose-400'
                                  : ev.action === 'deleted'
                                    ? 'text-amber-400'
                                    : 'text-indigo-400'
                              }`}
                            >
                              [{ev.action}]
                            </span>
                            <span className="break-all">
                              {ev.relPath && ev.detail
                                ? `${ev.relPath}: ${ev.detail}`
                                : ev.relPath || ev.detail}
                            </span>
                          </div>
                        ))
                      )}
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
