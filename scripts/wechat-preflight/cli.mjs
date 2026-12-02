import { parseArgs } from 'node:util';
import { mkdir, writeFile } from 'node:fs/promises';
import { resolve, dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { randomUUID } from 'node:crypto';
import { createInterface } from 'node:readline/promises';
import { articleURL, matchArticles, text } from './articles.mjs';
import { capturePublished, waitForLogin, accountName, scanPublished, verifyArticle, PreflightError } from './browser.mjs';

const root = dirname(fileURLToPath(import.meta.url));
const { values } = parseArgs({ options: {
  help: { type: 'boolean', short: 'h' },
  title: { type: 'string' }, date: { type: 'string' }, account: { type: 'string' },
  url: { type: 'string' }, channel: { type: 'string' },
  'max-pages': { type: 'string', default: '3' },
  'login-timeout': { type: 'string', default: '600' },
  'profile-dir': { type: 'string', default: join(root, '.local', 'browser-profile') },
} });

if (values.help) {
  console.log(`微信公众号文章定位原型（只读，不创建/修改/发表文章）

  npm start                         扫码登录，读取已发表列表，选择文章核对
  npm start -- --channel chrome      使用已安装的 Chrome，仍使用独立配置目录
  npm start -- --title "文章完整标题" --account "公众号名称"
  npm start -- --title "文章完整标题" --date 2026-10-18 --max-pages 5
  npm start -- --url "公开微信文章链接" --title "文章完整标题" --account "公众号名称"

  --url 只验证已知链接，不代表已完成列表发现。
  --login-timeout 默认 600 秒；--max-pages 默认 3（最多 20）。
  登录状态和脱敏报告保存在本目录 .local/，已被 Git 忽略。
  未识别到列表入口时，请在浏览器手动进入「已发表 / 发表记录」。
  Ctrl+C 退出并关闭本程序创建的浏览器，保留专用登录配置。
`);
  process.exit(0);
}

const maxPages = Number(values['max-pages']);
const loginTimeout = Number(values['login-timeout']);
if (!Number.isInteger(maxPages) || maxPages < 1 || maxPages > 20 || !Number.isInteger(loginTimeout) || loginTimeout < 10 || loginTimeout > 1800) {
  console.error('--max-pages 必须为 1–20，--login-timeout 必须为 10–1800 秒。');
  process.exit(1);
}
if (values.date && !/^\d{4}-\d{2}-\d{2}$/.test(values.date)) {
  console.error('--date 应为 YYYY-MM-DD。'); process.exit(1);
}
if (values.url && (!articleURL(values.url) || !values.title || !values.account)) {
  console.error('--url 模式必须提供公开微信文章 URL、--title 和 --account，以核对身份。'); process.exit(1);
}
if (values.channel && !['chrome', 'msedge', 'chromium'].includes(values.channel)) {
  console.error('--channel 仅支持 chrome、msedge 或 chromium。'); process.exit(1);
}

let context;
let capture;
let reader;
let ending = false;
const report = { verification_id: randomUUID(), mode: values.url ? 'known-url' : 'discover', checked_at: new Date().toISOString(), status: 'starting' };
async function close() {
  capture?.stop();
  reader?.close();
  await context?.close().catch(() => {});
}
async function finish(status, message) {
  if (ending) return;
  ending = true;
  report.status = status;
  if (message) report.message = message;
  await mkdir(join(root, '.local', 'reports'), { recursive: true });
  const path = join(root, '.local', 'reports', `${report.verification_id}.json`);
  await writeFile(path, JSON.stringify(report, null, 2) + '\n', { mode: 0o600 });
  console.log(`\n结果：${status}${message ? ' — ' + message : ''}\n验证报告：${path}`);
  await close();
  process.exitCode = status === 'matched' ? 0 : 1;
}
process.once('SIGINT', () => { void finish('cancelled', '用户取消验证。'); });
process.once('SIGTERM', () => { void finish('cancelled', '验证进程结束。'); });

try {
  const { chromium } = await import('playwright');
  const profileDir = resolve(values['profile-dir']);
  console.log('正在启动专用浏览器。请在弹出的窗口中完成公众号扫码登录；不会读取日常浏览器配置。');
  context = await chromium.launchPersistentContext(profileDir, {
    headless: false,
    ...(values.channel ? { channel: values.channel } : {}),
    locale: 'zh-CN', viewport: { width: 1360, height: 900 },
  });
  context.setDefaultTimeout(10000);
  if (values.url) {
    const result = await verifyArticle(context, { url: values.url, title: values.title }, { expectedAccount: values.account, expectedDate: values.date });
    Object.assign(report, result, { coverage: 'known_url_only' });
    console.log(`${result.actual_title}\n${result.final_url}\n公众号：${result.account}`);
    await finish('matched');
  } else {
    const page = context.pages()[0] || await context.newPage();
    capture = capturePublished(page);
    await page.goto('https://mp.weixin.qq.com/', { waitUntil: 'domcontentloaded', timeout: 45000 });
    await waitForLogin(page, loginTimeout * 1000, () => console.log('等待本人微信扫码、确认登录及选择公众号……程序会自动检测登录成功。'));
    const detectedAccount = await accountName(page);
    if (values.account && detectedAccount && text(values.account) !== detectedAccount) throw new PreflightError('identity_mismatch', '登录的公众号与 --account 不一致。');
    console.log(`已检测到后台登录${detectedAccount ? '：' + detectedAccount : '，公众号名称将在目标文章页继续核对'}。`);
    const scan = await scanPublished(page, capture, { maxPages });
    report.pages_scanned = scan.pages_scanned;
    report.scan_boundary = scan.scan_boundary;
    report.coverage = scan.coverage;
    report.candidates = scan.articles;
    if (!scan.articles.length) throw new PreflightError('needs_attention', '未捕获到真实已发表文章链接；可能列表尚未打开或页面结构有变化。');
    console.table(scan.articles.map((a, index) => ({ number: index + 1, title: a.title, date: a.date || '未识别', source: a.source })));
    let candidate;
    if (values.title) {
      const match = matchArticles(scan.articles, { title: values.title, date: values.date });
      if (match.status !== 'candidate') throw new PreflightError(match.status, match.status === 'ambiguous' ? '扫描范围中有多篇同名文章，请增加日期，或不传标题运行后选择明确记录。' : '本次扫描范围没有找到精确匹配，未宣称全部历史不存在。');
      candidate = match.candidates[0];
    } else {
      if (!process.stdin.isTTY) throw new PreflightError('selection_required', '已读取文章列表，请在终端运行后选择文章，或使用 --title 指定完整标题。');
      reader = createInterface({ input: process.stdin, output: process.stdout });
      const answer = await reader.question('请输入要验证的文章序号（q 退出）：');
      reader.close(); reader = null;
      if (answer.trim().toLowerCase() === 'q') throw new PreflightError('cancelled', '已读取列表，用户未选择文章。');
      if (!/^\d+$/.test(answer.trim())) throw new PreflightError('selection_required', '需要输入有效的文章序号。');
      candidate = scan.articles[Number(answer.trim()) - 1];
      if (!candidate) throw new PreflightError('selection_required', '文章序号超出范围。');
    }
    capture.stop();
    let expectedAccount = values.account || detectedAccount;
    if (!expectedAccount) {
      if (!process.stdin.isTTY) throw new PreflightError('account_required', '后台公众号名称未识别，请用 --account 显式指定预期公众号名称。');
      reader = createInterface({ input: process.stdin, output: process.stdout });
      expectedAccount = text(await reader.question('后台公众号名称未自动识别，请输入本次登录的公众号名称用于核对：'));
      reader.close(); reader = null;
      if (!expectedAccount) throw new PreflightError('account_required', '未提供预期公众号名称，不能核对文章归属。');
    }
    const result = await verifyArticle(context, candidate, { expectedAccount, expectedDate: values.date || candidate.date });
    Object.assign(report, result, { selected: candidate });
    console.log(`\n文章核对成功：${result.actual_title}\n公众号：${result.account}\nURL：${result.final_url}\n已用独立标签页重新打开核对。`);
    await finish('matched');
  }
} catch (error) {
  if (ending) { await close(); }
  else if (error instanceof PreflightError) await finish(error.status, error.message);
  else {
    // Do not dump Playwright exceptions: they can contain credential-bearing admin URLs.
    const missingBrowser = /Executable doesn't exist|browserType.launchPersistentContext/u.test(error.message || '');
    await finish('failed', missingBrowser ? '浏览器未能启动：先执行 npm run browser:install；或使用 --channel chrome。确认没有其他本原型进程占用专用配置目录。' : '执行失败，可能为网络、浏览器关闭或页面结构问题。请检查可见浏览器；未输出含凭据的异常堆栈。');
  }
}
