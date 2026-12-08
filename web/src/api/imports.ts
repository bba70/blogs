import { request } from './client'
import type { ImportOptions, ImportPreview, ImportResult } from '@/types/imports'

export async function previewMarkdown(file: File, signal?: AbortSignal) {
  const body = new FormData()
  body.append('file', file)
  return (await request<ImportPreview>('/imports/markdown/preview', { method: 'POST', body, signal })).data
}
export async function confirmMarkdown(id: string, options: ImportOptions) {
  return (await request<ImportResult>(`/imports/markdown/${encodeURIComponent(id)}/confirm`, { method: 'POST', body: JSON.stringify(options) })).data
}
export function previewAssetURL(id: string, hash: string) {
  return `/api/v1/imports/markdown/${encodeURIComponent(id)}/assets/${encodeURIComponent(hash)}`
}
