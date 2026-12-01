import React, { useState } from 'react'
import { AlertTriangle, Check, Copy, FolderOpen, Loader2, ShieldAlert, Trash2, XCircle } from 'lucide-react'
import { api, ConflictDTO, formatBytes, formatDate } from '../api'

interface Props {
  conflicts: ConflictDTO[]
  onResolved: () => void
  onError: (msg: string) => void
}

export const ConflictsView: React.FC<Props> = ({ conflicts, onResolved, onError }) => {
  const [busyId, setBusyId] = useState<string | null>(null)
  const [confirmForceId, setConfirmForceId] = useState<string | null>(null)

  const resolve = async (id: string, action: 'resolved_side1' | 'resolved_side2' | 'resolved_both') => {
    setBusyId(id)
    try {
      await api.resolveConflict(id, action)
      onResolved()
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyId(null)
    }
  }

  const resolveMaxDelete = async (id: string, forceDelete: boolean) => {
    setBusyId(id)
    try {
      await api.resolveMaxDeleteConflict(id, forceDelete)
      setConfirmForceId(null)
      onResolved()
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">Conflictos</h1>
        <p className="text-sm text-slate-500 dark:text-slate-400 mt-0.5">
          Resuelve manualmente ficheros en conflicto o bloqueos de borrado masivo (--max-delete)
        </p>
      </div>

      {conflicts.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 dark:border-slate-800 p-12 text-center">
          <Check className="w-8 h-8 text-emerald-500 mx-auto mb-2" />
          <p className="text-base font-medium text-slate-700 dark:text-slate-200">
            No hay conflictos pendientes
          </p>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
            Todas tus sincronizaciones y protecciones de borrado están al día.
          </p>
        </div>
      ) : (
        <div className="space-y-4">
          {conflicts.map((c) => {
            const busy = busyId === c.id
            if (c.kind === 'max_delete_blocked') {
              const confirming = confirmForceId === c.id
              return (
                <div
                  key={c.id}
                  className="rounded-2xl border border-rose-500/40 bg-white dark:bg-slate-900/85 p-5 space-y-4"
                >
                  <div className="flex items-start gap-3">
                    <div className="p-2.5 rounded-xl bg-rose-500/15 text-rose-400 shrink-0">
                      <ShieldAlert className="w-5 h-5" />
                    </div>
                    <div className="space-y-1">
                      <div className="text-sm font-semibold text-slate-900 dark:text-white">
                        Sincronización detenida por freno de borrado masivo — {c.jobName || c.jobId}
                      </div>
                      <p className="text-xs text-rose-400 font-medium break-all">{c.detail}</p>
                      <p className="text-xs text-slate-500 dark:text-slate-400">
                        No se realizaron borrados para proteger tus archivos. Las tareas programadas nunca omiten este freno; solo tú puedes autorizar esta ejecución manual si confirmas que los borrados son reales.
                      </p>
                    </div>
                  </div>

                  {!confirming ? (
                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      <button
                        disabled={busy}
                        onClick={() => setConfirmForceId(c.id)}
                        className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-rose-600 hover:bg-rose-500 text-white text-xs font-semibold disabled:opacity-50"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                        Permitir borrados y sincronizar ahora
                      </button>
                      <button
                        disabled={busy}
                        onClick={() => void resolveMaxDelete(c.id, false)}
                        className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium disabled:opacity-50"
                      >
                        {busy ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <XCircle className="w-3.5 h-3.5" />}
                        Descartar aviso
                      </button>
                    </div>
                  ) : (
                    <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 p-3.5 space-y-3">
                      <div className="text-xs font-semibold text-rose-400">
                        ¿Confirmas que realmente se han eliminado todos esos archivos y deseas ejecutar la sincronización permitiendo todos los borrados pendientes (solo esta vez)?
                      </div>
                      <div className="flex items-center gap-2">
                        <button
                          disabled={busy}
                          onClick={() => void resolveMaxDelete(c.id, true)}
                          className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-rose-600 hover:bg-rose-500 text-white text-xs font-semibold disabled:opacity-50"
                        >
                          {busy && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                          Sí, borrar todos y sincronizar
                        </button>
                        <button
                          disabled={busy}
                          onClick={() => setConfirmForceId(null)}
                          className="px-3 py-2 rounded-xl text-xs font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-200 dark:hover:bg-slate-800"
                        >
                          Cancelar
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              )
            }

            return (
              <div
                key={c.id}
                className="rounded-2xl border border-amber-500/30 bg-white dark:bg-slate-900/80 p-5 space-y-4"
              >
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2.5">
                    <AlertTriangle className="w-5 h-5 text-amber-500" />
                    <div>
                      <div className="text-sm font-semibold text-slate-900 dark:text-white">{c.relPath}</div>
                      <div className="text-xs text-slate-500 dark:text-slate-400">Tarea: {c.jobName || c.jobId}</div>
                    </div>
                  </div>
                  {(c.side1Path || c.side2Path) && (
                    <button
                      onClick={() => api.openConflictFolder(c.side1Path || c.side2Path)}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                      Abrir carpeta
                    </button>
                  )}
                </div>

                <div className="grid grid-cols-2 gap-4">
                  <div className="p-3.5 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/60">
                    <div className="text-xs font-semibold text-indigo-400 uppercase">Lado A (.conflict1)</div>
                    <div className="text-xs text-slate-500 dark:text-slate-400 mt-1 break-all">
                      {c.side1Path || 'No disponible localmente'}
                    </div>
                    <div className="text-xs text-slate-700 dark:text-slate-200 mt-2">
                      Tamaño: <strong>{formatBytes(c.side1Size)}</strong> · Modificado:{' '}
                      <strong>{formatDate(c.side1Mtime)}</strong>
                    </div>
                  </div>
                  <div className="p-3.5 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/60">
                    <div className="text-xs font-semibold text-cyan-400 uppercase">Lado B (.conflict2)</div>
                    <div className="text-xs text-slate-500 dark:text-slate-400 mt-1 break-all">
                      {c.side2Path || 'No disponible localmente'}
                    </div>
                    <div className="text-xs text-slate-700 dark:text-slate-200 mt-2">
                      Tamaño: <strong>{formatBytes(c.side2Size)}</strong> · Modificado:{' '}
                      <strong>{formatDate(c.side2Mtime)}</strong>
                    </div>
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-2 pt-1">
                  <button
                    disabled={busy}
                    onClick={() => resolve(c.id, 'resolved_side1')}
                    className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-semibold disabled:opacity-50"
                  >
                    {busy && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    Mantener Lado A
                  </button>
                  <button
                    disabled={busy}
                    onClick={() => resolve(c.id, 'resolved_side2')}
                    className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-cyan-600 hover:bg-cyan-500 text-white text-xs font-semibold disabled:opacity-50"
                  >
                    Mantener Lado B
                  </button>
                  <button
                    disabled={busy}
                    onClick={() => resolve(c.id, 'resolved_both')}
                    className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium disabled:opacity-50"
                  >
                    <Copy className="w-3.5 h-3.5" />
                    Mantener ambos (renombrar)
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
