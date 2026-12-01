import React, { useState } from 'react'
import {
  ArrowLeft,
  ArrowLeftRight,
  ArrowRight,
  Bell,
  BellOff,
  ChevronDown,
  ChevronRight,
  Clock,
  FolderOpen,
  HelpCircle,
  Loader2,
  Plus,
  ShieldAlert,
  Trash2,
  X
} from 'lucide-react'
import {
  api,
  ConflictPolicy,
  ConnectionDTO,
  EngineType,
  JobDTO,
  SaveJobRequest,
  ScheduleTrigger,
  SyncMode,
  TriggerKind
} from '../api'
import { RemoteBrowserModal } from './RemoteBrowserModal'

interface Props {
  initial?: JobDTO | null
  connections: ConnectionDTO[]
  onClose: () => void
  onSaved: () => void
}

const WEEKDAYS: { key: string; short: string; label: string }[] = [
  { key: 'mon', short: 'L', label: 'Lunes' },
  { key: 'tue', short: 'M', label: 'Martes' },
  { key: 'wed', short: 'X', label: 'Miércoles' },
  { key: 'thu', short: 'J', label: 'Jueves' },
  { key: 'fri', short: 'V', label: 'Viernes' },
  { key: 'sat', short: 'S', label: 'Sábado' },
  { key: 'sun', short: 'D', label: 'Domingo' }
]

const TRIGGER_OPTIONS: { kind: TriggerKind; label: string }[] = [
  { kind: 'logon', label: 'Al iniciar sesión' },
  { kind: 'boot', label: 'Al iniciar el equipo (admin)' },
  { kind: 'interval_minutes', label: 'Cada N minutos' },
  { kind: 'interval_hours', label: 'Cada N horas' },
  { kind: 'daily', label: 'Diario (hora exacta)' },
  { kind: 'weekly', label: 'Semanal (días y hora exacta)' }
]

function defaultTrigger(kind: TriggerKind): ScheduleTrigger {
  switch (kind) {
    case 'logon':
    case 'boot':
      return { kind, delay_seconds: 30 }
    case 'interval_minutes':
      return { kind, interval: 15, start_time: '00:00' }
    case 'interval_hours':
      return { kind, interval: 2, start_time: '00:00' }
    case 'daily':
      return { kind, start_time: '03:00' }
    case 'weekly':
      return { kind, start_time: '22:00', days_of_week: ['mon', 'wed', 'fri'] }
  }
}

