import { useLayoutEffect, useRef, useState, type MouseEvent } from 'react'
import { flushSync } from 'react-dom'
import { useLocation, useNavigate, type Location } from 'react-router'
import './readingMotion.css'

const reducedMotion = '(prefers-reduced-motion: reduce)'
const readingPaths = new Set(['/', '/blog', '/essays', '/topics', '/archive'])

interface ReadingOrigin {
  path: string
  scroll: number
  sidebar: boolean
  restoration: ScrollRestoration
}

export function readingOrigin(location: Location): ReadingOrigin | undefined {
  const origin = location.state?.readingOrigin
  if (typeof origin?.path === 'string' && readingPaths.has(origin.path.split('?')[0]) && Number.isFinite(origin.scroll)) {
    return origin
  }
}

// Keep navigation independent of the network. A late response gets the normal loading UI.
function waitForTarget(root: HTMLElement, selector: string) {
  return new Promise<HTMLElement | null>((resolve) => {
    const observer = new MutationObserver(check)
    const timer = window.setTimeout(() => finish(null), 180)
    function finish(node: HTMLElement | null) {
      observer.disconnect()
      window.clearTimeout(timer)
      resolve(node)
    }
    function check() {
      const target = root.querySelector<HTMLElement>(selector)
      if (target) finish(target)
    }
    observer.observe(root, { childList: true, subtree: true })
    check()
  })
}

function markShared(entry: HTMLElement, withCover: boolean) {
  entry.dataset.readingActive = withCover ? 'cover' : 'title'
  return () => { delete entry.dataset.readingActive }
}

function hasImage(entry: HTMLElement, selector: string) {
  const image = entry.querySelector<HTMLImageElement>(selector)
  return Boolean(image?.naturalWidth && image.getClientRects().length)
}

function watchMotion(transition: ViewTransition, cleanup: () => void) {
  const preference = window.matchMedia(reducedMotion)
  const skip = () => transition.skipTransition()
  preference.addEventListener('change', skip)
  transition.finished.finally(() => {
    preference.removeEventListener('change', skip)
    cleanup()
  })
}

