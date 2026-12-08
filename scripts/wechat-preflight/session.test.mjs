import { before, after, test } from 'node:test';
import assert from 'node:assert/strict';
import { chromium } from 'playwright';
import { ATTENTION_REASONS, SESSION_STATUSES, classifySession, checkSession, cookieMetadata, errorKind, hasAdminSession, pageType, summarizeChecks } from './session.mjs';

let browser;
before(async () => {
  // 与 browser.test.mjs 一致：本地拦截页面，不访问真实微信账号；未安装配套 Chromium 时用 PREFLIGHT_TEST_CHANNEL。
  browser = await chromium.launch({ headless: true, ...(process.env.PREFLIGHT_TEST_CHANNEL ? { channel: process.env.PREFLIGHT_TEST_CHANNEL } : {}) });
});
after(async () => { await browser?.close(); });

const TOKEN = 'fixture-session-token';
const ADMIN_URL = `https://mp.weixin.qq.com/cgi-bin/home?t=home/index&lang=zh_CN&token=${TOKEN}`;
const LOGIN_HTML = '<html><head><meta charset="utf-8"></head><body><div class="login__type__container__scan__qrcode">扫码登录</div><img src="/cgi-bin/scanloginqrcode?action=getqrcode"></body></html>';
const adminHTML = account => `<html><head><meta charset="utf-8"></head><body><script>window.wx={data:{nick_name:${JSON.stringify(account)}}}</script><div class="weui-desktop-account__nickname">${account}</div><div>已发表 发表记录 草稿箱</div></body></html>`;

// 每个夹具都只响应本地拦截内容，页面类型与真实后台结构一致。
async function fixture({ kind = 'admin', account = '测试公众号', aborted = false } = {}) {
  const context = await browser.newContext();
  const requests = [];
  context.on('request', request => requests.push({ method: request.method(), url: request.url() }));
  await context.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.hostname !== 'mp.weixin.qq.com') return route.abort();
    if (aborted) return route.abort('failed');
    if (url.pathname === '/') {
      if (kind === 'login') return route.fulfill({ contentType: 'text/html; charset=utf-8', body: LOGIN_HTML });
      if (kind === 'qr_expired') return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<html><body>二维码已过期，请点击刷新</body></html>' });
      if (kind === 'stall') return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<html><body><div>加载中</div></body></html>' });
      // 真实后台入口会跳到带 token 的后台地址。这里用页面内跳转：Playwright 不会重新路由 fulfill 产生的 3xx 重定向。
      return route.fulfill({ contentType: 'text/html; charset=utf-8', body: `<html><head><meta charset="utf-8"></head><body><script>location.replace(${JSON.stringify(ADMIN_URL)})</script></body></html>` });
    }
    if (url.pathname === '/cgi-bin/home') {
      if (kind === 'verification') return route.fulfill({ contentType: 'text/html; charset=utf-8', body: adminHTML(account).replace('</body>', '<div>环境异常，请完成验证</div></body>') });
      if (kind === 'login_expired') return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<html><body>登录已过期，请重新登录</body></html>' });
      return route.fulfill({ contentType: 'text/html; charset=utf-8', body: adminHTML(account) });
    }
    if (url.pathname === '/cgi-bin/loginpage') {
      return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<html><body>请选择要管理的公众号</body></html>' });
    }
    return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<html><body>无关页面</body></html>' });
  });
  return { context, requests };
}

async function checkOn(page, options = {}) {
  return checkSession(page, { profileDir: 'test-profile-does-not-exist', channel: 'chromium', log() {}, signalTimeoutMs: 1500, navigationTimeoutMs: 10000, ...options });
}

// 失败信息只包含白名单字段，便于定位判定原因且不泄露凭据。
const describe = record => JSON.stringify({
  status: record.status, signal: record.signal, attention_reason: record.attention_reason,
  page_type: record.page_type, probe: record.probe, probe_detail: record.probe_detail,
  detail: record.detail, account: record.account,
});

