import { useEffect, useId, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { CaretDown, CaretUp, Notebook, Plus, X } from '@/components/blogIcons'
import { useEssayStore } from '@/stores/essayStore'
import { useAuthStore } from '@/stores'
import ErrorMessage from '@/components/ErrorMessage'
import LoadingSpinner from '@/components/LoadingSpinner'
import Pagination from '@/components/Pagination'
import PostCover from '@/components/PostCover'
import BrowseSidebar from '@/components/BrowseSidebar'
import RollingCount from '@/components/effects/RollingCount'
import MarkdownRenderer from '@/modules/editor/MarkdownRenderer'
import useArticleReveal from '@/hooks/useArticleReveal'
import type { Post } from '@/types'
import './EssayPage.css'

const essayDateFormatter = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
})

function formatDate(value: string) {
  return essayDateFormatter.format(new Date(value)).replaceAll('/', '.')
}

function readingMinutes(content: string) {
  return Math.max(1, Math.ceil(content.replace(/\s/g, '').length / 500))
}

function EssayListItem({ post, featured, index }: { post: Post; featured?: boolean; index: number }) {
  const [expanded, setExpanded] = useState(false)
  const revealRef = useArticleReveal(index * 60)
  const contentId = useId()
  const postUrl = `/posts/${encodeURIComponent(post.slug)}`
  const date = post.status === 'draft' ? post.created_at : post.published_at ?? post.created_at
  const minutes = String(readingMinutes(post.content)).padStart(2, '0')

  return (
    <article ref={revealRef} data-reading-entry={post.slug} className={`essay-list-item${featured ? ' essay-list-item--featured' : ''}`}>
      <div className="essay-list-item__row">
        <div className="essay-list-item__content">
          <div className="essay-list-item__eyebrow">
            {featured && post.status !== 'draft' && (
              <span className="essay-list-item__latest">
                <span className="essay-list-item__latest-dot" aria-hidden="true" />最新
              </span>
            )}
            {post.status === 'draft' && <span className="essay-badge essay-badge--draft">草稿</span>}
            <time dateTime={date}>
              {formatDate(date)}{post.status === 'draft' ? ' · 创建' : ''}
            </time>
            <span className="essay-list-item__sep" aria-hidden="true">·</span>
            <span>{minutes} MIN</span>
          </div>

          <Link to={postUrl} data-reading-link={post.slug} className="essay-list-item__title-link">
            <h2 data-reading-title>{post.title}</h2>
          </Link>

          {!expanded && (
            <p className="essay-list-item__summary">
              {post.summary || '这篇随笔暂时没有摘要，点击标题继续阅读全文。'}
            </p>
          )}

          <div className="essay-list-item__meta">
            {post.tags.length > 0 && (
              <div className="essay-list-item__tags">
                {post.tags.slice(0, 3).map((tag) => (
                  <Link key={tag} to={`/topics?tag=${encodeURIComponent(tag)}`} className="essay-list-item__tag">
                    {tag}
                  </Link>
                ))}
              </div>
            )}
            <button
              type="button"
              className="essay-expand"
              aria-expanded={expanded}
              aria-controls={contentId}
              onClick={() => setExpanded((open) => !open)}
            >
              <span>{expanded ? '收起正文' : '展开全文'}</span>
              {expanded ? <CaretUp size={13} aria-hidden="true" /> : <CaretDown size={13} aria-hidden="true" />}
            </button>
          </div>
        </div>

        {post.cover_url && (
          <Link to={postUrl} data-reading-link={post.slug} tabIndex={-1} aria-hidden="true" className="essay-list-item__cover-link">
            <PostCover src={post.cover_url} owner={{ ownerType: 'post', ownerId: post.id, ownerSlug: post.slug }} className="essay-list-item__cover" />
          </Link>
        )}
      </div>

      <div id={contentId} hidden={!expanded} className="essay-expanded-content">
        {expanded && <MarkdownRenderer content={post.content} mediaOwner={{ ownerType: 'post', ownerId: post.id, ownerSlug: post.slug }} />}
      </div>
    </article>
  )
}

