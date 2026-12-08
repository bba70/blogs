import { Link } from 'react-router'
import type { Post, Tag } from '@/types'
import { ArrowRight } from './blogIcons'
import AuthorAvatar from './AuthorAvatar'
import ProfileLinks from './ProfileLinks'

interface ProfileSidebarProps {
  articleCount: number
  posts: Post[]
  tags: Tag[]
}

export default function ProfileSidebar({ articleCount, posts, tags }: ProfileSidebarProps) {
  const archive = posts.reduce<Record<string, number>>((years, post) => {
    const year = String(new Date(post.published_at ?? post.created_at).getFullYear())
    years[year] = (years[year] ?? 0) + 1
    return years
  }, {})
  const archiveRows = Object.entries(archive).sort(([a], [b]) => Number(b) - Number(a))

  return (
    <aside className="space-y-5 lg:sticky lg:top-[100px] lg:self-start">
      <section id="about" className="scroll-mt-28 rounded-[4px] border border-line bg-white p-7 pb-5 text-center">
        <AuthorAvatar className="mx-auto h-24 w-24 rounded-full border border-line bg-soft" />
        <h2 className="mt-5 font-serif text-2xl font-normal tracking-tight">bba70</h2>
        <p className="mt-1.5 text-sm text-muted">独立开发者 <span className="text-line-strong">/</span> 写作者</p>

        <dl className="mt-6 grid grid-cols-3 border-y border-line py-4">
          <div className="flex flex-col-reverse items-center">
            <dt className="mt-1 text-[11px] text-faint">文章</dt>
            <dd className="font-mono text-xl font-medium text-ink">{articleCount}</dd>
          </div>
          <div className="flex flex-col-reverse items-center border-x border-line">
            <dt className="mt-1 text-[11px] text-faint">标签</dt>
            <dd className="font-mono text-xl font-medium text-ink">{tags.length}</dd>
          </div>
          <div className="flex flex-col-reverse items-center">
            <dt className="mt-1 text-[11px] text-faint">年份</dt>
            <dd className="font-mono text-xl font-medium text-ink">{archiveRows.length}</dd>
          </div>
        </dl>

        <ProfileLinks />
      </section>

      <section id="topics" className="scroll-mt-28 rounded-[4px] border border-line bg-white p-6">
        <h2 className="font-mono text-[11px] font-medium uppercase tracking-[0.14em] text-faint">EXPLORING / 正在探索</h2>
        <p className="mt-2.5 text-sm leading-6 text-muted">AI 辅助写作，但保留人的判断</p>
        {tags.length > 0 && (
          <div className="mt-4 flex flex-wrap gap-2 border-t border-line pt-4">
            {tags.slice(0, 6).map((tag) => (
              <Link key={tag.id} to={`/topics?tag=${encodeURIComponent(tag.name)}`} className="inline-flex min-h-[27px] items-center rounded-full border border-[rgb(15_17_21/11%)] bg-transparent px-3 text-xs leading-none text-muted hover:border-[rgb(15_17_21/36%)] hover:bg-white hover:text-ink [@media(pointer:coarse)]:min-h-11">
                {tag.name}
              </Link>
            ))}
          </div>
        )}
        <Link to="/topics" className="mt-4 inline-flex min-h-11 items-center gap-2 text-sm text-ink hover:text-primary">查看全部专题标签 <ArrowRight size={14} aria-hidden="true" /></Link>
      </section>

      <section id="archive" className="scroll-mt-28 rounded-[4px] border border-line bg-white p-6">
        <h2 className="font-mono text-[11px] font-medium uppercase tracking-[0.14em] text-faint">ARCHIVE / 归档</h2>
        <div className="mt-3 divide-y divide-line">
          {archiveRows.length > 0 ? archiveRows.map(([year, count]) => (
            <div key={year} className="flex items-center justify-between py-3.5 first:pt-1 last:pb-0">
              <span className="font-mono text-base font-medium">{year}</span>
              <span className="inline-flex items-center gap-2 font-mono text-xs text-muted">{count} 篇 <ArrowRight size={13} aria-hidden="true" /></span>
            </div>
          )) : (
            <p className="py-3 text-sm text-muted">发布文章后将在这里形成时间线。</p>
          )}
        </div>
        <Link to="/archive" className="mt-4 inline-flex min-h-11 items-center gap-2 text-sm text-ink hover:text-primary">查看完整月度归档 <ArrowRight size={14} aria-hidden="true" /></Link>
      </section>
    </aside>
  )
}