test('classifies network failures and slow loads separately from an expired login', () => {
  for (const kind of ['dns', 'connection', 'tls', 'unknown']) {
    const outcome = classifySession({ network_error_kind: kind });
    assert.equal(outcome.status, 'network_error');
    assert.match(outcome.detail, /不代表微信登录过期/u);
    assert.notEqual(outcome.status, 'waiting_scan');
  }
  assert.equal(classifySession({ navigation_error_kind: 'timeout' }).status, 'timeout');
  assert.equal(classifySession({ probe_timeout: true }).status, 'timeout');
  assert.equal(classifySession({ page_closed: true }).status, 'cancelled');
  assert.equal(classifySession({ platform_verification: true }).status, 'needs_attention');
  assert.equal(classifySession({ platform_verification: true }).attention_reason, 'platform_verification');
  assert.equal(classifySession({ login_expired: true, admin_session: true, account: '测试公众号' }).signal, 'login_expired');
  assert.equal(errorKind(new Error('page.goto: net::ERR_NAME_NOT_RESOLVED at https://mp.weixin.qq.com/')), 'dns');
  assert.equal(errorKind(new Error('page.goto: net::ERR_CONNECTION_REFUSED at https://mp.weixin.qq.com/')), 'connection');
  assert.equal(errorKind(new Error('page.goto: Timeout 45000ms exceeded.')), 'timeout');
  assert.equal(pageType('https://mp.weixin.qq.com/s/AbCdEf'), 'article');
  assert.equal(hasAdminSession('https://mp.weixin.qq.com/cgi-bin/home?token=secret'), true);
  assert.equal(hasAdminSession('https://mp.weixin.qq.com/s?__biz=a&mid=1&idx=1'), false);
});

test('reports cookie metadata as counts and expiry only', () => {
  const metadata = cookieMetadata([
    { name: 'session_secret', value: 'session-value', domain: '.mp.weixin.qq.com', expires: -1 },
    { name: 'slave_sid', value: 'slave-value', domain: 'mp.weixin.qq.com', expires: 1792281600 },
    { name: 'unrelated', value: 'other', domain: '.example.test', expires: 1792281600 },
  ]);
  assert.deepEqual(Object.keys(metadata).sort(), ['count', 'domain', 'earliest_expires_at', 'expiring_count', 'latest_expires_at', 'session_count']);
  assert.equal(metadata.count, 2);
  assert.equal(metadata.session_count, 1);
  assert.equal(metadata.expiring_count, 1);
  assert.equal(metadata.earliest_expires_at, new Date(1792281600 * 1000).toISOString());
  const serialized = JSON.stringify(metadata);
  assert.ok(!serialized.includes('session_secret') && !serialized.includes('session-value') && !serialized.includes('slave-value'));
});

test('an admin backend is ready, and the account is checked rather than assumed', async () => {
  const { context } = await fixture();
  try {
    const page = await context.newPage();
    const ready = await checkOn(page, { probe: 'home', expectedAccount: '测试公众号' });
    assert.equal(ready.status, 'ready', describe(ready));
    assert.equal(ready.signal, 'admin_backend');
    assert.equal(ready.page_type, 'admin');
    assert.equal(ready.account.detected, '测试公众号');
    assert.equal(ready.account.match, true);
    assert.ok(ready.cookies.count >= 0);

    const mismatch = await checkOn(page, { probe: 'home', expectedAccount: '另一个公众号' });
    assert.equal(mismatch.status, 'account_mismatch', describe(mismatch));
    assert.equal(mismatch.account.match, false);
  } finally { await context.close(); }
});

test('distinguishes the login page, expired QR code, unfinished account selection and platform verification', async () => {
  const cases = [
    { kind: 'login', probe: 'home', expected: 'waiting_scan', signal: 'login_qr' },
    { kind: 'qr_expired', probe: 'home', expected: 'qr_expired', signal: 'qr_expired' },
    { kind: 'login_expired', probe: 'no_refresh', expected: 'waiting_scan', signal: 'login_expired' },
    { kind: 'verification', probe: 'home', expected: 'needs_attention', signal: 'platform_verification' },
  ];
  for (const item of cases) {
    const { context } = await fixture({ kind: item.kind });
    try {
      const page = await context.newPage();
      if (item.kind === 'login_expired' || item.kind === 'verification') await page.goto(ADMIN_URL);
      const record = await checkOn(page, { probe: item.probe });
      assert.equal(record.status, item.expected, `${item.kind}: ${describe(record)}`);
      assert.equal(record.signal, item.signal, describe(record));
      assert.ok(SESSION_STATUSES.includes(record.status));
    } finally { await context.close(); }
  }

  const { context } = await fixture();
  try {
    const page = await context.newPage();
    await page.goto('https://mp.weixin.qq.com/cgi-bin/loginpage?lang=zh_CN');
    const selection = await checkOn(page, { probe: 'no_refresh' });
    assert.equal(selection.status, 'needs_attention', describe(selection));
    assert.equal(selection.signal, 'account_selection');
    assert.ok(ATTENTION_REASONS.includes(selection.attention_reason));
  } finally { await context.close(); }
});

