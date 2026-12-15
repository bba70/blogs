import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Link, useLocation } from 'react-router'
import { isApiError } from '@/api/client'
import { fetchDrafts } from '@/api/posts'
import { useAuthStore } from '@/stores'
import type { Draft, PaginatedResponse } from '@/types'
import BlogListItem from './BlogListItem'
import { Lock, X } from './blogIcons'
import ErrorMessage from './ErrorMessage'
import LoadingSpinner from './LoadingSpinner'
import Pagination from './Pagination'
import './DraftDrawer.css'

function groupName(value: string, today: Date) {
  const date = new Date(value)
  if (date.toDateString() === today.toDateString()) return '今天'
  const year = date.getFullYear() === today.getFullYear() ? '' : `${date.getFullYear()} 年 `
  return `${year}${date.getMonth() + 1} 月`
}

function DraftList({ drafts }: { drafts: Draft[] }) {
  const today = new Date()
  const groups = new Map<string, Draft[]>()
  for (const draft of drafts) {
    const name = groupName(draft.updated_at, today)
    const group = groups.get(name)
    if (group) group.push(draft)
    else groups.set(name, [draft])
  }
  return Array.from(groups, ([name, items]) => (
    <section key={name} aria-label={name}>
      <h3 className="draft-drawer__group">{name}</h3>
      <div className="blog-list">
        {items.map((post, index) => <BlogListItem key={post.id} post={post} index={index} />)}
      </div>
    </section>
  ))
}

export default function DraftDrawer({ onClose }: { onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const location = useLocation()
  const openedAt = useRef(location.key)
  const [page, setPage] = useState(1)
  const [result, setResult] = useState<PaginatedResponse<Draft> | null>(null)
  const [error, setError] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const expireSession = useAuthStore((state) => state.expireSession)

  useLayoutEffect(() => {
    const node = dialog.current!
    node.showModal()
    return () => node.close()
  }, [])

  useEffect(() => {
    if (location.key !== openedAt.current) onClose()
  }, [location.key, onClose])

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    fetchDrafts(page, signal).then((response) => {
      if (signal.aborted) return
      const { total, per_page: perPage } = response.meta
      const lastPage = Math.max(1, Math.ceil(total / perPage))
      if (page > lastPage) setPage(lastPage)
      else setResult(response)
    }).catch((err) => {
      if (signal.aborted) return
      if (isApiError(err) && err.status === 401) expireSession()
      else setError(true)
    })
    return () => controller.abort()
  }, [page, attempt, expireSession])

  return createPortal(
    <dialog
      ref={dialog}
      className="draft-drawer"
      aria-labelledby="draft-title"
      onCancel={(event) => {
        event.preventDefault()
        onClose()
      }}
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div className="draft-drawer__panel">
        <div className="draft-drawer__header">
          <h2 id="draft-title">草稿箱</h2>
          {result && <span className="draft-drawer__count">{result.meta.total}</span>}
          <span className="draft-drawer__privacy"><Lock size={13} aria-hidden="true" />仅自己可见</span>
          <button type="button" aria-label="关闭草稿箱" onClick={onClose}><X size={20} aria-hidden="true" /></button>
        </div>
        <div ref={body} className="draft-drawer__body" aria-live="polite" aria-busy={!result && !error}>
          {error ? (
            <ErrorMessage message="暂时无法加载草稿" onRetry={() => {
              setError(false)
              setAttempt(attempt + 1)
            }} />
          ) : !result ? (
            <div role="status" aria-label="正在加载草稿"><LoadingSpinner /></div>
          ) : result.data.length === 0 ? (
            <div className="draft-drawer__empty">
              <p>还没有草稿</p>
              <Link to="/editor">开始写作</Link>
            </div>
          ) : (
            <>
              <DraftList drafts={result.data} />
              {result.meta.total > result.meta.per_page && (
                <Pagination
                  label="草稿分页"
                  page={page}
                  total={result.meta.total}
                  perPage={result.meta.per_page}
                  onPageChange={(next) => {
                    body.current?.scrollTo(0, 0)
                    setResult(null)
                    setPage(next)
                  }}
                />
              )}
            </>
          )}
        </div>
      </div>
    </dialog>,
    document.body,
  )
}
