import { before, after, test } from 'node:test';
import assert from 'node:assert/strict';
import { chromium } from 'playwright';
import { capturePublished, scanPublished, verifyArticle } from './browser.mjs';

let browser;
before(async () => {
  browser = await chromium.launch({ headless: true, ...(process.env.PREFLIGHT_TEST_CHANNEL ? { channel: process.env.PREFLIGHT_TEST_CHANNEL } : {}) });
});
after(async () => { await browser?.close(); });

const first = 'https://mp.weixin.qq.com/s?__biz=test&mid=10&idx=1&sn=one';
const second = 'https://mp.weixin.qq.com/s?__biz=test&mid=10&idx=2&sn=two';

async function fixture({ wrongAccount = false, redirectFirst = false } = {}) {
  const context = await browser.newContext();
  // No actual WeChat requests or account credentials are involved in these tests.
  await context.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.hostname !== 'mp.weixin.qq.com') return route.abort();
    if (url.pathname === '/cgi-bin/test-published-data') {
      const idx = Number(url.searchParams.get('page') || '1');
      return route.fulfill({ json: { base_resp: { ret: 0 }, publish_page: JSON.stringify({ publish_list: [{ publish_info: JSON.stringify({ publish_time: 1792281600, appmsgex: [{ title: `文章${idx}`, link: idx === 1 ? first : second }] }) }] }) } });
    }
    if (url.pathname === '/cgi-bin/appmsgpublish') {
      const idx = Number(url.searchParams.get('page') || '1');
      return route.fulfill({ contentType: 'text/html', body: `<html><head><meta charset="utf-8"></head><body><h1>已发表</h1><div class="weui-desktop-account__nickname">测试公众号</div><button ${idx === 2 ? 'disabled' : ''} onclick="location.href='/cgi-bin/appmsgpublish?token=fixture&page=2'">下一页</button><script>fetch('/cgi-bin/test-published-data?page=${idx}')</script></body></html>` });
    }
    if (url.pathname === '/s') {
      const idx = url.searchParams.get('idx');
      if (redirectFirst && idx === '1') return route.fulfill({ contentType: 'text/html', body: `<html><script>location.replace(${JSON.stringify(second)})</script></html>` });
      return route.fulfill({ contentType: 'text/html', body: `<html><head><meta charset="utf-8"></head><body><h1 id="activity-name">${redirectFirst ? '同名文章' : `文章${idx}`}</h1><span id="js_name">${wrongAccount ? '错误公众号' : '测试公众号'}</span><span id="publish_time">2026年10月18日</span><div id="js_content">这是真实正文结构的测试夹具。</div></body></html>` });
    }
    return route.fulfill({ contentType: 'text/html', body: '<html><body>无关标签页</body></html>' });
  });
  return context;
}

test('captures real page XHR shape and discovers the non-first article on the next page', async () => {
  const context = await fixture();
  try {
    const page = await context.newPage();
    const capture = capturePublished(page);
    await page.goto('https://mp.weixin.qq.com/cgi-bin/appmsgpublish?token=fixture&page=1');
    const result = await scanPublished(page, capture, { maxPages: 3, log() {} });
    capture.stop();
    assert.equal(result.pages_scanned, 2);
    assert.deepEqual(result.articles.map(a => a.url), [first, second]);
  } finally { await context.close(); }
});

test('verifies the explicitly bound article despite an unrelated active tab, and reopens it', async () => {
  const context = await fixture();
  try {
    const other = await context.newPage();
    await other.goto('https://mp.weixin.qq.com/unrelated');
    const result = await verifyArticle(context, { title: '文章2', url: second }, { expectedAccount: '测试公众号', expectedDate: '2026-10-18' });
    assert.equal(result.status, 'matched');
    assert.equal(result.final_url, second);
    assert.equal(result.reopened, true);
    assert.equal(context.pages().length, 1);
    assert.equal(other.url(), 'https://mp.weixin.qq.com/unrelated');
  } finally { await context.close(); }
});

test('a valid article from the wrong account fails rather than matching only its title', async () => {
  const context = await fixture({ wrongAccount: true });
  try {
    await assert.rejects(verifyArticle(context, { title: '文章1', url: first }, { expectedAccount: '测试公众号' }), error => error.status === 'identity_mismatch');
    assert.equal(context.pages().length, 0);
  } finally { await context.close(); }
});

test('redirecting to another same-title article in a group fails stable identity validation', async () => {
  const context = await fixture({ redirectFirst: true });
  try {
    await assert.rejects(verifyArticle(context, { title: '同名文章', url: first }, { expectedAccount: '测试公众号' }), error => error.status === 'identity_mismatch');
  } finally { await context.close(); }
});
