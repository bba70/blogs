// Authenticated local acceptance test: existing .env credentials are kept in
// memory only. Never print request headers, cookies, passwords or raw errors.
import { parseArgs } from 'node:util';
import { readFile, writeFile } from 'node:fs/promises';
import { resolve, dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createHash } from 'node:crypto';

const root = dirname(fileURLToPath(import.meta.url));
const { values } = parseArgs({ options: { file: { type: 'string' }, api: { type: 'string', default: 'http://localhost:8080' }, origin: { type: 'string', default: 'http://localhost:5173' } } });
const api = new URL(values.api);
if (!['localhost', '127.0.0.1', '[::1]'].includes(api.hostname) || api.username || api.password || !values.file) throw new Error('local_api_and_file_required');
process.loadEnvFile(resolve(root, '..', '..', '.env'));
let cookie = ''; let stage = 'login';
const report = { checked_at: new Date().toISOString(), status: 'running', scope: 'real local ZIP to owner-only editable draft', published: false };
async function request(path, options = {}, authenticated = true) {
  const response = await fetch(`${api.origin}/api/v1${path}`, { ...options, signal: AbortSignal.timeout(30000), headers: { Origin: values.origin, ...(authenticated && cookie ? { Cookie: cookie } : {}), ...(options.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }), ...options.headers } });
  return response;
}
async function json(path, options = {}) {
  const response = await request(path, options);
  if (!response.ok) throw new Error(`http_${response.status}`);
  const value = await response.json(); if (value.code !== 0) throw new Error('invalid_response'); return value;
}
try {
  if (!process.env.AUTH_PASSWORD) throw new Error('local_password_not_configured');
  const login = await request('/auth/login', { method: 'POST', body: JSON.stringify({ password: process.env.AUTH_PASSWORD }) }, false);
  if (!login.ok) throw new Error('local_login_failed');
  cookie = login.headers.get('set-cookie')?.split(';')[0] || '';
  if (!cookie) throw new Error('cookie_not_issued');
  const file = await readFile(resolve(values.file));
  const hash = createHash('sha256').update(file).digest('hex');
  const slug = 'wechat-import-local-e4a7a1c0';
  const existingResponse = await request(`/posts/${slug}`);
  let post;
  if (existingResponse.ok) {
    post = (await existingResponse.json()).data;
    if (post.title !== '【导入验证】Codex 连续 Reconnecting 的原因与解决方案' || post.status !== 'draft') throw new Error('existing_post_mismatch');
    report.reused_existing_test_draft = true;
  } else {
    if (existingResponse.status !== 404) throw new Error('existing_post_check_failed');
    stage = 'preview';
    const before = await json('/posts?status=all&per_page=100');
    const form = new FormData(); form.append('file', new Blob([file]), 'article.zip');
    const preview = (await json('/imports/markdown/preview', { method: 'POST', body: form })).data;
    if (preview.blocking_errors.length || preview.assets.length !== 2) throw new Error('preview_blocked');
    const after = await json('/posts?status=all&per_page=100');
    if (before.meta.total !== after.meta.total) throw new Error('preview_created_post');
    report.preview_created_posts = 0;
    const options = { preview_version: preview.preview_version, idempotency_key: `local-acceptance-${hash}`, title: '【导入验证】Codex 连续 Reconnecting 的原因与解决方案', slug, summary: '本地微信文章提取与 Markdown ZIP 导入验证，未发表。', tags: [], accept_external_images: false };
    stage = 'confirm';
    const confirmed = (await json(`/imports/markdown/${preview.import_id}/confirm`, { method: 'POST', body: JSON.stringify(options) })).data;
    const duplicate = (await json(`/imports/markdown/${preview.import_id}/confirm`, { method: 'POST', body: JSON.stringify(options) })).data;
    if (confirmed.post_id !== duplicate.post_id || !duplicate.duplicate) throw new Error('duplicate_import');
    report.import_id = preview.import_id; report.duplicate_confirmation_same_post = true;
    post = (await json(`/posts/${confirmed.slug}`)).data;
  }
  stage = 'readback';
  if (post.status !== 'draft' || post.kind !== 'article' || !post.cover_url?.startsWith('/api/v1/media/') || !post.content.includes('/api/v1/media/')) throw new Error('draft_or_media_invalid');
  if (!post.content.includes('Reconnecting... 1/5\nReconnecting... 2/5') || !post.content.includes('| --- | --- |')) throw new Error('code_or_table_lost');
  const mediaURLs = [...new Set([post.cover_url, ...[...post.content.matchAll(/\/api\/v1\/media\/[a-f0-9]{32}\.(?:png|jpg|gif)/g)].map(match => match[0])])];
  for (const url of mediaURLs) {
    const response = await fetch(`${api.origin}${url}`, { signal: AbortSignal.timeout(10000) });
    if (!response.ok || !(response.headers.get('content-type') || '').startsWith('image/')) throw new Error('media_unavailable');
  }
  stage = 'edit_save_reopen';
  const summary = '本地微信文章提取与 Markdown ZIP 导入验证，已完成保存回读，未发表。';
  await json(`/posts/${post.slug}`, { method: 'PUT', body: JSON.stringify({ summary }) });
  const reopened = (await json(`/posts/${post.slug}`)).data;
  if (reopened.summary !== summary || reopened.content !== post.content || reopened.status !== 'draft') throw new Error('reopen_mismatch');
  stage = 'anonymous_visibility';
  const anonymous = await request(`/posts/${post.slug}`, {}, false);
  if (anonymous.status !== 404) throw new Error('draft_leaked');
  const publicList = await request('/posts?per_page=100', {}, false);
  const publicPosts = (await publicList.json()).data;
  if (publicPosts.some(item => item.id === post.id)) throw new Error('draft_in_public_list');
  Object.assign(report, { status: 'passed', post_id: post.id, slug: post.slug, edit_url: `${values.origin}/editor/${post.slug}`, title: post.title, media_count: mediaURLs.length, anonymous_detail_status: anonymous.status, anonymous_list_excludes_draft: true, edited_saved_reopened: true, code_newlines_preserved: true, tables_preserved: true });
} catch (error) {
  Object.assign(report, { status: 'failed', stage, error_code: /^[a-z_0-9]+$/.test(error.message) ? error.message : 'acceptance_check_failed' });
  process.exitCode = 1;
} finally {
  cookie = ''; delete process.env.AUTH_PASSWORD; delete process.env.AUTH_JWT_SECRET;
  await writeFile(join(root, '.local', 'reports', 'local-import-acceptance.json'), JSON.stringify(report, null, 2), { mode: 0o600 });
  console.log(JSON.stringify(report));
}
