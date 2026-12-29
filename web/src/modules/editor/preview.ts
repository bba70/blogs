import { draftContent, type EditorValues } from './draft'

export type Preview = ReturnType<typeof draftContent>
export const previewKey = 'editor-preview'

export function openPreview(values: EditorValues) {
  const tab = window.open('', '_blank')
  if (!tab) return false
  try {
    // 只把快照交给新标签页，不经过 URL、原标签页存储或文章写接口。
    tab.opener = null
    tab.sessionStorage.setItem(previewKey, JSON.stringify(draftContent(values, 'preview')))
    tab.location.replace('/preview')
    return true
  } catch {
    tab.close()
    return false
  }
}

export function readPreview(): Preview | null {
  try {
    const raw = sessionStorage.getItem(previewKey)
    return raw ? JSON.parse(raw) : null
  } catch {
    return null
  }
}
