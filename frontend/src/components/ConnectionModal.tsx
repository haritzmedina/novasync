import React, { useState } from 'react'
import {
  AlertCircle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FolderOpen,
  KeyRound,
  Loader2,
  Lock,
  ShieldCheck,
  X
} from 'lucide-react'
import {
  api,
  ConnectionDTO,
  ConnectionType,
  PROTOCOL_LABELS,
  SaveConnectionRequest
} from '../api'
import { RemoteBrowserModal } from './RemoteBrowserModal'

interface Props {
  initial?: ConnectionDTO | null
  onClose: () => void
  onSaved: () => void
}

const PROTOCOL_OPTIONS: { type: ConnectionType; label: string; defaultPort: number }[] = [
  { type: 'local', label: 'Local / UNC', defaultPort: 0 },
  { type: 'smb', label: 'SMB', defaultPort: 445 },
  { type: 'sftp', label: 'SSH / SFTP', defaultPort: 22 },
  { type: 'nfs', label: 'NFS', defaultPort: 22 },
  { type: 'ftp', label: 'FTP / FTPS', defaultPort: 21 },
  { type: 's3', label: 'S3', defaultPort: 0 }
]

export const ConnectionModal: React.FC<Props> = ({ initial, onClose, onSaved }) => {
  const isEdit = Boolean(initial?.id)
  const [name, setName] = useState(initial?.name ?? '')
  const [type, setType] = useState<ConnectionType>(initial?.type ?? 'local')
  const [host, setHost] = useState(initial?.host ?? '')
  const [port, setPort] = useState<number>(initial?.port ?? 0)
  const [username, setUsername] = useState(initial?.username ?? '')
  const [basePath, setBasePath] = useState(initial?.basePath ?? '')

  // Advanced / extra fields
  const [domain, setDomain] = useState(initial?.extra?.domain ?? '')
  const [tlsMode, setTlsMode] = useState(initial?.extra?.tls_mode ?? 'explicit')
  const [nfsMode, setNfsMode] = useState(initial?.extra?.nfs_mode ?? 'mount')
  const [provider, setProvider] = useState(initial?.extra?.provider ?? 'AWS')
  const [region, setRegion] = useState(initial?.extra?.region ?? '')
  const [endpoint, setEndpoint] = useState(initial?.extra?.endpoint ?? '')
  const [bucket, setBucket] = useState(initial?.extra?.bucket ?? '')

  // Secrets
  const [password, setPassword] = useState('')
  const [sshKeyFile, setSshKeyFile] = useState(initial?.sshKeyFile ?? '')
  const [sshKeyPass, setSshKeyPass] = useState('')
  const [s3AccessKeyId, setS3AccessKeyId] = useState(initial?.s3AccessKey ?? '')
  const [s3SecretKey, setS3SecretKey] = useState('')

  const [showAdvanced, setShowAdvanced] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testMsg, setTestMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [browsingRemote, setBrowsingRemote] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const selectType = (next: ConnectionType) => {
    setType(next)
    setTestMsg(null)
    if (!isEdit) {
      const opt = PROTOCOL_OPTIONS.find((o) => o.type === next)
      if (opt) setPort(opt.defaultPort)
    }
  }

  const buildPayload = (): SaveConnectionRequest => ({
    id: initial?.id,
    name: name.trim(),
    type,
    host: host.trim(),
    port: Number(port) || 0,
    username: username.trim(),
    basePath: basePath.trim(),
    extra: {
      domain: type === 'smb' ? domain.trim() : undefined,
      tls_mode: type === 'ftp' ? tlsMode : undefined,
      nfs_mode: type === 'nfs' ? nfsMode : undefined,
      provider: type === 's3' ? provider.trim() : undefined,
      region: type === 's3' ? region.trim() : undefined,
      endpoint: type === 's3' ? endpoint.trim() : undefined,
      bucket: type === 's3' ? bucket.trim() : undefined
    },
    password: password || undefined,
    sshKeyFile: type === 'sftp' || (type === 'nfs' && nfsMode === 'sftp') ? sshKeyFile.trim() : undefined,
    sshKeyPass: sshKeyPass || undefined,
    s3AccessKeyId: type === 's3' ? s3AccessKeyId.trim() : undefined,
    s3SecretKey: type === 's3' && s3SecretKey ? s3SecretKey : undefined
  })

  const handleBrowseFolder = async () => {
    if (isLocalLike) {
      try {
        const chosen = await api.pickDirectory('Seleccionar carpeta')
        if (chosen) setBasePath(chosen)
      } catch {
        /* ignore dialog cancel */
      }
      return
    }
    setBrowsingRemote(true)
  }

  const handleRemoteSelected = (chosen: string) => {
    if (type === 's3' && !bucket.trim() && chosen) {
      const parts = chosen.replace(/^\/+/, '').split('/').filter(Boolean)
      if (parts.length > 0) {
        setBucket(parts[0])
        setBasePath(parts.slice(1).join('/'))
      }
    } else {
      setBasePath(chosen)
    }
    setBrowsingRemote(false)
  }

  const handleBrowseKey = async () => {
    try {
      const chosen = await api.pickFile('Seleccionar clave privada SSH')
      if (chosen) setSshKeyFile(chosen)
    } catch {
      /* ignore */
    }
  }

  const handleTest = async () => {
    setTesting(true)
    setTestMsg(null)
    setError('')
    try {
      await api.testConnectionDraft(buildPayload())
      setTestMsg({ ok: true, text: 'Conexión verificada correctamente' })
    } catch (e) {
      setTestMsg({ ok: false, text: e instanceof Error ? e.message : String(e) })
    } finally {
      setTesting(false)
    }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      await api.saveConnection(buildPayload())
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const isLocalLike = type === 'local' || (type === 'nfs' && nfsMode === 'mount')
  const needsRemoteHost = !isLocalLike && type !== 's3'
  const hasAdvancedSection = type !== 'local' && !(type === 'nfs' && nfsMode === 'mount')

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4">
      <div className="w-full max-w-3xl max-h-[90vh] flex flex-col rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 shadow-2xl">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800">
          <div>
            <h2 className="text-lg font-semibold text-slate-900 dark:text-white">
              {isEdit ? `Editar conexión: ${initial?.name}` : 'Nueva conexión'}
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400 flex items-center gap-1.5 mt-0.5">
              <ShieldCheck className="w-3.5 h-3.5 text-emerald-500" />
              Credenciales cifradas localmente con Windows DPAPI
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

        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-6 space-y-4">
          {/* Compact segmented protocol selector */}
          <div className="grid grid-cols-6 gap-1.5 p-1 rounded-xl bg-slate-100 dark:bg-slate-950 border border-slate-200 dark:border-slate-800">
            {PROTOCOL_OPTIONS.map((opt) => {
              const active = type === opt.type
              return (
                <button
                  type="button"
                  key={opt.type}
                  onClick={() => selectType(opt.type)}
                  className={`py-2 px-2 rounded-lg text-xs font-semibold transition-all ${
                    active
                      ? 'bg-indigo-600 text-white shadow-sm'
                      : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white'
                  }`}
                >
                  {opt.label}
                </button>
              )
            })}
          </div>

          {/* NFS Mode selector */}
          {type === 'nfs' && (
            <div className="grid grid-cols-2 gap-2">
              {[
                { val: 'mount', title: 'Montado en Windows (Z:\\ o \\\\nas\\nfs)' },
                { val: 'sftp', title: 'Acceso remoto vía SSH / SFTP' }
              ].map((m) => (
                <button
                  type="button"
                  key={m.val}
                  onClick={() => setNfsMode(m.val)}
                  className={`px-3 py-2 rounded-xl border text-xs font-medium text-left ${
                    nfsMode === m.val
                      ? 'border-indigo-500 bg-indigo-500/10 text-indigo-400'
                      : 'border-slate-200 dark:border-slate-800 text-slate-500'
                  }`}
                >
                  {m.title}
                </button>
              ))}
            </div>
          )}

          {/* Essential fields: 2-column grid */}
          <div className="grid grid-cols-2 gap-4">
            <div className={isLocalLike ? 'col-span-2' : ''}>
              <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                Nombre de la conexión
              </label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={`Ej. ${PROTOCOL_LABELS[type]}`}
                className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500"
              />
            </div>

            {needsRemoteHost && (
              <div>
                <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  Servidor / IP
                </label>
                <input
                  required
                  value={host}
                  onChange={(e) => setHost(e.target.value)}
                  placeholder="192.168.1.50 o nas.local"
                  className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
                />
              </div>
            )}

            {needsRemoteHost && (
              <>
                <div>
                  <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    Usuario
                  </label>
                  <input
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    placeholder="usuario"
                    className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1 flex items-center gap-1.5">
                    <Lock className="w-3 h-3 text-emerald-500" />
                    Contraseña {isEdit && initial?.hasSecret && <span className="text-[11px] text-slate-400">(guardada)</span>}
                  </label>
                  <input
                    type="password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={isEdit && initial?.hasSecret ? 'Dejar vacío para conservar' : 'Contraseña'}
                    className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
                  />
                </div>
              </>
            )}

            {type === 's3' && (
              <>
                <div>
                  <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    Bucket
                  </label>
                  <input
                    required
                    value={bucket}
                    onChange={(e) => setBucket(e.target.value)}
                    placeholder="mi-bucket"
                    className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    Access Key ID
                  </label>
                  <input
                    required={!isEdit}
                    value={s3AccessKeyId}
                    onChange={(e) => setS3AccessKeyId(e.target.value)}
                    placeholder="AKIA..."
                    className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1 flex items-center gap-1.5">
                    <Lock className="w-3 h-3 text-emerald-500" />
                    Secret Access Key
                  </label>
                  <input
                    type="password"
                    required={!isEdit}
                    value={s3SecretKey}
                    onChange={(e) => setS3SecretKey(e.target.value)}
                    placeholder={isEdit && initial?.hasSecret ? 'Dejar vacío para conservar' : 'Secret key'}
                    className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
                  />
                </div>
              </>
            )}
          </div>

          {/* Base Path + Visual Explorer */}
          <div>
            <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
              {type === 'smb'
                ? 'Carpeta / recurso compartido'
                : type === 's3'
                  ? 'Prefijo dentro del bucket (opcional)'
                  : 'Carpeta'}
            </label>
            <div className="flex gap-2">
              <input
                required={isLocalLike}
                value={basePath}
                onChange={(e) => setBasePath(e.target.value)}
                placeholder={
                  isLocalLike
                    ? 'E:\\Musica o \\\\servidor\\carpeta'
                    : type === 'smb'
                      ? 'Musica'
                      : type === 'sftp'
                        ? '/srv/backups'
                        : 'opcional'
                }
                className="flex-1 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3.5 py-2 text-sm"
              />
              <button
                type="button"
                onClick={handleBrowseFolder}
                className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-sm font-medium"
              >
                <FolderOpen className="w-4 h-4" />
                Explorar
              </button>
            </div>
          </div>

          {/* Collapsible Advanced Options */}
          {hasAdvancedSection && (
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
                  {type === 'smb' && `Puerto ${port || 445}${domain ? ` · ${domain}` : ''}`}
                  {(type === 'sftp' || type === 'nfs') && `Puerto ${port || 22}${sshKeyFile ? ' · Clave SSH' : ''}`}
                  {type === 'ftp' && `Puerto ${port || 21} · TLS ${tlsMode}`}
                  {type === 's3' && `${provider}${region ? ` · ${region}` : ''}`}
                </span>
              </button>

              {showAdvanced && (
                <div className="p-4 space-y-3 border-t border-slate-200 dark:border-slate-800">
                  {needsRemoteHost && (
                    <div className="grid grid-cols-2 gap-3">
                      <div>
                        <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                          Puerto
                        </label>
                        <input
                          type="number"
                          value={port || ''}
                          onChange={(e) => setPort(Number(e.target.value))}
                          placeholder="445"
                          className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                        />
                      </div>

                      {type === 'smb' && (
                        <div>
                          <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                            Dominio / Grupo de trabajo
                          </label>
                          <input
                            value={domain}
                            onChange={(e) => setDomain(e.target.value)}
                            placeholder="WORKGROUP"
                            className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                          />
                        </div>
                      )}

                      {type === 'ftp' && (
                        <div>
                          <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                            Modo TLS
                          </label>
                          <select
                            value={tlsMode}
                            onChange={(e) => setTlsMode(e.target.value)}
                            className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                          >
                            <option value="explicit">FTPS Explícito (AUTH TLS)</option>
                            <option value="implicit">FTPS Implícito (Puerto 990)</option>
                            <option value="none">FTP plano (sin cifrado)</option>
                          </select>
                        </div>
                      )}

                      {(type === 'sftp' || (type === 'nfs' && nfsMode === 'sftp')) && (
                        <div>
                          <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                            Frase de paso de la clave SSH
                          </label>
                          <input
                            type="password"
                            value={sshKeyPass}
                            onChange={(e) => setSshKeyPass(e.target.value)}
                            placeholder="Opcional"
                            className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                          />
                        </div>
                      )}
                    </div>
                  )}

                  {(type === 'sftp' || (type === 'nfs' && nfsMode === 'sftp')) && (
                    <div>
                      <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1 flex items-center gap-1.5">
                        <KeyRound className="w-3.5 h-3.5 text-indigo-400" />
                        Archivo de clave privada SSH (PEM / OpenSSH)
                      </label>
                      <div className="flex gap-2">
                        <input
                          value={sshKeyFile}
                          onChange={(e) => setSshKeyFile(e.target.value)}
                          placeholder="C:\Users\...\id_ed25519"
                          className="flex-1 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                        />
                        <button
                          type="button"
                          onClick={handleBrowseKey}
                          className="px-3 py-1.5 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
                        >
                          Examinar
                        </button>
                      </div>
                    </div>
                  )}

                  {type === 's3' && (
                    <div className="grid grid-cols-3 gap-3">
                      <div>
                        <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                          Proveedor
                        </label>
                        <select
                          value={provider}
                          onChange={(e) => setProvider(e.target.value)}
                          className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                        >
                          <option value="AWS">Amazon AWS</option>
                          <option value="Minio">MinIO</option>
                          <option value="Cloudflare">Cloudflare R2</option>
                          <option value="Wasabi">Wasabi</option>
                          <option value="Other">Otro compatible</option>
                        </select>
                      </div>
                      <div>
                        <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                          Región
                        </label>
                        <input
                          value={region}
                          onChange={(e) => setRegion(e.target.value)}
                          placeholder="eu-west-1 / auto"
                          className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                        />
                      </div>
                      <div>
                        <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                          Endpoint personalizado
                        </label>
                        <input
                          value={endpoint}
                          onChange={(e) => setEndpoint(e.target.value)}
                          placeholder="https://s3.ejemplo.com"
                          className="w-full rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-3 py-1.5 text-sm"
                        />
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}

          {testMsg && (
            <div
              className={`flex items-start gap-2 rounded-xl p-3 text-sm ${
                testMsg.ok
                  ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border border-emerald-500/30'
                  : 'bg-rose-500/10 text-rose-600 dark:text-rose-400 border border-rose-500/30'
              }`}
            >
              {testMsg.ok ? <CheckCircle2 className="w-4 h-4 mt-0.5 shrink-0" /> : <AlertCircle className="w-4 h-4 mt-0.5 shrink-0" />}
              <span className="break-all">{testMsg.text}</span>
            </div>
          )}

          {error && (
            <div className="rounded-xl bg-rose-500/10 border border-rose-500/30 p-3 text-sm text-rose-500">
              {error}
            </div>
          )}

          <div className="flex items-center justify-between pt-3 border-t border-slate-200 dark:border-slate-800">
            <button
              type="button"
              onClick={handleTest}
              disabled={testing || saving}
              className="inline-flex items-center gap-2 px-4 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-sm font-medium disabled:opacity-50"
            >
              {testing && <Loader2 className="w-4 h-4 animate-spin" />}
              Probar conexión
            </button>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-xl text-sm font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                Cancelar
              </button>
              <button
                type="submit"
                disabled={saving}
                className="inline-flex items-center gap-2 px-5 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-semibold shadow-lg shadow-indigo-600/20 disabled:opacity-50"
              >
                {saving && <Loader2 className="w-4 h-4 animate-spin" />}
                {isEdit ? 'Guardar cambios' : 'Crear conexión'}
              </button>
            </div>
          </div>
        </form>
      </div>

      {browsingRemote && (
        <RemoteBrowserModal
          title={`Explorar ${PROTOCOL_LABELS[type]}`}
          subtitle={host ? `${host}${port ? ':' + port : ''}` : bucket ? `s3://${bucket}` : undefined}
          initialPath={basePath}
          allowRootSlash={type === 'sftp' || (type === 'nfs' && nfsMode === 'sftp')}
          listDirs={(relPath) => api.browseConnectionDraft(buildPayload(), relPath)}
          onSelect={handleRemoteSelected}
          onClose={() => setBrowsingRemote(false)}
        />
      )}
    </div>
  )
}
