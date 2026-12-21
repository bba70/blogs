import type { ImageOwnerContext } from '@/utils/imageUrl'
import { request } from './client'

export async function uploadImage(file: File, signal?: AbortSignal) {
  const body = new FormData()
  body.append('file', file)
  return request<{ url: string }>('/media', { method: 'POST', body, signal })
}

export interface DeliveryTier {
  kind: 'r2' | 'proxy' | 'local' | 'direct'
  url: string
}

export interface ResolveMediaItem {
  source_url: string
  authorized: boolean
  status: 'ok' | 'unauthorized' | 'not_found'
  public: boolean
  tiers: DeliveryTier[]
}

interface ResolveMediaResponse {
  items: ResolveMediaItem[]
}

const RESOLVE_CACHE_TTL_MS = 60_000

interface CachedResolve {
  item: ResolveMediaItem
  expiresAt: number
}

const resolvedCache = new Map<string, CachedResolve>()

interface BatchBucket {
  owner: ImageOwnerContext
  urls: Set<string>
  waiters: Map<string, Array<{ resolve: (item: ResolveMediaItem) => void; reject: (err: unknown) => void }>>
  timer: number | null
}

const pendingBatches = new Map<string, BatchBucket>()

function ownerBucketKey(owner: ImageOwnerContext): string {
  if (owner.ownerType === 'preview') return 'preview'
  if (owner.ownerType === 'moment') return `moment:${owner.ownerId}`
  return `post:${owner.ownerId ?? 0}:${owner.ownerSlug ?? ''}`
}

export function invalidateMediaDeliveryCache() {
  resolvedCache.clear()
}

export function resolveMediaDelivery(
  owner: ImageOwnerContext,
  src: string,
  options?: { forceRefresh?: boolean },
): Promise<ResolveMediaItem> {
  const trimmed = src.trim()
  const bKey = ownerBucketKey(owner)
  const cKey = `${bKey}\0${trimmed}`

  if (!options?.forceRefresh) {
    const cached = resolvedCache.get(cKey)
    if (cached && cached.expiresAt > Date.now()) {
      return Promise.resolve(cached.item)
    }
  } else {
    resolvedCache.delete(cKey)
  }

  return new Promise<ResolveMediaItem>((resolve, reject) => {
    let bucket = pendingBatches.get(bKey)
    if (!bucket) {
      bucket = {
        owner,
        urls: new Set<string>(),
        waiters: new Map(),
        timer: null,
      }
      pendingBatches.set(bKey, bucket)
    }
    bucket.urls.add(trimmed)
    const list = bucket.waiters.get(trimmed) ?? []
    list.push({ resolve, reject })
    bucket.waiters.set(trimmed, list)

    if (bucket.timer === null) {
      bucket.timer = window.setTimeout(() => {
        const current = pendingBatches.get(bKey)
        if (!current) return
        pendingBatches.delete(bKey)
        const payload = {
          owner_type: current.owner.ownerType,
          owner_id: current.owner.ownerType === 'preview' ? 0 : current.owner.ownerId ?? 0,
          owner_slug: current.owner.ownerType === 'post' ? current.owner.ownerSlug ?? '' : '',
          urls: Array.from(current.urls),
        }
        request<ResolveMediaResponse>('/media/resolve', {
          method: 'POST',
          body: JSON.stringify(payload),
        })
          .then((res) => {
            const byURL = new Map<string, ResolveMediaItem>()
            for (const item of res.data.items) {
              byURL.set(item.source_url, item)
              resolvedCache.set(`${bKey}\0${item.source_url}`, {
                item,
                expiresAt: Date.now() + RESOLVE_CACHE_TTL_MS,
              })
            }
            for (const [url, waiters] of current.waiters.entries()) {
              const found: ResolveMediaItem = byURL.get(url) ?? {
                source_url: url,
                authorized: false,
                status: 'not_found',
                public: false,
                tiers: [],
              }
              waiters.forEach((w) => w.resolve(found))
            }
          })
          .catch((err) => {
            for (const waiters of current.waiters.values()) {
              waiters.forEach((w) => w.reject(err))
            }
          })
      }, 10)
    }
  })
}

// ---------------- Media Library Admin APIs ----------------

export interface MediaSettings {
  proxy_daily_limit_bytes: number
  proxy_monthly_limit_bytes: number
  r2_storage_limit_bytes: number
  cache_max_bytes: number
  cache_ttl_seconds: number
  retry_max_attempts: number
  retention_days: number
  updated_at?: string
}

export interface MediaProxyUsage {
  daily_bytes_used: number
  daily_requests: number
  daily_limit_bytes: number
  daily_exceeded: boolean
  monthly_bytes_used: number
  monthly_requests: number
  monthly_limit_bytes: number
  monthly_exceeded: boolean
  daily_period_key: string
  monthly_period_key: string
}

export interface MediaAlert {
  level: 'info' | 'warning' | 'error'
  code: string
  message: string
}

export interface MediaReferenceItem {
  id: number
  owner_type: 'post' | 'moment'
  owner_id: number
  owner_title: string
  owner_slug?: string
  owner_kind?: string
  owner_status?: string
  owner_public: boolean
  slot: 'cover' | 'body' | 'moment_image'
  source_url: string
  source_kind: string
  strategy: 'mirror_r2' | 'external_only'
  strategy_manual: boolean
  manual_override: boolean
  asset_id?: number
  task_status?: string
  task_error?: string
}