export default function EssayPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const requestedPage = Number(searchParams.get('page'))
  const page = Number.isSafeInteger(requestedPage) && requestedPage > 0 ? requestedPage : 1
  const activeTag = searchParams.get('tag') || undefined
  const authenticated = useAuthStore((state) => state.authenticated)
  const initialized = useAuthStore((state) => state.initialized)
  const { posts, pagination, loading, error, fetchEssays } = useEssayStore()

  useEffect(() => {
    if (initialized) void fetchEssays(page, activeTag)
  }, [activeTag, fetchEssays, page, initialized, authenticated])

  function selectTag(tag?: string) {
    setSearchParams((previous) => {
      const next = new URLSearchParams(previous)
      next.delete('page')
      if (tag) next.set('tag', tag)
      else next.delete('tag')
      return next
    })
  }

  function handlePageChange(nextPage: number) {
    setSearchParams((previous) => {
      const next = new URLSearchParams(previous)
      next.set('page', String(nextPage))
      return next
    })
    window.scrollTo({
      top: 0,
      behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth',
    })
  }

  return (
    <div className="essay-page">
      <header className="essay-hero">
        <div className="essay-shell">
          <div className="essay-hero__row">
            <div>
              <p className="essay-hero__eyebrow">INDEX / ESSAYS</p>
              <h1>
                <span>随笔</span>
                <span className="essay-hero__sub" aria-hidden="true">Short notes &amp; fragments</span>
              </h1>
              <p className="essay-hero__desc">不必成篇，记下此刻的想法。</p>
            </div>

            <div className="essay-hero__aside">
              <p className="essay-hero__count">
                <strong><RollingCount value={error ? undefined : pagination?.total} /></strong>
                <span>篇随笔记录</span>
              </p>
              {authenticated && (
                <Link to="/editor?kind=essay" className="essay-write">
                  <Plus size={15} className="essay-write__icon" aria-hidden="true" />
                  <span>写随笔</span>
                </Link>
              )}
            </div>
          </div>
        </div>
      </header>

      <div className="essay-shell essay-layout">
        <main className="essay-main">
          {activeTag && (
            <section className="essay-filters" aria-label="随笔筛选">
              <p className="essay-filters__note">标签 “{activeTag}” 下的记录</p>
              <button type="button" onClick={() => selectTag()} className="essay-filters__clear">
                <X size={15} aria-hidden="true" />清除筛选
              </button>
            </section>
          )}

          <section className="essay-list" aria-label="随笔列表" aria-live="polite" aria-busy={loading}>
            {loading && posts.length === 0 ? (
              <div className="essay-loading" role="status" aria-label="正在加载随笔">
                <LoadingSpinner />
              </div>
            ) : error ? (
              <div className="essay-state" role="alert">
                <ErrorMessage message={error} onRetry={() => void fetchEssays(page, activeTag)} />
              </div>
            ) : posts.length > 0 ? (
              posts.map((post, index) => (
                <EssayListItem
                  key={post.id}
                  post={post}
                  index={index}
                  featured={page === 1 && !activeTag && index === 0}
                />
              ))
            ) : (
              <div className="essay-empty">
                <span className="essay-empty__icon" aria-hidden="true">
                  <Notebook size={24} strokeWidth={1.5} />
                </span>
                <h2>{activeTag ? '这个标签下还没有记录' : page > 1 ? '这一页没有随笔' : '还没有随笔'}</h2>
                <p>
                  {activeTag
                    ? '换一个标签，或查看全部随笔。'
                    : page > 1
                      ? '回到第一页，继续翻阅已有的记录。'
                      : authenticated
                        ? '把此刻的想法记下来，留给以后的自己。'
                        : '新的记录会在发布后出现在这里。'}
                </p>
                {activeTag ? (
                  <button type="button" className="essay-empty__action" onClick={() => selectTag()}>
                    查看全部随笔
                  </button>
                ) : page > 1 ? (
                  <button type="button" className="essay-empty__action" onClick={() => handlePageChange(1)}>
                    返回第一页
                  </button>
                ) : authenticated ? (
                  <Link to="/editor?kind=essay" className="essay-empty__action">
                    写第一篇随笔
                  </Link>
                ) : null}
              </div>
            )}
          </section>

          {!error && pagination && posts.length > 0 && (
            <Pagination
              label="随笔分页"
              disabled={loading}
              page={pagination.page}
              perPage={pagination.per_page}
              total={pagination.total}
              onPageChange={handlePageChange}
            />
          )}
        </main>

        <BrowseSidebar pageCount={posts.length} />
      </div>
    </div>
  )
}
