import { useEffect, useMemo } from 'react'
import { useSearchParams } from 'react-router'
import { MagnifyingGlass, X } from '@/components/blogIcons'
import ErrorMessage from '@/components/ErrorMessage'
import LoadingSpinner from '@/components/LoadingSpinner'
import Pagination from '@/components/Pagination'
import BlogListItem from '@/components/BlogListItem'
import BrowseSidebar from '@/components/BrowseSidebar'
import RollingCount from '@/components/effects/RollingCount'
import { usePostStore } from '@/stores'
import './BlogPage.css'

const PAGE_SIZE = 8

export default function BlogPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const requestedPage = Number(searchParams.get('page'))
  const page = Number.isSafeInteger(requestedPage) && requestedPage > 0 ? requestedPage : 1
  const activeTag = searchParams.get('tag') ?? undefined
  const query = searchParams.get('q')?.trim().toLocaleLowerCase('zh-CN') ?? ''
  const perPage = query ? 100 : PAGE_SIZE

  const { posts, pagination, loading, error, fetchPosts } = usePostStore()
  useEffect(() => {
    fetchPosts({ page: query ? 1 : page, per_page: perPage, tag: activeTag, status: 'published', kind: 'article' })
  }, [activeTag, fetchPosts, page, perPage, query])

  const visiblePosts = useMemo(() => {
    if (!query) return posts
    return posts.filter((post) =>
      [post.title, post.summary, ...post.tags].some((value) => value.toLocaleLowerCase('zh-CN').includes(query)),
    )
  }, [posts, query])

  function handlePageChange(nextPage: number) {
    setSearchParams((previous) => {
      const next = new URLSearchParams(previous)
      next.set('page', String(nextPage))
      return next
    })
    window.scrollTo({ top: 0, behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' })
  }

  function clearFilters() {
    setSearchParams({})
  }

  return (
    <div className="blog-index-page">
      <header className="blog-index-hero">
        <div className="blog-index-shell">
          <div className="blog-index-hero__title-row">
            <div>
              <p className="blog-index-hero__eyebrow">INDEX / ARTICLES</p>
              <h1>
                <span>全部文章</span>
                <span className="blog-index-hero__sub" aria-hidden="true">Code, craft &amp; quiet thoughts</span>
              </h1>
              <p className="blog-index-hero__desc">关于代码、产品与生活的长期记录。</p>
            </div>
            <p className="blog-index-hero__count">
              <strong><RollingCount value={error ? undefined : pagination?.total} /></strong>
              <span>篇公开记录</span>
            </p>
          </div>
        </div>
      </header>

      <div className="blog-index-shell blog-index-layout">
        <main className="blog-index-main">
          {(activeTag || query) && (
            <section className="blog-index-filters" aria-label="文章筛选">
              <button type="button" onClick={clearFilters} className="blog-index-filters__clear">
                <X size={15} aria-hidden="true" />清除筛选
              </button>
            </section>
          )}

          {query && (
            <p className="blog-index-result-note">
              “{searchParams.get('q')}” 的搜索结果 · {visiblePosts.length} 篇
            </p>
          )}

          <section className="blog-list" aria-label="文章列表" aria-live="polite" aria-busy={loading}>
            {loading && posts.length === 0 ? (
              <div role="status" aria-label="正在加载文章"><LoadingSpinner /></div>
            ) : error ? (
              <ErrorMessage
                message={error}
                onRetry={() => fetchPosts({ page: query ? 1 : page, per_page: perPage, tag: activeTag, status: 'published', kind: 'article' })}
              />
            ) : visiblePosts.length > 0 ? (
              visiblePosts.map((post, index) => (
                <BlogListItem
                  key={post.id}
                  post={post}
                  index={index}
                  featured={page === 1 && !query && index === 0}
                />
              ))
            ) : (
              <div className="blog-index-empty">
                <span className="blog-empty-icon"><MagnifyingGlass size={24} strokeWidth={1.5} aria-hidden="true" /></span>
                <p>没有找到匹配的文章</p>
                <button type="button" onClick={clearFilters}>查看全部文章</button>
              </div>
            )}
          </section>

          {pagination && !error && !query && (
            <Pagination
              disabled={loading}
              page={pagination.page}
              perPage={pagination.per_page}
              total={pagination.total}
              onPageChange={handlePageChange}
            />
          )}
        </main>

        <BrowseSidebar pageCount={visiblePosts.length} />
      </div>
    </div>
  )
}