export const JobModal: React.FC<Props> = ({ initial, connections, onClose, onSaved }) => {
  const isEdit = Boolean(initial?.id)

  const [name, setName] = useState(initial?.name ?? '')
  const [side1ConnId, setSide1ConnId] = useState(initial?.side1ConnId ?? connections[0]?.id ?? '')
  const [side1Path, setSide1Path] = useState(initial?.side1Path ?? '')
  const [side2ConnId, setSide2ConnId] = useState(
    initial?.side2ConnId ?? connections[1]?.id ?? connections[0]?.id ?? ''
  )
  const [side2Path, setSide2Path] = useState(initial?.side2Path ?? '')
  const [mode, setMode] = useState<SyncMode>(initial?.mode ?? 'bidirectional')
  const [engine, setEngine] = useState<EngineType>(initial?.engine ?? 'rclone')
  const [propagateDeletes, setPropagateDeletes] = useState(initial?.propagateDeletes ?? true)
  const [conflictPolicy, setConflictPolicy] = useState<ConflictPolicy>(initial?.conflictPolicy ?? 'manual')
  const [maxDeletePct, setMaxDeletePct] = useState<number>(initial?.maxDeletePct ?? 75)
  const [includeText, setIncludeText] = useState((initial?.filters?.include ?? []).join(', '))
  const [excludeText, setExcludeText] = useState((initial?.filters?.exclude ?? []).join(', '))
  const [ignoreCase, setIgnoreCase] = useState(initial?.filters?.ignore_case ?? false)

  const [triggers, setTriggers] = useState<ScheduleTrigger[]>(() => initial?.triggers ?? [])
  const [enabled, setEnabled] = useState(initial?.enabled ?? true)
  const [notifyOnError, setNotifyOnError] = useState(initial?.notifyOnError ?? true)

  const [showAdvanced, setShowAdvanced] = useState(false)
  const [showMaxDeleteHelp, setShowMaxDeleteHelp] = useState(false)
  const [saving, setSaving] = useState(false)
  const [browsingSide, setBrowsingSide] = useState<1 | 2 | null>(null)
  const [error, setError] = useState('')

  const c1 = connections.find((c) => c.id === side1ConnId)
  const c2 = connections.find((c) => c.id === side2ConnId)
  const isLocalSide = (c?: ConnectionDTO) =>
    c?.type === 'local' || (c?.type === 'nfs' && c.extra?.nfs_mode !== 'sftp')
  const canUseRobocopy = mode !== 'bidirectional' && isLocalSide(c1) && isLocalSide(c2)

  const handleModeChange = (nextMode: SyncMode) => {
    setMode(nextMode)
    if (nextMode === 'bidirectional' && engine === 'robocopy') {
      setEngine('rclone')
    }
  }

  const addTrigger = () => {
    setTriggers((prev) => [...prev, defaultTrigger(prev.length === 0 ? 'interval_hours' : 'logon')])
  }

  const removeTrigger = (idx: number) => {
    setTriggers((prev) => prev.filter((_, i) => i !== idx))
  }

  const changeTriggerKind = (idx: number, kind: TriggerKind) => {
    setTriggers((prev) => prev.map((t, i) => (i === idx ? defaultTrigger(kind) : t)))
  }

  const updateTrigger = (idx: number, patch: Partial<ScheduleTrigger>) => {
    setTriggers((prev) => prev.map((t, i) => (i === idx ? { ...t, ...patch } : t)))
  }

  const toggleWeekday = (idx: number, dayKey: string) => {
    setTriggers((prev) =>
      prev.map((t, i) => {
        if (i !== idx) return t
        const cur = t.days_of_week ?? []
        const exists = cur.includes(dayKey)
        if (exists && cur.length === 1) return t
        const next = exists ? cur.filter((d) => d !== dayKey) : [...cur, dayKey]
        return { ...t, days_of_week: next }
      })
    )
  }

  const splitPatterns = (txt: string) =>
    txt
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      const payload: SaveJobRequest = {
        id: initial?.id,
        name: name.trim(),
        side1ConnId,
        side1Path: side1Path.trim(),
        side2ConnId,
        side2Path: side2Path.trim(),
        engine: canUseRobocopy ? engine : 'rclone',
        mode,
        propagateDeletes,
        conflictPolicy,
        maxDeletePct: Number(maxDeletePct) || 0,
        filters: {
          include: splitPatterns(includeText),
          exclude: splitPatterns(excludeText),
          ignore_case: ignoreCase
        },
        schedule: '',
        triggers,
        enabled,
        notifyOnError
      }
      await api.saveJob(payload)
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4">
      <div className="w-full max-w-4xl max-h-[92vh] flex flex-col rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 shadow-2xl">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800">
          <div>
            <h2 className="text-lg font-semibold text-slate-900 dark:text-white">
              {isEdit ? `Editar tarea: ${initial?.name}` : 'Nueva tarea de sincronización'}
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Conecta dos ubicaciones, elige cómo sincronizar y programa cuándo ejecutarla
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-6 space-y-5">
          {/* Job Name + Mode compact row */}
          <div className="grid grid-cols-12 gap-4 items-end">
            <div className="col-span-5">
              <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                Nombre de la tarea
              </label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Ej. Música PC <-> NAS"
                className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
              />
            </div>

            <div className="col-span-7">
              <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                Dirección de sincronización
              </label>
              <div className="grid grid-cols-3 gap-1.5 p-1 rounded-xl bg-slate-100 dark:bg-slate-950 border border-slate-200 dark:border-slate-800">
                {[
                  { val: 'bidirectional' as SyncMode, label: 'Bidireccional (A ⇄ B)', icon: ArrowLeftRight },
                  { val: 'unidirectional_1to2' as SyncMode, label: 'Solo A → B', icon: ArrowRight },
                  { val: 'unidirectional_2to1' as SyncMode, label: 'Solo B → A', icon: ArrowLeft }
                ].map((m) => {
                  const Icon = m.icon
                  const active = mode === m.val
                  return (
                    <button
                      type="button"
                      key={m.val}
                      onClick={() => handleModeChange(m.val)}
                      className={`inline-flex items-center justify-center gap-1.5 py-1.5 px-2 rounded-lg text-xs font-semibold transition-all ${
                        active
                          ? 'bg-indigo-600 text-white shadow-sm'
                          : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white'
                      }`}
                    >
                      <Icon className="w-3.5 h-3.5" />
                      {m.label}
                    </button>
                  )
                })}
              </div>
            </div>
          </div>

          {/* Side A & Side B */}
          <div className="grid grid-cols-2 gap-4">
            <div className="p-3.5 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/50 space-y-2.5">
              <div className="text-xs font-semibold uppercase tracking-wider text-indigo-400">Lado A</div>
              <select
                required
                value={side1ConnId}
                onChange={(e) => setSide1ConnId(e.target.value)}
                className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2 text-sm"
              >
                {connections.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name} ({c.type.toUpperCase()})
                  </option>
                ))}
              </select>
              <div className="flex gap-2">
                <input
                  value={side1Path}
                  onChange={(e) => setSide1Path(e.target.value)}
                  placeholder="Subcarpeta opcional"
                  className="flex-1 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-1.5 text-xs"
                />
                <button
                  type="button"
                  disabled={!side1ConnId}
                  onClick={() => setBrowsingSide(1)}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium disabled:opacity-40"
                >
                  <FolderOpen className="w-3.5 h-3.5" />
                  Explorar
                </button>
              </div>
            </div>

            <div className="p-3.5 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/50 space-y-2.5">
              <div className="text-xs font-semibold uppercase tracking-wider text-cyan-400">Lado B</div>
              <select
                required
                value={side2ConnId}
                onChange={(e) => setSide2ConnId(e.target.value)}
                className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2 text-sm"
              >
                {connections.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name} ({c.type.toUpperCase()})
                  </option>
                ))}
              </select>
              <div className="flex gap-2">
                <input
                  value={side2Path}
                  onChange={(e) => setSide2Path(e.target.value)}
                  placeholder="Subcarpeta opcional"
                  className="flex-1 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-1.5 text-xs"
                />
                <button
                  type="button"
                  disabled={!side2ConnId}
                  onClick={() => setBrowsingSide(2)}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium disabled:opacity-40"
                >
                  <FolderOpen className="w-3.5 h-3.5" />
                  Explorar
                </button>
              </div>
            </div>
          </div>

          {/* Essential Policies: Conflict Policy + Propagate Deletes */}
          <div className="grid grid-cols-12 gap-4 items-center">
            <div className="col-span-8">
              <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
                Si un archivo cambia en ambos lados (conflictos)
              </label>
              <div className="grid grid-cols-4 gap-1.5">
                {[
                  { val: 'newer' as ConflictPolicy, title: 'Más reciente' },
                  { val: 'side1' as ConflictPolicy, title: 'Prevalece A' },
                  { val: 'side2' as ConflictPolicy, title: 'Prevalece B' },
                  { val: 'manual' as ConflictPolicy, title: 'Manual' }
                ].map((p) => {
                  const active = conflictPolicy === p.val
                  return (
                    <button
                      type="button"
                      key={p.val}
                      onClick={() => setConflictPolicy(p.val)}
                      className={`py-2 px-2.5 rounded-xl border text-xs font-semibold transition-all ${
                        active
                          ? 'border-indigo-500 bg-indigo-500/15 text-indigo-400'
                          : 'border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-300 hover:border-slate-300 dark:hover:border-slate-700'
                      }`}
                    >
                      {p.title}
                    </button>
                  )
                })}
              </div>
            </div>

            <div className="col-span-4 pt-5">
              <label className="flex items-center gap-2.5 px-3.5 py-2 rounded-xl border border-slate-200 dark:border-slate-800 cursor-pointer hover:bg-slate-50 dark:hover:bg-slate-800/40">
                <input
                  type="checkbox"
                  checked={propagateDeletes}
                  onChange={(e) => setPropagateDeletes(e.target.checked)}
                  className="rounded border-slate-400 text-indigo-600"
                />
                <span className="text-xs font-medium text-slate-800 dark:text-slate-200 flex items-center gap-1.5">
                  <Trash2 className="w-3.5 h-3.5 text-amber-500" />
                  Propagar borrados
                </span>
              </label>
            </div>
          </div>

          {/* Multi-Trigger Windows Task Scheduler */}
          <div className="p-4 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/50 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Clock className="w-4 h-4 text-indigo-400" />
                <span className="text-sm font-semibold text-slate-900 dark:text-white">
                  Programación en Windows Task Scheduler
                </span>
              </div>
              <div className="flex items-center gap-3">
                <label className="flex items-center gap-1.5 text-xs font-medium text-slate-600 dark:text-slate-300 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={enabled}
                    onChange={(e) => setEnabled(e.target.checked)}
                    className="rounded border-slate-400 text-indigo-600"
                  />
                  Habilitada
                </label>
                <button
                  type="button"
                  onClick={addTrigger}
                  className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-semibold"
                >
                  <Plus className="w-3.5 h-3.5" />
                  Añadir desencadenador
                </button>
              </div>
            </div>

            {triggers.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-300 dark:border-slate-800 px-4 py-2.5 text-xs text-slate-500 dark:text-slate-400">
                Sin desencadenadores: <strong>solo manual</strong> (no se crea tarea en Windows Task Scheduler).
              </div>
            ) : (
              <div className="space-y-2.5">
                {triggers.map((tr, idx) => (
                  <div
                    key={idx}
                    className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-3 space-y-2.5"
                  >
                    <div className="flex items-center gap-2">
                      <span className="px-2 py-0.5 rounded-md bg-indigo-500/15 text-indigo-400 text-[11px] font-bold">
                        #{idx + 1}
                      </span>
                      <select
                        value={tr.kind}
                        onChange={(e) => changeTriggerKind(idx, e.target.value as TriggerKind)}
                        className="flex-1 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2.5 py-1.5 text-xs font-medium"
                      >
                        {TRIGGER_OPTIONS.map((opt) => (
                          <option key={opt.kind} value={opt.kind}>
                            {opt.label}
                          </option>
                        ))}
                      </select>
                      <button
                        type="button"
                        onClick={() => removeTrigger(idx)}
                        title="Eliminar desencadenador"
                        className="p-1.5 rounded-lg text-slate-400 hover:text-rose-500 hover:bg-rose-500/10"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>

                    {(tr.kind === 'logon' || tr.kind === 'boot') && (
                      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-600 dark:text-slate-300">
                        <div className="flex items-center gap-2">
                          <span>Retraso opcional:</span>
                          <input
                            type="number"
                            min={0}
                            max={3600}
                            value={tr.delay_seconds ?? 0}
                            onChange={(e) =>
                              updateTrigger(idx, { delay_seconds: Math.max(0, Number(e.target.value) || 0) })
                            }
                            className="w-20 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2.5 py-1 text-xs"
                          />
                          <span>segundos</span>
                        </div>
                        {tr.kind === 'boot' && (
                          <span className="text-[11px] text-amber-500">
                            Requiere permisos de administrador al guardar.
                          </span>
                        )}
                      </div>
                    )}

                    {(tr.kind === 'interval_minutes' || tr.kind === 'interval_hours') && (
                      <div className="flex flex-wrap items-center justify-between gap-3 text-xs text-slate-600 dark:text-slate-300">
                        <div className="flex items-center gap-2">
                          <span>Cada</span>
                          <input
                            type="number"
                            min={1}
                            max={tr.kind === 'interval_minutes' ? 1439 : 24}
                            value={tr.interval ?? 1}
                            onChange={(e) =>
                              updateTrigger(idx, { interval: Math.max(1, Number(e.target.value) || 1) })
                            }
                            className="w-20 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2.5 py-1 text-xs font-semibold"
                          />
                          <span>{tr.kind === 'interval_minutes' ? 'minuto(s)' : 'hora(s)'}</span>
                          <div className="flex items-center gap-1 ml-1">
                            {(tr.kind === 'interval_minutes' ? [1, 5, 10, 15, 30] : [1, 2, 4, 6, 12]).map((preset) => (
                              <button
                                type="button"
                                key={preset}
                                onClick={() => updateTrigger(idx, { interval: preset })}
                                className={`px-2 py-0.5 rounded border text-[11px] ${
                                  tr.interval === preset
                                    ? 'border-indigo-500 bg-indigo-500/15 text-indigo-400 font-semibold'
                                    : 'border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800'
                                }`}
                              >
                                {preset}
                              </button>
                            ))}
                          </div>
                        </div>
                        <div className="flex items-center gap-2">
                          <span>Hora base:</span>
                          <input
                            type="time"
                            value={tr.start_time ?? '00:00'}
                            onChange={(e) => updateTrigger(idx, { start_time: e.target.value || '00:00' })}
                            className="rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2 py-1 text-xs"
                          />
                        </div>
                      </div>
                    )}

                    {tr.kind === 'daily' && (
                      <div className="flex items-center gap-2 text-xs text-slate-600 dark:text-slate-300">
                        <span>Ejecutar todos los días a las:</span>
                        <input
                          type="time"
                          value={tr.start_time ?? '03:00'}
                          onChange={(e) => updateTrigger(idx, { start_time: e.target.value || '03:00' })}
                          className="rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2.5 py-1 text-xs"
                        />
                      </div>
                    )}

                    {tr.kind === 'weekly' && (
                      <div className="flex flex-wrap items-center justify-between gap-3 text-xs text-slate-600 dark:text-slate-300">
                        <div className="flex items-center gap-1.5">
                          <span className="mr-1">Días:</span>
                          {WEEKDAYS.map((wd) => {
                            const active = (tr.days_of_week ?? []).includes(wd.key)
                            return (
                              <button
                                type="button"
                                key={wd.key}
                                title={wd.label}
                                onClick={() => toggleWeekday(idx, wd.key)}
                                className={`w-7 h-7 rounded-lg text-xs font-semibold border transition-colors ${
                                  active
                                    ? 'border-indigo-500 bg-indigo-600 text-white'
                                    : 'border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800'
                                }`}
                              >
                                {wd.short}
                              </button>
                            )
                          })}
                        </div>
                        <div className="flex items-center gap-2">
                          <span>Hora exacta:</span>
                          <input
                            type="time"
                            value={tr.start_time ?? '22:00'}
                            onChange={(e) => updateTrigger(idx, { start_time: e.target.value || '22:00' })}
                            className="rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2.5 py-1 text-xs"
                          />
                        </div>
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Collapsible Advanced Options */}
          <div className="rounded-xl border border-slate-200 dark:border-slate-800 overflow-hidden">
            <button
              type="button"
              onClick={() => setShowAdvanced((v) => !v)}
              className="w-full flex items-center justify-between px-4 py-2.5 text-xs font-semibold text-slate-600 dark:text-slate-300 bg-slate-50/70 dark:bg-slate-950/60 hover:bg-slate-100 dark:hover:bg-slate-800/60"
            >
              <span className="flex items-center gap-2">
                {showAdvanced ? <ChevronDown className="w-4 h-4" /> : <ChevronRight className="w-4 h-4" />}
                Opciones avanzadas
              </span>
              <span className="text-[11px] font-normal text-slate-400">
                {engine} · máx borrado {maxDeletePct}% · {notifyOnError ? 'avisos Windows ON' : 'avisos OFF'}
              </span>
            </button>

            {showAdvanced && (
              <div className="p-4 space-y-4 border-t border-slate-200 dark:border-slate-800">
                <div className="grid grid-cols-2 gap-4">
                  <div className="space-y-3">
                    <div className="flex items-center justify-between">
                      <span className="text-xs font-medium text-slate-700 dark:text-slate-200">Motor</span>
                      <div className="flex rounded-lg border border-slate-300 dark:border-slate-700 overflow-hidden text-xs font-medium">
                        <button
                          type="button"
                          onClick={() => setEngine('rclone')}
                          className={`px-3 py-1 ${
                            engine === 'rclone'
                              ? 'bg-indigo-600 text-white'
                              : 'bg-transparent text-slate-500 hover:text-slate-900 dark:hover:text-white'
                          }`}
                        >
                          rclone
                        </button>
                        <button
                          type="button"
                          disabled={!canUseRobocopy}
                          title={
                            canUseRobocopy
                              ? 'Robocopy nativo de Windows'
                              : 'Solo disponible para tareas unidireccionales entre carpetas locales o UNC'
                          }
                          onClick={() => setEngine('robocopy')}
                          className={`px-3 py-1 disabled:opacity-40 ${
                            engine === 'robocopy'
                              ? 'bg-indigo-600 text-white'
                              : 'bg-transparent text-slate-500 hover:text-slate-900 dark:hover:text-white'
                          }`}
                        >
                          robocopy
                        </button>
                      </div>
                    </div>

                    <label className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer pt-1">
                      <input
                        type="checkbox"
                        checked={notifyOnError}
                        onChange={(e) => setNotifyOnError(e.target.checked)}
                        className="rounded border-slate-400 text-indigo-600"
                      />
                      {notifyOnError ? (
                        <Bell className="w-3.5 h-3.5 text-indigo-400" />
                      ) : (
                        <BellOff className="w-3.5 h-3.5 text-slate-400" />
                      )}
                      Notificar en Windows si ocurre un error o conflicto
                    </label>
                  </div>

                  <div className="space-y-2">
                    <div className="flex items-center justify-between">
                      <span className="text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1.5">
                        <ShieldAlert className="w-3.5 h-3.5 text-emerald-500" />
                        Freno --max-delete
                        <button
                          type="button"
                          onClick={() => setShowMaxDeleteHelp((v) => !v)}
                          title="¿Cómo funciona ante caídas de red o carpetas vacías?"
                          className={`p-0.5 rounded-full transition-colors ${
                            showMaxDeleteHelp
                              ? 'text-indigo-400 bg-indigo-500/15'
                              : 'text-slate-400 hover:text-indigo-400 hover:bg-slate-100 dark:hover:bg-slate-800'
                          }`}
                        >
                          <HelpCircle className="w-3.5 h-3.5" />
                        </button>
                      </span>
                      <span className="text-xs font-bold text-indigo-500">{maxDeletePct}%</span>
                    </div>
                    <input
                      type="range"
                      min={0}
                      max={100}
                      step={5}
                      value={maxDeletePct}
                      disabled={!propagateDeletes}
                      onChange={(e) => setMaxDeletePct(Number(e.target.value))}
                      className="w-full accent-indigo-600 disabled:opacity-40"
                    />
                    {showMaxDeleteHelp && (
                      <div className="rounded-xl border border-indigo-500/30 bg-indigo-500/10 p-2.5 text-[11px] text-slate-700 dark:text-slate-200 space-y-1">
                        <p>
                          <strong>1. Red caída:</strong> NovaSync comprueba ambos lados antes de empezar; si no responden, aborta sin borrar nada.
                        </p>
                        <p>
                          <strong>2. Carpeta vacía ({maxDeletePct}%):</strong> Si un montaje remoto responde pero está vacío, detiene el borrado y lo envía a <strong>Conflictos</strong> para aprobación manual (nunca en tareas programadas).
                        </p>
                      </div>
                    )}
                  </div>
                </div>

                <div className="grid grid-cols-2 gap-3">
                  <div>
                    <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                      Excluir patrones (separados por coma)
                    </label>
                    <input
                      value={excludeText}
                      onChange={(e) => setExcludeText(e.target.value)}
                      placeholder="*.tmp, Thumbs.db, .DS_Store"
                      className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-xs"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                      Incluir solo patrones (opcional)
                    </label>
                    <input
                      value={includeText}
                      onChange={(e) => setIncludeText(e.target.value)}
                      placeholder="*.flac, *.mp3"
                      className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-xs"
                    />
                  </div>
                </div>

                <label className="flex items-center gap-2 text-xs text-slate-600 dark:text-slate-300 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={ignoreCase}
                    onChange={(e) => setIgnoreCase(e.target.checked)}
                    className="rounded border-slate-400 text-indigo-600"
                  />
                  Ignorar mayúsculas/minúsculas en filtros
                </label>
              </div>
            )}
          </div>

          {error && (
            <div className="rounded-xl bg-rose-500/10 border border-rose-500/30 p-3 text-sm text-rose-500">
              {error}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-3 border-t border-slate-200 dark:border-slate-800">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-xl text-sm font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
            >
              Cancelar
            </button>
            <button
              type="submit"
              disabled={saving || connections.length === 0}
              className="inline-flex items-center gap-2 px-5 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-semibold shadow-lg shadow-indigo-600/20 disabled:opacity-50"
            >
              {saving && <Loader2 className="w-4 h-4 animate-spin" />}
              {isEdit ? 'Guardar y actualizar programación' : 'Crear tarea'}
            </button>
          </div>
        </form>
      </div>

      {browsingSide !== null && (
        <RemoteBrowserModal
          title={browsingSide === 1 ? `Explorar Lado A (${c1?.name ?? ''})` : `Explorar Lado B (${c2?.name ?? ''})`}
          subtitle={browsingSide === 1 ? c1?.basePath : c2?.basePath}
          initialPath={browsingSide === 1 ? side1Path : side2Path}
          listDirs={(relPath) =>
            api.browseConnection(browsingSide === 1 ? side1ConnId : side2ConnId, relPath)
          }
          onSelect={(chosen) => {
            if (browsingSide === 1) {
              setSide1Path(chosen)
            } else {
              setSide2Path(chosen)
            }
            setBrowsingSide(null)
          }}
          onClose={() => setBrowsingSide(null)}
        />
      )}
    </div>
  )
}
