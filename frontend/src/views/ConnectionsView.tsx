import React, { useState } from 'react'
import {
  CheckCircle2,
  Edit3,
  HardDrive,
  Loader2,
  Network,
  Plus,
  Server,
  ShieldCheck,
  Trash2,
  Wifi,
  XCircle
} from 'lucide-react'
import { api, ConnectionDTO, PROTOCOL_LABELS } from '../api'

interface Props {
  connections: ConnectionDTO[]
  onCreate: () => void
  onEdit: (conn: ConnectionDTO) => void
  onDelete: (conn: ConnectionDTO) => void
}

export const ConnectionsView: React.FC<Props> = ({ connections, onCreate, onEdit, onDelete }) => {
  const [testingId, setTestingId] = useState<string | null>(null)
  const [probeState, setProbeState] = useState<Record<string, { ok: boolean; msg: string }>>({})

  const handleTest = async (id: string) => {
    setTestingId(id)
    try {
      await api.testConnection(id)
      setProbeState((prev) => ({ ...prev, [id]: { ok: true, msg: 'Conectado' } }))
    } catch (e) {
      setProbeState((prev) => ({
        ...prev,
        [id]: { ok: false, msg: e instanceof Error ? e.message : String(e) }
      }))
    } finally {
      setTestingId(null)
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">Conexiones</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-0.5">
            Local, SMB, SSH/SFTP, NFS, FTP/FTPS y S3 con credenciales cifradas mediante Windows DPAPI
          </p>
        </div>
        <button
          onClick={onCreate}
          className="inline-flex items-center gap-2 px-4 py-2.5 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-semibold shadow-lg shadow-indigo-600/20"
        >
          <Plus className="w-4 h-4" />
          Nueva conexión
        </button>
      </div>

      {connections.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 dark:border-slate-800 p-12 text-center">
          <p className="text-base font-medium text-slate-700 dark:text-slate-200">Sin conexiones todavía</p>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
            Añade una carpeta local o un servidor remoto para empezar a sincronizar.
          </p>
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {connections.map((c) => {
            const probe = probeState[c.id]
            const Icon = c.type === 'local' ? HardDrive : c.type === 's3' ? Server : Network
            return (
              <div
                key={c.id}
                className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 flex flex-col justify-between gap-4"
              >
                <div className="flex items-start justify-between gap-3">
                  <div className="flex items-start gap-3 min-w-0">
                    <div className="p-2.5 rounded-xl bg-indigo-500/10 text-indigo-400 shrink-0">
                      <Icon className="w-5 h-5" />
                    </div>
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <h3 className="text-base font-semibold text-slate-900 dark:text-white truncate">{c.name}</h3>
                        <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300">
                          {PROTOCOL_LABELS[c.type]}
                        </span>
                      </div>
                      <div className="text-xs text-slate-500 dark:text-slate-400 mt-1 truncate">
                        {c.host ? `${c.host}${c.port ? ':' + c.port : ''} · ` : ''}
                        {c.type === 's3' && c.extra?.bucket ? `s3://${c.extra.bucket}/` : ''}
                        {c.basePath || '(raíz)'}
                      </div>
                      {c.hasSecret && (
                        <div className="inline-flex items-center gap-1 text-[11px] text-emerald-500 mt-1.5">
                          <ShieldCheck className="w-3.5 h-3.5" />
                          Credencial protegida con DPAPI
                        </div>
                      )}
                    </div>
                  </div>
                </div>

                {probe && (
                  <div
                    className={`flex items-center gap-2 text-xs px-3 py-2 rounded-xl ${
                      probe.ok
                        ? 'bg-emerald-500/10 text-emerald-500'
                        : 'bg-rose-500/10 text-rose-400'
                    }`}
                  >
                    {probe.ok ? (
                      <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                    ) : (
                      <XCircle className="w-3.5 h-3.5 shrink-0" />
                    )}
                    <span className="truncate" title={probe.msg}>
                      {probe.msg}
                    </span>
                  </div>
                )}

                <div className="flex items-center justify-between pt-2 border-t border-slate-100 dark:border-slate-800/80">
                  <button
                    disabled={testingId === c.id}
                    onClick={() => handleTest(c.id)}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium disabled:opacity-50"
                  >
                    {testingId === c.id ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <Wifi className="w-3.5 h-3.5" />
                    )}
                    Probar conexión
                  </button>
                  <div className="flex items-center gap-1.5">
                    <button
                      onClick={() => onEdit(c)}
                      className="p-2 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500 hover:text-slate-900 dark:hover:text-white"
                      title="Editar"
                    >
                      <Edit3 className="w-4 h-4" />
                    </button>
                    <button
                      onClick={() => onDelete(c)}
                      className="p-2 rounded-xl hover:bg-rose-500/10 text-slate-500 hover:text-rose-500"
                      title="Eliminar"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
