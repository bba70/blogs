import { Link } from 'react-router'
import type { Draft, Post } from '@/types'
import useArticleReveal from '@/hooks/useArticleReveal'
import PostCover from './PostCover'

function formatDate(value: string) {
  return new Date(value)
    .toLocaleDateString('zh-CN', {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    })
    .replaceAll('/', '.')
}

function readingMinutes(content: string) {
  return Math.max(1, Math.ceil(content.replace(/\s/g, '').length / 500))
}

export default function BlogListItem({ post, featured, index }: { post: Post | Draft; featured?: boolean; index: number }) {
  const revealRef = useArticleReveal(index * 60)
  const draft = 'from_notion' in post
  const date = draft ? post.updated_at : post.published_at ?? post.created_at
  const postUrl = draft ? `/editor/${encodeURIComponent(post.slug)}` : `/posts/${encodeURIComponent(post.slug)}`
  const readingSlug = draft ? undefined : post.slug

  return (
    <article ref={revealRef} data-reading-entry={readingSlug} className={`blog-list-item${featured ? ' blog-list-item--featured' : ''}`}>
      <div className="blog-list-item__content">
        <div className="blog-list-item__eyebrow">
          {featured && <span className="blog-list-item__latest"><span className="blog-list-item__latest-dot" aria-hidden="true" />最新</span>}
          {draft && post.from_notion && <span className="blog-list-item__latest">Notion</span>}
          <time dateTime={date}>
            {formatDate(date)}
            {draft && ` ${new Date(date).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })}`}
          </time>
          <span className="blog-list-item__sep" aria-hidden="true">·</span>
          <span>{draft ? (post.kind === 'essay' ? '随笔' : '文章') : `${String(readingMinutes(post.content)).padStart(2, '0')} MIN`}</span>
        </div>
        <Link to={postUrl} data-reading-link={readingSlug} className="blog-list-item__title-link">
          <h2 data-reading-title>{post.title}</h2>
        </Link>
        {(post.summary || !draft) && (
          <p className="blog-list-item__summary">
            {post.summary || '这篇文章暂时没有摘要，点击标题继续阅读全文。'}
          </p>
        )}
        {post.tags.length > 0 && (
          <div className="blog-list-item__meta">
            {post.tags.slice(0, 3).map((tag) => draft ? (
              <span key={tag} className="blog-list-item__tag">{tag}</span>
            ) : (
              <Link key={tag} to={`/topics?tag=${encodeURIComponent(tag)}`} className="blog-list-item__tag">
                {tag}
              </Link>
            ))}
          </div>
        )}
      </div>

      {post.cover_url && (
        <Link to={postUrl} data-reading-link={readingSlug} data-reading-cover tabIndex={-1} aria-hidden="true" className="blog-list-item__cover-link">
          <PostCover src={post.cover_url} owner={{ ownerType: 'post', ownerId: post.id, ownerSlug: post.slug }} className="blog-list-item__cover" />
        </Link>
      )}
    </article>
  )
}
