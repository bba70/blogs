import { useEffect, useRef, useState, type FormEvent } from 'react'
import { momentImageURL, saveMoment, type Moment } from '@/api/moments'
import { Camera, X } from './blogIcons'

const maxImages = 4
const maxBytes = 5 * 1024 * 1024
const maxBody = 2000
const imageTypes = ['image/jpeg', 'image/png', 'image/gif']

export default function MomentComposer({ entry, modulePublic, onClose, onSave }: {
  entry?: Moment
  modulePublic: boolean
  onClose: () => void
  onSave: (entry: Moment) => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const urls = useRef(new Set<string>())
  const [body, setBody] = useState(entry?.body ?? '')
  const [isPublic, setIsPublic] = useState(entry?.public ?? false)
  const [kept, setKept] = useState(entry?.image_ids ?? [])
  const [files, setFiles] = useState<{ file: File; url: string }[]>([])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const length = Array.from(body.trim()).length
  const photoCount = kept.length + files.length

  useEffect(() => {
    if (!dialog.current?.open) dialog.current?.showModal()
    const previews = urls.current
    return () => previews.forEach((url) => URL.revokeObjectURL(url))
  }, [])

  function close() {
    dialog.current?.close()
    onClose()
  }

  function addPhotos(selected: File[]) {
    if (photoCount + selected.length > maxImages) {
      setError('每条动态最多添加 4 张图片。')
      return
    }
    if (selected.some((file) => !imageTypes.includes(file.type)) ||
        [...files.map(({ file }) => file), ...selected].reduce((size, file) => size + file.size, 0) > maxBytes) {
      setError('请选择 JPEG、PNG 或 GIF，本次上传合计不能超过 5 MB。')
      return
    }
    const added = selected.map((file) => {
      const url = URL.createObjectURL(file)
      urls.current.add(url)
      return { file, url }
    })
    setFiles([...files, ...added])
    setError('')
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving || length > maxBody || (length === 0 && photoCount === 0)) return
    const data = new FormData()
    data.set('body', body)
    data.set('public', String(isPublic))
    kept.forEach((id) => data.append('keep', String(id)))
    files.forEach(({ file }) => data.append('images', file))
    setSaving(true)
    setError('')
    try {
      const result = await saveMoment(entry?.id, data)
      dialog.current?.close()
      onSave(result.data)
    } catch (error) {
      setError(error instanceof Error ? error.message : '暂时无法保存动态。')
      setSaving(false)
    }
  }

  return (
    <dialog ref={dialog} className="moments-dialog" aria-labelledby="moment-composer-title" onCancel={(event) => {
      event.preventDefault()
      if (!saving) close()
    }}>
      <form onSubmit={submit} className="moments-composer">
        <div className="moments-dialog__header">
          <h2 id="moment-composer-title">{entry ? '编辑动态' : '写动态'}</h2>
          <button type="button" className="moments-icon-button" aria-label="关闭编辑" onClick={close} disabled={saving}><X size={20} aria-hidden="true" /></button>
        </div>
        <label className="sr-only" htmlFor="moment-body">动态正文</label>
        <textarea id="moment-body" rows={5} value={body} disabled={saving} placeholder="记下一件事，或者留几张照片。" onChange={(event) => setBody(event.target.value)} />
        {photoCount > 0 && <ul className="moments-composer__previews" aria-label="已添加的图片">
          {kept.map((id, index) => <li key={id}>
            <img src={momentImageURL(id)} alt="" />
            <button type="button" className="moments-icon-button" aria-label={`移除第 ${index + 1} 张图片`} disabled={saving} onClick={() => setKept(kept.filter((value) => value !== id))}><X size={16} aria-hidden="true" /></button>
          </li>)}
          {files.map(({ url }, index) => <li key={url}>
            <img src={url} alt="" />
            <button type="button" className="moments-icon-button" aria-label={`移除第 ${kept.length + index + 1} 张图片`} disabled={saving} onClick={() => {
              URL.revokeObjectURL(url)
              urls.current.delete(url)
              setFiles(files.filter((item) => item.url !== url))
            }}><X size={16} aria-hidden="true" /></button>
          </li>)}
        </ul>}
        <div className="moments-composer__tools">
          <label className="moments-button moments-file" aria-disabled={saving || photoCount === maxImages}>
            <Camera size={18} aria-hidden="true" /> 添加图片
            <input className="sr-only" type="file" multiple accept={imageTypes.join(',')} disabled={saving || photoCount === maxImages} onChange={(event) => {
              addPhotos(Array.from(event.currentTarget.files ?? []))
              event.currentTarget.value = ''
            }} />
          </label>
          <span className="moments-meta">{length} / {maxBody} 字</span>
        </div>
        <div className="moments-composer__footer">
          <label className="moments-checkbox"><input type="checkbox" checked={isPublic} disabled={saving} onChange={(event) => setIsPublic(event.target.checked)} /> 公开这条动态</label>
          <button type="submit" className="moments-button moments-button--primary" disabled={saving || length > maxBody || (length === 0 && photoCount === 0)}>{saving ? '保存中…' : entry ? '保存修改' : '发布动态'}</button>
        </div>
        {isPublic && !modulePublic && <p className="moments-meta">栏目目前未公开，开启后访客才会看到这条动态。</p>}
        {error && <p className="moments-error" role="alert">{error}</p>}
      </form>
    </dialog>
  )
}
