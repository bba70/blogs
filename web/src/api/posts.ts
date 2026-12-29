import type {
  Post,
  Draft,
  PostKind,
  PostListParams,
  CreatePostPayload,
  UpdatePostPayload,
} from '@/types'
import { request, requestPaginated } from './client'

function buildQuery(params?: PostListParams): string {
  if (!params) return ''
  const sp = new URLSearchParams()
  if (params.page) sp.set('page', String(params.page))
  if (params.per_page) sp.set('per_page', String(params.per_page))
  if (params.tag) sp.set('tag', params.tag)
  if (params.status) sp.set('status', params.status)
  if (params.kind) sp.set('kind', params.kind)
  const q = sp.toString()
  return q ? `?${q}` : ''
}

export async function fetchDrafts(page: number, signal?: AbortSignal) {
  return requestPaginated<Draft>(`/drafts${buildQuery({ page, per_page: 8 })}`, { signal })
}

export async function fetchPosts(params?: PostListParams, signal?: AbortSignal) {
  return requestPaginated<Post>(`/posts${buildQuery(params)}`, { signal })
}

// fetchArchivePosts 按内容类型取完所有已发布内容。
// 归档只收录已发布内容；随笔请求仅限作者。
export async function fetchArchivePosts(kind: PostKind, signal?: AbortSignal) {
  const posts: Post[] = []
  let page = 1
  while (true) {
    const result = await requestPaginated<Post>(
      `/posts${buildQuery({ page, per_page: 100, status: 'published', kind })}`,
      { signal },
    )
    posts.push(...result.data)
    if (result.data.length === 0 || page * result.meta.per_page >= result.meta.total) break
    page += 1
  }
  return [...new Map(posts.filter((post) => post.status === 'published').map((post) => [post.id, post])).values()]
}

export async function fetchPost(slug: string) {
  return request<Post>(`/posts/${encodeURIComponent(slug)}`)
}

export async function createPost(payload: CreatePostPayload) {
  return request<Post>('/posts', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function updatePost(slug: string, payload: UpdatePostPayload) {
  return request<Post>(`/posts/${encodeURIComponent(slug)}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  })
}

export async function deletePost(slug: string) {
  return request<void>(`/posts/${encodeURIComponent(slug)}`, {
    method: 'DELETE',
  })
}
