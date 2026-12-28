import { useRef, useEffect, useImperativeHandle, type Ref } from 'react'
import { useEditor, Milkdown, MilkdownProvider } from '@milkdown/react'
import { Crepe } from '@milkdown/crepe'
import { editorViewCtx } from '@milkdown/kit/core'
import type { Node } from '@milkdown/kit/prose/model'
import { getMarkdown } from '@milkdown/kit/utils'
import { uploadImage } from '@/api/media'
import { editorImageFallback, editorImageURL, isDirectPasteImageURL, normalizeExternalImageURL } from '@/utils/imageUrl'
import '@milkdown/crepe/theme/common/style.css'
import '@milkdown/crepe/theme/classic.css'
import './MilkdownEditor.css'

const toolbarLabels: Record<string, string> = {
  bold: '加粗',
  italic: '斜体',
  strikethrough: '删除线',
  code: '行内代码',
  'bullet-list': '无序列表',
  'ordered-list': '有序列表',
  'task-list': '任务列表',
  link: '插入链接',
  image: '插入图片',
  table: '插入表格',
  'code-block': '代码块',
  math: '数学公式',
  quote: '引用',
  hr: '分隔线',
}

export interface EditorHeading {
  text: string
  level: number
}

function collectHeadings(doc: Node): EditorHeading[] {
  const headings: EditorHeading[] = []
  doc.descendants((node) => {
    if (node.type.name === 'heading') {
      headings.push({ text: node.textContent, level: Number(node.attrs.level) })
    }
  })
  return headings
}

function enforceNoReferrerImages(root: HTMLElement) {
  root.querySelectorAll<HTMLImageElement>('img').forEach((img) => {
    if (img.referrerPolicy !== 'no-referrer') {
      img.referrerPolicy = 'no-referrer'
    }
  })
}

