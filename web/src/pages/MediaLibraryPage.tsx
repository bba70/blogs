import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import {
  confirmAssetReplace,
  fetchMediaAssets,
  fetchMediaMigrations,
  fetchMediaOverview,
  fetchMediaTasks,
  previewAssetReplace,
  retryMediaTask,
  startMediaMigration,
  updateMediaSettings,
  updateReferenceStrategy,
  type MediaAssetView,
  type MediaMigrationRun,
  type MediaMirrorTask,
  type MediaOverview,
  type MediaReferenceItem,
  type MediaReplacePreview,
  type MediaSettings,
} from '@/api/media'
import { X } from '@/components/blogIcons'
import './AuthorTools.css'
import './MediaLibraryPage.css'

type TabKey = 'assets' | 'tasks' | 'settings' | 'migrations'

const MB = 1024 * 1024

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < MB) return `${(bytes / 1024).toFixed(1)} KB`
  if (bytes < 1024 * MB) return `${(bytes / MB).toFixed(2)} MB`
  return `${(bytes / (1024 * MB)).toFixed(2)} GB`
}

function pct(used: number, limit: number): number {
  if (limit <= 0) return 0
  return Math.min(100, Math.round((used / limit) * 100))
}

function slotLabel(slot: string): string {
  if (slot === 'cover') return '封面'
  if (slot === 'moment_image') return '动态配图'
  return '正文'
}

function sourceKindLabel(kind: string): string {
  switch (kind) {
    case 'local_upload': return '本地上传'
    case 'moment_blob': return '动态原图'
    case 'notion_hosted': return 'Notion 托管'
    case 'google_drive': return 'Google Drive'
    default: return '站外直链'
  }
}

function taskStatusLabel(status: string): string {
  switch (status) {
    case 'pending': return '等待中'
    case 'running': return '执行中'
    case 'succeeded': return '已完成'
    case 'failed': return '退避重试中'
    case 'needs_action': return '需处理'
    default: return status
  }
}

function migrationStatusLabel(status: string): string {
  switch (status) {
    case 'running': return '迁移中'
    case 'completed': return '已完成'
    case 'completed_with_errors': return '部分失败（已保留旧文件）'
    case 'failed': return '迁移失败'
    default: return status
  }
}

function ownerLink(ref: MediaReferenceItem): string {
  if (ref.owner_type === 'moment') return `/moments/${ref.owner_id}`
  if (ref.owner_slug) {
    return ref.owner_status === 'draft'
      ? `/editor/${encodeURIComponent(ref.owner_slug)}`
      : `/posts/${encodeURIComponent(ref.owner_slug)}`
  }
  return '/blog'
}

function ownerBadge(ref: MediaReferenceItem): string {
  if (ref.owner_type === 'moment') return ref.owner_public ? '公开动态' : '私密动态'
  if (ref.owner_status === 'draft') return ref.owner_kind === 'essay' ? '随笔草稿' : '文章草稿'
  return ref.owner_kind === 'essay' ? '随笔' : '公开文章'
}

