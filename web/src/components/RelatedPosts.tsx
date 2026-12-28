import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { fetchPosts } from '@/api/posts'
import type { Post } from '@/types'
import './RelatedPosts.css'

function formatDate(value: string) {
  return new Date(value).toLocaleDateString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  })
}

export default function RelatedPosts({ currentSlug, tags }: { currentSlug: string; tags: string[] }) {
  const [items, setItems] = useState<Post[]>([])
  const tagKey = tags.join('\u0000')

  useEffect(() => {
    const controller = new AbortController()
    const tagSet = new Set(tagKey ? tagKey.split('\u0000') : [])

    fetchPosts({ page: 1, per_page: 40, status: 'published', kind: 'article' }, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return
        const candidates = result.data
          .filter((post) => post.slug !== currentSlug)
          .map((post) => ({
            post,
            score: post.tags.reduce((count, tag) => count + (tagSet.has(tag) ? 1 : 0), 0),
            time: Date.parse(post.published_at ?? post.created_at) || 0,
          }))
          .sort((a, b) => b.score - a.score || b.time - a.time)
          .slice(0, 4)
          .map((entry) => entry.post)
        setItems(candidates)
      })
      .catch(() => {
        if (!controller.signal.aborted) setItems([])
      })

    return () => controller.abort()
  }, [currentSlug, tagKey])

  if (items.length === 0) return null

  return (
    <section className="related-posts" aria-labelledby="related-posts-title">
      <h2 id="related-posts-title" className="related-posts__heading">相关文章</h2>
      <div className="related-posts__grid">
        {items.map((post) => (
          <Link key={post.id} to={`/posts/${encodeURIComponent(post.slug)}`} data-reading-link={post.slug} className="related-posts__card">
            <h3 className="related-posts__title" data-reading-title>{post.title}</h3>
            <div className="related-posts__meta">
              <time dateTime={post.published_at ?? post.created_at}>{formatDate(post.published_at ?? post.created_at)}</time>
              {post.tags.length > 0 && (
                <span className="related-posts__tags">
                  {post.tags.slice(0, 2).map((tag) => (
                    <span key={tag} className="related-posts__tag">#{tag}</span>
                  ))}
                </span>
              )}
            </div>
          </Link>
        ))}
      </div>
    </section>
  )
}
