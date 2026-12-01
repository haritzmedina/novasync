import React, { useState } from 'react'
import { Check, Copy, Download, Loader2, Moon, RefreshCw, ShieldCheck, Sun } from 'lucide-react'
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
    <div className="max-w-3xl space-y-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">Ajustes</h1>
        <p className="text-sm text-slate-500 dark:text-slate-400 mt-0.5">
          Versión, apariencia y copia de seguridad de tu configuración
        </p>
      </div>

      {/* Versión y Actualizaciones */}
      <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-white">NovaSync</h2>
              <span className="px-2 py-0.5 rounded-full text-xs font-semibold bg-indigo-500/15 text-indigo-400">
                v{appInfo?.version || '1.0.0'}
              </span>
            </div>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-1 flex items-center gap-1.5">
              <ShieldCheck className="w-3.5 h-3.5 text-emerald-500" />
              {appInfo?.health && !appInfo.health.ok
                ? appInfo.health.issues.join(' · ')
                : 'Instalación verificada y lista para usar'}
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
                {installingUpdate ? 'Descargando...' : `Actualizar a v${updateInfo.latestVersion}`}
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
                  Nueva versión disponible: v{updateInfo.latestVersion}
                </div>
                {updateInfo.releaseNotes && (
                  <p className="text-[11px] text-slate-400 whitespace-pre-line">{updateInfo.releaseNotes}</p>
                )}
              </>
            ) : (
              <div>Tienes la última versión instalada (v{updateInfo.currentVersion}).</div>
            )}
          </div>
        )}
      </div>

      {/* Apariencia */}
      <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 flex items-center justify-between">
        <div>
          <h2 className="text-sm font-semibold text-slate-900 dark:text-white">Apariencia</h2>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            Elige entre modo claro u oscuro para la interfaz
          </p>
        </div>
        <button
          onClick={onToggleTheme}
          className="inline-flex items-center gap-2 px-4 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
        >
          {darkMode ? <Sun className="w-4 h-4 text-amber-400" /> : <Moon className="w-4 h-4 text-indigo-500" />}
          {darkMode ? 'Cambiar a modo claro' : 'Cambiar a modo oscuro'}
        </button>
      </div>

      {/* Exportar configuración */}
      <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/75 p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-white">Exportar configuración</h2>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              Guarda una copia de tus conexiones y tareas (sin contraseñas)
            </p>
          </div>
          <div className="flex items-center gap-2">
            {exported && (
              <button
                onClick={handleCopy}
                className="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 text-xs font-medium"
              >
                {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
                {copied ? 'Copiado' : 'Copiar'}
              </button>
            )}
            <button
              onClick={handleExport}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-semibold"
            >
              <Download className="w-3.5 h-3.5" />
              Exportar
            </button>
          </div>
        </div>
        {exported && (
          <textarea
            readOnly
            value={exported}
            rows={8}
            className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-slate-950 p-3 font-mono text-xs text-slate-700 dark:text-slate-300"
          />
        )}
      </div>
    </div>
  )
}
