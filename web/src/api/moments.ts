import { request } from './client'

export interface MomentImage {
  id: number
  url: string
}

export interface Moment {
  id: number
  body: string
  public: boolean
  created_at: string
  image_ids: number[]
  images?: MomentImage[]
}

interface MomentPage {
  entries: Moment[]
  next_before: number
}

export function fetchMomentSettings() {
  return request<{ public: boolean }>('/moments/settings')
}

export function updateMomentSettings(isPublic: boolean) {
  return request<{ public: boolean }>('/moments/settings', {
    method: 'PUT', body: JSON.stringify({ public: isPublic }),
  })
}

export function fetchMoments(before: number, signal?: AbortSignal) {
  return request<MomentPage>(before ? `/moments?before=${before}` : '/moments', { signal })
}

export function fetchMoment(id: string, signal?: AbortSignal) {
  return request<Moment>(`/moments/${encodeURIComponent(id)}`, { signal })
}

export function saveMoment(id: number | undefined, data: FormData) {
  return request<Moment>(id ? `/moments/${id}` : '/moments', {
    method: id ? 'PUT' : 'POST', body: data,
  })
}

export function deleteMoment(id: number) {
  return request<void>(`/moments/${id}`, { method: 'DELETE' })
}

export function momentImageURL(id: number) {
  return `/api/v1/moments/images/${id}`
}

export function resolveMomentImages(entry?: Pick<Moment, 'image_ids' | 'images'>): MomentImage[] {
  if (!entry) return []
  if (entry.images && entry.images.length > 0) return entry.images
  return (entry.image_ids ?? []).map((id) => ({ id, url: momentImageURL(id) }))
}
