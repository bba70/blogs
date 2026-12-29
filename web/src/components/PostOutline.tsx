import { useEffect, useRef, useState, type RefObject } from 'react'
import { LazyMotion, useReducedMotion } from 'motion/react'
import * as motion from 'motion/react-m'
import ReadingProgress from './ReadingProgress'

const loadMotionFeatures = () => import('./headerMotionFeatures').then((module) => module.default)

interface Heading {
  id: string
  text: string
  depth: number
  number: string
}

function currentHash() {
  try {
    return decodeURIComponent(window.location.hash.slice(1))
  } catch {
    return ''
  }
}

export default function PostOutline({ contentRef, content }: {
  contentRef: RefObject<HTMLDivElement | null>
  content: string
}) {
  const [headings, setHeadings] = useState<Heading[]>([])
  const [active, setActive] = useState('')
  const detailsRef = useRef<HTMLDetailsElement>(null)
  const reducedMotion = useReducedMotion()

  useEffect(() => {
    const root = contentRef.current
    if (!root) return
    const elements = [...root.querySelectorAll<HTMLElement>('h1, h2, h3, h4, h5, h6')]
      .filter((element) => !element.closest('[data-footnotes]') && element.textContent?.trim())
    const minLevel = Math.min(...elements.map((element) => Number(element.tagName[1])))
    const used = new Set<string>()
    const counters = [0, 0, 0, 0]
    const entries = elements.map((element) => {
      const text = element.textContent!.trim()
      const stem = text.normalize('NFKC').toLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, '-').replace(/^-|-$/g, '') || 'heading'
      const base = `section-${stem}`
      let id = base
      for (let suffix = 2; used.has(id); suffix += 1) id = `${base}-${suffix}`
      used.add(id)
      const depth = Math.min(3, Number(element.tagName[1]) - minLevel)
      counters[depth] += 1
      for (let d = depth + 1; d < counters.length; d += 1) counters[d] = 0
      const number = counters.slice(0, depth + 1).map((value) => Math.max(1, value)).join('.')
      element.id = id
      element.tabIndex = -1
      element.dataset.sectionNumber = number
      return { id, text, depth, number }
    })

    let frame = 0
    function update() {
      frame = 0
      const header = document.querySelector('.site-header')?.getBoundingClientRect().height ?? 0
      const threshold = header + 52
      let id = entries[0]?.id ?? ''
      for (const element of elements) {
        if (element.getBoundingClientRect().top > threshold) break
        id = element.id
      }
      if (window.scrollY > 0 && window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 2) {
        id = entries.at(-1)?.id ?? id
      }
      setActive(id)
    }

    function scheduleUpdate() {
      if (!frame) frame = window.requestAnimationFrame(update)
    }

    frame = window.requestAnimationFrame(() => {
      setHeadings(entries)
      update()
    })
    const observer = new ResizeObserver(scheduleUpdate)
    observer.observe(root)
    window.addEventListener('scroll', scheduleUpdate, { passive: true })
    window.addEventListener('resize', scheduleUpdate)
    return () => {
      observer.disconnect()
      window.removeEventListener('scroll', scheduleUpdate)
      window.removeEventListener('resize', scheduleUpdate)
      window.cancelAnimationFrame(frame)
    }
  }, [content, contentRef])

  useEffect(() => {
    const target = headings.find((heading) => heading.id === currentHash())
    if (target) document.getElementById(target.id)?.scrollIntoView({ behavior: 'instant' })
  }, [headings])

  if (!headings.length) return null

  function renderLinks(desktop = false) {
    return <ol>{headings.map((heading) => (
      <li key={heading.id} style={{ paddingInlineStart: `${heading.depth * 12}px` }}>
        <a href={`#${encodeURIComponent(heading.id)}`} aria-current={active === heading.id ? 'location' : undefined} onClick={(event) => {
          if (!event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey && detailsRef.current?.open) detailsRef.current.open = false
        }}>
          <span aria-hidden="true">{heading.number}</span><span>{heading.text}</span>
          {desktop && active === heading.id && (
            <motion.span
              aria-hidden="true"
              className="post-outline__marker"
              layoutId={reducedMotion ? undefined : 'reading-section'}
              transition={{ type: 'spring', stiffness: 460, damping: 38 }}
            />
          )}
        </a>
      </li>
    ))}</ol>
  }

  return (
    <aside className="post-outline" aria-label="文章导航">
      <div className="post-outline__desktop">
        <ReadingProgress contentRef={contentRef} variant="outline" />
        <LazyMotion features={loadMotionFeatures} strict>
          <nav aria-label="目录"><p className="post-outline__title">目录</p>{renderLinks(true)}</nav>
        </LazyMotion>
      </div>
      <details className="post-outline__mobile" ref={detailsRef}>
        <summary>目录</summary>
        <nav aria-label="目录">{renderLinks()}</nav>
      </details>
    </aside>
  )
}
