import React, { useCallback, useEffect, useMemo, useState } from 'react'
import {
  AlertCircle,
  ArrowUp,
  ChevronRight,
  Folder,
  FolderOpen,
  Home,
  Loader2,
  RefreshCw,
  Search,
  X
} from 'lucide-react'
import { DirEntry } from '../api'

interface Props {
  title: string
  subtitle?: string
  initialPath?: string
  allowRootSlash?: boolean
  listDirs: (relPath: string) => Promise<DirEntry[]>
  onSelect: (selectedPath: string) => void
  onClose: () => void
}

function normalizeInitial(p?: string): string {
  const clean = (p ?? '').trim().replace(/\\/g, '/')
  if (clean === '/' || clean === '') return clean
  return clean.replace(/\/+$/, '')
}

function parentOf(p: string): string {
  if (!p || p === '/') return ''
  const idx = p.lastIndexOf('/')
  if (idx < 0) return ''
  if (idx === 0) return '/'
  return p.slice(0, idx)
}

export const RemoteBrowserModal: React.FC<Props> = ({
  title,
  subtitle,
  initialPath,
  allowRootSlash = false,
  listDirs,
  onSelect,
  onClose
}) => {
  const [currentPath, setCurrentPath] = useState<string>(() => normalizeInitial(initialPath))
  const [entries, setEntries] = useState<DirEntry[]>([])
  const [selectedPath, setSelectedPath] = useState<string | null>(null)
  const [filter, setFilter] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const loadPath = useCallback(
    async (target: string) => {
      setLoading(true)
      setError('')
      setSelectedPath(null)
      try {
        const res = await listDirs(target)
        setEntries(res ?? [])
        setCurrentPath(target)
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e))
      } finally {
        setLoading(false)
      }
    },
    [listDirs]
  )

  useEffect(() => {
    void loadPath(normalizeInitial(initialPath))
  }, [initialPath, loadPath])

  const segments = useMemo(() => {
    if (!currentPath || currentPath === '/') return []
    const isAbs = currentPath.startsWith('/')
    const parts = currentPath.split('/').filter(Boolean)
    return parts.map((name, i) => ({
      name,
      path: (isAbs ? '/' : '') + parts.slice(0, i + 1).join('/')
    }))
  }, [currentPath])

  const filteredEntries = useMemo(() => {
    const q = filter.trim().toLowerCase()
    if (!q) return entries
    return entries.filter((e) => e.name.toLowerCase().includes(q))
  }, [entries, filter])

  const effectiveSelection = selectedPath ?? currentPath

  return (
    <div className="fixed inset-0 z-[60] flex items-center justify-center bg-black/65 backdrop-blur-sm p-4">
      <div className="w-full max-w-2xl h-[78vh] flex flex-col rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-200 dark:border-slate-800">
          <div className="min-w-0">
            <h3 className="text-base font-semibold text-slate-900 dark:text-white flex items-center gap-2">
              <FolderOpen className="w-4 h-4 text-indigo-400" />
              {title}
            </h3>
            {subtitle && <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5 truncate">{subtitle}</p>}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Navigation & Breadcrumbs */}
        <div className="px-5 py-3 border-b border-slate-200 dark:border-slate-800 space-y-2.5 bg-slate-50/70 dark:bg-slate-950/50">
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={!currentPath || loading}
              onClick={() => void loadPath(parentOf(currentPath))}
              title="Subir un nivel"
              className="p-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40"
            >
              <ArrowUp className="w-4 h-4" />
            </button>

            <div className="flex-1 flex items-center gap-1 overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 px-2.5 py-1.5 text-xs">
              <button
                type="button"
                onClick={() => void loadPath('')}
                className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-slate-100 dark:hover:bg-slate-800 shrink-0 ${
                  currentPath === '' ? 'font-semibold text-indigo-400' : 'text-slate-600 dark:text-slate-300'
                }`}
              >
                <Home className="w-3.5 h-3.5" />
                {allowRootSlash ? 'Inicio' : 'Raíz'}
              </button>
              {allowRootSlash && (
                <button
                  type="button"
                  onClick={() => void loadPath('/')}
                  title="Explorar raíz absoluta del servidor (/)"
                  className={`px-1.5 py-0.5 rounded hover:bg-slate-100 dark:hover:bg-slate-800 shrink-0 font-mono ${
                    currentPath.startsWith('/') ? 'font-semibold text-indigo-400' : 'text-slate-500'
                  }`}
                >
                  /
                </button>
              )}
              {segments.map((seg) => (
                <React.Fragment key={seg.path}>
                  <ChevronRight className="w-3.5 h-3.5 text-slate-400 shrink-0" />
                  <button
                    type="button"
                    onClick={() => void loadPath(seg.path)}
                    className="px-1.5 py-0.5 rounded hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-700 dark:text-slate-200 truncate max-w-[160px] shrink-0"
                  >
                    {seg.name}
                  </button>
                </React.Fragment>
              ))}
            </div>

            <button
              type="button"
              disabled={loading}
              onClick={() => void loadPath(currentPath)}
              title="Actualizar"
              className="p-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40"
            >
              <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>

          <div className="relative">
            <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder="Filtrar carpetas en este nivel..."
              className="w-full rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 pl-8 pr-3 py-1.5 text-xs focus:outline-none focus:ring-1 focus:ring-indigo-500"
            />
          </div>
        </div>

        {/* Directory Listing */}
        <div className="flex-1 overflow-y-auto p-3">
          {loading ? (
            <div className="h-full flex flex-col items-center justify-center gap-2 text-sm text-slate-500 dark:text-slate-400">
              <Loader2 className="w-6 h-6 animate-spin text-indigo-500" />
              <span>Consultando carpetas...</span>
            </div>
          ) : error ? (
            <div className="p-4 rounded-xl bg-rose-500/10 border border-rose-500/30 text-sm text-rose-500 space-y-2">
              <div className="flex items-start gap-2">
                <AlertCircle className="w-4 h-4 mt-0.5 shrink-0" />
                <span className="break-all">{error}</span>
              </div>
              <div className="flex gap-2">
                <button
                  type="button"
                  onClick={() => void loadPath(currentPath)}
                  className="px-3 py-1 rounded-lg bg-rose-500/20 hover:bg-rose-500/30 text-xs font-medium"
                >
                  Reintentar
                </button>
                {currentPath !== '' && (
                  <button
                    type="button"
                    onClick={() => void loadPath('')}
                    className="px-3 py-1 rounded-lg border border-rose-500/30 text-xs font-medium"
                  >
                    Volver a raíz
                  </button>
                )}
              </div>
            </div>
          ) : filteredEntries.length === 0 ? (
            <div className="h-full flex flex-col items-center justify-center text-center text-sm text-slate-500 dark:text-slate-400 px-6">
              <Folder className="w-8 h-8 text-slate-400/60 mb-2" />
              <p>{entries.length === 0 ? 'Esta carpeta no contiene subcarpetas.' : 'Ninguna carpeta coincide con el filtro.'}</p>
              <p className="text-xs mt-1">Puedes seleccionar la ruta actual pulsando &quot;Seleccionar carpeta&quot;.</p>
            </div>
          ) : (
            <div className="space-y-1">
              {filteredEntries.map((entry) => {
                const isSelected = selectedPath === entry.path
                return (
                  <div
                    key={entry.path}
                    onClick={() => setSelectedPath(entry.path)}
                    onDoubleClick={() => void loadPath(entry.path)}
                    className={`group flex items-center justify-between px-3 py-2 rounded-xl cursor-pointer select-none transition-colors ${
                      isSelected
                        ? 'bg-indigo-600 text-white'
                        : 'hover:bg-slate-100 dark:hover:bg-slate-800/70 text-slate-800 dark:text-slate-200'
                    }`}
                  >
                    <div className="flex items-center gap-2.5 min-w-0">
                      <Folder className={`w-4 h-4 shrink-0 ${isSelected ? 'text-white' : 'text-amber-400'}`} />
                      <span className="text-sm font-medium truncate">{entry.name}</span>
                    </div>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation()
                        void loadPath(entry.path)
                      }}
                      title="Abrir carpeta"
                      className={`p-1 rounded-lg ${
                        isSelected
                          ? 'hover:bg-white/20 text-white'
                          : 'opacity-60 group-hover:opacity-100 hover:bg-slate-200 dark:hover:bg-slate-700'
                      }`}
                    >
                      <ChevronRight className="w-4 h-4" />
                    </button>
                  </div>
                )
              })}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between gap-3 px-5 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/50">
          <div className="min-w-0 text-xs text-slate-500 dark:text-slate-400">
            <span>Ruta seleccionada: </span>
            <code className="font-mono text-slate-800 dark:text-slate-200">
              {effectiveSelection || '(raíz)'}
            </code>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-xl text-sm font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
            >
              Cancelar
            </button>
            <button
              type="button"
              onClick={() => onSelect(effectiveSelection)}
              className="px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-semibold shadow-md shadow-indigo-600/20"
            >
              Seleccionar carpeta
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}
