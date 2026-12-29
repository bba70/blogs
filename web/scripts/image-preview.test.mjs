import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'
import ts from 'typescript'

const source = await readFile(new URL('../src/utils/imageUrl.ts', import.meta.url), 'utf8')
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } })
const { resolveImageURL, previewDirectFallback, editorImageURL, editorImageFallback } = await import('data:text/javascript,' + encodeURIComponent(outputText))

test('loopback tries the thumbnail first and proxy once, production keeps proxy first', () => {
  const original = 'https://drive.google.com/file/d/abcdefghijk/view'
  const thumbnail = 'https://drive.google.com/thumbnail?id=abcdefghijk&sz=w1600'
  const first = editorImageURL(original, true)
  assert.equal(first, thumbnail)
  assert.equal(editorImageURL(thumbnail, true), first)
  const proxy = editorImageFallback(thumbnail, true)
  assert.equal(proxy, editorImageURL(thumbnail, false))
  assert.match(proxy, /^\/api\/v1\/media\/preview-proxy\?/)
  assert.equal(editorImageFallback(proxy, true), null)
  assert.equal(editorImageFallback(proxy, false), thumbnail)
  assert.equal(editorImageFallback(thumbnail, false), null)
})

test('direct previews preserve resource keys, private routes and ordinary images', () => {
  const keyed = editorImageURL('https://drive.google.com/open?id=abcdefghijk&resourcekey=a%2Bb', true)
  assert.equal(keyed, 'https://drive.google.com/thumbnail?id=abcdefghijk&sz=w1600&resourcekey=a%2Bb')
  assert.equal(previewDirectFallback(editorImageFallback(keyed, true)), keyed)
  for (const url of ['/api/v1/media/private/123', 'https://example.com/file.png']) {
    assert.equal(editorImageURL(url, true), url)
    assert.equal(editorImageFallback(url, true), null)
  }
})

test('editor retries Drive previews directly once and retains resource keys', () => {
  const original = 'https://drive.google.com/file/d/abcdefghijk/view?resourcekey=a%2Bb'
  const proxy = resolveImageURL(original, { ownerType: 'preview' })
  const direct = previewDirectFallback(proxy)
  assert.equal(direct, 'https://drive.google.com/thumbnail?id=abcdefghijk&sz=w1600&resourcekey=a%2Bb')
  assert.equal(previewDirectFallback(direct), null)
  assert.equal(previewDirectFallback(resolveImageURL(direct, { ownerType: 'preview' })), direct)
})

test('private media and untrusted URLs cannot trigger a direct retry', () => {
  for (const src of [null, '/api/v1/media/private/1?src=https://drive.google.com/open?id=abcdefghijk',
    '/api/v1/media/preview-proxy?src=https://example.com/file.jpg',
    '/api/v1/media/preview-proxy?src=javascript:alert(1)', '/uploads/file.png']) {
    assert.equal(previewDirectFallback(src), null)
  }
})
