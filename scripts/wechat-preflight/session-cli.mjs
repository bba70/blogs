import { parseArgs } from 'node:util';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { randomUUID } from 'node:crypto';
import { chromium } from 'playwright';
import { checkSession, processInstance, profileSummary, runtimeSummary, summarizeChecks, writeSessionReport, SESSION_REPORT_NOTES } from './session.mjs';

const root = dirname(fileURLToPath(import.meta.url));
const { values } = parseArgs({ options: {
  help: { type: 'boolean', short: 'h' },
  'wait-for-login': { type: 'boolean', default: false },
  account: { type: 'string' }, channel: { type: 'string' },
  group: { type: 'string', default: 'B' },
  probe: { type: 'string', default: 'home' },
  'profile-dir': { type: 'string', default: join(root, '.local', 'browser-profile') },
  'observe-minutes': { type: 'string' }, 'observe-hours': { type: 'string' },
  checkpoints: { type: 'string', default: '0,15,30,60,120,240,480' },
  'restart-at-minutes': { type: 'string' },
  'login-timeout': { type: 'string', default: '600' },
  'signal-timeout': { type: 'string', default: '8' },
} });

if (values.help) {
  console.log(`微信登录会话只读诊断与持续性观察（不注销、不清 Cookie、不创建草稿）

  node session-cli.mjs --channel chrome
      单次只读检查：正常访问公众号后台，输出登录状态与脱敏报告。

  node session-cli.mjs --channel chrome --group A --observe-hours 8
      A 组：建立基线后不再刷新页面，按检查点读取当前页面信号；最后一轮做一次正常只读访问核对。

  node session-cli.mjs --channel chrome --group B --observe-hours 8
      B 组：同一进程内按检查点做正常只读访问（默认 home，可用 --probe published 刷新已发表列表）。

  node session-cli.mjs --channel chrome --group C --observe-hours 8
      C 组：与 B 组相同，并在指定检查点执行一次正常关闭+重启对照，记录重启前后状态。

  --account "公众号名称"        核对登录账号，不一致记 account_mismatch
  --wait-for-login             单次检查也等待本人扫码；默认只检查一次，持续性观察自动等待基线登录
  --checkpoints 0,15,30,60,120,240,480   检查点（分钟），默认见上；--observe-minutes 为 0 时只做一次检查
  --restart-at-minutes 120     C 组重启时刻，必须是检查点之一，默认取观察窗口中点检查点
  --login-timeout 600          基线扫码等待秒数（10–1800）
  --signal-timeout 8           每次检查等待可判断信号的秒数（1–120）

  观察矩阵与最低运行目标见 docs/phase-6-browser-extension/04-sync-system-plan/design.md 第 2 节。
  报告写入本目录 .local/reports/session-*.json，只含状态、账号、Cookie 数量/会话属性/过期时间与版本摘要。
  网络失败和加载过慢单独分类，不会被记成登录过期；未运行的检查点不会出现在报告里。
`);
  process.exit(0);
}

const channel = values.channel ?? '';
if (channel && !['chrome', 'chromium', 'msedge'].includes(channel)) {
  console.error('--channel 仅支持 chrome、chromium 或 msedge。'); process.exit(1);
}
const group = String(values.group).toUpperCase();
if (!['A', 'B', 'C'].includes(group)) {
  console.error('--group 仅支持 A、B、C。'); process.exit(1);
}
if (!['home', 'published'].includes(values.probe)) {
  console.error('--probe 仅支持 home 或 published。'); process.exit(1);
}
const loginTimeout = Number(values['login-timeout']);
if (!Number.isInteger(loginTimeout) || loginTimeout < 10 || loginTimeout > 1800) {
  console.error('--login-timeout 必须为 10–1800 秒。'); process.exit(1);
}
const signalTimeout = Number(values['signal-timeout']);
if (!Number.isInteger(signalTimeout) || signalTimeout < 1 || signalTimeout > 120) {
  console.error('--signal-timeout 必须为 1–120 秒。'); process.exit(1);
}
const observeMinutes = values['observe-minutes'] != null
  ? Number(values['observe-minutes'])
  : values['observe-hours'] != null ? Number(values['observe-hours']) * 60 : 0;
