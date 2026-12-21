import { useEffect, useRef, useState, type ReactNode, type SyntheticEvent } from 'react'
import { resolveMediaDelivery, type DeliveryTier } from '@/api/media'
import { resolveImageURL, type ImageOwnerContext } from '@/utils/imageUrl'
import './ResilientImage.css'

const LOAD_TIMEOUT_MS = 15_000

type FailureKind = 'none' | 'unauthorized' | 'timeout' | 'error'

interface ResolvedState {
  requestKey: string
  tiers: DeliveryTier[]
  tierIndex: number
  failure: FailureKind
}

/**
 * 原创银盐胶片小相机失联插画（随前端内联打包，不依赖任何外链）。
 */
function CuteBrokenImageIllustration({ compact }: { compact?: boolean }) {
  return (
    <span aria-hidden="true"
      className={`resilient-img__art${compact ? ' resilient-img__art--compact' : ''}`}
    />
  )
}

export interface ResilientImageProps {
  src?: string | null
  alt?: string
  owner?: ImageOwnerContext
  className?: string
  variant?: 'figure' | 'tile' | 'cover' | 'lightbox'
  loading?: 'lazy' | 'eager'
  decoding?: 'async' | 'auto' | 'sync'
  width?: number
  height?: number
  dataLightboxImg?: boolean
  fallback?: ReactNode
  onLoad?: (event: SyntheticEvent<HTMLImageElement>) => void
  onResolvedSrc?: (resolvedSrc: string) => void
}

function failureCopy(kind: FailureKind): { title: string; detail: string } {
  if (kind === 'unauthorized') {
    return {
      title: '图片暂无访问权限',
      detail: '所属内容未公开或链接授权已撤销',
    }
  }
  if (kind === 'timeout') {
    return {
      title: '图片加载超时了',
      detail: '网络有点慢，可以点击重试重新拉取',
    }
  }
  return {
    title: '图片暂时走丢了',
    detail: '可能是网络波动或原图暂时无法访问',
  }
}