function ReplaceDialog({
  asset,
  onClose,
  onCompleted,
}: {
  asset: MediaAssetView
  onClose: () => void
  onCompleted: () => void
}) {
  const dialogRef = useRef<HTMLDialogElement>(null)
  const [preview, setPreview] = useState<MediaReplacePreview | null>(null)
  const [loading, setLoading] = useState(true)
  const [file, setFile] = useState<File | null>(null)
  const [filePreviewURL, setFilePreviewURL] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const [driftWarning, setDriftWarning] = useState('')

  useEffect(() => {
    if (!dialogRef.current?.open) dialogRef.current?.showModal()
  }, [])

  useEffect(() => () => {
    if (filePreviewURL) URL.revokeObjectURL(filePreviewURL)
  }, [filePreviewURL])

  useEffect(() => {
    let active = true
    previewAssetReplace(asset.id)
      .then((res) => {
        if (!active) return
        setPreview(res.data)
        setLoading(false)
      })
      .catch((err) => {
        if (!active) return
        setError(err instanceof Error ? err.message : '无法加载受影响引用清单')
        setLoading(false)
      })
    return () => { active = false }
  }, [asset.id])

  function close() {
    if (submitting) return
    dialogRef.current?.close()
    onClose()
  }

  function handleSelectFile(next?: File) {
    if (filePreviewURL) URL.revokeObjectURL(filePreviewURL)
    if (!next) {
      setFile(null)
      setFilePreviewURL('')
      return
    }
    setFile(next)
    setFilePreviewURL(URL.createObjectURL(next))
    setError('')
  }

  async function handleConfirm(event: FormEvent) {
    event.preventDefault()
    if (!preview || !file || submitting) return
    setSubmitting(true)
    setError('')
    setDriftWarning('')
    try {
      const result = await confirmAssetReplace(asset.id, preview.manifest_hash, file)
      if (result.status === 'manifest_changed') {
        setPreview(result.preview)
        setDriftWarning(result.message)
        setSubmitting(false)
        return
      }
      dialogRef.current?.close()
      onCompleted()
    } catch (err) {
      setError(err instanceof Error ? err.message : '替换失败，已保留原图及全部原引用。')
      setSubmitting(false)
    }
  }

  return (
    <dialog
      ref={dialogRef}
      className="media-dialog"
      aria-labelledby="replace-dialog-title"
      onCancel={(event) => {
        event.preventDefault()
        close()
      }}
    >
      <form className="media-dialog__form" onSubmit={(e) => void handleConfirm(e)}>
        <header className="media-dialog__header">
          <div>
            <h2 id="replace-dialog-title">批量替换共享图片</h2>
            <p className="author-tools__hint">取消或失败时将完整保留原图与所有原引用。</p>
          </div>
          <button type="button" className="media-icon-btn" aria-label="关闭批量替换弹窗" onClick={close} disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {loading && <p role="status">正在核对受影响内容清单…</p>}
        {error && <p className="author-tools__error" role="alert">{error}</p>}
        {driftWarning && <p className="media-alert media-alert--warning" role="alert">{driftWarning}</p>}

        {preview && (
          <>
            <div className="media-replace-summary">
              <strong>共影响 {preview.counts.total} 处引用</strong>
              <span>
                文章 {preview.counts.articles} · 随笔 {preview.counts.essays} · 草稿 {preview.counts.drafts} · 动态 {preview.counts.moments}
              </span>
            </div>

            {preview.items.length > 0 ? (
              <ul className="media-replace-list" aria-label="受影响内容列表">
                {preview.items.map((item) => (
                  <li key={item.id}>
                    <span className="media-chip">{ownerBadge(item)}</span>
                    <span className="media-replace-list__title">{item.owner_title || `#${item.owner_id}`}</span>
                    <span className="media-replace-list__slot">{slotLabel(item.slot)}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="author-tools__hint">当前没有内容引用该资源。</p>
            )}

            <div className="media-replace-upload">
              <label htmlFor="replace-image-file">选择替换的新图片（JPEG / PNG / GIF / WebP，最大 10 MB）</label>
              <input
                id="replace-image-file"
                type="file"
                accept="image/jpeg,image/png,image/gif,image/webp"
                disabled={submitting}
                onChange={(event) => handleSelectFile(event.currentTarget.files?.[0])}
              />
              {filePreviewURL && (
                <div className="media-replace-compare">
                  <figure>
                    <img src={asset.preview_url} alt="原图片预览" referrerPolicy="no-referrer" />
                    <figcaption>当前图片</figcaption>
                  </figure>
                  <figure>
                    <img src={filePreviewURL} alt="新图片预览" />
                    <figcaption>替换后图片</figcaption>
                  </figure>
                </div>
              )}
            </div>
          </>
        )}

        <footer className="media-dialog__footer">
          <button type="button" onClick={close} disabled={submitting}>取消</button>
          <button
            type="submit"
            className="author-tools__primary"
            disabled={loading || !preview || !file || submitting || preview.counts.total === 0}
          >
            {submitting ? '正在替换…' : `确认替换全部 ${preview?.counts.total ?? 0} 处引用`}
          </button>
        </footer>
      </form>
    </dialog>
  )
}

export default function MediaLibraryPage() {
  const [tab, setTab] = useState<TabKey>('assets')
  const [overview, setOverview] = useState<MediaOverview | null>(null)
  const [assets, setAssets] = useState<MediaAssetView[]>([])
  const [unlinkedRefs, setUnlinkedRefs] = useState<MediaReferenceItem[]>([])
  const [tasks, setTasks] = useState<MediaMirrorTask[]>([])
  const [migrations, setMigrations] = useState<MediaMigrationRun[]>([])
  const [filter, setFilter] = useState('all')
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [actionNotice, setActionNotice] = useState('')
  const [busyId, setBusyId] = useState<string>('')
  const [replaceTarget, setReplaceTarget] = useState<MediaAssetView | null>(null)

  // Settings form state (in MB for ergonomic editing)
  const [dailyMB, setDailyMB] = useState(500)
  const [monthlyMB, setMonthlyMB] = useState(10240)
  const [r2LimitMB, setR2LimitMB] = useState(10240)
  const [cacheMB, setCacheMB] = useState(64)
  const [cacheTTL, setCacheTTL] = useState(900)
  const [retryMax, setRetryMax] = useState(5)
  const [retentionDays, setRetentionDays] = useState(30)
  const [savingSettings, setSavingSettings] = useState(false)

  const loadAll = useCallback(async (signal?: AbortSignal) => {
    try {
      const [ovRes, assetsRes, tasksRes, migRes] = await Promise.all([
        fetchMediaOverview(signal),
        fetchMediaAssets(filter, query, signal),
        fetchMediaTasks(signal),
        fetchMediaMigrations(signal),
      ])
      if (signal?.aborted) return
      setError('')
      setOverview(ovRes.data)
      setAssets(assetsRes.data.assets ?? [])
      setUnlinkedRefs(assetsRes.data.unlinked_references ?? [])
      setTasks(tasksRes.data.tasks ?? [])
      setMigrations(migRes.data.runs ?? [])

      const s = ovRes.data.settings
      setDailyMB(Math.round(s.proxy_daily_limit_bytes / MB))
      setMonthlyMB(Math.round(s.proxy_monthly_limit_bytes / MB))
      setR2LimitMB(Math.round(s.r2_storage_limit_bytes / MB))
      setCacheMB(Math.round(s.cache_max_bytes / MB))
      setCacheTTL(s.cache_ttl_seconds)
      setRetryMax(s.retry_max_attempts)
      setRetentionDays(s.retention_days)
    } catch (err) {
      if (!signal?.aborted) {
        setError(err instanceof Error ? err.message : '无法读取媒体库数据，请重试。')
      }
    } finally {
      if (!signal?.aborted) setLoading(false)
    }
  }, [filter, query])

  useEffect(() => {
    const controller = new AbortController()
    // Initial and filter-driven fetch; all state updates happen asynchronously after Promise.all resolves.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void loadAll(controller.signal)
    return () => controller.abort()
  }, [loadAll])

  async function handleToggleStrategy(ref: MediaReferenceItem) {
    const nextStrategy = ref.strategy === 'mirror_r2' ? 'external_only' : 'mirror_r2'
    setBusyId(`ref-${ref.id}`)
    setActionNotice('')
    setError('')
    try {
      await updateReferenceStrategy(ref.id, nextStrategy)
      setActionNotice(nextStrategy === 'mirror_r2' ? '已切换为「转存 R2」，并加入后台转存队列。' : '已切换为「保留外链」。')
      await loadAll()
    } catch (err) {
      setError(err instanceof Error ? err.message : '切换转存策略失败。')
    } finally {
      setBusyId('')
    }
  }

  async function handleRetryTask(taskId: number) {
    setBusyId(`task-${taskId}`)
    setActionNotice('')
    setError('')
    try {
      await retryMediaTask(taskId)
      setActionNotice('已重新安排该转存任务（复用原任务，不会重复转存）。')
      await loadAll()
    } catch (err) {
      setError(err instanceof Error ? err.message : '手动重试失败。')
    } finally {
      setBusyId('')
    }
  }

  async function handleSaveSettings(event: FormEvent) {
    event.preventDefault()
    setSavingSettings(true)
    setActionNotice('')
    setError('')
    const payload: MediaSettings = {
      proxy_daily_limit_bytes: Math.max(0, Math.round(dailyMB * MB)),
      proxy_monthly_limit_bytes: Math.max(0, Math.round(monthlyMB * MB)),
      r2_storage_limit_bytes: Math.max(0, Math.round(r2LimitMB * MB)),
      cache_max_bytes: Math.max(0, Math.round(cacheMB * MB)),
      cache_ttl_seconds: Math.max(0, Math.round(cacheTTL)),
      retry_max_attempts: Math.min(20, Math.max(1, Math.round(retryMax))),
      retention_days: Math.min(3650, Math.max(1, Math.round(retentionDays))),
    }
    try {
      await updateMediaSettings(payload)
      setActionNotice('用量限额与缓存配置已保存并即时生效。')
      await loadAll()
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存设置失败，请检查数值范围。')
    } finally {
      setSavingSettings(false)
    }
  }

  async function handleStartMigration() {
    setBusyId('migration')
    setActionNotice('')
    setError('')
    try {
      await startMediaMigration()
      setActionNotice('已启动历史图片迁移任务，可点击刷新查看最新进度。')
      await loadAll()
    } catch (err) {
      setError(err instanceof Error ? err.message : '启动历史迁移失败。')
    } finally {
      setBusyId('')
    }
  }

  const manualOnly = overview?.manual_only === true
  return (
    <main className="author-tools media-library">
      <header className="author-tools__heading">
        <div>
          <p className="media-library__eyebrow">MEDIA LIBRARY / STORAGE &amp; PROXY</p>
          <h1>媒体库</h1>
          <p>管理文章、随笔与动态引用的图片副本、R2 异步转存、白名单代理额度与 30 天回收期。</p>
        </div>
        <button type="button" className="author-tools__primary" onClick={() => void loadAll()} disabled={loading}>
          {loading ? '读取中…' : '刷新状态'}
        </button>
      </header>

      {error && <p className="author-tools__error" role="alert">{error}</p>}
      {actionNotice && <p className="media-notice" role="status">{actionNotice}</p>}

      {overview && overview.alerts.length > 0 && (
        <section className="media-alerts" aria-label="媒体库运行提醒">
          {overview.alerts.map((alert) => (
            <div key={alert.code} className={`media-alert media-alert--${alert.level}`} role="status">
              <strong>{alert.level === 'error' ? '异常提醒' : alert.level === 'warning' ? '额度提醒' : '状态说明'}</strong>
              <span>{alert.message}</span>
            </div>
          ))}
        </section>
      )}

      {overview && (
        <section className="media-metrics" aria-label="媒体用量概览">
          <article className="media-metric-card">
            <div className="media-metric-card__head">
              <span>R2 对象存储</span>
              <span className={`media-dot${overview.r2_configured ? ' media-dot--ok' : ''}`}>
                {manualOnly ? '本地手动模式' : overview.r2_configured ? '已接入' : '未配置'}
              </span>
            </div>
            <strong>{formatBytes(overview.r2_used_bytes)}</strong>
            <div className="media-bar" aria-hidden="true">
              <span style={{ width: `${pct(overview.r2_used_bytes, overview.settings.r2_storage_limit_bytes)}%` }} />
            </div>
            <small>上限 {formatBytes(overview.settings.r2_storage_limit_bytes)} · {overview.asset_count} 个去重资源 · 回收期 {overview.recycling_count}</small>
          </article>

          <article className="media-metric-card">
            <div className="media-metric-card__head">
              <span>白名单代理 · 今日</span>
              <span className={`media-dot${overview.proxy_usage.daily_exceeded ? ' media-dot--warn' : ' media-dot--ok'}`}>
                {overview.proxy_usage.daily_exceeded ? '已超限' : '正常'}
              </span>
            </div>
            <strong>{formatBytes(overview.proxy_usage.daily_bytes_used)}</strong>
            <div className="media-bar" aria-hidden="true">
              <span style={{ width: `${pct(overview.proxy_usage.daily_bytes_used, overview.proxy_usage.daily_limit_bytes)}%` }} />
            </div>
            <small>日限额 {formatBytes(overview.proxy_usage.daily_limit_bytes)} · {overview.proxy_usage.daily_requests} 次取图</small>
          </article>

          <article className="media-metric-card">
            <div className="media-metric-card__head">
              <span>白名单代理 · 本月</span>
              <span className={`media-dot${overview.proxy_usage.monthly_exceeded ? ' media-dot--warn' : ' media-dot--ok'}`}>
                {overview.proxy_usage.monthly_exceeded ? '已超限' : '正常'}
              </span>
            </div>
            <strong>{formatBytes(overview.proxy_usage.monthly_bytes_used)}</strong>
            <div className="media-bar" aria-hidden="true">
              <span style={{ width: `${pct(overview.proxy_usage.monthly_bytes_used, overview.proxy_usage.monthly_limit_bytes)}%` }} />
            </div>
            <small>月限额 {formatBytes(overview.proxy_usage.monthly_limit_bytes)} · {overview.proxy_usage.monthly_requests} 次取图</small>
          </article>

          <article className="media-metric-card">
            <div className="media-metric-card__head">
              <span>内存代理缓存</span>
              <span className="media-dot media-dot--ok">仅内存</span>
            </div>
            <strong>{formatBytes(overview.cache_used_bytes)}</strong>
            <div className="media-bar" aria-hidden="true">
              <span style={{ width: `${pct(overview.cache_used_bytes, overview.cache_max_bytes)}%` }} />
            </div>
            <small>上限 {formatBytes(overview.cache_max_bytes)} · {overview.cache_item_count} 项缓存 · TTL {overview.settings.cache_ttl_seconds}s</small>
          </article>
        </section>
      )}

      <nav className="media-tabs" role="tablist" aria-label="媒体库功能分区">
        <button type="button" role="tab" aria-selected={tab === 'assets'} onClick={() => setTab('assets')}>
          图片与引用 ({assets.length + unlinkedRefs.length})
        </button>
        <button type="button" role="tab" aria-selected={tab === 'tasks'} onClick={() => setTab('tasks')}>
          转存任务 ({tasks.length})
        </button>
        <button type="button" role="tab" aria-selected={tab === 'settings'} onClick={() => setTab('settings')}>
          用量与限额
        </button>
        <button type="button" role="tab" aria-selected={tab === 'migrations'} onClick={() => setTab('migrations')}>
          历史迁移 ({migrations.length})
        </button>
      </nav>

      {loading && !overview && <p role="status">正在加载媒体库…</p>}

      {tab === 'assets' && (
        <section className="author-tools__section" aria-label="媒体资源与引用查询">
          <div className="media-toolbar">
            <div className="media-filters" role="group" aria-label="状态筛选">
              {[
                ['all', '全部'],
                ['mirrored', '已转存 R2'],
                ['public', '公开'],
                ['private', '仅私密'],
                ['external', '仅外链'],
                ['recycling', '回收期'],
                ['failed', '异常'],
              ].map(([key, label]) => (
                <button
                  key={key}
                  type="button"
                  className={`media-filter-btn${filter === key ? ' media-filter-btn--active' : ''}`}
                  aria-pressed={filter === key}
                  onClick={() => setFilter(key)}
                >
                  {label}
                </button>
              ))}
            </div>
            <label className="media-search">
              <span className="sr-only">搜索图片链接、文章标题或 SHA-256</span>
              <input
                type="search"
                value={query}
                placeholder="搜索标题、链接或 SHA-256…"
                onChange={(event) => setQuery(event.target.value)}
              />
            </label>
          </div>

          {assets.length === 0 && unlinkedRefs.length === 0 ? (
            <p className="author-tools__hint">当前筛选条件下没有媒体资源或图片引用。</p>
          ) : (
            <div className="media-asset-list">
              {assets.map((asset) => (
                <article key={asset.id} className="media-asset-card">
                  <div className="media-asset-card__thumb">
                    <img src={asset.preview_url} alt={`资源 #${asset.id}`} loading="lazy" referrerPolicy="no-referrer" />
                  </div>
                  <div className="media-asset-card__body">
                    <div className="media-asset-card__meta">
                      <span className="media-chip">{asset.storage_backend === 'r2' ? 'R2 副本' : '本地文件'}</span>
                      <span className={`media-chip${asset.public_enabled ? ' media-chip--public' : ''}`}>
                        {asset.public_enabled ? '公开稳定地址' : '私密临时授权'}
                      </span>
                      {asset.days_until_purge !== undefined && (
                        <span className="media-chip media-chip--warn">
                          回收期 · 剩余 {asset.days_until_purge} 天
                        </span>
                      )}
                      <code>SHA-256 {asset.sha256.slice(0, 12)}</code>
                      <span>{formatBytes(asset.size_bytes)}{asset.width > 0 ? ` · ${asset.width}×${asset.height}` : ''}</span>
                    </div>

                    <div className="media-asset-card__refs">
                      <div className="media-asset-card__refs-head">
                        <strong>引用关系（共 {asset.total_ref_count} 处 · 公开 {asset.public_ref_count} 处）</strong>
                        {asset.total_ref_count > 0 && (
                          <button type="button" disabled={manualOnly} onClick={() => setReplaceTarget(asset)}>
                            批量替换全部引用
                          </button>
                        )}
                      </div>
                      {asset.references.length === 0 ? (
                        <p className="author-tools__hint">暂无内容引用，进入 {overview?.settings.retention_days ?? 30} 天回收期；重新引用将自动取消回收。</p>
                      ) : (
                        <ul className="media-ref-list">
                          {asset.references.map((ref) => (
                            <li key={ref.id}>
                              <div className="media-ref-list__info">
                                <span className="media-chip">{ownerBadge(ref)}</span>
                                <Link to={ownerLink(ref)}>{ref.owner_title || `#${ref.owner_id}`}</Link>
                                <small>{slotLabel(ref.slot)} · {sourceKindLabel(ref.source_kind)}{ref.manual_override ? ' · 已手动替换' : ''}</small>
                                <small className="media-ref-list__url">{ref.source_url}</small>
                              </div>
                              <button
                                type="button"
                                disabled={manualOnly || busyId === `ref-${ref.id}`}
                                onClick={() => void handleToggleStrategy(ref)}
                              >
                                {ref.strategy === 'mirror_r2' ? '切为保留外链' : '切为转存 R2'}
                              </button>
                            </li>
                          ))}
                        </ul>
                      )}
                    </div>
                  </div>
                </article>
              ))}

              {unlinkedRefs.length > 0 && (
                <div className="media-unlinked">
                  <h2>尚未生成 R2 副本的引用（{unlinkedRefs.length}）</h2>
                  <ul className="media-ref-list">
                    {unlinkedRefs.map((ref) => (
                      <li key={ref.id}>
                        <div className="media-ref-list__info">
                          <span className="media-chip">{ownerBadge(ref)}</span>
                          <Link to={ownerLink(ref)}>{ref.owner_title || `#${ref.owner_id}`}</Link>
                          <small>
                            {slotLabel(ref.slot)} · {sourceKindLabel(ref.source_kind)} · 策略：
                            {ref.strategy === 'mirror_r2' ? '转存 R2' : '保留外链'}
                            {ref.task_status ? ` · 任务：${taskStatusLabel(ref.task_status)}` : ''}
                          </small>
                          <small className="media-ref-list__url">{ref.source_url}</small>
                          {ref.task_error && <small className="media-ref-list__err">{ref.task_error}</small>}
                        </div>
                        <button
                          type="button"
                          disabled={manualOnly || busyId === `ref-${ref.id}`}
                          onClick={() => void handleToggleStrategy(ref)}
                        >
                          {ref.strategy === 'mirror_r2' ? '切为保留外链' : '切为转存 R2'}
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          )}
        </section>
      )}

      {tab === 'tasks' && (
        <section className="author-tools__section" aria-label="转存与来源检查任务">
          <h2>后台异步转存与来源检查任务</h2>
          <p className="author-tools__hint">暂时性网络错误会按退避间隔（1m / 5m / 15m / 1h / 6h）自动重试；权限或来源失效问题可处理后手动重试，不会重复转存。</p>
          {tasks.length === 0 ? (
            <p className="author-tools__hint">当前没有转存任务记录。</p>
          ) : (
            <div className="media-task-list">
              {tasks.map((task) => (
                <div key={task.id} className="author-tools__row">
                  <div>
                    <div className="media-task-head">
                      <span className={`media-chip media-chip--task-${task.status}`}>{taskStatusLabel(task.status)}</span>
                      <strong>{task.owner_title || `${task.owner_type} #${task.owner_id}`}</strong>
                      <small>{slotLabel(task.slot || '')} · 尝试 {task.attempts}/{task.max_attempts}</small>
                    </div>
                    <small>{task.source_url}</small>
                    {task.last_error && <small className="media-ref-list__err">原因：{task.last_error}</small>}
                    {task.action_hint && <small>建议：{task.action_hint}</small>}
                    {task.status === 'failed' && (
                      <small>下次自动重试：{new Date(task.next_retry_at).toLocaleString()}</small>
                    )}
                  </div>
                  <div className="author-tools__actions">
                    <button
                      type="button"
                      disabled={manualOnly || task.status === 'running' || busyId === `task-${task.id}`}
                      onClick={() => void handleRetryTask(task.id)}
                    >
                      {busyId === `task-${task.id}` ? '提交中…' : '手动重试'}
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {tab === 'settings' && (
        <section className="author-tools__section" aria-label="媒体用量与限额设置">
          <form className="author-tools__form" onSubmit={(e) => void handleSaveSettings(e)}>
            <h2>用量限额与缓存策略</h2>
            <p className="author-tools__hint">
              {manualOnly ? '本地手动模式下设置只读。后端按需从 Windows 凭据管理器读取 R2 凭据。' :
                '超限不会影响已转存的 R2 可用副本。代理超限时访客将自动跳过代理继续后续降级。凭据仅由服务端读取。'}
            </p>
            <div className="media-settings-grid" inert={manualOnly}>
              <label>
                <span>代理日限额（MB，0 表示不限）</span>
                <input type="number" min={0} value={dailyMB} onChange={(e) => setDailyMB(Number(e.target.value))} />
              </label>
              <label>
                <span>代理月限额（MB，0 表示不限）</span>
                <input type="number" min={0} value={monthlyMB} onChange={(e) => setMonthlyMB(Number(e.target.value))} />
              </label>
              <label>
                <span>R2 容量预警上限（MB）</span>
                <input type="number" min={0} value={r2LimitMB} onChange={(e) => setR2LimitMB(Number(e.target.value))} />
              </label>
              <label>
                <span>内存代理缓存上限（MB）</span>
                <input type="number" min={0} value={cacheMB} onChange={(e) => setCacheMB(Number(e.target.value))} />
              </label>
              <label>
                <span>内存缓存有效期（秒）</span>
                <input type="number" min={0} value={cacheTTL} onChange={(e) => setCacheTTL(Number(e.target.value))} />
              </label>
              <label>
                <span>自动重试上限（次，1–20）</span>
                <input type="number" min={1} max={20} value={retryMax} onChange={(e) => setRetryMax(Number(e.target.value))} />
              </label>
              <label>
                <span>无引用副本回收期（天）</span>
                <input type="number" min={1} max={3650} value={retentionDays} onChange={(e) => setRetentionDays(Number(e.target.value))} />
              </label>
            </div>
            <div className="author-tools__footer">
              <span className="author-tools__hint">保存后立即更新缓存容量与代理额度判定。</span>
              <button type="submit" className="author-tools__primary" disabled={manualOnly || savingSettings}>
                {savingSettings ? '保存中…' : '保存设置'}
              </button>
            </div>
          </form>
        </section>
      )}

      {tab === 'migrations' && (
        <section className="author-tools__section" aria-label="历史图片迁移到 R2">
          <div className="media-migration-head">
            <div>
              <h2>历史图片迁移</h2>
              <p className="author-tools__hint">
                扫描历史文章、随笔、动态与本地上传目录并分批转存到 R2，保留原始 Markdown。单个本地旧文件仅在 R2 校验通过、旧地址映射生效且按权限可读后才会自动清理；失败项保留旧文件，绝不删除 Drive、Notion 或其他站外原件。
              </p>
            </div>
            <button
              type="button"
              className="author-tools__primary"
              disabled={manualOnly || !overview?.r2_configured || busyId === 'migration' || migrations.some((r) => r.status === 'running')}
              onClick={() => void handleStartMigration()}
            >
              {busyId === 'migration' ? '启动中…' : '开始历史迁移'}
            </button>
          </div>
          {!overview?.r2_configured && (
            <p className="author-tools__hint">请先在服务端配置 R2 环境变量后再启动历史迁移。</p>
          )}
          {migrations.length === 0 ? (
            <p className="author-tools__hint">尚未执行过历史迁移。</p>
          ) : (
            <div className="media-migration-runs">
              {migrations.map((run) => (
                <article key={run.id} className="media-migration-run">
                  <div className="media-task-head">
                    <span className="media-chip">批次 #{run.id}</span>
                    <strong>{migrationStatusLabel(run.status)}</strong>
                    <small>
                      总计 {run.total_items} · 成功 {run.migrated_items} · 清理本地旧文件 {run.cleaned_local_files} · 失败 {run.failed_items}
                    </small>
                  </div>
                  <small>
                    开始于 {new Date(run.started_at).toLocaleString()}
                    {run.finished_at ? ` · 结束于 ${new Date(run.finished_at).toLocaleString()}` : ''}
                  </small>
                  {run.summary?.items && run.summary.items.length > 0 && (
                    <details>
                      <summary>查看明细（{run.summary.items.length} 项）</summary>
                      <ul className="media-ref-list">
                        {run.summary.items.map((item, idx) => (
                          <li key={`${run.id}-${idx}`}>
                            <div className="media-ref-list__info">
                              <span className="media-chip">{item.status === 'migrated' ? '已迁移' : item.status === 'failed' ? '失败' : '跳过'}</span>
                              {item.local_cleaned && <span className="media-chip media-chip--public">已清理本地旧文件</span>}
                              <small className="media-ref-list__url">{item.source_url}</small>
                              {item.detail && <small className="media-ref-list__err">{item.detail}</small>}
                            </div>
                          </li>
                        ))}
                      </ul>
                    </details>
                  )}
                </article>
              ))}
            </div>
          )}
        </section>
      )}

      {replaceTarget && (
        <ReplaceDialog
          asset={replaceTarget}
          onClose={() => setReplaceTarget(null)}
          onCompleted={() => {
            setReplaceTarget(null)
            setActionNotice('已完成批量替换，所有受影响引用已切换至新图片并刷新缓存。')
            void loadAll()
          }}
        />
      )}
    </main>
  )
}
