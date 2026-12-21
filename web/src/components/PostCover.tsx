import type { ReactNode } from 'react'
import ResilientImage from '@/components/ResilientImage'
import type { ImageOwnerContext } from '@/utils/imageUrl'

export default function PostCover({
  src,
  owner,
  className,
  fallback,
}: {
  src?: string
  owner?: ImageOwnerContext
  className?: string
  fallback?: ReactNode
}) {
  if (!src?.trim()) return fallback ?? null
  return (
    <ResilientImage
      src={src}
      owner={owner}
      className={className}
      alt=""
      variant="cover"
      loading="lazy"
      decoding="async"
      fallback={fallback}
    />
  )
}
