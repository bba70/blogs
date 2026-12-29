import { isValidElement, useEffect, useRef, useState, type ReactNode } from 'react'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import rehypeHighlight from 'rehype-highlight'
import { Check, Copy, X } from '@/components/blogIcons'
import ResilientImage from '@/components/ResilientImage'
import { resolveImageURL, type ImageOwnerContext } from '@/utils/imageUrl'
import rehypeLineBreaks from './rehypeLineBreaks'
import './MarkdownRenderer.css'

interface LightboxImage {
  src: string
  rawSrc?: string
  alt: string
}

function extractText(node: ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(extractText).join('')
  if (isValidElement<{ children?: ReactNode }>(node)) return extractText(node.props.children)
  return ''
}

function extractLanguage(node: ReactNode): string {
  if (!isValidElement<{ className?: string }>(node)) return 'CODE'
  const match = node.props.className?.match(/language-([\w-]+)/)
  return match ? match[1].toUpperCase() : 'CODE'
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<number | null>(null)
  const language = extractLanguage(children)

  useEffect(() => () => {
    if (timerRef.current) window.clearTimeout(timerRef.current)
  }, [])

  async function handleCopy() {
    const raw = extractText(children).replace(/\n$/, '')
    try {
      await navigator.clipboard.writeText(raw)
      setCopied(true)
      if (timerRef.current) window.clearTimeout(timerRef.current)
      timerRef.current = window.setTimeout(() => setCopied(false), 1800)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div className="md-codeblock">
      <div className="md-codeblock__header">
        <span className="md-codeblock__lang">{language}</span>
        <button
          type="button"
          className="md-codeblock__copy"
          data-copied={copied ? 'true' : undefined}
          aria-label="复制代码"
          onClick={() => void handleCopy()}
        >
          {copied ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
          <span>{copied ? '已复制' : '复制'}</span>
        </button>
      </div>
      <pre>{children}</pre>
    </div>
  )
}

function ImageLightbox({
  images,
  start,
  owner,
  onClose,
}: {
  images: LightboxImage[]
  start: number
  owner?: ImageOwnerContext
  onClose: () => void
}) {
  const dialogRef = useRef<HTMLDialogElement>(null)
  const [index, setIndex] = useState(start)
  const current = images[index]

  useEffect(() => {
    if (!dialogRef.current?.open) dialogRef.current?.showModal()
  }, [])

  function close() {
    dialogRef.current?.close()
    onClose()
  }

  if (!current) return null

  return (
    <dialog
      ref={dialogRef}
      className="md-lightbox"
      aria-label="查看文章图片"
      onClick={(event) => {
        if (event.target === dialogRef.current) close()
      }}
      onCancel={(event) => {
        event.preventDefault()
        close()
      }}
      onKeyDown={(event) => {
        if (event.key === 'ArrowLeft') setIndex((value) => Math.max(0, value - 1))
        if (event.key === 'ArrowRight') setIndex((value) => Math.min(images.length - 1, value + 1))
      }}
    >
      <div className="md-lightbox__header">
        <span aria-live="polite">{images.length > 1 ? `${index + 1} / ${images.length}` : '图片预览'}</span>
        <button type="button" className="md-lightbox__close" aria-label="关闭图片预览" onClick={close}>
          <X size={20} aria-hidden="true" />
        </button>
      </div>
      <ResilientImage
        className="md-lightbox__img"
        src={current.rawSrc || current.src}
        owner={owner}
        alt={current.alt || '文章图片'}
        variant="lightbox"
        loading="eager"
      />
      {current.alt && <p className="md-lightbox__caption">{current.alt}</p>}
      {images.length > 1 && (
        <div className="md-lightbox__controls">
          <button type="button" className="md-lightbox__nav" disabled={index === 0} onClick={() => setIndex((value) => value - 1)}>
            上一张
          </button>
          <button type="button" className="md-lightbox__nav" disabled={index === images.length - 1} onClick={() => setIndex((value) => value + 1)}>
            下一张
          </button>
        </div>
      )}
    </dialog>
  )
}

export default function MarkdownRenderer({
  content,
  imageURL,
  mediaOwner,
}: {
  content: string
  imageURL?: (src: string) => string | undefined
  mediaOwner?: ImageOwnerContext
}) {
  const articleRef = useRef<HTMLElement>(null)
  const [lightbox, setLightbox] = useState<{ images: LightboxImage[]; start: number } | null>(null)

  function openLightbox(targetRawSrc: string, targetAlt: string) {
    const imgs = [...(articleRef.current?.querySelectorAll<HTMLImageElement>('img[data-lightbox-img]') ?? [])]
    const list: LightboxImage[] = imgs.map((img) => ({
      src: img.currentSrc || img.src,
      rawSrc: img.dataset.rawSrc || img.currentSrc || img.src,
      alt: img.alt || '',
    }))
    const found = list.findIndex((item) => item.rawSrc === targetRawSrc || item.src === targetRawSrc || item.src.endsWith(targetRawSrc))
    setLightbox({
      images: list.length > 0 ? list : [{ src: targetRawSrc, rawSrc: targetRawSrc, alt: targetAlt }],
      start: found >= 0 ? found : 0,
    })
  }

  return (
    <article ref={articleRef} className="prose prose-neutral md-prose max-w-none">
      <Markdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeLineBreaks, [rehypeHighlight, { detect: false, ignoreMissing: true }]]}
        components={{
          pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
          table: ({ children }) => (
            <div className="md-table-wrap">
              <table>{children}</table>
            </div>
          ),
          img: ({ src, alt }) => {
            const rawSrc = src || ''
            const caption = alt?.trim() || ''
            if (imageURL) {
              const resolved = resolveImageURL(imageURL(rawSrc), mediaOwner)
              return resolved
                ? <ResilientImage src={resolved} alt={caption} variant="figure" />
                : <span>图片待确认：{caption || '正文图片'}</span>
            }
            if (!rawSrc.trim()) return null
            return (
              <span className="md-figure">
                <button
                  type="button"
                  className="md-image-trigger"
                  aria-label={caption ? `查看大图：${caption}` : '查看大图'}
                  onClick={() => openLightbox(rawSrc, caption)}
                >
                  <ResilientImage
                    src={rawSrc}
                    owner={mediaOwner}
                    alt={caption}
                    variant="figure"
                    dataLightboxImg
                  />
                </button>
                {caption && <span className="md-figcaption">{caption}</span>}
              </span>
            )
          },
        }}
      >
        {content}
      </Markdown>
      {lightbox && (
        <ImageLightbox
          images={lightbox.images}
          start={lightbox.start}
          owner={mediaOwner}
          onClose={() => setLightbox(null)}
        />
      )}
    </article>
  )
}
