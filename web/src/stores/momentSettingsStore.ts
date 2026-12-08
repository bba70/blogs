import { create } from 'zustand'
import { fetchMomentSettings, updateMomentSettings } from '@/api/moments'

interface MomentSettings {
  isPublic: boolean | null
  loading: boolean
  error: string | null
  load: () => Promise<void>
  change: (isPublic: boolean) => Promise<void>
}

export const useMomentSettings = create<MomentSettings>()((set, get) => ({
  isPublic: null,
  loading: false,
  error: null,
  load: async () => {
    if (get().loading || get().isPublic !== null) return
    set({ loading: true, error: null })
    try {
      const { data } = await fetchMomentSettings()
      set({ isPublic: data.public })
    } catch {
      set({ error: '暂时无法读取动态设置。' })
    } finally {
      set({ loading: false })
    }
  },
  change: async (isPublic) => {
    set({ loading: true, error: null })
    try {
      const { data } = await updateMomentSettings(isPublic)
      set({ isPublic: data.public })
    } catch {
      set({ error: '未能保存动态设置，请重试。' })
    } finally {
      set({ loading: false })
    }
  },
}))
