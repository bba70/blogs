import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { fetchPost } from '@/api'
import type { Post, PostKind } from '@/types'
import ErrorMessage from '@/components/ErrorMessage'
import LoadingSpinner from '@/components/LoadingSpinner'
import AuthorAvatar from '@/components/AuthorAvatar'
import MilkdownEditor, { type EditorHeading } from './MilkdownEditor'
import useDraftSave from './useDraftSave'
import { openPreview } from './preview'
import TagSelector from './TagSelector'
import CoverUploader from './CoverUploader'
import './EditorPage.css'

function generateSlug(title: string): string {
  return title
    .toLowerCase()
    .replace(/\s+/g, '-')
    .replace(/[^a-z0-9一-鿿-]/g, '')
    .slice(0, 100)
}

function countCharacters(content: string) {
  return content.replace(/\s/g, '').length
}

export default function EditorPage({ editorKey }: { editorKey: string }) {
  const { slug } = useParams()
  // 保存后地址可能改变，只在打开另一篇稿件时重新加载。
  const [initialSlug] = useState(slug)
  const [post, setPost] = useState<Post | null>(null)
  const [loadError, setLoadError] = useState(false)
  const [searchParams] = useSearchParams()

  useEffect(() => {
    if (!initialSlug) return
    let active = true
    fetchPost(initialSlug).then(
      ({ data }) => { if (active) setPost(data) },
      () => { if (active) setLoadError(true) },
    )
    return () => { active = false }
  }, [initialSlug])

  if (loadError) return <ErrorMessage message="稿件加载失败，请重试。" onRetry={() => window.location.reload()} />
  if (initialSlug && !post) return <LoadingSpinner />
  const kind = searchParams.get('kind') === 'essay' ? 'essay' : 'article'
  return <EditorWorkspace post={post} kind={kind} editorKey={editorKey} />
}

