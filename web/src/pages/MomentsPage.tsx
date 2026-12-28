import { useEffect, useId, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { deleteMoment, fetchMoment, fetchMoments, resolveMomentImages, type Moment, type MomentImage } from '@/api/moments'
import ResilientImage from '@/components/ResilientImage'
import { isApiError } from '@/api/client'
import AuthorAvatar from '@/components/AuthorAvatar'
import MomentComposer from '@/components/MomentComposer'
import LoadingSpinner from '@/components/LoadingSpinner'
import RollingCount from '@/components/effects/RollingCount'
import { ArrowRight, DotsThree, Globe, Lock, Plus, X } from '@/components/blogIcons'
import { useAuthStore } from '@/stores'
import { useMomentSettings } from '@/stores/momentSettingsStore'
import './MomentsPage.css'

const zone = { timeZone: 'Asia/Shanghai' }
const dayKey = new Intl.DateTimeFormat('sv-SE', { ...zone, year: 'numeric', month: '2-digit', day: '2-digit' })
const dayLabel = new Intl.DateTimeFormat('zh-CN', { ...zone, month: 'long', day: 'numeric' })
const weekday = new Intl.DateTimeFormat('zh-CN', { ...zone, weekday: 'long' })
const hour = new Intl.DateTimeFormat('zh-CN', { ...zone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
const yearLabel = new Intl.DateTimeFormat('zh-CN', { ...zone, year: 'numeric' })

function errorText(error: unknown) {
  return error instanceof Error ? error.message : '加载动态失败，请重试。'
}

function PhotoViewer({ momentId, images, start, onClose }: { momentId: number; images: MomentImage[]; start: number; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const [index, setIndex] = useState(start)

  useEffect(() => {
    if (!ref.current?.open) ref.current?.showModal()
  }, [])

  function close() {
    ref.current?.close()
    onClose()
  }

  return (
    <dialog ref={ref} className="moments-dialog moments-lightbox" aria-label="查看动态图片" onCancel={(event) => {
      event.preventDefault()
      close()
    }} onKeyDown={(event) => {
      if (event.key === 'ArrowLeft') setIndex((current) => Math.max(0, current - 1))
      if (event.key === 'ArrowRight') setIndex((current) => Math.min(images.length - 1, current + 1))
    }}>
      <div className="moments-dialog__header">
        <span aria-live="polite">{index + 1} / {images.length}</span>
        <button className="moments-icon-button" type="button" aria-label="关闭图片" onClick={close}><X size={22} aria-hidden="true" /></button>
      </div>
      <ResilientImage
        src={images[index]?.url}
        owner={{ ownerType: 'moment', ownerId: momentId }}
        alt={`第 ${index + 1} 张动态图片`}
        variant="lightbox"
        loading="eager"
      />
      {images.length > 1 && <div className="moments-lightbox__controls">
        <button type="button" className="moments-button" disabled={index === 0} onClick={() => setIndex(index - 1)}>上一张</button>
        <button type="button" className="moments-button" disabled={index === images.length - 1} onClick={() => setIndex(index + 1)}>下一张</button>
      </div>}
    </dialog>
  )
}

const DEFAULT_PHOTO_RATIO = 4 / 3

function clampRatio(ratio: number, min = 0.65, max = 1.85) {
  return Math.min(max, Math.max(min, ratio))
}

function MomentPhotoGrid({ momentId, images, onOpen }: { momentId: number; images: MomentImage[]; onOpen: (index: number) => void }) {
  const [ratios, setRatios] = useState<Record<number, number>>({})

  function recordRatio(id: number, img: HTMLImageElement) {
    if (!img.naturalWidth || !img.naturalHeight) return
    const ratio = img.naturalWidth / img.naturalHeight
    setRatios((previous) => (previous[id] === ratio ? previous : { ...previous, [id]: ratio }))
  }

  function ratioOf(id: number, min = 0.65, max = 1.85) {
    return clampRatio(ratios[id] ?? DEFAULT_PHOTO_RATIO, min, max)
  }

  function renderTile(image: MomentImage, index: number, extraClass?: string, badge?: string) {
    return (
      <button
        type="button"
        key={image.id}
        className={`moment-photo-tile${extraClass ? ` ${extraClass}` : ''}`}
        onClick={() => onOpen(index)}
        aria-label={`查看第 ${index + 1} 张图片`}
      >
        <ResilientImage
          src={image.url}
          owner={{ ownerType: 'moment', ownerId: momentId }}
          alt=""
          variant="tile"
          loading="lazy"
          decoding="async"
          onLoad={(event) => recordRatio(image.id, event.currentTarget)}
        />
        {badge && <span className="moment-photo-tile__badge" aria-hidden="true">{badge}</span>}
      </button>
    )
  }

  if (images.length === 1) {
    const first = images[0]
    const ratio = ratios[first.id]
    const isLong = ratio !== undefined && ratio < 0.45
    const shape = isLong
      ? 'long'
      : ratio !== undefined && ratio < 0.85
        ? 'portrait'
        : ratio !== undefined && ratio <= 1.25
          ? 'square'
          : 'landscape'

    return (
      <div className={`moment-entry__photos moment-entry__photos--single moment-entry__photos--${shape}`}>
        {renderTile(first, 0, undefined, isLong ? '长图' : undefined)}
      </div>
    )
  }

  if (images.length === 2) {
    const r0 = ratioOf(images[0].id)
    const r1 = ratioOf(images[1].id)
    const sum = r0 + r1
    const style = {
      gridTemplateColumns: `${r0.toFixed(3)}fr ${r1.toFixed(3)}fr`,
      aspectRatio: sum.toFixed(3),
      maxWidth: sum < 1.65 ? '440px' : '580px',
    } as CSSProperties

    return (
      <div className="moment-entry__photos moment-entry__photos--row" style={style}>
        {renderTile(images[0], 0)}
        {renderTile(images[1], 1)}
      </div>
    )
  }

  if (images.length === 3) {
    const rawFirst = ratios[images[0].id]
    const r1 = ratioOf(images[1].id)
    const r2 = ratioOf(images[2].id)

    if (rawFirst !== undefined && rawFirst >= 1.15) {
      const topRatio = clampRatio(rawFirst, 1.3, 2.05)
      const bottomSum = r1 + r2
      return (
        <div className="moment-entry__photos moment-entry__photos--stack">
          <div className="moment-entry__photos-row" style={{ aspectRatio: topRatio.toFixed(3) }}>
            {renderTile(images[0], 0)}
          </div>
          <div
            className="moment-entry__photos-row"
            style={{
              gridTemplateColumns: `${r1.toFixed(3)}fr ${r2.toFixed(3)}fr`,
              aspectRatio: bottomSum.toFixed(3),
            }}
          >
            {renderTile(images[1], 1)}
            {renderTile(images[2], 2)}
          </div>
        </div>
      )
    }

    const r0 = ratioOf(images[0].id, 0.65, 1.15)
    const rightCombined = 1 / (1 / r1 + 1 / r2)
    const totalRatio = Math.max(1.25, r0 + rightCombined)
    return (
      <div
        className="moment-entry__photos moment-entry__photos--trio-left"
        style={{
          '--trio-cols': `${r0.toFixed(3)}fr ${rightCombined.toFixed(3)}fr`,
          '--trio-rows': `${(1 / r1).toFixed(3)}fr ${(1 / r2).toFixed(3)}fr`,
          '--trio-ratio': totalRatio.toFixed(3),
        } as CSSProperties}
      >
        {renderTile(images[0], 0)}
        {renderTile(images[1], 1)}
        {renderTile(images[2], 2)}
      </div>
    )
  }

  // 4 images (or fallback): paired justified rows
  const topR0 = ratioOf(images[0].id)
  const topR1 = ratioOf(images[1].id)
  const botR0 = ratioOf(images[2].id)
  const botR1 = ratioOf(images[3].id)

  return (
    <div className="moment-entry__photos moment-entry__photos--stack">
      <div
        className="moment-entry__photos-row"
        style={{
          gridTemplateColumns: `${topR0.toFixed(3)}fr ${topR1.toFixed(3)}fr`,
          aspectRatio: (topR0 + topR1).toFixed(3),
        }}
      >
        {renderTile(images[0], 0)}
        {renderTile(images[1], 1)}
      </div>
      <div
        className="moment-entry__photos-row"
        style={{
          gridTemplateColumns: `${botR0.toFixed(3)}fr ${botR1.toFixed(3)}fr`,
          aspectRatio: (botR0 + botR1).toFixed(3),
        }}
      >
        {renderTile(images[2], 2)}
        {renderTile(images[3], 3)}
      </div>
    </div>
  )
}

function MomentCard({ entry, owner, detail, removing, onEdit, onDelete }: {
  entry: Moment
  owner: boolean
  detail: boolean
  removing: boolean
  onEdit: () => void
  onDelete: () => void
}) {
  const [photo, setPhoto] = useState<number | null>(null)
  const images = resolveMomentImages(entry)
  const time = <time dateTime={entry.created_at}>{hour.format(new Date(entry.created_at))}</time>

  return (
    <article className="moment-entry" aria-label={`动态，${dayLabel.format(new Date(entry.created_at))} ${hour.format(new Date(entry.created_at))}`}>
      {entry.body && <p className="moment-entry__body">{entry.body}</p>}
      {images.length > 0 && <MomentPhotoGrid momentId={entry.id} images={images} onOpen={setPhoto} />}
      <footer className="moment-entry__meta">
        <div className="moment-entry__info">
          {detail ? time : <Link className="moment-entry__time" to={`/moments/${entry.id}`} aria-label={`${hour.format(new Date(entry.created_at))}，查看单条动态`}>{time}</Link>}
          {owner && (
            <span className={`moment-entry__badge${entry.public ? ' moment-entry__badge--public' : ''}`}>
              {entry.public ? <Globe size={11} aria-hidden="true" /> : <Lock size={11} aria-hidden="true" />}
              {entry.public ? '公开' : '仅自己'}
            </span>
          )}
        </div>
        {owner && (
          <div className="moment-entry__actions">
            <button type="button" disabled={removing} onClick={onEdit}>编辑</button>
            <button type="button" className="moment-entry__delete" disabled={removing} onClick={onDelete}>{removing ? '删除中…' : '删除'}</button>
          </div>
        )}
      </footer>
      {photo !== null && <PhotoViewer momentId={entry.id} images={images} start={photo} onClose={() => setPhoto(null)} />}
    </article>
  )
}

interface MomentStats {
  entries: number
  photos: number
  days: number
  hasMore: boolean
}

function MomentsSidebar({ owner, stats, children }: { owner: boolean; stats?: MomentStats; children?: ReactNode }) {
  const { isPublic, loading, error, change } = useMomentSettings()
  const settingsId = useId()
  const suffix = stats?.hasMore ? '+' : ''
  const subtitle = owner
    ? isPublic === null
      ? '生活片段与图文记录'
      : isPublic
        ? '栏目对访客可见'
        : '栏目仅作者可见'
    : '生活片段与图文记录'

  return (
    <aside className="moments-sidebar" aria-label="动态栏目">
      <div className="moments-sidebar-card">
        <header className="moments-header">
          <AuthorAvatar editable={false} className="moments-header__avatar" />
          <div className="moments-header__title">
            <h1>动态</h1>
            <p className="moments-header__subtitle">{subtitle}</p>
          </div>
          {owner && isPublic !== null && (
            <>
              <button type="button" className="moments-settings-trigger" aria-label="动态栏目设置" popoverTarget={settingsId}>
                <DotsThree size={18} aria-hidden="true" />
              </button>
              <div id={settingsId} popover="auto" role="dialog" aria-label="动态栏目设置" className="moments-settings">
                <label className="moments-checkbox">
                  <input type="checkbox" checked={isPublic} disabled={loading} aria-describedby={`${settingsId}-help`} onChange={(event) => void change(event.target.checked)} /> 向访客开放动态栏目
                </label>
                <p id={`${settingsId}-help`} className="moments-meta">只有设为公开的记录才会展示。</p>
                {error && <p className="moments-error" role="alert">{error}</p>}
              </div>
            </>
          )}
        </header>
        {children}
        {stats && (
          <dl className="moments-stats">
            <div><dt>记录</dt><dd><RollingCount value={stats.entries} />{suffix}</dd></div>
            <div><dt>相片</dt><dd><RollingCount value={stats.photos} />{suffix}</dd></div>
            <div><dt>天数</dt><dd><RollingCount value={stats.days} />{suffix}</dd></div>
          </dl>
        )}
      </div>
    </aside>
  )
}

function Timeline({ id, owner, publicPage }: { id?: string; owner: boolean; publicPage: boolean }) {
  const navigate = useNavigate()
  const [entries, setEntries] = useState<Moment[]>([])
  const [next, setNext] = useState(0)
  const [loading, setLoading] = useState(true)
  const [more, setMore] = useState(false)
  const [error, setError] = useState('')
  const [missing, setMissing] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [composer, setComposer] = useState<Moment | 'new' | null>(null)
  const [removing, setRemoving] = useState<number | null>(null)
  const [actionError, setActionError] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    async function load() {
      try {
        if (id) {
          const { data } = await fetchMoment(id, controller.signal)
          setEntries([data])
        } else {
          const { data } = await fetchMoments(0, controller.signal)
          setEntries(data.entries)
          setNext(data.next_before)
        }
      } catch (error) {
        if (controller.signal.aborted) return
        if (isApiError(error) && error.status === 404) setMissing(true)
        else setError(errorText(error))
      } finally {
        if (!controller.signal.aborted) setLoading(false)
      }
    }
    void load()
    return () => controller.abort()
  }, [attempt, id])

  async function loadOlder() {
    if (more || !next) return
    setMore(true)
    setActionError('')
    try {
      const { data } = await fetchMoments(next)
      setEntries((previous) => [...previous, ...data.entries])
      setNext(data.next_before)
    } catch (error) {
      setActionError(errorText(error))
    } finally {
      setMore(false)
    }
  }

  async function remove(entry: Moment) {
    if (removing || !window.confirm('确定删除这条动态和它的图片吗？')) return
    setRemoving(entry.id)
    setActionError('')
    try {
      await deleteMoment(entry.id)
      if (id) navigate('/moments', { replace: true })
      else setEntries((previous) => previous.filter((item) => item.id !== entry.id))
    } catch (error) {
      setActionError(errorText(error))
    } finally {
      setRemoving(null)
    }
  }

  function saved(entry: Moment) {
    setEntries((previous) => previous.some((item) => item.id === entry.id)
      ? previous.map((item) => item.id === entry.id ? entry : item)
      : [entry, ...previous])
    setComposer(null)
  }

  const days = new Map<string, Moment[]>()
  for (const entry of entries) {
    const key = dayKey.format(new Date(entry.created_at))
    const day = days.get(key)
    if (day) day.push(entry)
    else days.set(key, [entry])
  }

  const photoCount = entries.reduce((sum, entry) => sum + resolveMomentImages(entry).length, 0)
  const stats: MomentStats | undefined = !loading && !error && !missing && !id
    ? { entries: entries.length, photos: photoCount, days: days.size, hasMore: next > 0 }
    : undefined

  return (
    <>
      <MomentsSidebar owner={owner} stats={stats}>
        {id ? <Link to="/moments" className="moments-back">返回全部动态</Link> : owner && (
          <button className="moments-button moments-button--primary moments-write" type="button" disabled={loading || Boolean(error)} onClick={() => setComposer('new')}><Plus size={15} aria-hidden="true" /> 写动态</button>
        )}
      </MomentsSidebar>
      <section className="moments-feed" aria-label="动态时间线" aria-busy={loading || more}>
        {loading && <div className="moments-state" role="status" aria-label="正在加载动态"><LoadingSpinner /></div>}
        {error && <div className="moments-state" role="alert"><p>{error}</p><button type="button" className="moments-button" onClick={() => { setLoading(true); setError(''); setAttempt(attempt + 1) }}>重试</button></div>}
        {missing && <div className="moments-state"><p>这条动态不存在或未公开。</p></div>}
        {!loading && !error && !missing && entries.length === 0 && <div className="moments-state"><p>{owner ? '还没有动态，随手记下一件事吧。' : '还没有公开动态。'}</p></div>}
          {[...days].map(([key, day], index) => {
          const date = new Date(day[0].created_at)
          return (
            <section key={key} className="moments-day" aria-labelledby={`day-${key}`}>
              <h2 id={`day-${key}`} className="moments-day__date">
                <span className="section-accent-bar" aria-hidden="true" />
                <time dateTime={key}>{dayLabel.format(date)}</time>
                <span>{yearLabel.format(date)} · {weekday.format(date)}</span>
              </h2>
              <div className={index === 0 ? 'moments-day__entries reading-sequence' : 'moments-day__entries'}>
                {day.map((entry) => <MomentCard key={entry.id} entry={entry} owner={owner} detail={Boolean(id)} removing={removing === entry.id}
                  onEdit={() => setComposer(entry)} onDelete={() => void remove(entry)} />)}
              </div>
            </section>
          )
        })}
        {actionError && <p className="moments-error" role="alert">{actionError}</p>}
        {next > 0 && <div className="moments-more"><button type="button" className="moments-button" disabled={more} onClick={() => void loadOlder()}>{more ? '加载中…' : '查看更早的动态'}<ArrowRight size={15} aria-hidden="true" /></button></div>}
      </section>
      {composer && <MomentComposer entry={composer === 'new' ? undefined : composer} modulePublic={publicPage} onClose={() => setComposer(null)} onSave={saved} />}
    </>
  )
}

export default function MomentsPage() {
  const { id } = useParams()
  const { authenticated, initialized } = useAuthStore()
  const { isPublic, error, load } = useMomentSettings()

  useEffect(() => { window.scrollTo({ top: 0, behavior: 'instant' }) }, [id])

  return (
    <div className="moments-shell">
      <div className="moments-page">
        {initialized && isPublic !== null && (authenticated || isPublic) ? (
          <Timeline key={`${authenticated}:${id ?? ''}`} id={id} owner={authenticated} publicPage={isPublic} />
        ) : (
          <>
            <MomentsSidebar owner={false} />
            <div className="moments-feed">
              {!initialized || (isPublic === null && !error) ? <div className="moments-state" role="status" aria-label="正在加载动态"><LoadingSpinner /></div>
                : isPublic === null ? <div className="moments-state" role="alert"><p>{error}</p><button type="button" className="moments-button" onClick={() => void load()}>重试</button></div>
                  : <div className="moments-state"><p>动态栏目暂未开放。</p></div>}
            </div>
          </>
        )}
      </div>
    </div>
  )
}