export default function useReadingMotion() {
  const location = useLocation()
  const navigate = useNavigate()
  const active = useRef<ViewTransition | null>(null)

  return function handleReadingClick(event: MouseEvent<HTMLElement>) {
    if (event.defaultPrevented || event.button !== 0 || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    if (!(event.target instanceof Element) || event.target.closest('button')) return
    const link = event.target.closest<HTMLAnchorElement>('a[data-reading-link]')
    if (!link || link.target || link.hasAttribute('download') || link.origin !== window.location.origin) return
    const slug = link.dataset.readingLink
    if (!slug) return

    const source = link.closest<HTMLElement>('[data-reading-entry]') ?? link
    const root = event.currentTarget
    const fromList = link.pathname.startsWith('/posts/') && readingPaths.has(location.pathname)
    const open = () => {
      const destination = link.pathname + link.search
      if (!fromList) return navigate(destination)
      const origin: ReadingOrigin = {
        path: location.pathname + location.search,
        scroll: window.scrollY,
        sidebar: Boolean(link.closest('.blog-sidebar')),
        restoration: history.scrollRestoration,
      }
      // On Back, the browser would apply the list's scroll offset to the
      // outgoing article before it could be captured. Scope manual mode to that entry.
      history.scrollRestoration = 'manual'
      try {
        navigate(destination, { state: { readingOrigin: origin } })
      } finally {
        history.scrollRestoration = origin.restoration
      }
    }
    event.preventDefault()
    if (window.matchMedia(reducedMotion).matches || !document.startViewTransition) {
      open()
      return
    }

    const withCover = hasImage(source, '[data-reading-cover] img')
    active.current?.skipTransition()
    const clearSource = markShared(source, withCover)
    let clearTarget: (() => void) | undefined
    const transition = document.startViewTransition(async () => {
      clearSource()
      if (active.current !== transition) return
      open()
      const target = await waitForTarget(root, `[data-reading-target="${CSS.escape(slug)}"]`)
      if (!target || active.current !== transition) {
        transition.skipTransition()
        return
      }
      clearTarget = markShared(target, withCover)
      // Mobile browsers can finish a pending list scroll on the first frame
      // after capture. Correct that frame only, before the reader starts scrolling.
      if (fromList) {
        requestAnimationFrame(() => {
          if (active.current === transition && target.isConnected && !window.location.hash && window.scrollY) {
            window.scrollTo({ top: 0, behavior: 'instant' })
          }
        })
      }
    })
    active.current = transition
    watchMotion(transition, () => {
      clearTarget?.()
      if (active.current === transition) active.current = null
    })
  }
}

// The old root is a viewport snapshot. Crop it to the destination proportions
// while scaling uniformly, so even mid-article text never stretches.
function aimPageAt(target: HTMLElement) {
  const bounds = target.getBoundingClientRect()
  const root = document.documentElement
  const header = document.querySelector('.site-header')?.getBoundingClientRect().height ?? 0
  const scale = Math.min(.76, Math.max(bounds.width / innerWidth, bounds.height / (innerHeight - header)))
  if (!scale) return
  const inset = Math.max(0, (innerWidth - bounds.width / scale) / 2)
  const bottom = Math.max(0, innerHeight - header - bounds.height / scale)
  const left = bounds.left + (bounds.width - innerWidth * scale) / 2
  root.style.setProperty('--return-transform', `translate(${left}px, ${bounds.top - header * scale}px) scale(${scale})`)
  root.style.setProperty('--return-clip', `inset(${header}px ${inset}px ${bottom}px round 12px)`)
}

// Hold the outgoing route for the old snapshot, including browser Back, which
// doesn't dispatch a link click. React Router still owns the history change.
export function useReadingLocation() {
  const location = useLocation()
  const [displayed, setDisplayed] = useState(location)
  const origin = readingOrigin(displayed)
  const returning = displayed !== location && displayed.pathname.startsWith('/posts/') &&
    (origin?.path === location.pathname + location.search || location.pathname === '/blog' || location.pathname === '/essays')

  if (displayed !== location && !returning) setDisplayed(location)

  useLayoutEffect(() => {
    if (!returning) return
    const root = document.documentElement
    const hero = document.querySelector<HTMLElement>('.post-detail-hero[data-reading-target]')
    const slug = hero?.dataset.readingTarget
    const sameList = origin?.path === location.pathname + location.search
    const scroll = sameList ? origin.scroll : 0
    let cancelled = false

    function showList() {
      if (cancelled) return
      flushSync(() => setDisplayed(location))
      if (sameList && origin.restoration) history.scrollRestoration = origin.restoration
      window.scrollTo({ top: scroll, behavior: 'instant' })
    }

    if (!hero || !slug || !document.startViewTransition || window.matchMedia(reducedMotion).matches) {
      queueMicrotask(showList)
      return () => { cancelled = true }
    }

    const shared = hero.getBoundingClientRect().top >= 0 && hasImage(hero, 'img') &&
      location.pathname === '/blog' && !(sameList && origin.sidebar)
    const clearHero = shared ? markShared(hero, true) : undefined
    root.dataset.readingReturn = shared ? 'cover' : 'page'
    const id = CSS.escape(slug)
    const selector = sameList && origin.sidebar
      ? `.blog-sidebar [data-reading-link="${id}"]`
      : location.pathname === '/blog' || location.pathname === '/essays'
        ? `[data-reading-entry="${id}"]`
        : `[data-reading-link="${id}"]:not(.blog-sidebar *)`
    let clearTarget: (() => void) | undefined
    const transition = document.startViewTransition(async () => {
      clearHero?.()
      if (cancelled) return
      showList()
      const target = await waitForTarget(root, selector)
      if (!target || !target.isConnected) {
        transition.skipTransition()
        return
      }
      window.scrollTo({ top: scroll, behavior: 'instant' })
      const rect = target.getBoundingClientRect()
      if (rect.top >= innerHeight || rect.bottom <= 0) {
        target.scrollIntoView({ block: 'center', behavior: 'instant' })
      }
      if (shared) clearTarget = markShared(target, true)
      else aimPageAt(target)
    })
    watchMotion(transition, () => {
      clearTarget?.()
      delete root.dataset.readingReturn
      root.style.removeProperty('--return-transform')
      root.style.removeProperty('--return-clip')
    })
    return () => { cancelled = true }
  }, [location, origin, returning])

  return displayed
}
