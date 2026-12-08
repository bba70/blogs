import { parseArgs } from 'node:util';
import { mkdir, writeFile } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { randomUUID } from 'node:crypto';
import { chromium } from 'playwright';
import { waitForLogin, PreflightError } from './browser.mjs';
import { createTestDraft } from './draft.mjs';

const root = dirname(fileURLToPath(import.meta.url));
const { values } = parseArgs({ options: {
  help: { type: 'boolean', short: 'h' }, account: { type: 'string' },
  channel: { type: 'string' }, 'text-only': { type: 'boolean' },
  'profile-dir': { type: 'string', default: join(root, '.local/browser-profile') },
} });
if (values.help) {
  console.log('node draft-cli.mjs --account "公众号名称" --channel chrome [--text-only]\n每次运行仅新建一篇标注【同步验证】的测试草稿，默认包含生成的测试图片。不会发表/群发，不覆盖现有文章。\n失败或结果 unknown 后先按报告核对草稿箱，不自动重复保存。');
  process.exit(0);
}
if (!values.account || (values.channel && !['chrome', 'chromium', 'msedge'].includes(values.channel))) {
  console.error('必须指定 --account；--channel 仅支持 chrome、chromium、msedge。'); process.exit(1);
}
const id = randomUUID();
const label = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'short' }).format(new Date());
const title = `【同步验证】Node草稿箱 ${label} ${id.slice(0, 6)}`;
const body = `这是一篇仅用于草稿同步验证的测试文章，不用于正式发表。\n\n验证编号：${id}\n\n验证项目：Node 执行器复用本人登录状态，将中文标题、正文和测试图片保存到微信公众号草稿箱。\n\n保存后程序会重新打开草稿，核对内容是否真实保留。`;
const report = { verification_id: id, mode: 'draft-write', created_at: new Date().toISOString(), title, status: 'starting', image_requested: !values['text-only'], published: false };
const reportsDir = join(root, '.local/reports');
await mkdir(reportsDir, { recursive: true });
const reportPath = join(reportsDir, `draft-${id}.json`);
const checkpoint = async patch => {
  Object.assign(report, patch);
  await writeFile(reportPath, JSON.stringify(report, null, 2) + '\n', { mode: 0o600 });
};
await checkpoint({});
let context;
try {
  console.log(`将新建一篇测试草稿：${title}\n仅保存草稿，不点击发表。`);
  context = await chromium.launchPersistentContext(resolve(values['profile-dir']), { headless: false, ...(values.channel ? { channel: values.channel } : {}), locale: 'zh-CN', viewport: { width: 1360, height: 900 } });
  context.setDefaultTimeout(15000);
  const page = context.pages()[0] || await context.newPage();
  await page.goto('https://mp.weixin.qq.com/', { waitUntil: 'domcontentloaded', timeout: 45000 });
  await waitForLogin(page, 600000, () => console.log('请本人在专用浏览器里扫码并确认登录。'));
  const result = await createTestDraft(context, page, { title, body, account: values.account, image: !values['text-only'], checkpoint });
  await checkpoint(result);
  console.log(`验证成功：草稿 ${result.draft_id}，正文和 ${result.image_count} 张图片已回读核对。`);
} catch (error) {
  const status = error instanceof PreflightError ? error.status : report.draft_id ? 'saved_unverified' : report.save_attempted ? 'unknown' : 'failed';
  const message = error instanceof PreflightError ? error.message : '浏览器或页面操作失败；未输出可能含凭据的错误堆栈。';
  await checkpoint({ status, message });
  console.error(`结果：${status} — ${message}`);
  process.exitCode = 1;
} finally {
  await context?.close().catch(() => {});
  console.log(`验证报告：${reportPath}`);
}
