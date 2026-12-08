import { useEffect } from 'react'
import { Outlet, useLocation } from 'react-router'
import { useAuthStore, useProfileStore } from '@/stores'
import { useMomentSettings } from '@/stores/momentSettingsStore'
import Header from './Header'
import Footer from './Footer'

export default function Layout() {
  const location = useLocation()
  const isHome = location.pathname === '/'
  const initializeAuth = useAuthStore((state) => state.initialize)
  const initializeProfile = useProfileStore((state) => state.initialize)
  const loadMomentSettings = useMomentSettings((state) => state.load)

  useEffect(() => {
    void initializeAuth()
    // 头像要在访客态的作者卡片里展示，进入站点时统一读取一次。
    void initializeProfile()
    void loadMomentSettings()
  }, [initializeAuth, initializeProfile, loadMomentSettings])

  return (
    <div className={`site-shell flex min-h-screen flex-col bg-canvas text-ink${isHome ? ' site-shell--home' : ''}`}>
      <Header />
      <main className={isHome ? 'flex min-h-0 flex-1 flex-col' : 'flex-1'}>
        <Outlet />
      </main>
      {!isHome && <Footer />}
    </div>
  )
}
