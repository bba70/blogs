const DRIVE_PATH_RE = /^\/(?:file\/d|d)\/([A-Za-z0-9_-]{10,})(?:\/|$)/
const DRIVE_ID_RE = /^[A-Za-z0-9_-]{10,}$/
const IMAGE_EXT_RE = /\.(?:avif|bmp|gif|jpe?g|png|svg|webp)$/i

export type ImageOwnerContext =
  | { ownerType: 'post'; ownerId?: number; ownerSlug?: string }
  | { ownerType: 'moment'; ownerId: number }
  | { ownerType: 'preview' }

export interface GoogleDriveInfo {
  fileId: string
  resourceKey?: string
}

export function extractGoogleDriveInfo(url: URL): GoogleDriveInfo | null {
  const host = url.hostname.toLowerCase()
  const resourceKey = url.searchParams.get('resourcekey')?.trim() || undefined
  if (host === 'drive.google.com' || host === 'docs.google.com') {
    const match = url.pathname.match(DRIVE_PATH_RE)
    if (match?.[1]) return { fileId: match[1], resourceKey }
    const id = url.searchParams.get('id')
    if (id && DRIVE_ID_RE.test(id) && ['/open', '/uc', '/thumbnail'].includes(url.pathname)) {
      return { fileId: id, resourceKey }
    }
  }
  if (host === 'drive.usercontent.google.com') {
    const id = url.searchParams.get('id')
    if (id && DRIVE_ID_RE.test(id)) return { fileId: id, resourceKey }
  }
  return null
}

export function extractGoogleDriveFileId(url: URL): string | null {
  return extractGoogleDriveInfo(url)?.fileId ?? null
}

export function buildGoogleDriveImageURL(info: GoogleDriveInfo): string {
  const params = new URLSearchParams({ id: info.fileId, sz: 'w1600' })
  if (info.resourceKey) params.set('resourcekey', info.resourceKey)
  return `https://drive.google.com/thumbnail?${params.toString()}`
}

export function isWhitelistedProxyURL(raw?: string | null): boolean {
  if (!raw) return false
  try {
    const parsed = new URL(raw.trim())
    if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || parsed.username || parsed.password) {
      return false
    }
    return extractGoogleDriveInfo(parsed) !== null
  } catch {
    return false
  }
}

export function isNotionTemporaryURL(raw?: string | null): boolean {
  if (!raw) return false
  try {
    const parsed = new URL(raw.trim())
    const host = parsed.hostname.toLowerCase()
    if (host.startsWith('prod-files-secure.s3.') && host.endsWith('.amazonaws.com')) return true
    if (host === 's3.us-west-2.amazonaws.com' && parsed.pathname.startsWith('/secure.notion-static.com/')) return true
    if ((host === 'www.notion.so' || host === 'notion.so' || host.endsWith('.notion.site')) && parsed.pathname.startsWith('/image/')) {
      return true
    }
    return false
  } catch {
    return false
  }
}

/**
 * 保存/粘贴阶段：校验并规范化外部图片链接（仅允许 http / https，无凭据与空白）。
 * Google Drive 链接保留 resourcekey 等必要分享参数，便于后续代理与转存。
 */
export function normalizeExternalImageURL(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > 2048 || /[\s\\]/.test(trimmed)) return null
  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return null
  }
  if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.hostname) return null
  if (parsed.username || parsed.password) return null

  const driveInfo = extractGoogleDriveInfo(parsed)
  if (driveInfo) {
    return buildGoogleDriveImageURL(driveInfo)
  }
  return trimmed
}

/**
 * 展示阶段的基础地址解析（无所属内容上下文时的兜底展示地址）。
 * 含所属内容（文章/随笔/动态/预览）的渲染应通过 ResilientImage + /api/v1/media/resolve
 * 获取经权限校验的 R2 → 白名单代理 → 本地/直连降级链路。
 */
export function resolveImageURL(raw?: string | null, owner?: ImageOwnerContext): string {
  if (!raw) return ''
  const trimmed = raw.trim()
  if (!trimmed) return ''
  if (trimmed.startsWith('/') && !trimmed.startsWith('//') && !trimmed.includes('..')) {
    return trimmed
  }
  if (trimmed.startsWith('blob:')) return trimmed
  if (isNotionTemporaryURL(trimmed)) return ''

  const normalized = normalizeExternalImageURL(trimmed)
  if (!normalized) return ''

  if (owner && isWhitelistedProxyURL(trimmed)) {
    if (owner.ownerType === 'preview') {
      return `/api/v1/media/preview-proxy?src=${encodeURIComponent(trimmed)}`
    }
    if (owner.ownerId && owner.ownerId > 0) {
      const params = new URLSearchParams({
        owner_type: owner.ownerType,
        owner_id: String(owner.ownerId),
        src: trimmed,
      })
      return `/api/v1/media/proxy?${params.toString()}`
    }
  }
  return normalized
}

// Only the loopback editor can prefer the browser's network over the local Go server.
export function editorImageURL(raw: string, local: boolean): string {
  return resolveImageURL(raw, local ? undefined : { ownerType: 'preview' }) || raw
}

export function editorImageFallback(src: string | null, local: boolean): string | null {
  if (!local || !src) return previewDirectFallback(src)
  // A local preview tries the proxy last. Never loop from it back to Drive.
  if (!isWhitelistedProxyURL(src)) return null
  return resolveImageURL(src, { ownerType: 'preview' }) || null
}

// Only retry our own preview route. Never unwrap private media or arbitrary src parameters.
export function previewDirectFallback(src: string | null): string | null {
  const prefix = '/api/v1/media/preview-proxy?'
  if (!src?.startsWith(prefix)) return null
  const original = new URLSearchParams(src.slice(prefix.length)).get('src')
  if (!original || !isWhitelistedProxyURL(original)) return null
  return normalizeExternalImageURL(original)
}

/**
 * 判断纯文本是否为“可直接转成图片粘贴”的独立链接：
 * - 任意 Google Drive 文件分享链接或 googleusercontent 直链
 * - 以常见图片后缀结尾的 http(s) 链接
 */
export function isDirectPasteImageURL(raw: string): boolean {
  const normalized = normalizeExternalImageURL(raw)
  if (!normalized) return false
  try {
    const parsed = new URL(raw.trim())
    if (extractGoogleDriveInfo(parsed)) return true
    if (parsed.hostname.toLowerCase().endsWith('.googleusercontent.com')) return true
    return IMAGE_EXT_RE.test(parsed.pathname)
  } catch {
    return false
  }
}
