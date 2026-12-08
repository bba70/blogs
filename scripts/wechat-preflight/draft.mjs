import { deflateSync } from 'node:zlib';
import { text } from './articles.mjs';
import { accountName, PreflightError } from './browser.mjs';

// A small generated image avoids sending existing private files as test data.
export function testPNG() {
  const width = 320, height = 160;
  const raw = Buffer.alloc((width * 3 + 1) * height);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const offset = y * (width * 3 + 1) + 1 + x * 3;
      raw[offset] = 24; raw[offset + 1] = 100 + Math.floor(x / 4); raw[offset + 2] = 140 + Math.floor(y / 3);
    }
  }
  const chunk = (type, data) => {
    const name = Buffer.from(type);
    const payload = Buffer.concat([name, data]);
    let crc = 0xffffffff;
    for (const byte of payload) {
      crc ^= byte;
      for (let bit = 0; bit < 8; bit++) crc = (crc >>> 1) ^ ((crc & 1) ? 0xedb88320 : 0);
    }
    const size = Buffer.alloc(4); size.writeUInt32BE(data.length);
    const checksum = Buffer.alloc(4); checksum.writeUInt32BE((crc ^ 0xffffffff) >>> 0);
    return Buffer.concat([size, payload, checksum]);
  };
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width, 0); header.writeUInt32BE(height, 4); header[8] = 8; header[9] = 2;
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', header), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}

export async function editorFields(page) {
  const choose = async selectors => {
    for (const selector of selectors) {
      const locator = page.locator(selector);
      if (await locator.count() === 1 && await locator.isVisible()) return locator;
    }
    throw new PreflightError('needs_attention', '未识别到唯一的标题或正文编辑区，已停止，避免写入错误位置。');
  };
  return {
    title: await choose(['.title-editor__input .ProseMirror[contenteditable="true"]:visible', '#title:visible', 'textarea[placeholder="请在这里输入标题"]:visible']),
    body: await choose(['.rich_media_content .ProseMirror[contenteditable="true"]:visible', '.rich_media_content[contenteditable="true"]:visible']),
  };
}

async function fieldText(locator) {
  return text(await locator.evaluate(element => 'value' in element ? element.value : element.innerText));
}

