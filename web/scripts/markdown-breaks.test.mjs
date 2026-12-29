import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import ts from 'typescript'

const source = await readFile(new URL('../src/modules/editor/rehypeLineBreaks.ts', import.meta.url), 'utf8')
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } })
const { default: rehypeLineBreaks } = await import('data:text/javascript,' + encodeURIComponent(outputText))

function render(content) {
  return renderToStaticMarkup(createElement(Markdown, {
    remarkPlugins: [remarkGfm],
    rehypePlugins: [rehypeLineBreaks],
  }, content))
}

test('Milkdown blank paragraphs and consecutive breaks remain visible as line breaks', () => {
  assert.equal(render('前文\n\n<br />\n\n写道最后'), '<p>前文</p>\n<br/>\n<p>写道最后</p>')
  assert.equal(render('<br>\n<BR />'), '<br/><br/>')
  assert.equal(render('第一行<br/>下一行'), '<p>第一行<br/>下一行</p>')
  assert.match(render('|列|\n|---|\n|上<br>下|'), /<td>上<br\/>下<\/td>/)
})

test('literal examples stay literal and raw HTML cannot inject attributes', () => {
  assert.equal(render('`<br />`'), '<p><code>&lt;br /&gt;</code></p>')
  assert.equal(render('\\<br />'), '<p>&lt;br /&gt;</p>')
  assert.match(render('~~~html\n<br />\n~~~'), /&lt;br \/&gt;/)
  assert.match(render('<br onclick="alert(1)">'), /&lt;br onclick=/)
  assert.match(render('<script>alert(1)</script>'), /&lt;script&gt;/)
})
