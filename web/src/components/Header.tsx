import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link, useLocation, useMatch, useNavigate, useSearchParams } from 'react-router'
import { AnimatePresence, LayoutGroup, LazyMotion, useIsPresent, useReducedMotion } from 'motion/react'
import * as motion from 'motion/react-m'
import { useAuthStore, usePostStore } from '@/stores'
import { useMomentSettings } from '@/stores/momentSettingsStore'
import DraftDrawer from './DraftDrawer'
import {
  ArrowUpRight,
  BookOpen,
  CaretDown,
  Clock,
  DotsThree,
  Flask,
  MagnifyingGlass,
  Notebook,
  Plus,
  Rss,
  UserCircle,
  Users,
} from './blogIcons'

const primaryNavCatalog = [
  { label: '文章', to: '/blog', icon: BookOpen },
  { label: '动态', to: '/moments', icon: Clock },
  { label: '随笔', to: '/essays', icon: Notebook },
  { label: '试验田', to: '/lab', icon: Flask },
]

const exploreNavItems = [
  { label: '友链', to: '/friends', desc: '独立博客与邻居', icon: Users },
  { label: '关于', to: '/about', desc: '作者、理念与站点', icon: UserCircle },
]

const loadMotionFeatures = () => import('./headerMotionFeatures').then((module) => module.default)

function SearchPanel({ children, onSubmit }: { children: ReactNode; onSubmit: (event: FormEvent) => void }) {
  const present = useIsPresent()
  const reducedMotion = useReducedMotion()

  return (
    <motion.form
      onSubmit={onSubmit}
      className="site-search"
      role="search"
      inert={!present}
      aria-hidden={!present}
      initial={{ opacity: 0, y: reducedMotion ? 0 : -6 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, y: reducedMotion ? 0 : -4 }}
      transition={{ duration: reducedMotion ? 0 : 0.18 }}
    >
      {children}
    </motion.form>
  )
}

function isEditableTarget(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false
  return target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
}