if (!Number.isInteger(observeMinutes) || observeMinutes < 0 || observeMinutes > 1440) {
  console.error('--observe-minutes 必须为 0–1440；--observe-hours 必须为 0–24。'); process.exit(1);
}
const checkpoints = [...new Set(String(values.checkpoints).split(',').map(part => Number(part.trim())))]
  .filter(value => Number.isInteger(value) && value >= 0)
  .sort((left, right) => left - right);
if (!checkpoints.length || checkpoints.some(value => value > 1440)) {
  console.error('--checkpoints 必须是 0–1440 之间的分钟数列表，例如 0,15,30,60。'); process.exit(1);
}
const plannedCheckpoints = [...new Set([0, ...checkpoints.filter(value => value <= observeMinutes)])].sort((left, right) => left - right);
if (observeMinutes > 0 && !checkpoints.some(value => value > 0 && value <= observeMinutes)) {
  console.error('观察时长内没有任何检查点，请检查 --checkpoints 与 --observe-minutes。'); process.exit(1);
}

// 默认在观察窗口中点执行一次正常重启对照，遵循“额外记录一次重启前后状态”。
function defaultRestartAt(list) {
  const last = list[list.length - 1] ?? 0;
  const candidates = list.filter(value => value > 0 && value <= last / 2);
  if (candidates.length) return candidates[candidates.length - 1];
  return list.find(value => value > 0) ?? null;
}
let restartAt = null;
if (group === 'C' && observeMinutes > 0) {
  restartAt = values['restart-at-minutes'] != null ? Number(values['restart-at-minutes']) : defaultRestartAt(plannedCheckpoints);
  if (!Number.isInteger(restartAt) || !plannedCheckpoints.includes(restartAt)) {
    console.error(`--restart-at-minutes 必须是计划检查点之一：${plannedCheckpoints.join('、')}。`); process.exit(1);
  }
}

// A 组空闲期间不刷新页面；其余组按配置做正常只读访问。
const observationProbe = group === 'A' ? 'no_refresh' : values.probe;
const probeForCheck = (isLast) => (group === 'A' ? (isLast ? 'home' : 'no_refresh') : observationProbe);
const GROUP_NOTES = {
  A: '空闲组按检查点读取当前页面信号，不刷新页面；最后一轮执行一次正常只读访问用于核对状态。',
  B: '定期访问组每次检查都在同一进程内做正常只读访问。',
  C: '在指定检查点正常关闭并重启浏览器，重启前后各记录一次状态。',
};

const sessionId = randomUUID();
const profileDir = resolve(values['profile-dir']);
const reportPath = join(root, '.local', 'reports', `session-${sessionId}.json`);
const expectedAccount = values.account ?? '';
const report = {
  session_id: sessionId,
  mode: 'session-observe',
  group,
  started_at: new Date().toISOString(),
  expected_account: expectedAccount,
  probe: observationProbe,
  planned_checkpoints: plannedCheckpoints,
  observe_minutes: observeMinutes,
  restart_at_minutes: restartAt,
  status: 'starting',
  finish_reason: '',
  message: '',
  instance: processInstance(),
  runtime: runtimeSummary({ channel }),
  profile: await profileSummary(profileDir),
  group_note: GROUP_NOTES[group],
  baseline_wait: { attempts: 0, last_status: '', ready_at: null },
  checks: [],
  restarts: [],
  summary: null,
  notes: [...SESSION_REPORT_NOTES],
};

const patch = async changes => {
  Object.assign(report, changes);
  await writeSessionReport(reportPath, report);
};
await patch({});

let stopping = false;
let finishReason = '';
const stop = reason => {
  if (stopping) return;
  stopping = true;
  finishReason = reason;
  console.log('\n收到停止请求，正在写入已记录结果并正常关闭浏览器。');
};
process.once('SIGINT', () => stop('signal_interrupt'));
process.once('SIGTERM', () => stop('signal_terminate'));

