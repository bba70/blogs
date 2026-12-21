import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import ResilientImage from '@/components/ResilientImage'
import type { ImageOwnerContext } from '@/utils/imageUrl'

interface ImageNode {
  type: string
  tagName?: string
  children?: ImageNode[]
}

// Select from parsed Markdown so code examples, escaped syntax and reference
// images behave the same way as the article renderer.
function firstImageOnly() {
  return (tree: { children: ImageNode[] }) => {
    function findImage(node: ImageNode): ImageNode | undefined {
      if (node.type === 'element' && node.tagName === 'img') return node
      for (const child of node.children ?? []) {
        const image = findImage(child)
        if (image) return image
      }
    }
    const image = findImage({ type: 'root', children: tree.children })
    tree.children = image ? [image] : []
  }
}

function CoverImage({ src, owner }: { src?: string; owner?: ImageOwnerContext }) {
  if (!src?.trim()) return null
  return (
    <ResilientImage
      src={src}
      owner={owner}
      alt=""
      variant="cover"
      width={150}
      height={100}
      loading="lazy"
      decoding="async"
      fallback={null}
    />
  )
}

export default function ArchiveCover({ content, coverURL, owner }: { content: string; coverURL?: string; owner?: ImageOwnerContext }) {
  return (
    <div className="archive-entry__cover">
      {coverURL ? <CoverImage key={coverURL} src={coverURL} owner={owner} /> : <Markdown
        skipHtml
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[firstImageOnly]}
        components={{ img: ({ src }) => <CoverImage key={src} src={src} owner={owner} /> }}
      >
        {content}
      </Markdown>}
    </div>
  )
}
