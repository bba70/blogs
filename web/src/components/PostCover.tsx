import { useState, type ReactNode } from 'react'
import { resolveImageURL } from '@/utils/imageUrl'

export default function PostCover({ src, className, fallback }: { src?: string; className?: string; fallback?: ReactNode }) {
  const [failedSrc, setFailedSrc] = useState<string>()
  const resolved = resolveImageURL(src)
  if (!resolved || failedSrc === resolved) return fallback ?? null
  return (
    <img
      src={resolved}
      className={className}
      alt=""
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
      onError={() => setFailedSrc(resolved)}
    />
  )
}
