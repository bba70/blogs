import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useLocation, useParams, Link } from 'react-router'
import { readingOrigin } from '@/hooks/useReadingMotion'
import { useAuthStore, usePostStore } from '@/stores'
import LoadingSpinner from '@/components/LoadingSpinner'
import ErrorMessage from '@/components/ErrorMessage'
import MarkdownRenderer from '@/modules/editor/MarkdownRenderer'
import { previewKey, readPreview, type Preview } from '@/modules/editor/preview'
import type { Post } from '@/types'
import type { ImageOwnerContext } from '@/utils/imageUrl'
import ReadingProgress from '@/components/ReadingProgress'
import PostCover from '@/components/PostCover'
import PostOutline from '@/components/PostOutline'
import RelatedPosts from '@/components/RelatedPosts'
import BackToTop from '@/components/BackToTop'
import { Check, LinkSimple, Rss } from '@/components/blogIcons'
import './PostDetailPage.css'

function readingMinutes(content: string) {
  return Math.max(1, Math.ceil(content.replace(/\s/g, '').length / 500))
}

function characterCount(content: string) {
  const count = content.replace(/\s/g, '').length
  return count >= 1000 ? `${(count / 1000).toFixed(1)}k` : String(count)
}

function formatDate(value: string) {
  return new Date(value).toLocaleDateString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  })
}

export default function PostDetailPage() {
  const { slug } = useParams<{ slug: string }>()
  const [loadedSlug, setLoadedSlug] = useState<string>()
  const { currentPost, loading, error, fetchPost } = usePostStore()
  const authenticated = useAuthStore((state) => state.authenticated)

  useLayoutEffect(() => {
    // Route navigation keeps the list's scroll offset; start each article at its header.
    window.scrollTo({ top: 0, left: 0, behavior: 'instant' })
  }, [slug])

  // The store may still hold this slug from an earlier visit. Don't expose
  // its old hero as a transition target before this visit's request settles.
  useEffect(() => {
    if (!slug) return
    let active = true
    void fetchPost(slug).then(() => {
      if (active) setLoadedSlug(slug)
    })
    return () => { active = false }
  }, [slug, fetchPost, authenticated])

  if (loading || loadedSlug !== slug) return <div className="post-detail-state" role="status" aria-label="正在加载正文"><LoadingSpinner /></div>
  if (error) return <div className="post-detail-state"><ErrorMessage message={error} onRetry={() => slug && fetchPost(slug)} /></div>
  if (!currentPost || currentPost.slug !== slug) return <div className="post-detail-state"><LoadingSpinner /></div>
  if (!authenticated && (currentPost.status === 'draft' || currentPost.kind === 'essay')) {
    return <div className="post-detail-state"><LoadingSpinner /></div>
  }

  return <PostReader currentPost={currentPost} />
}

export function PostPreviewPage() {
  const [preview] = useState(readPreview)
  useEffect(() => {
    if (preview) sessionStorage.removeItem(previewKey)
  }, [preview])

  if (!preview) return <ErrorMessage message="预览已失效，请回到编辑器重新打开。" />
  return <PostReader currentPost={preview} />
}