export default function Header() {
  const location = useLocation()
  const postRoute = useMatch('/posts/:slug')
  const detailIsEssay = usePostStore((state) => Boolean(postRoute && state.currentPost?.slug === postRoute.params.slug && state.currentPost?.kind === 'essay'))
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const [searchOpen, setSearchOpen] = useState(Boolean(searchParams.get('q')))
  const [menuOpen, setMenuOpen] = useState(false)
  const [exploreOpen, setExploreOpen] = useState(false)
  const [ownerMenuOpen, setOwnerMenuOpen] = useState(false)
  const [draftsOpen, setDraftsOpen] = useState(false)
  const [query, setQuery] = useState(searchParams.get('q') ?? '')
  const [previewNav, setPreviewNav] = useState<string | null>(null)
  const reducedMotion = useReducedMotion()
  const searchInputRef = useRef<HTMLInputElement>(null)
  const searchButtonRef = useRef<HTMLButtonElement>(null)
  const menuButtonRef = useRef<HTMLButtonElement>(null)
  const exploreRef = useRef<HTMLDivElement>(null)
  const ownerMenuRef = useRef<HTMLDivElement>(null)
  const { authenticated, logout } = useAuthStore()
  const momentsPublic = useMomentSettings((state) => state.isPublic)

  const primaryItems = primaryNavCatalog.filter((item) => {
    if (item.to === '/essays') return authenticated
    if (item.to === '/moments') return authenticated || momentsPublic
    return true
  })
  const mobileNavItems = [...primaryItems, ...exploreNavItems]

  useEffect(() => {
    if (searchOpen) searchInputRef.current?.focus()
  }, [searchOpen])

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.target instanceof Element && event.target.closest('.draft-drawer')) return
      if (event.key === 'Escape') {
        if (document.activeElement?.closest('.site-search')) searchButtonRef.current?.focus()
        if (document.activeElement?.closest('.mobile-navigation')) menuButtonRef.current?.focus()
        setSearchOpen(false)
        setMenuOpen(false)
        setExploreOpen(false)
        setOwnerMenuOpen(false)
      }

      if (event.key === '/' && !isEditableTarget(event.target)) {
        event.preventDefault()
        setMenuOpen(false)
        setExploreOpen(false)
        setOwnerMenuOpen(false)
        setSearchOpen(true)
      }
    }

    function handlePointerDown(event: PointerEvent) {
      if (!(event.target instanceof Node)) return
      if (exploreRef.current && !exploreRef.current.contains(event.target)) setExploreOpen(false)
      if (ownerMenuRef.current && !ownerMenuRef.current.contains(event.target)) setOwnerMenuOpen(false)
    }

    window.addEventListener('keydown', handleKeyDown)
    window.addEventListener('pointerdown', handlePointerDown)
    return () => {
      window.removeEventListener('keydown', handleKeyDown)
      window.removeEventListener('pointerdown', handlePointerDown)
    }
  }, [])

  function closeAllMenus() {
    setMenuOpen(false)
    setSearchOpen(false)
    setExploreOpen(false)
    setOwnerMenuOpen(false)
  }

  function handleSearch(event: FormEvent) {
    event.preventDefault()
    const value = query.trim()
    setSearchOpen(false)
    navigate(value ? `/blog?q=${encodeURIComponent(value)}` : '/blog')
  }

  async function handleLogout() {
    await logout()
    closeAllMenus()
    navigate('/')
  }

  function isRouteActive(to: string) {
    if (to === '/essays') return location.pathname === '/essays' || detailIsEssay
    if (to === '/moments') return location.pathname === '/moments' || location.pathname.startsWith('/moments/')
    if (to === '/blog') {
      return location.pathname === '/blog' || (location.pathname.startsWith('/posts/') && !detailIsEssay)
    }
    return location.pathname === to
  }

  const exploreActive = exploreNavItems.some((item) => isRouteActive(item.to))

  const searchPanel = searchOpen && (
    <SearchPanel key="search" onSubmit={handleSearch}>
      <label className="sr-only" htmlFor="site-search">搜索文章</label>
      <MagnifyingGlass className="site-search__icon" size={16} aria-hidden="true" />
      <input
        id="site-search"
        ref={searchInputRef}
        value={query}
        onChange={(event) => setQuery(event.target.value)}
        className="site-search__input"
        placeholder="搜索文章…"
        autoComplete="off"
      />
      <kbd className="site-search__hint" aria-hidden="true">ESC</kbd>
    </SearchPanel>
  )

  return (
    <LazyMotion features={loadMotionFeatures} strict>
      <header className="site-header">
        <div className="site-header__rules" aria-hidden="true" />
        <div className="site-header__inner">
          <Link
            to="/"
            className="site-brand"
            aria-label="逃跑计划首页"
            title="返回主页"
            onClick={closeAllMenus}
          >
            <span className="site-brand__tracks" aria-hidden="true" />
            <span className="site-brand__name">逃跑计划</span>
          </Link>

          <div className="site-header__right">
            <LayoutGroup id="header-navigation">
              <nav
                className="site-nav"
                aria-label="主导航"
                onMouseLeave={() => setPreviewNav(null)}
                onBlur={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget)) setPreviewNav(null)
                }}
              >
                {primaryItems.map((item) => {
                  const active = isRouteActive(item.to)
                  return (
                    <Link
                      key={item.to}
                      to={item.to}
                      className="site-nav__link"
                      aria-current={active ? 'location' : undefined}
                      onMouseEnter={() => setPreviewNav(item.to)}
                      onFocus={() => setPreviewNav(item.to)}
                      onClick={closeAllMenus}
                    >
                      {item.label}
                      {(previewNav ? previewNav === item.to : active) && (
                        <motion.span
                          className="site-nav__indicator"
                          aria-hidden="true"
                          layoutId={reducedMotion ? undefined : 'nav-indicator'}
                          transition={{ type: 'spring', stiffness: 420, damping: 34 }}
                        />
                      )}
                    </Link>
                  )
                })}

                <div
                  ref={exploreRef}
                  className="site-nav__dropdown"
                  data-open={exploreOpen ? 'true' : undefined}
                  onMouseEnter={() => {
                    setPreviewNav('explore')
                    setExploreOpen(true)
                  }}
                  onMouseLeave={() => setExploreOpen(false)}
                  onBlur={(event) => {
                    if (!event.currentTarget.contains(event.relatedTarget)) setExploreOpen(false)
                  }}
                >
                  <button
                    type="button"
                    className="site-nav__link site-nav__trigger"
                    aria-expanded={exploreOpen}
                    aria-haspopup="menu"
                    aria-current={exploreActive ? 'location' : undefined}
                    onFocus={() => setPreviewNav('explore')}
                    onClick={() => {
                      setOwnerMenuOpen(false)
                      setSearchOpen(false)
                      setExploreOpen((open) => !open)
                    }}
                  >
                    <span>探索</span>
                    <CaretDown className="site-nav__caret" size={13} aria-hidden="true" />
                    {(previewNav ? previewNav === 'explore' : exploreActive) && (
                      <motion.span
                        className="site-nav__indicator"
                        aria-hidden="true"
                        layoutId={reducedMotion ? undefined : 'nav-indicator'}
                        transition={{ type: 'spring', stiffness: 420, damping: 34 }}
                      />
                    )}
                  </button>

                  <div className="site-nav__menu" role="menu" aria-label="探索导航">
                    {exploreNavItems.map((item) => {
                      const active = isRouteActive(item.to)
                      return (
                        <Link
                          key={item.to}
                          to={item.to}
                          role="menuitem"
                          className="site-nav__menu-item"
                          aria-current={active ? 'page' : undefined}
                          onClick={closeAllMenus}
                        >
                          <span className="site-nav__menu-bar" aria-hidden="true" />
                          <span className="site-nav__menu-copy">
                            <strong>{item.label}</strong>
                            <span>{item.desc}</span>
                          </span>
                        </Link>
                      )
                    })}
                  </div>
                </div>
              </nav>
            </LayoutGroup>

            <span className="site-header__divider" aria-hidden="true" />

            <div className="site-header__actions">
            <button
              ref={searchButtonRef}
              type="button"
              onClick={() => {
                setMenuOpen(false)
                setExploreOpen(false)
                setOwnerMenuOpen(false)
                setSearchOpen((open) => !open)
              }}
              className="site-header__search-trigger"
              aria-label={searchOpen ? '关闭搜索' : '搜索文章，快捷键斜杠'}
              aria-expanded={searchOpen}
            >
              <MagnifyingGlass size={14} aria-hidden="true" />
              <span className="site-header__search-label">搜索</span>
              <kbd className="site-header__search-kbd" aria-hidden="true">/</kbd>
            </button>

            {authenticated ? (
              <div className="site-header__owner-group">
                <div className="site-header__writing">
                  <Link to="/editor" className="site-header__write" onClick={closeAllMenus}>
                    <Plus size={14} aria-hidden="true" />
                    <span>写作</span>
                  </Link>
                  <button
                    type="button"
                    className="site-header__write site-header__drafts"
                    aria-label="打开草稿箱"
                    title="草稿箱"
                    aria-haspopup="dialog"
                    aria-expanded={draftsOpen}
                    onClick={() => {
                      closeAllMenus()
                      setDraftsOpen(true)
                    }}
                  >
                    <CaretDown size={15} aria-hidden="true" />
                  </button>
                </div>
                <div
                  ref={ownerMenuRef}
                  className="site-owner-menu"
                  data-open={ownerMenuOpen ? 'true' : undefined}
                >
                  <button
                    type="button"
                    className="site-header__icon-button"
                    aria-label="更多作者操作"
                    aria-expanded={ownerMenuOpen}
                    aria-haspopup="menu"
                    onClick={() => {
                      setSearchOpen(false)
                      setExploreOpen(false)
                      setOwnerMenuOpen((open) => !open)
                    }}
                  >
                    <DotsThree size={16} aria-hidden="true" />
                  </button>
                  <div className="site-owner-menu__panel" role="menu" aria-label="作者操作菜单">
                    <Link to="/admin/media" role="menuitem" onClick={closeAllMenus}>媒体库</Link>
                    <Link to="/admin/import" role="menuitem" onClick={closeAllMenus}>导入 Markdown</Link>
                    <Link to="/admin/notion" role="menuitem" onClick={closeAllMenus}>Notion 同步</Link>
                    <button type="button" role="menuitem" className="site-owner-menu__danger" onClick={() => void handleLogout()}>退出登录</button>
                  </div>
                </div>
              </div>
            ) : (
              <a
                href="/api/v1/rss.xml"
                className="site-header__icon-button site-header__rss"
                aria-label="RSS 订阅"
                title="RSS 订阅"
              >
                <Rss size={15} aria-hidden="true" />
              </a>
            )}

            <button
              ref={menuButtonRef}
              type="button"
              onClick={() => {
                setSearchOpen(false)
                setExploreOpen(false)
                setOwnerMenuOpen(false)
                setMenuOpen((open) => !open)
              }}
              className="site-header__menu-button"
              aria-label={menuOpen ? '关闭导航菜单' : '打开导航菜单'}
              aria-expanded={menuOpen}
              aria-controls="mobile-navigation"
            >
              <span aria-hidden="true" />
              <span aria-hidden="true" />
            </button>
          </div>
          </div>

          <AnimatePresence initial={false}>{searchPanel}</AnimatePresence>
        </div>

        <motion.nav
          id="mobile-navigation"
          className={`mobile-navigation ${menuOpen ? 'mobile-navigation--open' : ''}`}
          aria-label="移动端导航"
          aria-hidden={!menuOpen}
          inert={!menuOpen}
          initial={false}
          animate={{ opacity: menuOpen ? 1 : 0, y: reducedMotion || menuOpen ? 0 : -8 }}
          transition={{ duration: reducedMotion ? 0 : 0.2 }}
        >
          {mobileNavItems.map((item, index) => (
            <Link
              key={item.to}
              to={item.to}
              className="mobile-navigation__link"
              aria-current={isRouteActive(item.to) ? 'location' : undefined}
              onClick={closeAllMenus}
            >
              <span className="mobile-navigation__index" aria-hidden="true">0{index + 1}</span>
              <span className="mobile-navigation__label"><item.icon size={16} aria-hidden="true" />{item.label}</span>
              <ArrowUpRight size={15} aria-hidden="true" />
            </Link>
          ))}
          {authenticated && (
            <>
              <Link to="/admin/media" className="mobile-navigation__link mobile-navigation__owner-link" onClick={closeAllMenus}>
                <span className="mobile-navigation__index" aria-hidden="true">媒体</span>
                媒体库
                <ArrowUpRight size={15} aria-hidden="true" />
              </Link>
              <Link to="/admin/notion" className="mobile-navigation__link mobile-navigation__owner-link" onClick={closeAllMenus}>Notion 同步</Link>
              <Link to="/admin/import" className="mobile-navigation__link mobile-navigation__owner-link" onClick={closeAllMenus}>
                <span className="mobile-navigation__index" aria-hidden="true">工具</span>
                导入 Markdown
                <ArrowUpRight size={15} aria-hidden="true" />
              </Link>
              <Link
                to="/editor"
                className="mobile-navigation__link mobile-navigation__owner-link"
                onClick={closeAllMenus}
              >
                <span className="mobile-navigation__index" aria-hidden="true">作者</span>
                新建文章
                <span aria-hidden="true">＋</span>
              </Link>
              <button
                type="button"
                className="mobile-navigation__link mobile-navigation__owner-link"
                onClick={() => void handleLogout()}
              >
                <span className="mobile-navigation__index" aria-hidden="true">会话</span>
                退出登录
                <span aria-hidden="true">←</span>
              </button>
            </>
          )}
        </motion.nav>
      </header>
      {authenticated && draftsOpen && <DraftDrawer onClose={() => setDraftsOpen(false)} />}
    </LazyMotion>
  )
}
