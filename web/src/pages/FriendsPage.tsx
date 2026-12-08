import { useEffect, useRef, useState } from 'react'
import { ArrowUpRight, Check, Copy, Envelope, Users } from '@/components/blogIcons'
import './FriendsPage.css'

interface FriendSite {
  name: string
  url: string
  description: string
  tag: string
}

// 后续新增友链只需在此列表追加一项即可。
const friendSites: FriendSite[] = []

const siteCardLines = [
  '站点名称：逃跑计划',
  '作者：bba70',
  '简介：一名独立开发者与写作者，记录代码、产品与生活。',
  'RSS：/api/v1/rss.xml',
]

export default function FriendsPage() {
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<number | null>(null)

  useEffect(() => () => {
    if (timerRef.current) window.clearTimeout(timerRef.current)
  }, [])

  async function handleCopySiteInfo() {
    try {
      const origin = window.location.origin
      const payload = [
        '站点名称：逃跑计划',
        `站点地址：${origin}`,
        '作者：bba70',
        '简介：一名独立开发者与写作者，记录代码、产品与生活。',
        `RSS：${origin}/api/v1/rss.xml`,
      ].join('\n')
      await navigator.clipboard.writeText(payload)
      setCopied(true)
      if (timerRef.current) window.clearTimeout(timerRef.current)
      timerRef.current = window.setTimeout(() => setCopied(false), 1800)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div className="friends-page">
      <header className="friends-hero">
        <div className="friends-shell">
          <p className="friends-hero__eyebrow">INDEX / FRIENDS</p>
          <h1>
            <span>友链</span>
            <span className="friends-hero__sub" aria-hidden="true">Independent blogs &amp; neighbors</span>
          </h1>
          <p className="friends-hero__desc">
            在算法信息流之外，收藏一些值得偶尔串门的独立博客与朋友们。
          </p>
        </div>
      </header>

      <div className="friends-shell friends-body">
        <section aria-labelledby="friends-list-title">
          <div className="friends-section__heading">
            <h2 id="friends-list-title">
              <span className="section-accent-bar" aria-hidden="true" />
              互联网邻居
            </h2>
            <span className="friends-section__count">{String(friendSites.length).padStart(2, '0')} SITES</span>
          </div>

          {friendSites.length > 0 ? (
            <div className="friends-grid">
              {friendSites.map((site) => (
                <a
                  key={site.url}
                  href={site.url}
                  target="_blank"
                  rel="noreferrer"
                  className="friend-card"
                >
                  <div className="friend-card__head">
                    <span className="friend-card__avatar" aria-hidden="true">{site.name.slice(0, 1)}</span>
                    <div className="friend-card__title">
                      <h3>{site.name}</h3>
                      <span className="friend-card__host">{site.url.replace(/^https?:\/\//, '').replace(/\/$/, '')}</span>
                    </div>
                    <ArrowUpRight className="friend-card__arrow" size={16} aria-hidden="true" />
                  </div>
                  <p className="friend-card__desc">{site.description}</p>
                  <span className="friend-card__tag">{site.tag}</span>
                </a>
              ))}
            </div>
          ) : (
            <div className="friends-empty">
              <Users size={26} strokeWidth={1.35} aria-hidden="true" />
              <h3>第一批邻居正在陆续收录</h3>
              <p>如果你也在维护自己的独立博客、个人主页或技术试验田，欢迎通过下方邮箱联系交换链接。</p>
            </div>
          )}
        </section>

        <section className="friends-exchange" aria-labelledby="friends-exchange-title">
          <div className="friends-section__heading">
            <h2 id="friends-exchange-title">
              <span className="section-accent-bar" aria-hidden="true" />
              交换友链 · 本站信息
            </h2>
            <span className="friends-section__count">EXCHANGE</span>
          </div>

          <div className="friends-exchange__card">
            <ul className="friends-exchange__meta">
              {siteCardLines.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
            <div className="friends-exchange__actions">
              <button type="button" className="friends-button friends-button--primary" onClick={() => void handleCopySiteInfo()}>
                {copied ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />}
                <span>{copied ? '已复制本站信息' : '复制本站信息'}</span>
              </button>
              <a href="mailto:bba70c@163.com?subject=%E4%BA%A4%E6%8D%A2%E5%8F%8B%E9%93%BE" className="friends-button">
                <Envelope size={15} aria-hidden="true" />
                <span>发邮件交换友链</span>
              </a>
            </div>
          </div>
        </section>
      </div>
    </div>
  )
}
