import { test } from 'node:test';
import assert from 'node:assert/strict';
import { chromium } from 'playwright';
import { checkSession, classifySession, summarizeChecks } from './session.mjs';

test('continuity excludes stale page signals and resets across browser restarts', () => {
  const make = (hour, instance, verification = 'backend_read') => ({ status: 'ready', checked_at: `2026-10-18T${String(hour).padStart(2, '0')}:00:00Z`, verification, session: { browser_instance_id: instance } });
  assert.equal(summarizeChecks([make(0, 'one'), make(8, 'two')]).continuous_ready_minutes, 0);
  assert.equal(summarizeChecks([make(0, 'one'), make(8, 'one', 'page_signals_only')]).continuous_ready_minutes, 0);
  assert.equal(summarizeChecks([make(0, 'one'), make(8, 'one')]).continuous_ready_minutes, 480);
});

test('a token URL without an identified account cannot authorize work', () => {
  for (const expected_account of ['', '测试公众号']) {
    assert.notEqual(classifySession({ admin_session: true, expected_account }).status, 'ready');
  }
  assert.notEqual(classifySession({ admin_session: true, account: '测试公众号', login_prompt: true }).status, 'ready');
  assert.equal(classifySession({ admin_session: true, account: '测试公众号', account_selection: true }).attention_reason, 'account_selection');
});

test('waits for a delayed account and rejects a backend shell with no identity', async () => {
  const browser = await chromium.launch({ headless: true, ...(process.env.PREFLIGHT_TEST_CHANNEL ? { channel: process.env.PREFLIGHT_TEST_CHANNEL } : {}) });
  try {
    for (const delayed of [false, true]) {
      const page = await browser.newPage();
      await page.route('**/*', route => route.fulfill({ contentType: 'text/html; charset=utf-8', body: `<html><body>加载中${delayed ? '<script>setTimeout(() => {window.wx={data:{nick_name:"测试公众号"}}}, 500)</script>' : ''}</body></html>` }));
      await page.goto('https://mp.weixin.qq.com/cgi-bin/home?token=fixture-secret');
      const result = await checkSession(page, { probe: 'no_refresh', expectedAccount: '测试公众号', signalTimeoutMs: 1200, log() {} });
      assert.equal(result.status, delayed ? 'ready' : 'needs_attention');
      assert.equal(result.account.match, delayed ? true : null);
      await page.close();
    }
  } finally { await browser.close(); }
});

test('an HTTP failure cannot be reported as an expired login', async () => {
  const browser = await chromium.launch({ headless: true, ...(process.env.PREFLIGHT_TEST_CHANNEL ? { channel: process.env.PREFLIGHT_TEST_CHANNEL } : {}) });
  try {
    const page = await browser.newPage();
    await page.route('**/*', route => route.fulfill({ status: 503, contentType: 'text/html; charset=utf-8', body: '<html><body>请重新登录</body></html>' }));
    const record = await checkSession(page, { probe: 'home', signalTimeoutMs: 500, log() {} });
    assert.equal(record.status, 'network_error');
    assert.equal(record.signal, 'http_error');
    assert.ok(!JSON.stringify(record).includes('cgi-bin'));
  } finally { await browser.close(); }
});
