import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { getNotionResults, type NotionResults } from '@/api/notion'
import './AuthorTools.css'

const statusLabel = { pending: '处理中', done: '已同步', failed: '失败' }

export default function NotionSyncPage() {
  const [data, setData] = useState<NotionResults>()
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    getNotionResults(controller.signal).then(result => {
      if (!controller.signal.aborted) setData(result)
    }).catch(() => {
      if (!controller.signal.aborted) setError('暂时无法读取同步记录，请刷新重试。')
    })
    return () => controller.abort()
  }, [refresh])

  return <main className="author-tools">
    <header className="author-tools__heading"><div><h1>Notion 同步</h1><p>最近 100 条投稿记录</p></div>
      <button className="author-tools__primary" onClick={() => { setError(''); setRefresh(value => value + 1) }}>刷新记录</button>
    </header>
    {error && <p className="author-tools__error" role="alert">{error}</p>}
    {!data && !error && <p role="status">正在读取同步记录…</p>}
    {data && <>
      {!data.enabled && <p>尚未配置 Notion 连接。</p>}
      {data.enabled && !data.last_poll.startsWith('0001-') && <p>上次检查于 {new Date(data.last_poll).toLocaleString()}</p>}
      {data.problem && <p className="author-tools__error" role="alert">{data.problem}</p>}
      {data.records.length === 0 && <p>暂无已识别的提交。</p>}
      {data.records.map(item => <article className="author-tools__section" key={item.page + '/' + item.revision}>
        <h2>{item.title || '未命名稿件'}</h2>
        <p>第 {item.revision} 次提交 · {statusLabel[item.status]} · {new Date(item.updated_at).toLocaleString()}</p>
        {item.detail && <p className="author-tools__error">{item.detail}</p>}
        {item.slug && <Link to={'/editor/' + encodeURIComponent(item.slug)}>打开博文</Link>}
      </article>)}
    </>}
  </main>
}
