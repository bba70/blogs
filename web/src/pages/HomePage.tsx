import { useEffect, useState } from 'react'
import { LazyMotion, useReducedMotion } from 'motion/react'
import * as motion from 'motion/react-m'
import { Link } from 'react-router'
import { fetchPosts } from '@/api/posts'
import { ArrowRight } from '@/components/blogIcons'
import RevealText from '@/components/home/RevealText'
import ProfileLinks from '@/components/ProfileLinks'
import type { Post } from '@/types'
import './HomePage.css'

const loadMotionFeatures = () => import('@/components/headerMotionFeatures').then((module) => module.default)

export default function HomePage() {
  const reducedMotion = useReducedMotion()
  const [latestPost, setLatestPost] = useState<Post | null>(null)
  const [loading, setLoading] = useState(true)

  const entrance = (delay: number) => ({
    initial: { opacity: 1, transform: 'none' },
    animate: reducedMotion ? { opacity: 1, transform: 'none' } : {
      opacity: [0.55, 1],
      transform: ['translateY(10px)', 'translateY(0px)'],
    },
    transition: {
      duration: reducedMotion ? 0 : 0.42,
      delay: reducedMotion ? 0 : delay,
      ease: [0.22, 1, 0.36, 1] as const,
    },
  })

  useEffect(() => {
    const controller = new AbortController()
    fetchPosts({ page: 1, per_page: 1, status: 'published', kind: 'article' }, controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) setLatestPost(result.data[0] ?? null)
      })
      .catch(() => {
        if (!controller.signal.aborted) setLatestPost(null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [])

  return (
    <LazyMotion features={loadMotionFeatures} strict>
      <section id="home" className="home-hero home-stage" aria-labelledby="home-title">
        <div className="home-hero__glow" aria-hidden="true" />

        <div className="home-stage__main">
          <p className="home-hero__welcome">
            <span className="home-hero__eyebrow-code">ESCAPE PLAN</span>
            <span className="home-hero__eyebrow-sep" aria-hidden="true">/</span>
            <span className="home-hero__eyebrow-copy">你好，欢迎来到逃跑计划。</span>
          </p>

          <h1 id="home-title" className="home-hero__title" aria-label="我是 bba70。">
            <span className="home-hero__intro" aria-hidden="true"><RevealText text="我是" /></span>
            <span className="home-hero__name" aria-hidden="true">
              <RevealText text="bba70" />
              <span className="home-hero__dot">.</span>
            </span>
          </h1>

          <motion.p {...entrance(0.08)} className="home-hero__description">
            <span>一名<strong>独立开发者</strong>与<em>写作者</em>，</span>
            <span>在这里记录代码、产品与生活。</span>
          </motion.p>

          <motion.div {...entrance(0.16)} className="home-hero__latest">
            {latestPost ? (
              <Link
                to={`/posts/${encodeURIComponent(latestPost.slug)}`}
                data-reading-link={latestPost.slug}
                className="home-hero__latest-link"
              >
                <span className="home-hero__latest-dot" aria-hidden="true" />
                <span className="home-hero__latest-prefix">LATEST</span>
                <span className="home-hero__latest-title" data-reading-title>{latestPost.title}</span>
                <ArrowRight size={15} className="home-hero__latest-arrow" aria-hidden="true" />
              </Link>
            ) : (
              <span className="home-hero__latest-fallback">
                <span className="home-hero__latest-dot" aria-hidden="true" />
                {loading ? '正在整理最新的记录…' : '思考不止，记录不断。'}
              </span>
            )}
          </motion.div>
        </div>

        <footer className="home-stage__footer" aria-label="站点信息与联系方式">
          <ProfileLinks />
          <p className="home-stage__copyright">
            <span className="home-stage__year">© {new Date().getFullYear()}</span>
            <span> 逃跑计划 · 保持好奇，持续记录。</span>
          </p>
        </footer>
      </section>
    </LazyMotion>
  )
}