export default function ResilientImage({
  src,
  alt = '',
  owner,
  className,
  variant = 'figure',
  loading = 'lazy',
  decoding = 'async',
  width,
  height,
  dataLightboxImg,
  fallback,
  onLoad,
  onResolvedSrc,
}: ResilientImageProps) {
  const trimmedSrc = src?.trim() ?? ''
  const [retrySeq, setRetrySeq] = useState(0)
  const [resolvedState, setResolvedState] = useState<ResolvedState | null>(null)
  const [staticFailure, setStaticFailure] = useState<{ key: string; kind: FailureKind } | null>(null)
  const timeoutRef = useRef<number | null>(null)
  const loadedRef = useRef(false)
  const ownerRef = useRef(owner)
  useEffect(() => {
    ownerRef.current = owner
  }, [owner])

  const ownerKey = owner
    ? owner.ownerType === 'preview'
      ? 'preview'
      : owner.ownerType === 'moment'
        ? `moment:${owner.ownerId}`
        : `post:${owner.ownerId ?? 0}:${owner.ownerSlug ?? ''}`
    : ''

  const needsAsyncResolve = Boolean(owner && trimmedSrc && !trimmedSrc.startsWith('blob:'))
  const requestKey = `${ownerKey}\0${trimmedSrc}\0${retrySeq}`

  useEffect(() => {
    if (!needsAsyncResolve || !ownerRef.current) return
    let active = true
    resolveMediaDelivery(ownerRef.current, trimmedSrc, { forceRefresh: retrySeq > 0 })
      .then((item) => {
        if (!active) return
        if (!item.authorized) {
          setResolvedState({ requestKey, tiers: [], tierIndex: 0, failure: 'unauthorized' })
          return
        }
        if (item.tiers.length === 0) {
          setResolvedState({ requestKey, tiers: [], tierIndex: 0, failure: 'error' })
          return
        }
        setResolvedState({ requestKey, tiers: item.tiers, tierIndex: 0, failure: 'none' })
      })
      .catch(() => {
        if (!active) return
        if (trimmedSrc.startsWith('/api/v1/media/') || trimmedSrc.startsWith('/api/v1/moments/images/')) {
          setResolvedState({
            requestKey,
            tiers: [{ kind: 'local', url: trimmedSrc }],
            tierIndex: 0,
            failure: 'none',
          })
        } else {
          setResolvedState({ requestKey, tiers: [], tierIndex: 0, failure: 'error' })
        }
      })
    return () => {
      active = false
    }
  }, [needsAsyncResolve, requestKey, retrySeq, trimmedSrc])

  // Derive active tiers, resolving state, and failure without synchronous setState in effects.
  let tiers: DeliveryTier[] = []
  let tierIndex = 0
  let failure: FailureKind = 'none'
  let resolving = false

  if (needsAsyncResolve) {
    if (resolvedState && resolvedState.requestKey === requestKey) {
      tiers = resolvedState.tiers
      tierIndex = resolvedState.tierIndex
      failure = resolvedState.failure
    } else {
      resolving = true
    }
  } else if (trimmedSrc) {
    const direct = trimmedSrc.startsWith('blob:') ? trimmedSrc : resolveImageURL(trimmedSrc)
    if (direct) {
      tiers = [{ kind: direct.startsWith('/') || direct.startsWith('blob:') ? 'local' : 'direct', url: direct }]
      if (staticFailure?.key === requestKey) {
        failure = staticFailure.kind
      }
    } else {
      failure = 'error'
    }
  }

  const currentTier = tiers[tierIndex]
  const currentURL = currentTier?.url ?? ''
  const renderedSrc = currentURL
    ? retrySeq > 0 && currentURL.startsWith('/api/v1/media/')
      ? `${currentURL}${currentURL.includes('?') ? '&' : '?'}_r=${retrySeq}`
      : currentURL
    : ''

  async function advanceOrFail(reason: 'timeout' | 'error') {
    if (timeoutRef.current !== null) {
      window.clearTimeout(timeoutRef.current)
      timeoutRef.current = null
    }
    if (!needsAsyncResolve) {
      setStaticFailure({ key: requestKey, kind: reason })
      return
    }
    if (!owner || tierIndex + 1 >= tiers.length) {
      setResolvedState({ requestKey, tiers, tierIndex, failure: reason })
      return
    }

    // An image error can mean a revoked URL (including 404) or a timeout.
    // Check the current reference before exposing any fallback source.
    try {
      const fresh = await resolveMediaDelivery(owner, trimmedSrc, { forceRefresh: true })
      if (loadedRef.current) return
      const remaining = tiers.slice(tierIndex + 1).filter((tier) =>
        fresh.tiers.some((allowed) => allowed.kind === tier.kind && allowed.url === tier.url),
      )
      setResolvedState((current) => {
        if (current?.requestKey !== requestKey || current.tiers !== tiers) return current
        if (!fresh.authorized) return { requestKey, tiers: [], tierIndex: 0, failure: 'unauthorized' }
        if (!remaining.length) return { ...current, failure: reason }
        return { requestKey, tiers: remaining, tierIndex: 0, failure: 'none' }
      })
    } catch {
      if (loadedRef.current) return
      setResolvedState((current) =>
        current?.requestKey === requestKey && current.tiers === tiers
          ? { ...current, failure: reason }
          : current,
      )
    }
  }

  const advanceRef = useRef(advanceOrFail)
  useEffect(() => {
    advanceRef.current = advanceOrFail
  })

  useEffect(() => {
    if (timeoutRef.current !== null) {
      window.clearTimeout(timeoutRef.current)
      timeoutRef.current = null
    }
    if (!renderedSrc || failure !== 'none' || resolving) return
    loadedRef.current = false
    timeoutRef.current = window.setTimeout(() => {
      if (!loadedRef.current) {
        void advanceRef.current('timeout')
      }
    }, LOAD_TIMEOUT_MS)
    return () => {
      if (timeoutRef.current !== null) {
        window.clearTimeout(timeoutRef.current)
        timeoutRef.current = null
      }
    }
  }, [renderedSrc, failure, resolving])

  if (!trimmedSrc) return fallback ? <>{fallback}</> : null

  if (failure !== 'none') {
    if (variant === 'cover' && fallback) {
      return <>{fallback}</>
    }
    const copy = failureCopy(failure)
    const compact = variant === 'tile' || variant === 'cover'
    return (
      <div
        className={`resilient-img__fallback resilient-img__fallback--${variant}${className ? ` ${className}` : ''}`}
        role="img"
        aria-label={alt ? `${alt}（${copy.title}）` : copy.title}
        onClick={(event) => event.stopPropagation()}
      >
        <CuteBrokenImageIllustration compact={compact} />
        <div className="resilient-img__copy">
          <strong className="resilient-img__title">{copy.title}</strong>
          {!compact && <span className="resilient-img__detail">{copy.detail}</span>}
        </div>
        {failure !== 'unauthorized' && (
          <button
            type="button"
            className="resilient-img__retry"
            aria-label={alt ? `重试加载图片：${alt}` : '重试加载图片'}
            onClick={(event) => {
              event.preventDefault()
              event.stopPropagation()
              setStaticFailure(null)
              setRetrySeq((n) => n + 1)
            }}
          >
            重试
          </button>
        )}
      </div>
    )
  }

  if (resolving || !renderedSrc) {
    return (
      <span
        className={`resilient-img__placeholder resilient-img__placeholder--${variant}${className ? ` ${className}` : ''}`}
        aria-busy="true"
        aria-label="正在加载图片"
      />
    )
  }

  return (
    <img
      key={`${tierIndex}-${retrySeq}-${renderedSrc}`}
      src={renderedSrc}
      alt={alt}
      className={className}
      width={width}
      height={height}
      loading={loading}
      decoding={decoding}
      referrerPolicy="no-referrer"
      data-lightbox-img={dataLightboxImg ? 'true' : undefined}
      data-raw-src={trimmedSrc}
      data-media-tier={currentTier?.kind}
      onLoad={(event) => {
        loadedRef.current = true
        if (timeoutRef.current !== null) {
          window.clearTimeout(timeoutRef.current)
          timeoutRef.current = null
        }
        onResolvedSrc?.(event.currentTarget.currentSrc || renderedSrc)
        onLoad?.(event)
      }}
      onError={() => {
        void advanceOrFail('error')
      }}
    />
  )
}
