import { create } from 'zustand'
import type { Post, PostListParams, PaginationMeta } from '@/types'
import * as api from '@/api'
import { useAuthStore } from './authStore'

function requestError(error: unknown) {
  if (api.isApiError(error) && error.status === 401) {
    useAuthStore.getState().expireSession()
    return '登录已过期，请重新登录。'
  }
  return (error as Error).message
}

interface PostState {
  posts: Post[]
  currentPost: Post | null
  pagination: PaginationMeta | null
  loading: boolean
  error: string | null
  fetchPosts: (params?: PostListParams) => Promise<void>
  fetchPost: (slug: string) => Promise<void>
  deletePost: (slug: string) => Promise<boolean>
}

export const usePostStore = create<PostState>()((set) => ({
  posts: [],
  currentPost: null,
  pagination: null,
  loading: false,
  error: null,

  fetchPosts: async (params) => {
    set({ loading: true, error: null })
    try {
      const res = await api.fetchPosts(params)
      set({ posts: res.data, pagination: res.meta, loading: false })
    } catch (e) {
      set({ error: requestError(e), loading: false })
    }
  },

  fetchPost: async (slug) => {
    set({ loading: true, error: null })
    try {
      const res = await api.fetchPost(slug)
      set({ currentPost: res.data, loading: false })
    } catch (e) {
      set({ error: requestError(e), loading: false })
    }
  },

  deletePost: async (slug) => {
    set({ loading: true, error: null })
    try {
      await api.deletePost(slug)
      set((s) => ({ posts: s.posts.filter((p) => p.slug !== slug), loading: false }))
      return true
    } catch (e) {
      set({ error: requestError(e), loading: false })
      return false
    }
  },
}))
