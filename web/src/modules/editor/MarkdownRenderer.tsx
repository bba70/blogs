import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

export default function MarkdownRenderer({ content, imageURL }: { content: string; imageURL?: (src: string) => string | undefined }) {
  return (
    <article className="prose prose-neutral max-w-none prose-headings:tracking-tight prose-a:text-primary prose-blockquote:border-primary prose-code:text-primary prose-img:rounded-[14px]">
      <Markdown remarkPlugins={[remarkGfm]} components={imageURL ? { img: ({ src, alt }) => {
        const resolved = imageURL(src || '')
        return resolved ? <img src={resolved} alt={alt || ''} loading="lazy" /> : <span>图片待确认：{alt || '正文图片'}</span>
      } } : undefined}>{content}</Markdown>
    </article>
  )
}
