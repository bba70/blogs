import { before, after, test } from 'node:test';
import assert from 'node:assert/strict';
import { chromium } from 'playwright';
import { createTestDraft, testPNG } from './draft.mjs';

let browser;
before(async () => { browser = await chromium.launch({ headless: true, ...(process.env.PREFLIGHT_TEST_CHANNEL ? { channel: process.env.PREFLIGHT_TEST_CHANNEL } : {}) }); });
after(async () => { await browser?.close(); });

async function fixture({ reject = false, preliminary = false } = {}) {
  const context = await browser.newContext();
  let saved;
  const writes = [];
  await context.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.hostname === 'mmbiz.qpic.cn') return route.fulfill({ contentType: 'image/png', body: testPNG() });
    if (url.hostname !== 'mp.weixin.qq.com') return route.abort();
    if (url.pathname === '/cgi-bin/operate_appmsg') {
      if (url.searchParams.get('sub') === 'check') return route.fulfill({ json: { base_resp: { ret: 0 } } });
      writes.push({ method: route.request().method(), sub: url.searchParams.get('sub') });
      saved = JSON.parse(route.request().postData());
      return route.fulfill({ json: reject ? { base_resp: { ret: 200003 } } : { base_resp: { ret: 0 }, appMsgId: '123456789' } });
    }
    if (url.pathname === '/cgi-bin/home') return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<script>window.wx={data:{nick_name:"测试公众号"}}</script><a href="/cgi-bin/appmsg?list=1&token=fixture">草稿箱</a>' });
    if (url.searchParams.has('list')) return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<button onclick="document.querySelector(\'span\').hidden=false">新的创作</button><span hidden class="weui-desktop-dropdown__list-ele__text" onclick="window.open(\'/cgi-bin/appmsg?token=fixture\')">文章</span>' });
    const value = url.searchParams.has('appmsgid') ? saved : null;
    return route.fulfill({ contentType: 'text/html', body: `<html><head><meta charset="utf-8"></head><body>
      <div class="title-editor__input"><div class="ProseMirror" contenteditable="true"></div></div>
      <div class="rich_media_content"><div class="ProseMirror" contenteditable="true"></div></div>
      <input type="file" accept="image/png" onchange="const img=document.createElement('img');img.src='https://mmbiz.qpic.cn/test.png';document.querySelector('.rich_media_content .ProseMirror').append(img)">
      <button onclick="${preliminary ? "fetch('/cgi-bin/operate_appmsg?sub=check',{method:'POST'}).then(()=>new Promise(r=>setTimeout(r,100))).then(()=>" : ''}fetch('/cgi-bin/operate_appmsg?sub=create',{method:'POST',body:JSON.stringify({title:document.querySelector('.title-editor__input .ProseMirror').innerText,body:document.querySelector('.rich_media_content .ProseMirror').innerText,image:!!document.querySelector('.rich_media_content img')})})${preliminary ? ')' : ''}">保存为草稿</button>
      <script>const saved=${JSON.stringify(value)};if(saved){document.querySelector('.title-editor__input .ProseMirror').innerText=saved.title;document.querySelector('.rich_media_content .ProseMirror').innerText=saved.body;if(saved.image){const img=document.createElement('img');img.src='https://mmbiz.qpic.cn/test.png';document.querySelector('.rich_media_content .ProseMirror').append(img)}}</script>
      </body></html>` });
  });
  const home = await context.newPage();
  await home.goto('https://mp.weixin.qq.com/cgi-bin/home?token=fixture');
  return { context, home, writes };
}

const input = { title: '【同步验证】离线测试', body: '仅用于草稿同步验证\n中文段落。', account: '测试公众号', log() {} };

test('saves once, uploads generated image and verifies persisted title/body/image in a new editor', async () => {
  const { context, home, writes } = await fixture();
  const checkpoints = [];
  try {
    const result = await createTestDraft(context, home, { ...input, checkpoint: async patch => checkpoints.push(patch) });
    assert.equal(result.status, 'draft_verified');
    assert.equal(result.draft_id, '123456789');
    assert.equal(result.image_count, 1);
    assert.equal(result.published, false);
    assert.deepEqual(writes, [{ method: 'POST', sub: 'create' }]);
    assert.ok(checkpoints.find(patch => patch.status === 'saving' && patch.save_attempted));
    assert.ok(checkpoints.find(patch => patch.status === 'saved_unverified' && patch.draft_id));
  } finally { await context.close(); }
});

test('wrong account cannot create a draft', async () => {
  const { context, home, writes } = await fixture();
  try {
    await assert.rejects(createTestDraft(context, home, { ...input, account: '其他公众号' }), error => error.status === 'identity_mismatch');
    assert.deepEqual(writes, []);
  } finally { await context.close(); }
});

test('preliminary validation response does not finish the save before an ID arrives', async () => {
  const { context, home, writes } = await fixture({ preliminary: true });
  try {
    const result = await createTestDraft(context, home, { ...input, image: false });
    assert.equal(result.status, 'draft_verified');
    assert.equal(writes.length, 1);
  } finally { await context.close(); }
});

test('platform rejection is recorded without a second save or publish request', async () => {
  const { context, home, writes } = await fixture({ reject: true });
  try {
    await assert.rejects(createTestDraft(context, home, { ...input, image: false }), error => error.status === 'save_rejected');
    assert.equal(writes.length, 1);
  } finally { await context.close(); }
});