const log = message => console.log(message);
async function sleep(milliseconds) {
  const end = Date.now() + milliseconds;
  while (Date.now() < end && !stopping) {
    await new Promise(done => setTimeout(done, Math.min(30000, end - Date.now())));
  }
}

const pendingStatuses = ['checking', 'waiting_scan', 'qr_expired', 'timeout', 'needs_attention'];
let context;
let page;
let restartCount = 0;
const checks = [];

async function launch() {
  const launched = await chromium.launchPersistentContext(profileDir, {
    headless: false,
    ...(channel ? { channel } : {}),
    locale: 'zh-CN',
    viewport: { width: 1360, height: 900 },
  });
  launched.setDefaultTimeout(15000);
  return { context: launched, page: launched.pages()[0] ?? await launched.newPage() };
}

const checkOptions = extra => ({
  profileDir, expectedAccount, channel, signalTimeoutMs: signalTimeout * 1000, restarts: restartCount, log, ...extra,
});

try {
  log(`会话诊断：${group} 组｜检查点 ${plannedCheckpoints.join('、')} 分钟（0 表示立即检查）｜时长约 ${observeMinutes} 分钟`);
  log(`只读模式：不注销、不清除 Cookie、不创建草稿；专用配置目录摘要 ${report.profile.profile_id}`);
  ({ context, page } = await launch());

  // 基线：先做一次正常访问；未登录时按登录页提示等待本人扫码，轮询不刷新登录二维码。
  const quiet = () => {};
  let current = await checkSession(page, checkOptions({ probe: 'home', navigationTimeoutMs: 45000, signalTimeoutMs: Math.max(5000, Math.min(signalTimeout * 1000, 15000)) }));
  // 首次诊断立即落盘；等待扫码期间失败或进程退出也保留真实起始状态。
  checks.push({ ...current, check_index: 0, scheduled_offset_minutes: null, initial_probe: true });
  await patch({ checks, status: current.status });
  const loginDeadline = Date.now() + loginTimeout * 1000;
  let attempts = 1;
  const baselineWait = { attempts, last_status: current.status, ready_at: current.status === 'ready' ? current.checked_at : null };
  let announcedStatus = current.status;
  while (!stopping && (observeMinutes > 0 || values['wait-for-login']) && pendingStatuses.includes(current.status) && Date.now() < loginDeadline) {
    if (current.status !== announcedStatus) {
      announcedStatus = current.status;
      if (['waiting_scan', 'qr_expired'].includes(current.status)) log('请在专用浏览器里完成扫码并选择公众号；程序只读检查登录状态，不会刷新二维码或注销。');
      else if (current.status === 'network_error') log('当前为网络类失败，等待网络恢复后继续；不按登录过期处理。');
      else if (current.status === 'needs_attention') log('页面需要人工处理（平台验证或账号选择）；程序不会自动处理，只等待状态变化。');
      else if (current.status === 'timeout') log('页面在限定时间内没有出现可判断信号，按加载过慢处理并继续观察。');
    }
    await sleep(5000);
    if (stopping) break;
    current = await checkSession(page, checkOptions({ probe: 'no_refresh', signalTimeoutMs: 5000, log: quiet }));
    attempts += 1;
    baselineWait.attempts = attempts;
    baselineWait.last_status = current.status;
    if (current.status === 'ready' && !baselineWait.ready_at) baselineWait.ready_at = current.checked_at;
    await patch({ baseline_wait: baselineWait, status: current.status });
  }
  baselineWait.last_status = current.status;
  if (current.status === 'ready' && !baselineWait.ready_at) baselineWait.ready_at = current.checked_at;
  await patch({ baseline_wait: baselineWait, status: current.status });
  log(`基线检查：${current.status} — ${current.detail}`);

  // 单次诊断不重复计数；观察基线与首次访问分开，避免掩盖曾经失败的访问。
  if (observeMinutes > 0) checks.push({ ...current, check_index: checks.length, scheduled_offset_minutes: 0, baseline: true });
  else if (attempts > 1) checks.push({ ...current, check_index: checks.length, scheduled_offset_minutes: null });
  await patch({ checks, status: current.status });

  if (observeMinutes > 0 && !stopping && current.status === 'ready') {
    const startAt = Date.now();
    for (const offset of plannedCheckpoints) {
      if (stopping || offset === 0) continue;
      const remaining = startAt + offset * 60000 - Date.now();
      if (remaining > 0) {
        log(`下次检查在 ${offset} 分钟检查点（约 ${Math.round(remaining / 60000)} 分钟后）。`);
        await sleep(remaining);
      }
      if (stopping) break;
      const isLast = offset === plannedCheckpoints[plannedCheckpoints.length - 1];
      const plannedRestart = group === 'C' && restartAt === offset;

      const record = await checkSession(page, checkOptions({ probe: probeForCheck(isLast), checkIndex: checks.length, offsetMinutes: offset }));
      checks.push(record);
      log(`[${offset} 分钟] ${record.status} — ${record.detail}`);
      await patch({ checks, status: record.status, summary: summarizeChecks(checks, { plannedCheckpoints }) });
      if (record.status === 'cancelled') { finishReason = 'page_closed'; break; }

      if (plannedRestart && !stopping) {
        // 正常关闭并重启：记录重启前状态，重启后立即再做一次只读检查。
        log('执行计划内的正常关闭与重启对照（C 组）。');
        const before = { at: new Date().toISOString(), status: record.status, checked_at: record.checked_at, instance_id: record.session.instance_id };
        await context.close().catch(() => {});
        await sleep(3000);
        if (stopping) break;
        ({ context, page } = await launch());
        restartCount += 1;
        const after = await checkSession(page, checkOptions({ probe: 'home', checkIndex: checks.length, offsetMinutes: offset }));
        checks.push({ ...after, post_restart: true });
        report.restarts.push({ ...before, after_status: after.status, after_checked_at: after.checked_at, after_instance_id: after.session.instance_id });
        log(`重启后：${after.status} — ${after.detail}`);
        await patch({ checks, restarts: report.restarts, status: after.status });
        if (after.status === 'cancelled') { finishReason = 'page_closed'; break; }
      }
    }
  }

  const summary = summarizeChecks(checks, { plannedCheckpoints });
  const lastStatus = checks[checks.length - 1]?.status ?? 'cancelled';
  await patch({
    status: lastStatus,
    finish_reason: finishReason || (observeMinutes > 0 ? (baselineWait.ready_at ? 'completed' : 'baseline_not_ready') : 'single_check'),
    finished_at: new Date().toISOString(),
    summary,
  });
  console.log(`\n检查次数：${summary.checks_total}｜状态统计：${Object.entries(summary.statuses).map(([key, value]) => `${key}×${value}`).join('、')}`);
  console.log(`已记录检查点：${summary.completed_checkpoints.join('、')} 分钟${report.restarts.length ? `｜重启对照 ${report.restarts.length} 次` : ''}`);
  console.log(`会话报告：${reportPath}`);
  // 只有每个检查点都 ready 且观察按计划结束，才用 0 退出；中断或出现异常状态用 1。
  process.exitCode = checks.length && finishReason === '' && checks.every(check => check.status === 'ready') ? 0 : 1;
} catch (error) {
  // 不输出 Playwright 异常堆栈：其中可能包含带 token 的后台地址。
  const launchFailed = /Executable doesn't exist|launchPersistentContext|ProcessSingleton|Target page, context or browser has been closed/u.test(String(error?.message ?? ''));
  const message = launchFailed
    ? '浏览器未能启动：先执行 npm run browser:install，或使用 --channel chrome；并确认没有其他进程占用专用配置目录。'
    : '执行失败，可能为网络、浏览器被关闭或页面结构问题；未输出含凭据的异常堆栈。';
  await patch({ status: 'failed', finish_reason: finishReason || 'error', message, finished_at: new Date().toISOString(), summary: summarizeChecks(checks, { plannedCheckpoints }) });
  console.error(`结果：failed — ${message}`);
  process.exitCode = 1;
} finally {
  await context?.close().catch(() => {});
  console.log(`会话报告：${reportPath}`);
}
