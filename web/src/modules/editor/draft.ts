import type { Post, PostKind } from '@/types'

export interface EditorValues {
  title: string
  postSlug: string
  summary: string
  coverURL: string
  content: string
  kind: PostKind
  tagNames: string[]
  autoSlug: boolean
}

export function initialValues(post: Post | null, kind: PostKind): EditorValues {
  return {
    title: post?.title ?? '',
    postSlug: post?.slug ?? '',
    summary: post?.summary ?? '',
    coverURL: post?.cover_url ?? '',
    content: post?.content ?? '',
    kind: post?.kind ?? kind,
    tagNames: post?.tags ?? [],
    autoSlug: !post,
  }
}

export function hasChanges(form: EditorValues, saved: EditorValues) {
  return form.title !== saved.title || form.postSlug !== saved.postSlug ||
    form.summary !== saved.summary || form.content !== saved.content ||
    form.coverURL !== saved.coverURL || form.kind !== saved.kind ||
    form.tagNames.length !== saved.tagNames.length ||
    form.tagNames.some((tag, index) => tag !== saved.tagNames[index])
}

export function hasDraftContent(form: EditorValues) {
  return Boolean(form.title.trim() || form.content.trim() || form.summary.trim() || form.coverURL)
}

export function draftContent(form: EditorValues, fallbackSlug: string) {
  return {
    title: form.title.trim() || (form.kind === 'essay' ? '未命名随笔' : '未命名文章'),
    slug: form.postSlug.trim() || (form.autoSlug ? fallbackSlug : ''),
    summary: form.summary.trim(),
    cover_url: form.coverURL,
    content: form.content,
    kind: form.kind,
    tags: form.tagNames,
  }
}
