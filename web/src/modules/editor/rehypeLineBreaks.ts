import type { Parent, RootContent } from 'hast'

// Milkdown serializes empty paragraphs as raw <br />. Only convert bare
// breaks, leaving code, escaped text and all other HTML to react-markdown.
export default function rehypeLineBreaks() {
  return function transform(parent: Parent) {
    parent.children = parent.children.flatMap<RootContent>((node) => {
      if (node.type === 'element') transform(node)
      if (node.type !== 'raw') return node

      const tags = node.value.trim().split(/(?<=>)\s*/).filter(Boolean)
      if (!tags.every((tag) => /^<br\s*\/?>$/i.test(tag))) return node
      return tags.map(() => ({ type: 'element' as const, tagName: 'br', properties: {}, children: [] }))
    })
  }
}