export async function createTestDraft(context, home, { title, body, account, image = true, checkpoint = async () => {}, log = console.log }) {
  if (!title.startsWith('【同步验证】') || !body.includes('仅用于草稿同步验证') || !account) {
    throw new PreflightError('invalid_test_input', '仅允许创建明确标注的同步测试稿，且必须指定公众号名称。');
  }
  const actualAccount = await accountName(home);
  if (!actualAccount || actualAccount !== text(account)) throw new PreflightError('identity_mismatch', '登录公众号未识别或与指定账号不一致，未创建草稿。');
  await home.getByRole('link', { name: '草稿箱', exact: true }).click();
  await home.getByRole('button', { name: '新的创作', exact: true }).click();
  const popupPromise = home.waitForEvent('popup', { timeout: 8000 }).catch(() => null);
  await home.locator('.weui-desktop-dropdown__list-ele__text').filter({ hasText: /^文章$/u }).click();
  const page = await popupPromise || home;
  await page.waitForLoadState('domcontentloaded');
  await page.waitForTimeout(1200);
  const fields = await editorFields(page);
  if (await fieldText(fields.title) || new URL(page.url()).searchParams.get('appmsgid')) {
    throw new PreflightError('not_empty_editor', '打开的不是空白新文章，已停止，避免覆盖已有草稿。');
  }
  await checkpoint({ status: 'editing', account: actualAccount });
  await fields.title.fill(title);
  await fields.body.fill(body);
  if (image) {
    const uploader = page.locator('input[type="file"][accept*="image/png"]');
    if (await uploader.count() !== 1) throw new PreflightError('needs_attention', '图片上传入口不唯一，未猜测上传位置。');
    await fields.body.focus();
    await fields.body.press('ControlOrMeta+End');
    await uploader.setInputFiles({ name: 'node-preflight.png', mimeType: 'image/png', buffer: testPNG() });
    try {
      await fields.body.locator('img[src*="mmbiz.qpic.cn"], img[src*="mmbiz.qlogo.cn"]').first().waitFor({ state: 'attached', timeout: 45000 });
    } catch { throw new PreflightError('image_failed', '测试图片尚未转存为微信图片地址，没有把未完成上传当作成功。'); }
  }
  if (await fieldText(fields.title) !== text(title) || !(await fieldText(fields.body)).includes(text(body))) {
    throw new PreflightError('editor_mismatch', '写入后的标题或正文与测试内容不一致，未执行保存。');
  }
  log('测试标题、正文及图片已进入编辑器，准备点击「保存为草稿」。');
  const save = page.getByText('保存为草稿', { exact: true });
  if (await save.count() !== 1 || !await save.isVisible()) throw new PreflightError('needs_attention', '未识别到唯一的保存草稿按钮。');
  let capturedID = '';
  let explicitFailure = false;
  const responses = [];
  let finish;
  const responsePromise = new Promise(resolve => { finish = resolve; });
  const timer = setTimeout(() => finish(null), 30000);
  const onResponse = async response => {
    try {
      const url = new URL(response.url());
      if (url.origin !== 'https://mp.weixin.qq.com' || url.pathname !== '/cgi-bin/operate_appmsg' || response.request().method() !== 'POST') return;
      const result = await response.json();
      const code = result?.base_resp?.ret ?? result?.ret;
      // A save may first issue a validation request without an ID. Do not close
      // the browser on that preliminary response while the real save is pending.
      responses.push({ keys: Object.keys(result), code: code == null ? null : Number(code) });
      if (result?.appMsgId != null || result?.appmsgid != null || (code != null && Number(code) !== 0)) finish(result);
    } catch { /* Non-JSON responses cannot confirm a save. */ }
  };
  page.on('response', onResponse);
  // Persist before the only save click. Never retry a possibly successful write.
  await checkpoint({ status: 'saving', save_attempted: true });
  try {
    await save.click();
    const result = await responsePromise;
    await checkpoint({ save_responses: responses });
    const code = result?.base_resp?.ret ?? result?.ret;
    if (code != null && Number(code) !== 0) {
      explicitFailure = true;
      await checkpoint({ status: 'save_rejected', platform_code: Number(code) });
      throw new PreflightError('save_rejected', `微信拒绝保存草稿（错误码 ${Number(code)}），未自动重试。`);
    }
    const value = result?.appMsgId ?? result?.appmsgid;
    if (value != null && /^\d+$/u.test(String(value))) capturedID = String(value);
    if (!capturedID) throw new PreflightError('unknown', '未取得微信返回的草稿 ID，保存结果待人工核对；不要直接重复运行。');
    await checkpoint({ status: 'saved_unverified', draft_id: capturedID });
    log(`微信已返回草稿 ID：${capturedID}，正在重新打开核对。`);
    const editURL = new URL(page.url());
    editURL.pathname = '/cgi-bin/appmsg';
    editURL.searchParams.set('t', 'media/appmsg_edit');
    editURL.searchParams.set('action', 'edit');
    editURL.searchParams.set('type', '77');
    editURL.searchParams.set('appmsgid', capturedID);
    const reopened = await context.newPage();
    try {
      await reopened.goto(editURL.href, { waitUntil: 'domcontentloaded', timeout: 45000 });
      await reopened.waitForTimeout(1500);
      const stored = await editorFields(reopened);
      const storedTitle = await fieldText(stored.title);
      const storedBody = await fieldText(stored.body);
      const imageCount = await stored.body.locator('img[src*="mmbiz.qpic.cn"], img[src*="mmbiz.qlogo.cn"]').count();
      if (storedTitle !== text(title) || !storedBody.includes(text(body)) || (image && imageCount < 1)) {
        throw new PreflightError('saved_unverified', '微信已返回草稿 ID，但重新打开后的标题、正文或图片核对失败。');
      }
      // Do not put the live editor URL (which contains the webpage token) in reports.
      return { status: 'draft_verified', account: actualAccount, draft_id: capturedID, title: storedTitle, body_verified: true, image_count: imageCount, reopened: true, published: false };
    } finally { await reopened.close().catch(() => {}); }
  } catch (error) {
    if (error instanceof PreflightError) throw error;
    throw new PreflightError(capturedID ? 'saved_unverified' : explicitFailure ? 'save_rejected' : 'unknown', '草稿保存或回读出现异常，保留本地记录，没有自动重复保存。');
  } finally {
    clearTimeout(timer);
    page.off('response', onResponse);
  }
}
