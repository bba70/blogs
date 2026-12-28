import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { createPost, isApiError, updatePost } from '@/api'
import type { Post, PostKind } from '@/types'
import type { MilkdownEditorHandle } from './MilkdownEditor'
import { draftContent, hasChanges, hasDraftContent, initialValues } from './draft'

type SaveAction = 'auto' | 'draft' | 'published'

function saveFailure(error: unknown) {
  if (isApiError(error)) {
    if (error.status === 401) return { message: '登录已过期。请在新标签页登录，再回来保存。', login: true }
    if (error.status === 412) return { message: '稿件已在其他地方更新或删除。请先复制当前修改，再重新打开稿件。', conflict: true }
    if (error.status === 409) return { message: '访问地址已被占用，请在文章设置中更换。' }
    if (error.status === 400) return { message: error.message }
  }
  return { message: '保存失败，请检查网络后重试。' }
}

export default function useDraftSave(post: Post | null, kind: PostKind, editorKey: string) {
  const navigate = useNavigate()
  const editorRef = useRef<MilkdownEditorHandle>(null)
  const [formState, setFormState] = useState(() => initialValues(post, kind))
  const [saved, setSaved] = useState({ post, values: formState, automatic: false })
  const [fallbackSlug] = useState(() => `draft-${Date.now().toString(36)}`)
  const [coverUploading, setCoverUploading] = useState(false)
  const [saving, setSaving] = useState<SaveAction | null>(null)
  const [failure, setFailure] = useState<ReturnType<typeof saveFailure> | null>(null)
  const inFlight = useRef(false)
  const mounted = useRef(false)
  const dirty = hasChanges(formState, saved.values)
  const status = saved.post?.status ?? 'draft'
  const available = !saving && !coverUploading && !failure?.conflict
  const canSave = available && hasDraftContent(formState)
  const canPublish = available && Boolean(formState.title.trim() && formState.content.trim())

  function snapshot() {
    // Milkdown 的变更通知有延迟，点击保存或预览时直接读取当前文档。
    return { ...formState, content: editorRef.current?.getMarkdown() ?? formState.content }
  }

  async function savePost(action: SaveAction) {
    if (!available || inFlight.current) return
    const values = snapshot()
    if (!hasDraftContent(values)) return
    if (action === 'auto' && !hasChanges(values, saved.values)) return
    if (action === 'published' && !(values.title.trim() && values.content.trim())) return
    const payload = {
      ...draftContent(values, saved.post?.slug ?? fallbackSlug),
      status: action === 'published' ? 'published' : 'draft',
    } as const
    if (!payload.slug || payload.slug === '.' || payload.slug === '..' || payload.slug.includes('/')) {
      setFailure({ message: '请在文章设置中填写有效的访问地址。' })
      return
    }

    inFlight.current = true
    setSaving(action)
    setFailure(null)
    try {
      const result = saved.post
        ? await updatePost(saved.post.slug, { ...payload, expected_updated_at: saved.post.updated_at })
        : await createPost(payload)
      if (!mounted.current) return
      const next = result.data
      if (action === 'published') {
        navigate(`/posts/${encodeURIComponent(next.slug)}`)
        return
      }
      // 只标记发出请求时的内容为已保存，保留等待响应期间的输入。
      setSaved({ post: next, values, automatic: action === 'auto' })
      if (next.slug !== saved.post?.slug) {
        navigate(`/editor/${encodeURIComponent(next.slug)}`, { replace: true, state: { editorKey } })
      }
    } catch (error) {
      if (mounted.current) setFailure(saveFailure(error))
    } finally {
      inFlight.current = false
      if (mounted.current) setSaving(null)
    }
  }

  const autosave = useEffectEvent(() => {
    // Continuous typing can postpone Milkdown's onChange past the timer tick.
    if (status === 'draft') void savePost('auto')
  })

  useEffect(() => {
    mounted.current = true
    const timer = window.setInterval(autosave, 60_000)
    return () => {
      mounted.current = false
      window.clearInterval(timer)
    }
  }, [])

  function statusText() {
    if (saving === 'published') return '正在发布…'
    if (saving) return saving === 'auto' ? '自动保存中…' : '正在保存…'
    if (failure) return '保存失败'
    if (dirty) return '有未保存的修改'
    if (status === 'published') return '已发布'
    if (!saved.post) return '草稿'
    const time = new Date(saved.post.updated_at).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
    return `${saved.automatic ? '已自动保存' : '草稿已保存'} ${time}`
  }

  return {
    formState, setFormState, editorRef, setCoverUploading, snapshot, savePost,
    canSave, canPublish, saving, failure, status, statusText: statusText(), isEdit: Boolean(saved.post),
  }
}