export interface MediaAssetView {
  id: number
  sha256: string
  mime_type: string
  extension: string
  size_bytes: number
  width: number
  height: number
  storage_backend: 'r2' | 'local'
  object_key: string
  public_token: string
  public_enabled: boolean
  public_revoked_at?: string
  purge_pending: boolean
  unreferenced_since?: string
  created_at: string
  updated_at: string
  preview_url: string
  public_url?: string
  total_ref_count: number
  public_ref_count: number
  days_until_purge?: number
  references: MediaReferenceItem[]
}

export interface MediaMirrorTask {
  id: number
  reference_id: number
  source_url: string
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'needs_action'
  attempts: number
  max_attempts: number
  next_retry_at: string
  last_error?: string
  error_category?: string
  action_hint?: string
  owner_type?: string
  owner_id?: number
  owner_title?: string
  owner_slug?: string
  slot?: string
  created_at: string
  updated_at: string
}

export interface MediaMigrationItem {
  source_type: string
  source_url: string
  status: 'migrated' | 'skipped' | 'failed'
  local_cleaned: boolean
  detail?: string
}

export interface MediaMigrationRun {
  id: number
  status: 'running' | 'completed' | 'completed_with_errors' | 'failed'
  total_items: number
  migrated_items: number
  cleaned_local_files: number
  failed_items: number
  summary: { items?: MediaMigrationItem[] }
  started_at: string
  finished_at?: string
}

export interface MediaOverview {
  r2_configured: boolean
  manual_only: boolean
  proxy_configured: boolean
  cf_purge_configured: boolean
  r2_used_bytes: number
  local_used_bytes: number
  asset_count: number
  recycling_count: number
  reference_count: number
  pending_task_count: number
  failed_task_count: number
  cache_used_bytes: number
  cache_max_bytes: number
  cache_item_count: number
  proxy_usage: MediaProxyUsage
  settings: MediaSettings
  alerts: MediaAlert[]
  latest_migration_run?: MediaMigrationRun
}

export interface MediaReplacePreview {
  asset_id: number
  manifest_hash: string
  counts: {
    articles: number
    essays: number
    drafts: number
    moments: number
    total: number
  }
  items: MediaReferenceItem[]
}

export function fetchMediaOverview(signal?: AbortSignal) {
  return request<MediaOverview>('/media/admin/overview', { signal })
}

export function updateMediaSettings(settings: MediaSettings) {
  return request<MediaSettings>('/media/admin/settings', {
    method: 'PUT',
    body: JSON.stringify(settings),
  })
}

export function fetchMediaAssets(filter = 'all', q = '', signal?: AbortSignal) {
  const params = new URLSearchParams()
  if (filter) params.set('filter', filter)
  if (q.trim()) params.set('q', q.trim())
  return request<{ assets: MediaAssetView[]; unlinked_references: MediaReferenceItem[] }>(
    `/media/admin/assets?${params.toString()}`,
    { signal },
  )
}

export function updateReferenceStrategy(refId: number, strategy: 'mirror_r2' | 'external_only') {
  return request(`/media/admin/references/${refId}/strategy`, {
    method: 'PUT',
    body: JSON.stringify({ strategy }),
  })
}

export function fetchMediaTasks(signal?: AbortSignal) {
  return request<{ tasks: MediaMirrorTask[] }>('/media/admin/tasks', { signal })
}

export function retryMediaTask(taskId: number) {
  return request<MediaMirrorTask>(`/media/admin/tasks/${taskId}/retry`, { method: 'POST' })
}

export function previewAssetReplace(assetId: number) {
  return request<MediaReplacePreview>(`/media/admin/assets/${assetId}/replace/preview`, {
    method: 'POST',
  })
}

export async function confirmAssetReplace(
  assetId: number,
  manifestHash: string,
  file: File,
): Promise<{ status: 'ok'; preview: MediaReplacePreview } | { status: 'manifest_changed'; message: string; preview: MediaReplacePreview }> {
  const form = new FormData()
  form.set('manifest_hash', manifestHash)
  form.set('file', file)
  const res = await fetch(`/api/v1/media/admin/assets/${assetId}/replace/confirm`, {
    method: 'POST',
    credentials: 'include',
    body: form,
  })
  const json = await res.json()
  if (res.status === 409 && json?.data?.reason === 'manifest_changed') {
    return {
      status: 'manifest_changed',
      message: json.data.message || '引用范围已变化，请重新确认。',
      preview: json.data.preview,
    }
  }
  if (!res.ok || json.code !== 0) {
    throw new Error(json.message || '批量替换失败，已保留原图及全部引用。')
  }
  invalidateMediaDeliveryCache()
  return { status: 'ok', preview: json.data.preview }
}

export function startMediaMigration() {
  return request<MediaMigrationRun>('/media/admin/migrations', { method: 'POST' })
}

export function fetchMediaMigrations(signal?: AbortSignal) {
  return request<{ runs: MediaMigrationRun[] }>('/media/admin/migrations', { signal })
}
