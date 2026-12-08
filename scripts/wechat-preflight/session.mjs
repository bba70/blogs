// 只读登录诊断与会话观察。本模块不注销、不清除 Cookie、不创建草稿，
// 报告只写白名单元数据：不记录 Cookie 值、token、完整后台 URL 或异常堆栈。
import { createHash, randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { mkdir, rename, stat, writeFile } from 'node:fs/promises';
import { dirname, resolve } from 'node:path';
import { text } from './articles.mjs';
import { accountName } from './browser.mjs';

export const WECHAT_ORIGIN = 'https://mp.weixin.qq.com';

// 与 design.md 登录状态机一致，另加网络/超时/取消三类独立结果。
export const SESSION_STATUSES = ['checking', 'ready', 'waiting_scan', 'qr_expired', 'needs_attention', 'account_mismatch', 'network_error', 'timeout', 'cancelled'];

export const ATTENTION_REASONS = ['platform_verification', 'account_selection', 'account_unverified', 'unclassified_page'];

const LOGIN_ENTRY_TEXT = /扫码登录|请使用微信扫描|微信扫一扫|使用微信扫描二维码|扫描二维码登录/u;
const LOGIN_EXPIRED_TEXT = /登录(已)?(过期|失效)|请重新登录|重新扫码|登录状态已失效/u;
const QR_EXPIRED_TEXT = /二维码(已)?(过期|失效)|请点击刷新|刷新二维码|重新获取二维码/u;
const ACCOUNT_SELECTION_TEXT = /(选择|请选择)(要管理的)?(公众号|帐号|账号)|(选择|请选择)(帐号|账号)类型/u;
const PLATFORM_VERIFICATION_TEXT = /环境异常|请完成验证|安全验证|操作频繁|访问过于频繁|请拖动滑块|拖动滑块|完成验证后继续/u;
const QR_SELECTORS = ['img[src*="scanloginqrcode"]', 'img[src*="qrcode"]', '.login__type__container__scan__qrcode', 'iframe[src*="scanlogin"]'];

// 网络类失败按错误码归类；不保留原始错误文本，避免混入 URL 或凭据。
const NETWORK_DETAILS = {
  dns: '域名解析失败，属于网络问题；不代表微信登录过期。',
  connection: '网络连接被拒绝或中断，属于网络问题；不代表微信登录过期。',
  connection_timeout: '连接超时，属于网络、代理或防火墙问题；不代表微信登录过期。',
  tls: 'HTTPS 证书或安全连接失败，属于网络问题；不代表微信登录过期。',
  aborted: '请求被中断，未取得可判断的页面；不代表微信登录过期。',
  unknown: '网络访问失败，未取得可判断的页面；不代表微信登录过期。',
};

export function hasAdminSession(value) {
  try {
    const url = new URL(String(value));
    return url.origin === WECHAT_ORIGIN && url.pathname.startsWith('/cgi-bin/') && Boolean(url.searchParams.get('token'));
  } catch { return false; }
}

// 只返回页面类型，不返回 URL 本身。
export function pageType(value) {
  let url;
  try { url = new URL(String(value)); } catch { return 'unknown'; }
  if (url.origin !== WECHAT_ORIGIN) return 'unknown';
  if (/^\/s(\/|$)/u.test(url.pathname)) return 'article';
  if (url.pathname === '/' || /login|scanlogin/u.test(url.pathname)) return 'login';
  if (url.pathname.startsWith('/cgi-bin/')) return hasAdminSession(value) ? 'admin' : 'backend';
  return 'unknown';
}

export function errorKind(error) {
  const message = String(error?.message ?? '');
  if (/ERR_NAME_NOT_RESOLVED|ERR_NAME_RESOLUTION_FAILED|ERR_DNS/u.test(message)) return 'dns';
  if (/ERR_CERT|ERR_SSL/u.test(message)) return 'tls';
  // 连接超时与“页面加载过慢”不同，必须单独归类，否则会被误当成加载慢。
  if (/ERR_CONNECTION_TIMED_OUT|ERR_TIMED_OUT|ERR_SOCKET_NOT_CONNECTED|ERR_CONNECTION_FAILED/u.test(message)) return 'connection_timeout';
  if (/ERR_CONNECTION_REFUSED|ERR_CONNECTION_RESET|ERR_CONNECTION_CLOSED|ERR_CONNECTION_ABORTED|ERR_INTERNET_DISCONNECTED|ERR_NETWORK_CHANGED|ERR_ADDRESS_UNREACHABLE|ERR_TUNNEL_CONNECTION_FAILED|ERR_PROXY/u.test(message)) return 'connection';
  if (/ERR_ABORTED/u.test(message)) return 'aborted';
  if (/Timeout|timed out/u.test(message)) return 'timeout';
  return 'unknown';
}

function decision(status, signal, attention_reason, detail) {
  return { status, signal, attention_reason, detail };
}

// 纯函数：由页面信号得出状态，便于离线回归网络失败、加载慢与登录过期的区别。
export function classifySession(signals = {}) {
  if (signals.page_closed) return decision('cancelled', 'page_closed', null, '浏览器页面已关闭，未继续检查。');
  if (signals.http_error) return decision('network_error', 'http_error', null, '后台返回 HTTP 错误，未取得可判断的页面；不代表微信登录过期。');
  if (signals.network_error_kind) return decision('network_error', 'network_error', null, NETWORK_DETAILS[signals.network_error_kind] ?? NETWORK_DETAILS.unknown);
  if (signals.navigation_error_kind) {
    if (signals.navigation_error_kind === 'timeout') return decision('timeout', 'navigation_timeout', null, '只读访问在限定时间内未完成，属于加载过慢或网络受限；不代表登录过期。');
    return decision('network_error', 'network_error', null, NETWORK_DETAILS[signals.navigation_error_kind] ?? NETWORK_DETAILS.unknown);
  }
  // 平台验证/风控优先于登录判断：此时页面既不能当成已登录，也不能当成登录过期。
  if (signals.platform_verification) return decision('needs_attention', 'platform_verification', 'platform_verification', '页面要求平台验证，需要本人在正常页面处理；程序未尝试绕过，也未改动会话数据。');
  if (signals.qr_expired) return decision('qr_expired', 'qr_expired', null, '登录二维码已过期，需要显式刷新后重新扫码。');
  // 带 token 的旧页面也可能已经失效，所以过期提示优先于后台地址判断。
  if (signals.login_expired) return decision('waiting_scan', 'login_expired', null, '页面提示需要重新登录，本人重新扫码后即可继续。');
  if (signals.account_selection) {
    return decision('needs_attention', 'account_selection', 'account_selection', '登录后尚未完成公众号选择，需要在正常页面选择目标公众号。');
  }
  if (signals.login_prompt) return decision('waiting_scan', 'login_qr', null, '当前是登录页面，需要本人扫码登录。');
  if (signals.admin_session) {
    const detected = text(signals.account);
    const expected = text(signals.expected_account);
    if (expected && detected && detected !== expected) return decision('account_mismatch', 'account_mismatch', null, '登录的公众号与预期账号不一致，未继续任何操作。');
    if (!detected) return decision('needs_attention', 'account_unverified', 'account_unverified', '后台地址存在，但未识别公众号身份，不能认定登录可用；请检查页面是否加载完成。');
    return decision('ready', 'admin_backend', null, '已进入公众号后台且账号已识别。');
  }
  if (signals.probe_timeout) return decision('timeout', 'probe_timeout', null, '限定时间内没有出现可判断的页面信号，属于加载过慢；不代表登录过期。');
  return decision('needs_attention', 'unclassified', 'unclassified_page', '页面信号无法归类，需要人工查看；不代表登录已过期。');
}

// Cookie 只保留数量、会话属性与过期时间；不读取或输出名称和值。
export function cookieMetadata(cookies = [], { origin = WECHAT_ORIGIN } = {}) {
  const host = new URL(origin).hostname.toLowerCase();
  const scoped = (Array.isArray(cookies) ? cookies : []).filter(cookie => {
    const domain = String(cookie?.domain ?? '').replace(/^\./u, '').toLowerCase();
    return domain === host || host.endsWith(`.${domain}`);
  });
  const expiries = scoped
    .map(cookie => Number(cookie?.expires))
    .filter(value => Number.isFinite(value) && value > 0)
    .sort((left, right) => left - right);
  return {
    domain: host,
    count: scoped.length,
    session_count: scoped.length - expiries.length,
    expiring_count: expiries.length,
    earliest_expires_at: expiries.length ? new Date(expiries[0] * 1000).toISOString() : null,
    latest_expires_at: expiries.length ? new Date(expiries[expiries.length - 1] * 1000).toISOString() : null,
  };
}

// profile 路径只保留摘要，避免把本机用户目录写进报告。
export async function profileSummary(profileDir) {
  const path = resolve(String(profileDir ?? ''));
  const profile_id = createHash('sha256').update(path, 'utf8').digest('hex').slice(0, 12);
  let exists = false;
  try { exists = (await stat(path)).isDirectory(); } catch { exists = false; }
  return { profile_id, exists };
}

const INSTANCE = { instance_id: randomUUID(), pid: process.pid, started_at: new Date().toISOString() };
const browserInstances = new WeakMap();

export function processInstance(extra = {}) {
  return { ...INSTANCE, ...extra };
}

function packageVersion(name) {
  try {
    const path = new URL(`./node_modules/${name}/package.json`, import.meta.url);
    return JSON.parse(readFileSync(path, 'utf8')).version ?? '';
  } catch { return ''; }
}

export function runtimeSummary({ channel = '', browserVersion = '' } = {}) {
  return {
    node: process.version,
    playwright: packageVersion('playwright'),
    channel: channel || 'chromium',
    browser: browserVersion || channel || 'bundled-chromium',
  };
}

async function anyVisible(page, locator) {
  const target = typeof locator === 'string' ? page.locator(locator) : page.getByText(locator);
  return target.first().isVisible().catch(() => false);
}

async function readSignals(page, { expectedAccount = '' } = {}) {
  if (page.isClosed()) return { page_closed: true, page_type: 'unknown' };
  const url = page.url();
  const signals = {
    page_closed: false,
    page_type: pageType(url),
    admin_session: hasAdminSession(url),
    login_prompt: false,
    login_expired: false,
    qr_expired: false,
    account_selection: false,
    platform_verification: false,
    account: '',
    expected_account: text(expectedAccount),
  };
  signals.platform_verification = await anyVisible(page, PLATFORM_VERIFICATION_TEXT);
  signals.qr_expired = await anyVisible(page, QR_EXPIRED_TEXT);
  signals.login_expired = await anyVisible(page, LOGIN_EXPIRED_TEXT);
  signals.account_selection = await anyVisible(page, ACCOUNT_SELECTION_TEXT);
  signals.login_prompt = await anyVisible(page, LOGIN_ENTRY_TEXT);
  if (!signals.login_prompt) {
    for (const selector of QR_SELECTORS) {
      if (await anyVisible(page, selector)) { signals.login_prompt = true; break; }
    }
  }
  signals.account = signals.admin_session ? await accountName(page, { waitForSelectors: false }) : '';
  return signals;
}

function isDecisive(signals) {
  if (signals.page_closed) return true;
  return Boolean(signals.platform_verification || signals.qr_expired || signals.login_expired
    || signals.account_selection || (signals.admin_session && signals.account) || signals.login_prompt);
}

// 在限定时间内反复读取只读信号，直到出现可判断的页面状态。
export async function collectSignals(page, { expectedAccount = '', timeoutMs = 8000, intervalMs = 500 } = {}) {
  const deadline = Date.now() + Math.max(0, timeoutMs);
  for (;;) {
    const signals = await readSignals(page, { expectedAccount });
    if (isDecisive(signals)) return signals;
    if (Date.now() >= deadline) return { ...signals, probe_timeout: true };
    await page.waitForTimeout(intervalMs).catch(() => {});
    if (page.isClosed()) return { page_closed: true, page_type: 'unknown' };
  }
}

async function openHomeProbe(page, timeout) {
  const response = await page.goto(`${WECHAT_ORIGIN}/`, { waitUntil: 'domcontentloaded', timeout });
  if (response && response.status() >= 400) return 'http_error';
  return 'home';
}

// 只读访问已发表列表：找不到入口时停留在后台首页，不猜测私有接口。
async function openPublishedProbe(page, timeout) {
  if (await openHomeProbe(page, timeout) === 'http_error') return 'http_error';
  const nav = page.getByRole('link', { name: /^(已发表|发表记录|已发布)(\s*\d+)?$/u });
  if (await nav.count() === 1 && await nav.isVisible().catch(() => false)) {
    await nav.click();
    await page.waitForLoadState('domcontentloaded').catch(() => {});
    return 'published_list_opened';
  }
  return 'published_link_not_found';
}

export async function probePage(page, { probe = 'home', navigationTimeoutMs = 45000 } = {}) {
  if (probe === 'no_refresh') return { probe_detail: 'no_refresh', signals: null };
  try {
    const probe_detail = probe === 'published'
      ? await openPublishedProbe(page, navigationTimeoutMs)
      : await openHomeProbe(page, navigationTimeoutMs);
    return { probe_detail, signals: probe_detail === 'http_error' ? { http_error: true, page_type: pageType(page.url()) } : null };
  } catch (error) {
    const kind = errorKind(error);
    const base = page.isClosed() ? { page_closed: true, page_type: 'unknown' } : { page_closed: false, page_type: pageType(page.url()) };
    return {
      probe_detail: `${probe}_navigation_failed`,
      signals: kind === 'timeout' ? { ...base, navigation_error_kind: 'timeout' } : { ...base, network_error_kind: kind },
    };
  }
}

// 一次只读检查：可选正常访问后台/已发表列表，然后记录状态、账号与 Cookie 元数据。
export async function checkSession(page, {
  profileDir = '', expectedAccount = '', probe = 'home', signalTimeoutMs = 8000,
  navigationTimeoutMs = 45000, channel = '', checkIndex = 0, offsetMinutes = null, restarts = 0, log = () => {},
} = {}) {
  const startedAt = Date.now();
  const context = page.context?.();
  if (context && !browserInstances.has(context)) browserInstances.set(context, randomUUID());
  const browserVersion = context?.browser?.()?.version?.() ?? '';
  const record = {
    check_id: randomUUID(),
    check_index: checkIndex,
    scheduled_offset_minutes: offsetMinutes,
    checked_at: new Date().toISOString(),
    elapsed_ms: 0,
    probe,
    probe_detail: '',
    status: 'checking',
    signal: 'none',
    attention_reason: null,
    detail: '',
    page_type: 'unknown',
    account: { expected: text(expectedAccount), detected: '', match: null },
    cookies: null,
    profile: await profileSummary(profileDir),
    session: processInstance({ restarts, browser_instance_id: context ? browserInstances.get(context) : null }),
    verification: probe === 'no_refresh' ? 'page_signals_only' : 'backend_read',
    runtime: runtimeSummary({ channel, browserVersion }),
  };

  const probed = probe === 'no_refresh' ? { probe_detail: 'no_refresh', signals: null } : await probePage(page, { probe, navigationTimeoutMs });
  const probeDetail = probed.probe_detail;
  const signals = probed.signals ?? await collectSignals(page, { expectedAccount, timeoutMs: signalTimeoutMs });

  const outcome = classifySession(signals);
  record.status = outcome.status;
  record.signal = outcome.signal;
  record.attention_reason = outcome.attention_reason;
  record.detail = outcome.detail;
  record.probe_detail = probeDetail;
  record.page_type = signals.page_type ?? 'unknown';
  record.account.detected = text(signals.account);
  if (record.account.expected && record.account.detected) record.account.match = record.account.detected === record.account.expected;
  record.cookies = signals.page_closed || !context ? null : cookieMetadata(await context.cookies().catch(() => []));
  record.elapsed_ms = Date.now() - startedAt;
  log(`${record.status}｜${record.detail}${record.account.detected ? `（${record.account.detected}）` : ''}`);
  return record;
}

export async function writeSessionReport(path, report) {
  const temporary = `${path}.tmp`;
  await mkdir(dirname(path), { recursive: true });
  await writeFile(temporary, `${JSON.stringify(report, null, 2)}\n`, { mode: 0o600 });
  await rename(temporary, path);
  return path;
}

// 汇总只描述实际记录到的检查点，不推断未观察时段。
export function summarizeChecks(checks = [], { plannedCheckpoints = [] } = {}) {
  const statuses = {};
  for (const check of checks) statuses[check.status] = (statuses[check.status] ?? 0) + 1;
  let continuous = 0;
  let runStart = null;
  let runEnd = null;
  let instance = null;
  for (const check of checks) {
    const currentInstance = check.session?.browser_instance_id ?? check.session?.restarts ?? null;
    if (currentInstance !== instance) { runStart = null; runEnd = null; instance = currentInstance; }
    if (check.status !== 'ready' || check.verification === 'page_signals_only') { runStart = null; runEnd = null; continue; }
    const at = Date.parse(check.checked_at);
    if (!Number.isFinite(at)) continue;
    if (runStart === null) runStart = at;
    runEnd = at;
    continuous = Math.max(continuous, Math.round((runEnd - runStart) / 60000));
  }
  const last = checks[checks.length - 1] ?? null;
  const offsets = checks.map(check => check.scheduled_offset_minutes).filter(value => value != null);
  return {
    checks_total: checks.length,
    statuses,
    ready_checks: checks.filter(check => check.status === 'ready').length,
    continuous_ready_minutes: continuous,
    observed_minutes: offsets.length ? Math.max(...offsets) : 0,
    first_check_at: checks[0]?.checked_at ?? null,
    last_check_at: last?.checked_at ?? null,
    last_status: last?.status ?? null,
    planned_checkpoints: plannedCheckpoints,
    completed_checkpoints: offsets,
  };
}

export const SESSION_REPORT_NOTES = [
  '只记录列出的检查点；未观察到的时段不构成会话有效或失效的结论。',
  '只读检查不注销、不清除 Cookie、不创建草稿；Cookie 仅记录数量、会话属性与过期时间。',
  '网络失败与加载过慢单独分类，不记为登录过期。',
];