function PostReader({ currentPost }: { currentPost: Post | Preview }) {
  const contentRef = useRef<HTMLDivElement>(null)
  const copyTimerRef = useRef<number | null>(null)
  const [linkCopied, setLinkCopied] = useState(false)
  const origin = readingOrigin(useLocation())
  const authenticated = useAuthStore((state) => state.authenticated)

  useEffect(() => () => {
    if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current)
  }, [])

  async function handleCopyLink() {
    try {
      await navigator.clipboard.writeText(window.location.href)
      setLinkCopied(true)
      if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current)
      copyTimerRef.current = window.setTimeout(() => setLinkCopied(false), 1800)
    } catch {
      setLinkCopied(false)
    }
  }

  const preview = !('id' in currentPost)
  const owner: ImageOwnerContext = preview
    ? { ownerType: 'preview' }
    : { ownerType: 'post', ownerId: currentPost.id, ownerSlug: currentPost.slug }
  const publishedDate = preview ? null : currentPost.status === 'draft' ? currentPost.created_at : currentPost.published_at ?? currentPost.created_at
  const isEssay = currentPost.kind === 'essay'
  const contentLabel = isEssay ? '随笔' : '文章'
  const listPath = isEssay ? '/essays' : '/blog'
  const returnPath = origin?.path ?? listPath
  const returnLabel = returnPath === listPath ? `全部${contentLabel}`
    : returnPath === '/' ? '返回首页'
    : returnPath.startsWith('/topics') ? '返回专题'
    : returnPath === '/archive' ? '返回归档'
    : '返回列表'

  return (
    <article className={`post-detail-page${isEssay ? ' post-detail-page--essay' : ''}`}>
      <ReadingProgress key={currentPost.slug} contentRef={contentRef} />
      <header className="post-detail-hero" data-reading-target={currentPost.slug} data-reading-cover={!isEssay || undefined}>
        <PostCover src={currentPost.cover_url} owner={owner} className="post-detail-cover" />
        <div className="post-detail-hero__art" aria-hidden="true">
          <span className="post-detail-hero__glyph">{currentPost.title.slice(0, 1)}</span>
          <span className="post-detail-hero__orbit" />
          <span className="post-detail-hero__dots" />
        </div>
        <div className="post-detail-hero__shade" aria-hidden="true" />

        <div className="post-detail-shell post-detail-hero__inner">
          <div className="post-detail-hero__actions">
            {preview ? (
              <button type="button" className="post-detail-back" onClick={() => window.close()}>关闭预览</button>
            ) : (
              <Link to={returnPath} className="post-detail-back">
                <span aria-hidden="true">←</span> {returnLabel}
              </Link>
            )}
            {!preview && authenticated && (
              <Link
                to={`/editor/${encodeURIComponent(currentPost.slug)}`}
                className="post-detail-back post-detail-edit"
                aria-label={`继续编辑${contentLabel}`}
              >
                继续编辑
              </Link>
            )}
          </div>

          <div className="post-detail-hero__content">
            {(preview || currentPost.status === 'draft' || isEssay) && (
              <div className="post-detail-hero__tags">
                {(preview || currentPost.status === 'draft') && <span className="post-detail-hero__draft">{preview ? '预览' : '草稿'}</span>}
                {isEssay && <span className="post-detail-hero__draft">随笔</span>}
              </div>
            )}
            <h1 data-reading-title>{currentPost.title}</h1>
            {currentPost.summary && <p className="post-detail-hero__summary">{currentPost.summary}</p>}
            <div className="post-detail-hero__meta">
              {!preview && publishedDate && <>
                <time dateTime={publishedDate}>{currentPost.status === 'draft' ? '创建于' : '发布于'} {formatDate(publishedDate)}</time>
                <span aria-hidden="true">·</span>
              </>}
              <span>约 {characterCount(currentPost.content)} 字</span>
              <span aria-hidden="true">·</span>
              <span>{readingMinutes(currentPost.content)} 分钟阅读</span>
            </div>
          </div>
        </div>
      </header>

      <div className="post-detail-shell post-detail-layout">
        {!isEssay && <PostOutline key={currentPost.slug} contentRef={contentRef} content={currentPost.content} />}
        <div className="post-detail-content-card">
          <div ref={contentRef} className="post-detail-markdown">
            {preview && !currentPost.content.trim()
              ? <p>正文内容会在这里呈现。</p>
              : <MarkdownRenderer content={currentPost.content} mediaOwner={owner} />}
          </div>

          {currentPost.tags.length > 0 && (
            <nav className="post-detail-tags" aria-label={`${contentLabel}标签`}>
              {currentPost.tags.map((tag) => (
                <Link key={tag} to={`/topics?tag=${encodeURIComponent(tag)}`} className="post-detail-tag">
                  <span>{tag}</span>
                </Link>
              ))}
            </nav>
          )}

          {!preview && <footer className="post-detail-footer">
            <div className="post-detail-footer__updated">
              <span>最后更新</span>
              <time dateTime={currentPost.updated_at}>{formatDate(currentPost.updated_at)}</time>
            </div>
            <div className="post-detail-footer__actions">
              <button
                type="button"
                className="post-detail-footer__action"
                data-copied={linkCopied ? 'true' : undefined}
                onClick={() => void handleCopyLink()}
              >
                {linkCopied ? <Check size={15} aria-hidden="true" /> : <LinkSimple size={15} aria-hidden="true" />}
                <span>{linkCopied ? '已复制链接' : '复制链接'}</span>
              </button>
              {!isEssay && (
                <a href="/api/v1/rss.xml" className="post-detail-footer__action">
                  <Rss size={15} aria-hidden="true" />
                  <span>RSS</span>
                </a>
              )}
              {authenticated && (
                <Link to={`/editor/${encodeURIComponent(currentPost.slug)}`} className="post-detail-footer__action post-detail-footer__edit">
                  编辑{contentLabel}
                </Link>
              )}
            </div>
          </footer>}

          {!preview && !isEssay && <RelatedPosts currentSlug={currentPost.slug} tags={currentPost.tags} />}
        </div>
      </div>

      <BackToTop />
    </article>
  )
}
