import { useEffect } from 'react'
import { Outlet } from 'react-router'
import { useAuthStore, useProfileStore } from '@/stores'
import { useMomentSettings } from '@/stores/momentSettingsStore'
import Header from './Header'
import Footer from './Footer'

export default function Layout() {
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
    <div className="flex min-h-screen flex-col bg-canvas text-ink">
      <Header />
      <main className="flex-1">
        <Outlet />
      </main>
      <Footer />
    </div>
  )
}
