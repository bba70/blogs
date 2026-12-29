import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'

const source = await readFile(new URL('../src/modules/editor/draft.ts', import.meta.url), 'utf8')
const code = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText
const draft = {}
vm.runInNewContext(code, { exports: draft })

test('empty pages are skipped but title-only and untitled drafts can be saved', () => {
  const empty = draft.initialValues(null, 'essay')
  assert.equal(draft.hasDraftContent({ ...empty, content: '  \n' }), false)
  assert.equal(draft.hasDraftContent({ ...empty, title: '想法' }), true)
  const writing = { ...empty, content: '第一段' }
  assert.equal(draft.hasDraftContent(writing), true)
  const payload = draft.draftContent(writing, 'draft-first')
  assert.equal(payload.title, '未命名随笔')
  assert.equal(payload.slug, 'draft-first')
  assert.equal(payload.content, '第一段')
  assert.equal(writing.title, '')
})

test('only changes to persisted fields trigger autosave', () => {
  const initial = draft.initialValues({
    title: '草稿', slug: 'original', summary: '', cover_url: '', kind: 'article',
    content: '原始正文', tags: ['写作'],
  }, 'essay')
  assert.equal(draft.hasChanges({ ...initial, tagNames: ['写作'], autoSlug: true }, initial), false)
  for (const change of [
    { content: '正文改动' }, { title: '新标题' }, { postSlug: 'new' }, { summary: '摘要' },
    { coverURL: '/api/v1/media/image' }, { kind: 'essay' }, { tagNames: ['改名'] }, { tagNames: [] },
  ]) {
    assert.equal(draft.hasChanges({ ...initial, ...change }, initial), true)
  }
  const renamed = draft.draftContent({ ...initial, title: '新标题' }, 'fallback')
  assert.equal(renamed.slug, 'original')
  assert.equal(renamed.kind, 'article')
})