test('a network failure is never recorded as an expired login, and a slow load is a timeout', async () => {
  const refused = await fixture({ aborted: true });
  try {
    const page = await refused.context.newPage();
    const record = await checkOn(page, { probe: 'home' });
    assert.equal(record.status, 'network_error', describe(record));
    assert.equal(record.signal, 'network_error');
    assert.notEqual(record.status, 'waiting_scan');
    assert.match(record.detail, /网络/u);
    // 只有明确的登录提示才能算登录问题；网络失败必须显式声明不是登录过期。
    assert.match(record.detail, /不代表微信登录过期/u);
  } finally { await refused.context.close(); }

  const slow = await fixture({ kind: 'stall' });
  try {
    const page = await slow.context.newPage();
    const record = await checkOn(page, { probe: 'home', signalTimeoutMs: 700 });
    assert.equal(record.status, 'timeout', describe(record));
    assert.equal(record.signal, 'probe_timeout');
  } finally { await slow.context.close(); }
});

test('reports carry no cookie values, tokens, admin URLs or stack traces, and the check is read-only', async () => {
  const { context, requests } = await fixture();
  try {
    await context.addCookies([
      { name: 'session_secret', value: 'secret-cookie-value', domain: '.mp.weixin.qq.com', path: '/', expires: Math.floor(Date.now() / 1000) + 3600, httpOnly: true },
      { name: 'slave_sid', value: 'second-cookie-value', domain: '.mp.weixin.qq.com', path: '/' },
    ]);
    const before = await context.cookies();
    const page = await context.newPage();
    const record = await checkOn(page, { probe: 'published', expectedAccount: '测试公众号' });

    const report = JSON.stringify({ checks: [record], summary: summarizeChecks([record]) });
    for (const secret of [TOKEN, 'secret-cookie-value', 'second-cookie-value', 'session_secret', 'slave_sid', 'cgi-bin', 'token=']) {
      assert.ok(!report.includes(secret), `报告不应包含 ${secret}`);
    }
    assert.ok(!/at Object\.|at async |node:internal|\.mjs:\d+/u.test(report));
    assert.equal(record.status, 'ready', describe(record));
    assert.equal(record.cookies.count, 2);
    assert.equal(record.cookies.session_count, 1);
    assert.equal(record.profile.profile_id.length, 12);
    assert.ok(!report.includes('test-profile-does-not-exist'));

    // 只读：Cookie 未被删除，也没有发生注销类请求或写请求。
    assert.equal((await context.cookies()).length, before.length);
    assert.ok(requests.length > 0);
    assert.ok(requests.every(request => request.method === 'GET'));
    assert.ok(requests.every(request => !/logout|loginout|clear|delete/iu.test(request.url)));
  } finally { await context.close(); }
});

test('summarizes only the checkpoints that were actually recorded', () => {
  const summary = summarizeChecks([
    { status: 'ready', checked_at: '2026-10-18T10:00:00.000Z', scheduled_offset_minutes: 0 },
    { status: 'ready', checked_at: '2026-10-18T10:15:00.000Z', scheduled_offset_minutes: 15 },
    { status: 'waiting_scan', checked_at: '2026-10-18T10:30:00.000Z', scheduled_offset_minutes: 30 },
    { status: 'ready', checked_at: '2026-10-18T11:00:00.000Z', scheduled_offset_minutes: 60 },
  ], { plannedCheckpoints: [0, 15, 30, 60, 120] });
  assert.equal(summary.checks_total, 4);
  assert.equal(summary.ready_checks, 3);
  assert.equal(summary.continuous_ready_minutes, 15);
  assert.equal(summary.observed_minutes, 60);
  assert.deepEqual(summary.completed_checkpoints, [0, 15, 30, 60]);
  assert.equal(summary.statuses.waiting_scan, 1);
  assert.equal(summary.last_status, 'ready');
});