const localPreview = ['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname)

function watchPreviewImages(root: HTMLElement) {
  const selector = '.milkdown-image-block .image-wrapper > img[src], img.image-inline[src]'
  const pending = new Map<HTMLImageElement, number>()
  function cancel(img: HTMLImageElement) {
    window.clearTimeout(pending.get(img))
    pending.delete(img)
  }
  function retry(img: HTMLImageElement) {
    cancel(img)
    const next = editorImageFallback(img.getAttribute('src'), localPreview)
    if (!next) {
      img.dataset.previewFailed = 'true'
      return
    }
    // Only change the display URL. Keep Milkdown's document and undo history intact.
    img.referrerPolicy = 'no-referrer'
    img.src = next
  }
  function settled(event: Event) {
    const img = event.target
    if (!(img instanceof HTMLImageElement) || !img.matches(selector)) return
    if (event.type === 'error') retry(img)
    else {
      cancel(img)
      delete img.dataset.previewFailed
    }
  }
  function refresh() {
    enforceNoReferrerImages(root)
    for (const img of pending.keys()) {
      if (!root.contains(img)) cancel(img)
    }
    root.querySelectorAll<HTMLImageElement>(selector).forEach(img => {
      if (img.dataset.previewFailed || !img.getAttribute('src')) return
      if (img.complete) {
        if (!img.naturalWidth) retry(img)
        return
      }
      if (pending.has(img)) return
      // Switch promptly when another route is available, in either order.
      const timeout = editorImageFallback(img.getAttribute('src'), localPreview) ? 3500 : 15000
      pending.set(img, window.setTimeout(() => {
        cancel(img)
        if (root.contains(img) && !img.naturalWidth) retry(img)
      }, timeout))
    })
  }
  // Image errors do not bubble. Capture both Milkdown block and inline images.
  root.addEventListener('error', settled, true)
  root.addEventListener('load', settled, true)
  const observer = new MutationObserver(records => {
    for (const record of records) {
      if (record.type === 'attributes' && record.target instanceof HTMLImageElement) {
        cancel(record.target)
        delete record.target.dataset.previewFailed
      }
    }
    refresh()
  })
  observer.observe(root, { childList: true, subtree: true, attributeFilter: ['src'] })
  refresh()
  return () => {
    observer.disconnect()
    root.removeEventListener('error', settled, true)
    root.removeEventListener('load', settled, true)
    pending.forEach(timer => window.clearTimeout(timer))
    pending.clear()
  }
}

export interface MilkdownEditorHandle {
  getMarkdown: () => string | undefined
}

interface MilkdownEditorProps {
  initialContent?: string
  onChange?: (markdown: string) => void
  editorRef?: Ref<MilkdownEditorHandle>
  onHeadingsChange?: (headings: EditorHeading[]) => void
}

function MilkdownInner({ initialContent, onChange, editorRef, onHeadingsChange }: MilkdownEditorProps) {
  const onChangeRef = useRef(onChange)
  const onHeadingsChangeRef = useRef(onHeadingsChange)
  const initialContentRef = useRef(initialContent ?? '')
  const initialDoc = useRef<Node | null>(null)
  const cleanupRef = useRef<(() => void) | null>(null)

  useEffect(() => {
    onChangeRef.current = onChange
    onHeadingsChangeRef.current = onHeadingsChange
  }, [onChange, onHeadingsChange])

  useEffect(() => () => {
    cleanupRef.current?.()
    cleanupRef.current = null
  }, [])

  const { get } = useEditor((root) => {
    let buttonLabels: string[] = []
    const crepe = new Crepe({
      root,
      defaultValue: initialContentRef.current,
      features: {
        [Crepe.Feature.TopBar]: true,
        [Crepe.Feature.Toolbar]: false,
      },
      featureConfigs: {
        [Crepe.Feature.Placeholder]: {
          text: '从这里开始写正文… 可直接粘贴图片或 Google Drive 链接',
          mode: 'block',
        },
        [Crepe.Feature.ImageBlock]: {
          proxyDomURL: (url) => editorImageURL(url, localPreview),
          onUpload: async (file) => (await uploadImage(file)).data.url,
          blockUploadPlaceholderText: '粘贴图片链接或 Google Drive 分享链接',
          blockUploadButton: '上传本地图片',
          blockConfirmButton: '确认',
          blockCaptionPlaceholderText: '输入图片说明（可选）',
          inlineUploadPlaceholderText: '粘贴图片链接或 Google Drive 链接',
          inlineUploadButton: '上传',
          inlineConfirmButton: '确认',
        },
        [Crepe.Feature.TopBar]: {
          buildTopBar: (builder) => {
            buttonLabels = builder.build().flatMap((group) => group.items
              .filter((item) => !item.selector && item.onRun)
              .map((item) => toolbarLabels[item.key] ?? item.key))
          },
          headingOptions: [
            { label: '正文', level: null },
            { label: '标题 1', level: 1 },
            { label: '标题 2', level: 2 },
            { label: '标题 3', level: 3 },
          ],
        },
      },
    })
    crepe.on((api) => {
      api.mounted((ctx) => {
        // Crepe's top bar has no label API; name the buttons in its built order.
        root.querySelectorAll<HTMLButtonElement>('.top-bar-item').forEach((button, index) => {
          const label = buttonLabels[index]
          if (!label) return
          button.title = label
          button.setAttribute('aria-label', label)
        })
        const headingButton = root.querySelector<HTMLButtonElement>('.top-bar-heading-button')
        if (headingButton) {
          headingButton.title = '正文与标题样式'
          headingButton.setAttribute('aria-label', '正文与标题样式')
        }
        cleanupRef.current?.()
        const stopWatching = watchPreviewImages(root)
        // Apply Crepe's trailing paragraph before recording the untouched document.
        // A metadata-only save must preserve the original Markdown byte for byte.
        const view = ctx.get(editorViewCtx)
        view.dispatch(view.state.tr.setMeta('addToHistory', false))
        initialDoc.current = view.state.doc
        onHeadingsChangeRef.current?.(collectHeadings(view.state.doc))

        const handlePaste = (event: ClipboardEvent) => {
          if (event.clipboardData?.files && event.clipboardData.files.length > 0) return
          const target = event.target
          if (target instanceof HTMLElement && ['INPUT', 'TEXTAREA'].includes(target.tagName)) return
          const text = event.clipboardData?.getData('text/plain')?.trim() ?? ''
          if (!isDirectPasteImageURL(text)) return
          const normalized = normalizeExternalImageURL(text)
          if (!normalized) return

          if (view.state.selection.$from.parent.type.spec.code) return
          const imageBlockType = view.state.schema.nodes['image-block']
          const imageType = view.state.schema.nodes.image
          const node = imageBlockType
            ? imageBlockType.create({ src: normalized })
            : imageType?.create({ src: normalized, alt: '' })
          if (!node) return

          event.preventDefault()
          event.stopPropagation()
          view.dispatch(view.state.tr.replaceSelectionWith(node).scrollIntoView())
        }

        root.addEventListener('paste', handlePaste, true)
        cleanupRef.current = () => {
          stopWatching()
          root.removeEventListener('paste', handlePaste, true)
        }
      })
      api.updated((_ctx, doc) => {
        enforceNoReferrerImages(root)
        onHeadingsChangeRef.current?.(collectHeadings(doc))
      })
      api.markdownUpdated((ctx, markdown) => {
        const unchanged = initialDoc.current?.eq(ctx.get(editorViewCtx).state.doc)
        onChangeRef.current?.(unchanged ? initialContentRef.current : markdown)
      })
    })
    return crepe
  }, [])

  // The change listener is debounced; saving/previewing must read the current document.
  useImperativeHandle(editorRef, () => ({
    getMarkdown: () => get()?.action((ctx) => (
      initialDoc.current?.eq(ctx.get(editorViewCtx).state.doc) ? initialContentRef.current : getMarkdown()(ctx)
    )),
  }), [get])

  return <Milkdown />
}

export default function MilkdownEditor(props: MilkdownEditorProps) {
  return (
    <MilkdownProvider>
      <div className="blog-editor">
        <MilkdownInner {...props} />
      </div>
    </MilkdownProvider>
  )
}
