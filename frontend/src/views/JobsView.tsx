import React from 'react'
import {
  AlertTriangle,
  ArrowLeft,
  ArrowLeftRight,
  ArrowRight,
  BellOff,
  CalendarClock,
  Edit3,
  Eye,
  Play,
  Plus,
  Power,
  Trash2
} from 'lucide-react'
import { ConnectionDTO, formatDate, JobDTO, POLICY_LABELS } from '../api'

interface Props {
  jobs: JobDTO[]
  connections: ConnectionDTO[]
  onCreate: () => void
  onEdit: (job: JobDTO) => void
  onDelete: (job: JobDTO) => void
  onToggleEnabled: (job: JobDTO) => void
  onRun: (jobId: string, dryRun: boolean) => void
}

export const JobsView: React.FC<Props> = ({
  jobs,
  connections,
  onCreate,
  onEdit,
  onDelete,
  onToggleEnabled,
  onRun
}) => {
  const modeBadge = (job: JobDTO) => {
    switch (job.mode) {
      case 'bidirectional':
        return (
          <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-medium bg-indigo-500/15 text-indigo-400">
            <ArrowLeftRight className="w-3 h-3" /> Bidireccional
          </span>
        )
      case 'unidirectional_2to1':
        return (
          <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-medium bg-cyan-500/15 text-cyan-400">
            <ArrowLeft className="w-3 h-3" /> Unidireccional B → A
          </span>
        )
      default:
        return (
          <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-medium bg-cyan-500/15 text-cyan-400">
            <ArrowRight className="w-3 h-3" /> Unidireccional A → B
          </span>
        )
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">Sincronizaciones</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-0.5">
            Configura reglas de sincronización, borrados, conflictos y tareas programadas de Windows
          </p>
        </div>
        <button
          disabled={connections.length === 0}
          onClick={onCreate}
          title={connections.length === 0 ? 'Crea al menos una conexión primero' : ''}
          className="inline-flex items-center gap-2 px-4 py-2.5 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-semibold shadow-lg shadow-indigo-600/20 disabled:opacity-50"
        >
          <Plus className="w-4 h-4" />
          Nueva tarea
        </button>
      </div>

      {jobs.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 dark:border-slate-800 p-12 text-center">
          <p className="text-base font-medium text-slate-700 dark:text-slate-200">
            No hay tareas de sincronización configuradas
          </p>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
            {connections.length === 0
              ? 'Primero añade tus conexiones en la pestaña Conexiones.'
              : 'Pulsa "Nueva tarea" para enlazar dos carpetas o servidores.'}
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {jobs.map((job) => (
            <div
              key={job.id}
              className={`rounded-2xl border p-5 transition-all bg-white dark:bg-slate-900/75 ${
                job.enabled
                  ? 'border-slate-200 dark:border-slate-800'
                  : 'border-slate-200/60 dark:border-slate-800/50 opacity-70'
              }`}
            >
              <div className="flex items-start justify-between gap-4">
                <div className="space-y-2 min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-base font-semibold text-slate-900 dark:text-white">{job.name}</h3>
                    {modeBadge(job)}
                    {job.pendingConflicts > 0 && (
                      <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-semibold bg-amber-500/20 text-amber-400">
                        <AlertTriangle className="w-3 h-3" /> {job.pendingConflicts} conflicto(s)
                      </span>
                    )}
                    {!job.propagateDeletes && (
                      <span className="px-2 py-0.5 rounded-full text-xs font-medium bg-emerald-500/10 text-emerald-500">
                        Sin borrados
                      </span>
                    )}
                  </div>

                  <div className="text-sm text-slate-600 dark:text-slate-300 flex flex-wrap items-center gap-2">
                    <span className="font-medium text-slate-800 dark:text-slate-100">
                      {job.side1ConnName}
                      {job.side1Path ? `/${job.side1Path}` : ''}
                    </span>
                    <span className="text-slate-400">
                      {job.mode === 'bidirectional' ? '⇄' : job.mode === 'unidirectional_2to1' ? '←' : '→'}
                    </span>
                    <span className="font-medium text-slate-800 dark:text-slate-100">
                      {job.side2ConnName}
                      {job.side2Path ? `/${job.side2Path}` : ''}
                    </span>
                    <span className="text-xs text-slate-400">
                      · {POLICY_LABELS[job.conflictPolicy]} · {job.engine}
                      {job.propagateDeletes ? ` · máx ${job.maxDeletePct}%` : ''}
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-4 text-xs text-slate-500 dark:text-slate-400 pt-1">
                    <span
                      className="inline-flex items-center gap-1.5"
                      title={
                        job.triggers && job.triggers.length > 0
                          ? job.triggers.map((t) => t.kind).join(', ')
                          : 'Solo manual'
                      }
                    >
                      <CalendarClock className="w-3.5 h-3.5 text-indigo-400" />
                      {job.scheduleLabel}
                      {job.triggers && job.triggers.length > 1 && (
                        <span className="px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-400 text-[10px] font-semibold">
                          {job.triggers.length} reglas
                        </span>
                      )}
                      {job.taskStatus?.exists && (
                        <span className="text-emerald-500 font-medium">
                          · Task Scheduler ({job.taskStatus.state || 'Listo'})
                        </span>
                      )}
                    </span>
                    {job.taskStatus?.next_run_time && (
                      <span>Próxima: {formatDate(job.taskStatus.next_run_time)}</span>
                    )}
                    {job.lastRun && (
                      <span>
                        Última: {formatDate(job.lastRun.startedAt)} ({job.lastRun.status})
                      </span>
                    )}
                    {!job.notifyOnError && (
                      <span className="inline-flex items-center gap-1 text-slate-400" title="Notificaciones de Windows desactivadas para esta tarea">
                        <BellOff className="w-3.5 h-3.5" /> Sin avisos
                      </span>
                    )}
                  </div>
                </div>

                {/* Action buttons */}
                <div className="flex items-center gap-1.5 shrink-0">
                  <button
                    disabled={job.running}
                    onClick={() => onRun(job.id, true)}
                    title="Simulación segura (--dry-run)"
                    className="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium disabled:opacity-50"
                  >
                    <Eye className="w-3.5 h-3.5" />
                    Simular
                  </button>
                  <button
                    disabled={job.running}
                    onClick={() => onRun(job.id, false)}
                    className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-semibold shadow-sm disabled:opacity-50"
                  >
                    <Play className="w-3.5 h-3.5" />
                    {job.running ? 'Ejecutando...' : 'Sincronizar'}
                  </button>
                  <button
                    onClick={() => onToggleEnabled(job)}
                    title={job.enabled ? 'Desactivar programación' : 'Activar programación'}
                    className={`p-2 rounded-xl border border-slate-200 dark:border-slate-800 hover:bg-slate-100 dark:hover:bg-slate-800 ${
                      job.enabled ? 'text-emerald-500' : 'text-slate-400'
                    }`}
                  >
                    <Power className="w-4 h-4" />
                  </button>
                  <button
                    onClick={() => onEdit(job)}
                    title="Editar"
                    className="p-2 rounded-xl border border-slate-200 dark:border-slate-800 hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500 hover:text-slate-900 dark:hover:text-white"
                  >
                    <Edit3 className="w-4 h-4" />
                  </button>
                  <button
                    onClick={() => onDelete(job)}
                    title="Eliminar"
                    className="p-2 rounded-xl border border-slate-200 dark:border-slate-800 hover:bg-rose-500/10 text-slate-500 hover:text-rose-500"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
