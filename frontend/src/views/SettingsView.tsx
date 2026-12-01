import React, { useState } from 'react'
import { Check, Copy, Database, Download, Loader2, Moon, RefreshCw, Sun, Terminal } from 'lucide-react'
import { api, AppInfoDTO, UpdateInfoDTO } from '../api'

interface Props {
  appInfo: AppInfoDTO | null
  darkMode: boolean
  onToggleTheme: () => void
}

export const SettingsView: React.FC<Props> = ({ appInfo, darkMode, onToggleTheme }) => {
  const [exported, setExported] = useState('')
  const [copied, setCopied] = useState(false)
  const [checkingUpdate, setCheckingUpdate] = useState(false)
  const [installingUpdate, setInstallingUpdate] = useState(false)
  const [updateInfo, setUpdateInfo] = useState<UpdateInfoDTO | null>(null)
  const [updateError, setUpdateError] = useState('')

  const handleCheckUpdates = async () => {
    setCheckingUpdate(true)
    setUpdateError('')
    try {
      const info = await api.checkForUpdates()
      setUpdateInfo(info)
    } catch (e) {
      setUpdateError(e instanceof Error ? e.message : String(e))
    } finally {
      setCheckingUpdate(false)
    }
  }

  const handleInstallUpdate = async () => {
    if (!updateInfo?.downloadUrl) return
    setInstallingUpdate(true)
    setUpdateError('')
    try {
      await api.installUpdate(updateInfo.downloadUrl, updateInfo.expectedSha256 || '')
    } catch (e) {
      setUpdateError(e instanceof Error ? e.message : String(e))
      setInstallingUpdate(false)
    }
  }

  const handleExport = async () => {
    const json = await api.exportConfig()
    setExported(json)
  }

  const handleCopy = async () => {
    if (!exported) return
    await navigator.clipboard.writeText(exported)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">Ajustes y Entorno</h1>
        <p className="text-sm text-slate-500 dark:text-slate-400 mt-0.5">
          Estado de los motores locales, base de datos SQLite/DPAPI y respaldo de configuración
        </p>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 space-y-3">
          <div className="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white">
            <Terminal className="w-4 h-4 text-indigo-400" />
            Motores y binarios detectados
          </div>
          <div className="space-y-2 text-xs">
            <div>
              <span className="text-slate-400">Versión NovaSync:</span>{' '}
              <span className="font-mono text-slate-800 dark:text-slate-200">{appInfo?.version || '1.0.0'}</span>
            </div>
            <div>
              <span className="text-slate-400">rclone:</span>{' '}
              <span className="font-mono text-slate-800 dark:text-slate-200 break-all">
                {appInfo?.rclonePath || 'No detectado'} {appInfo?.rcloneVersion ? `(${appInfo.rcloneVersion})` : ''}
              </span>
            </div>
            <div>
              <span className="text-slate-400">robocopy:</span>{' '}
              <span className="font-mono text-slate-800 dark:text-slate-200 break-all">
                {appInfo?.robocopyPath || 'No detectado'}
              </span>
            </div>
            <div>
              <span className="text-slate-400">Runner CLI (Task Scheduler):</span>{' '}
              <span className="font-mono text-slate-800 dark:text-slate-200 break-all">
                {appInfo?.cliPath || 'No detectado'}
              </span>
            </div>
          </div>
        </div>

        <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 space-y-4">
          <div className="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white">
            <Database className="w-4 h-4 text-emerald-400" />
            Almacenamiento y Apariencia
          </div>
          <div className="text-xs">
            <span className="text-slate-400">Base de datos SQLite + DPAPI:</span>
            <div className="font-mono text-slate-800 dark:text-slate-200 mt-1 break-all">
              {appInfo?.dbPath || '%LOCALAPPDATA%\\NovaSync\\novasync.db'}
            </div>
          </div>
          <div className="flex items-center justify-between pt-2 border-t border-slate-100 dark:border-slate-800">
            <span className="text-sm font-medium text-slate-700 dark:text-slate-200">Tema de interfaz</span>
            <button
              onClick={onToggleTheme}
              className="inline-flex items-center gap-2 px-3.5 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
            >
              {darkMode ? <Sun className="w-4 h-4 text-amber-400" /> : <Moon className="w-4 h-4 text-indigo-500" />}
              {darkMode ? 'Cambiar a Claro' : 'Cambiar a Oscuro'}
            </button>
          </div>
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-white">
              Actualizaciones desde GitHub
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Comprueba si hay una nueva versión en GitHub Releases y actualízala directamente.
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button
              onClick={handleCheckUpdates}
              disabled={checkingUpdate || installingUpdate}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium disabled:opacity-50"
            >
              {checkingUpdate ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <RefreshCw className="w-3.5 h-3.5" />}
              Buscar actualizaciones
            </button>
            {updateInfo?.updateAvailable && updateInfo.downloadUrl && (
              <button
                onClick={handleInstallUpdate}
                disabled={installingUpdate}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-semibold disabled:opacity-50"
              >
                {installingUpdate ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Download className="w-3.5 h-3.5" />}
                {installingUpdate ? 'Descargando e instalando...' : `Instalar v${updateInfo.latestVersion}`}
              </button>
            )}
          </div>
        </div>
        {updateError && (
          <div className="rounded-xl bg-rose-500/10 border border-rose-500/30 px-3 py-2 text-xs text-rose-400">
            {updateError}
          </div>
        )}
        {updateInfo && !updateError && (
          <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/60 px-3.5 py-2.5 text-xs text-slate-600 dark:text-slate-300 space-y-1">
            {updateInfo.updateAvailable ? (
              <>
                <div className="font-semibold text-emerald-500">
                  Nueva versión disponible: v{updateInfo.latestVersion} (actual: v{updateInfo.currentVersion})
                </div>
                {updateInfo.releaseNotes && (
                  <p className="text-[11px] text-slate-400 whitespace-pre-line">{updateInfo.releaseNotes}</p>
                )}
              </>
            ) : (
              <div>
                Tienes la última versión instalada (<strong>v{updateInfo.currentVersion}</strong>).
              </div>
            )}
          </div>
        )}
      </div>

      <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 space-y-3">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-white">
              Exportar configuración (sin secretos)
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Genera un JSON con conexiones y tareas excluyendo contraseñas y claves DPAPI.
            </p>
          </div>
          <div className="flex items-center gap-2">
            {exported && (
              <button
                onClick={handleCopy}
                className="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 text-xs font-medium"
              >
                {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
                {copied ? 'Copiado' : 'Copiar JSON'}
              </button>
            )}
            <button
              onClick={handleExport}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-semibold"
            >
              <Download className="w-3.5 h-3.5" />
              Generar JSON
            </button>
          </div>
        </div>
        {exported && (
          <pre className="p-3 rounded-xl bg-slate-950 text-slate-200 text-xs overflow-auto max-h-60 font-mono">
            {exported}
          </pre>
        )}
      </div>
    </div>
  )
}
