import { request } from './client'

export interface Submission {
  page: string
  revision: number
  title: string
  status: 'pending' | 'failed' | 'done'
  detail: string
  slug: string
  updated_at: string
}

export interface NotionResults {
  enabled: boolean
  last_poll: string
  problem: string
  records: Submission[]
}

export async function getNotionResults(signal: AbortSignal) {
  const result = await request<NotionResults>('/notion/submissions', { signal })
  if (!result.data) throw new Error('未能读取同步记录')
  return result.data
}
