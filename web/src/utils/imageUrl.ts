const DRIVE_PATH_RE = /^\/(?:file\/d|d)\/([A-Za-z0-9_-]{10,})(?:\/|$)/
const DRIVE_ID_RE = /^[A-Za-z0-9_-]{10,}$/
const IMAGE_EXT_RE = /\.(?:avif|bmp|gif|jpe?g|png|svg|webp)$/i

export function extractGoogleDriveFileId(url: URL): string | null {
  const host = url.hostname.toLowerCase()
  if (host === 'drive.google.com' || host === 'docs.google.com') {
    const match = url.pathname.match(DRIVE_PATH_RE)
    if (match?.[1]) return match[1]
    const id = url.searchParams.get('id')
    if (id && DRIVE_ID_RE.test(id) && ['/open', '/uc', '/thumbnail'].includes(url.pathname)) {
      return id
    }
  }
  if (host === 'drive.usercontent.google.com') {
    const id = url.searchParams.get('id')
    if (id && DRIVE_ID_RE.test(id)) return id
  }
  return null
}

/**
 * 校验并规范化外部图片链接（仅允许 http / https，无凭据与空白）。
 * Google Drive 分享链接会自动转为可直接渲染的高清直链。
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

  const driveId = extractGoogleDriveFileId(parsed)
  if (driveId) {
    return `https://drive.google.com/thumbnail?id=${driveId}&sz=w1600`
  }
  return trimmed
}

/**
 * 解析任意图片地址用于 <img> 渲染：
 * - 站内相对路径（/api/v1/... 或 /...）原样返回
 * - http / https 外链自动规范化（含 Google Drive 分享链接转换）
 * - 其他危险协议返回空串
 */
export function resolveImageURL(raw?: string | null): string {
  if (!raw) return ''
  const trimmed = raw.trim()
  if (!trimmed) return ''
  if (trimmed.startsWith('/') && !trimmed.startsWith('//') && !trimmed.includes('..')) {
    return trimmed
  }
  if (trimmed.startsWith('blob:')) return trimmed
  return normalizeExternalImageURL(trimmed) ?? ''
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
    if (extractGoogleDriveFileId(parsed)) return true
    if (parsed.hostname.toLowerCase().endsWith('.googleusercontent.com')) return true
    return IMAGE_EXT_RE.test(parsed.pathname)
  } catch {
    return false
  }
}
