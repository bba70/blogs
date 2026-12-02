import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { confirmMarkdown, previewAssetURL, previewMarkdown } from '@/api/imports'
import { isApiError } from '@/api/client'
import type { ImportPreview } from '@/types/imports'
import MarkdownRenderer from '@/modules/editor/MarkdownRenderer'
import './AuthorTools.css'

const messages: Record<string, string> = {
  front_matter_preserved: '文件开头的元信息会作为原文保留，不会执行或改变文章状态。',
  external_images_require_confirmation: '正文包含外链图片。确认保留后，阅读时将从原站加载图片。',
  missing_or_unsafe_image: '图片缺失或路径不安全，请改用包含完整 assets 的插件 ZIP 包。',
  invalid_image_reference: '图片地址格式不正确，请修正后重新上传。',
}
export default function MarkdownImportPage() {
  const navigate = useNavigate()
  const [preview, setPreview] = useState<ImportPreview | null>(null)
  const [phase, setPhase] = useState<'idle' | 'uploading' | 'preview' | 'confirming'>('idle')
  const [error, setError] = useState('')
  const [title, setTitle] = useState('')
  const [slug, setSlug] = useState('')
  const [summary, setSummary] = useState('')
  const [tags, setTags] = useState('')
  const [acceptExternal, setAcceptExternal] = useState(false)
  const [now, setNow] = useState(() => Date.now())
  const uploadController = useRef<AbortController | null>(null)
  const key = useRef(crypto.randomUUID())
  useEffect(() => { const timer = window.setInterval(() => setNow(Date.now()), 15000); return () => { clearInterval(timer); uploadController.current?.abort() } }, [])
  const expired = preview ? Date.parse(preview.expires_at) <= now : false
  const busy = phase === 'uploading' || phase === 'confirming'
  const externalWarning = preview?.warnings.includes('external_images_require_confirmation') ?? false

  async function upload(file?: File) {
    if (!file) return
    if (!/\.(md|zip)$/i.test(file.name) || file.size > 50 * 1024 * 1024) { setError('请选择不超过 50 MiB 的 .md 或 .zip 文件。'); return }
    uploadController.current?.abort()
    const controller = new AbortController()
    uploadController.current = controller
    setError(''); setPreview(null); setPhase('uploading'); setAcceptExternal(false)
    try {
      const result = await previewMarkdown(file, controller.signal)
      if (!result) throw new Error('预检结果为空，请重新上传。')
      setPreview(result); setTitle(result.manifest.title); setSummary(result.manifest.summary || ''); setTags((result.manifest.tags || []).join(', ')); setSlug(''); key.current = crypto.randomUUID(); setPhase('preview')
    } catch (error) {
      if (controller.signal.aborted) return
      setError(error instanceof Error ? error.message : '预检失败，请重试。'); setPhase('idle')
    }
  }
  async function confirm(event: FormEvent) {
    event.preventDefault()
    if (!preview || busy || expired || preview.blocking_errors.length) return
    setError(''); setPhase('confirming')
    try {
      const result = await confirmMarkdown(preview.import_id, { preview_version: preview.preview_version, idempotency_key: key.current, title, slug, summary, tags: tags.split(/[,，]/).map(tag => tag.trim()).filter(Boolean), accept_external_images: acceptExternal })
      if (!result) throw new Error('导入结果为空，请查看导入状态后重试。')
      navigate(`/editor/${encodeURIComponent(result.slug)}`)
    } catch (error) {
      setError(isApiError(error) && error.status === 410 ? '预检已过期，请重新选择文件。' : error instanceof Error ? error.message : '确认失败，请重试。')
      setPhase('preview')
    }
  }
  const imageURL = (src: string) => {
    const asset = preview?.assets.find(asset => asset.path === src)
    if (asset && preview) return previewAssetURL(preview.import_id, asset.sha256)
    return acceptExternal && /^https:\/\//.test(src) ? src : undefined
  }
  return <main className="author-tools">
    <header className="author-tools__heading"><div><h1>导入 Markdown</h1><p>先预览，再保存为新的文章草稿。</p></div><Link to="/blog">返回文章列表</Link></header>
    <section className="author-tools__section" aria-busy={phase === 'uploading'}>
      <label className="author-tools__file"><span>选择 .md 文件或插件 ZIP 包</span><input type="file" accept=".md,.zip,text/markdown,application/zip" disabled={busy} onChange={event => void upload(event.target.files?.[0])} /></label>
      <p className="author-tools__hint">Markdown 正文最多 2 MiB，含图片的包最多 50 MiB。请将相对图片与正文一起打包。</p>
      {phase === 'uploading' && <p role="status">正在上传并校验文件…</p>}
    </section>
    {error && <p className="author-tools__error" role="alert">{error}</p>}
    {preview && <form onSubmit={event => void confirm(event)}>
      <section className="author-tools__section author-tools__form">
        <h2>草稿信息</h2>
        <label>标题<input value={title} required maxLength={255} disabled={busy} onChange={event => { setTitle(event.target.value); key.current = crypto.randomUUID() }} /></label>
        <label>文章地址（可留空）<input value={slug} maxLength={255} disabled={busy} placeholder="自动生成唯一地址" onChange={event => { setSlug(event.target.value); key.current = crypto.randomUUID() }} /></label>
        <label>摘要<textarea value={summary} maxLength={500} disabled={busy} onChange={event => { setSummary(event.target.value); key.current = crypto.randomUUID() }} /></label>
        <label>标签（逗号分隔）<input value={tags} disabled={busy} onChange={event => { setTags(event.target.value); key.current = crypto.randomUUID() }} /></label>
        {preview.source_trust === 'declared' && <p className="author-tools__hint">文件声明的文章来源尚未在线核实，不会据此覆盖或合并已有文章。</p>}
        {preview.warnings.map((warning, index) => <p key={`${warning}-${index}`} className="author-tools__hint">{messages[warning] || '该文件包含需检查的格式，请核对正文。'}</p>)}
        {preview.blocking_errors.map((problem, index) => <p key={`${problem}-${index}`} className="author-tools__error">{messages[problem] || '文件未通过预检，请修正后重新上传。'}</p>)}
        {externalWarning && <label className="author-tools__check"><input type="checkbox" checked={acceptExternal} disabled={busy} onChange={event => { setAcceptExternal(event.target.checked); key.current = crypto.randomUUID() }} />确认保留外链图片</label>}
      </section>
      <section className="author-tools__section"><h2>正文预览</h2><MarkdownRenderer content={preview.markdown} imageURL={imageURL} />
        {preview.assets.length > 0 && <details><summary>查看包内图片（{preview.assets.length}）</summary><div className="author-tools__assets">{preview.assets.map(asset => <img key={asset.sha256} src={previewAssetURL(preview.import_id, asset.sha256)} alt={asset.path} loading="lazy" />)}</div></details>}
      </section>
      <footer className="author-tools__footer"><p>{expired ? '预检已过期，请重新上传。' : '保存后可继续编辑，不会自动发表。'}</p><button className="author-tools__primary" type="submit" disabled={busy || expired || preview.blocking_errors.length > 0 || !title.trim() || (externalWarning && !acceptExternal)}>{phase === 'confirming' ? '正在创建草稿…' : '确认并打开草稿'}</button></footer>
    </form>}
  </main>
}