function EditorWorkspace({ post, kind, editorKey }: { post: Post | null; kind: PostKind; editorKey: string }) {
  const {
    formState, setFormState, editorRef, setCoverUploading, snapshot, savePost,
    canSave, canPublish, saving, failure, status, statusText, isEdit,
  } = useDraftSave(post, kind, editorKey)
  const [previewError, setPreviewError] = useState(false)
  const [headings, setHeadings] = useState<EditorHeading[]>([])
  const contentRef = useRef<HTMLDivElement>(null)

  const isEssay = formState.kind === 'essay'
  const contentLabel = isEssay ? '随笔' : '文章'
  const listPath = isEssay ? '/essays' : '/blog'
  const characterCount = useMemo(() => countCharacters(formState.content), [formState.content])
  const outline = useMemo(() => {
    const stack: { level: number; number: number }[] = []
    return headings.map((heading, index) => {
      let number = 1
      while (stack.length && stack[stack.length - 1].level >= heading.level) {
        const previous = stack.pop()!
        if (previous.level === heading.level) number = previous.number + 1
      }
      stack.push({ level: heading.level, number })
      return { ...heading, index, depth: stack.length - 1, number: stack.map((item) => item.number).join('.') }
    })
  }, [headings])

  const setContent = useCallback((content: string) => {
    setFormState((previous) => ({ ...previous, content }))
  }, [setFormState])

  const setTagNames = useCallback((tagNames: string[]) => {
    setFormState((previous) => ({ ...previous, tagNames }))
  }, [setFormState])

  function handleTitleChange(title: string) {
    setFormState((previous) => ({
      ...previous,
      title,
      postSlug: previous.autoSlug ? generateSlug(title) : previous.postSlug,
    }))
  }

  function selectKind(kind: PostKind) {
    setFormState((previous) => ({
      ...previous,
      kind,
    }))
  }

  function handlePreview() {
    setPreviewError(!openPreview(snapshot()))
  }

  function focusHeading(index: number) {
    const heading = contentRef.current?.querySelectorAll<HTMLElement>('h1, h2, h3, h4, h5, h6')[index]
    if (!heading) return
    heading.scrollIntoView({ behavior: 'smooth', block: 'center' })
  }

  return (
    <div className="editor-workspace">
      <div className="editor-commandbar">
        <div className="editor-commandbar__inner">
          <div className="editor-commandbar__identity">
            <Link to={listPath} aria-label={`返回${contentLabel}列表`}>←</Link>
            <div>
              <strong>创作台</strong>
              <span>{isEdit ? '编辑' : '新建'}{contentLabel}</span>
            </div>
          </div>
          <div className="editor-commandbar__status" role="status" aria-label="发布状态">
            <span className={`editor-status-dot editor-status-dot--${status}`} aria-hidden="true" />
            <span>{statusText}</span>
            <span className="editor-commandbar__visibility">{status === 'published' && post?.kind === 'article' ? '公开可见' : '仅自己可见'}</span>
          </div>
          <div className="editor-commandbar__tools" aria-label="写作提示">
            <span>支持 Markdown</span>
            <span>{characterCount} 字</span>
          </div>
        </div>
      </div>

      {failure && (
        <div className="editor-error" role="alert">
          {failure.message}
          {failure.login && <a href="/login" target="_blank" rel="noopener noreferrer">重新登录</a>}
        </div>
      )}
      {previewError && <div className="editor-error" role="alert">预览打开失败，请允许浏览器打开新标签页后重试。</div>}

      <form onSubmit={(event) => event.preventDefault()} className="editor-workspace__layout" inert={saving === 'published'}>
        <aside className="editor-outline" aria-label="文章结构">
          <section className="editor-outline__card">
            <div className="editor-outline__author">
              <AuthorAvatar className="editor-outline__avatar" editable={false} />
              <div><strong>bba70</strong><span>个人博客</span></div>
            </div>
            <CoverUploader
              value={formState.coverURL}
              onChange={(coverURL) => setFormState((previous) => ({ ...previous, coverURL }))}
              onBusyChange={setCoverUploading}
            />
            <nav className="editor-outline__nav" aria-label="正文目录">
              <div className="editor-outline__label"><strong>文章目录</strong><span>自动识别标题</span></div>
              <div className="editor-outline__article">
                <strong>{formState.title.trim() || `未命名${contentLabel}`}</strong>
              </div>
              {outline.length ? (
                <ol className="editor-outline__list">
                  {outline.map((heading) => (
                    <li key={heading.index}>
                      <button type="button" style={{ paddingLeft: `${12 + heading.depth * 12}px` }} onClick={() => focusHeading(heading.index)}>
                        <span className="editor-outline__number">{heading.number}</span>
                        <span className="editor-outline__text">{heading.text.trim() || '未命名章节'}</span>
                      </button>
                    </li>
                  ))}
                </ol>
              ) : (
                <p className="editor-outline__empty">为正文添加标题，即可自动生成层级目录。可使用工具栏的标题格式，或输入 #、##、### 后按空格。</p>
              )}
            </nav>
          </section>
          {isEdit ? (
            <Link className="editor-outline__new" to={isEssay ? '/editor?kind=essay' : '/editor'}><span aria-hidden="true">＋</span> 新建{contentLabel}</Link>
          ) : (
            <p className="editor-outline__hint">目录会随正文标题更新，点击章节可定位内容。</p>
          )}
        </aside>

        <main className="editor-paper">
          <div className="editor-paper__heading">
            <label className="sr-only" htmlFor="editor-title">文章标题</label>
            <div className="editor-title-row">
              <input
                id="editor-title"
                type="text"
                value={formState.title}
                maxLength={80}
                onChange={(event) => handleTitleChange(event.target.value)}
                placeholder="请在这里输入标题"
              />
              <span>{formState.title.length}/80</span>
            </div>
            <label className="sr-only" htmlFor="editor-summary">文章摘要</label>
            <textarea
              id="editor-summary"
              value={formState.summary}
              onChange={(event) => setFormState({ ...formState, summary: event.target.value })}
              rows={2}
              maxLength={180}
              placeholder={isEssay ? '为这段记录留一句简短说明（可选）' : '写一段简短摘要，帮助读者了解文章内容（可选）'}
            />
          </div>

          <div ref={contentRef} className="editor-paper__body">
            <MilkdownEditor
              editorRef={editorRef}
              initialContent={formState.content}
              onChange={setContent}
              onHeadingsChange={setHeadings}
            />
          </div>

          <footer className="editor-paper__footer">
            <div>
              <strong>正文 {characterCount} 字</strong>
              <span>{status === 'published' ? '已发布内容需手动保存' : '每分钟自动保存草稿'}</span>
            </div>
            <div className="editor-paper__actions">
              <button type="button" className="editor-button editor-button--quiet" onClick={() => void savePost('draft')} disabled={!canSave}>
                {saving === 'draft' ? '保存中…' : status === 'published' ? '转为草稿' : '保存草稿'}
              </button>
              <button type="button" className="editor-button editor-button--outline" onClick={handlePreview} title="在新标签页预览">
                预览<span className="sr-only">（在新标签页打开）</span>
              </button>
              <button type="button" className="editor-button editor-button--primary" onClick={() => void savePost('published')} disabled={!canPublish}>
                {saving === 'published' ? '发布中…' : status === 'published' ? '更新发布' : '发布'}
              </button>
            </div>
          </footer>
        </main>

        <aside className="editor-settings" aria-label="文章设置">
          <details open className="editor-settings__panel">
            <summary><span>文章设置</span><span aria-hidden="true">⌄</span></summary>
            <div className="editor-settings__content">
              <div className="editor-setting-field">
                <div className="editor-setting-field__label">
                  <label htmlFor="editor-slug">访问地址</label>
                  <button
                    type="button"
                    onClick={() => setFormState((previous) => ({ ...previous, autoSlug: !previous.autoSlug }))}
                  >
                    {formState.autoSlug ? '自动生成' : '手动编辑'}
                  </button>
                </div>
                <div className="editor-slug-input">
                  <span>/posts/</span>
                  <input
                    id="editor-slug"
                    type="text"
                    value={formState.postSlug}
                    onChange={(event) => setFormState({ ...formState, postSlug: event.target.value })}
                    disabled={formState.autoSlug}
                    placeholder="article-slug"
                  />
                </div>
              </div>

              <div className="editor-setting-field">
                <TagSelector selectedTags={formState.tagNames} onChange={setTagNames} />
              </div>

              <div className="editor-setting-field">
                <span className="editor-setting-field__title">内容类型</span>
                <div className="editor-setting-choices">
                  <button
                    type="button"
                    aria-pressed={formState.kind === 'article'}
                    onClick={() => selectKind('article')}
                  >
                    文章
                  </button>
                  <button
                    type="button"
                    aria-pressed={formState.kind === 'essay'}
                    onClick={() => selectKind('essay')}
                  >
                    随笔
                  </button>
                </div>
              </div>

            </div>
          </details>

          <section className="editor-settings__tip">
            <span aria-hidden="true">✦</span>
            <div><strong>写作提示</strong><p>{isEssay ? '不必急着得出结论，先把此刻的想法记下来。' : '清晰的标题和摘要，能让文章更容易被理解。'}</p></div>
          </section>
        </aside>
      </form>
    </div>
  )
}
