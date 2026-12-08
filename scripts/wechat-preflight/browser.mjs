import { articleURL, articleKey, publishedArticles, mergeArticles, text, dateString } from './articles.mjs';

export class PreflightError extends Error {
  constructor(status, message) { super(message); this.status = status; }
}

export function capturePublished(page) {
  let articles = [];
  const pending = new Set();
  const listener = response => {
    let url;
    try { url = new URL(response.url()); } catch { return; }
    if (url.origin !== 'https://mp.weixin.qq.com' || !url.pathname.startsWith('/cgi-bin/')) return;
    if (!['xhr', 'fetch'].includes(response.request().resourceType())) return;
    const work = (async () => {
      try {
        const length = Number(response.headers()['content-length']);
        if (length > 4 * 1024 * 1024) return;
        const content = await response.text();
        if (content.length > 4 * 1024 * 1024) return;
        articles = mergeArticles(articles, publishedArticles(JSON.parse(content)));
      } catch { /* Non-JSON and unrelated backend responses are not article lists. */ }
    })();
    pending.add(work);
    void work.finally(() => pending.delete(work));
  };
  page.on('response', listener);
  return {
    async get() { await Promise.all([...pending]); return articles; },
    stop() { page.off('response', listener); },
  };
}

export async function loggedIn(page) {
  const url = new URL(page.url());
  if (url.origin !== 'https://mp.weixin.qq.com' || !url.pathname.startsWith('/cgi-bin/') || !url.searchParams.get('token')) return false;
  return !await page.getByText(/^(扫码登录|登录已过期|请重新登录|重新扫码)$/u).first().isVisible().catch(() => false);
}

export async function accountName(page, { waitForSelectors = true } = {}) {
  const pageAccount = await page.evaluate(() => {
    const value = globalThis.wx?.data?.nick_name;
    return typeof value === 'string' ? value : '';
  }).catch(() => '');
  if (text(pageAccount)) return text(pageAccount);
  for (const selector of ['.weui-desktop-account__nickname', '.weui-desktop-account__name', '.account_nickname', '#nickname']) {
    const locator = page.locator(selector).first();
    // 诊断循环自行管理总期限，不能在每个不存在的选择器上额外等待。
    if (!waitForSelectors && !await locator.count()) continue;
    const value = await locator.textContent({ timeout: 500 }).catch(() => '');
    if (text(value)) return text(value);
  }
  return '';
}

export async function waitForLogin(page, timeout, onWaiting) {
  const end = Date.now() + timeout;
  let announced = false;
  while (Date.now() < end) {
    if (page.isClosed()) throw new PreflightError('cancelled', '浏览器已关闭。');
    if (await loggedIn(page)) return;
    if (!announced) { onWaiting(); announced = true; }
    await page.waitForTimeout(700);
  }
  throw new PreflightError('login_required', '等待登录超时。请重新运行并在浏览器中完成微信扫码、确认及账号选择。');
}

async function domArticles(page) {
  const links = await page.locator('a[href]').evaluateAll(anchors => anchors.map(anchor => ({
    url: anchor.href,
    title: anchor.getAttribute('title') || anchor.querySelector('[title]')?.getAttribute('title') || anchor.innerText,
    date: anchor.closest('[class*="publish"], [class*="appmsg"], li')?.textContent?.match(/\d{4}[年/.-]\d{1,2}[月/.-]\d{1,2}/)?.[0] || '',
  })));
  return links.flatMap(link => {
    const url = articleURL(link.url);
    return url && text(link.title) ? [{ title: text(link.title), url, date: dateString(link.date), source: 'published_dom' }] : [];
  });
}

async function publishedPageVisible(page) {
  const url = new URL(page.url());
  if (/appmsgpublish|free_publish/u.test(url.pathname)) return true;
  return page.getByText(/^(已发表|发表记录|已发布)$/u).first().isVisible().catch(() => false);
}

async function enterPublished(page, capture, log, timeout) {
  // Use actual links and visible navigation; do not fabricate a private API URL.
  const nav = page.getByRole('link', { name: /^(已发表|发表记录|已发布)(\s*\d+)?$/u });
  if (await nav.count() === 1 && await nav.isVisible()) {
    await nav.click();
    await page.waitForLoadState('domcontentloaded').catch(() => {});
  }
  const end = Date.now() + timeout;
  let prompted = false;
  while (Date.now() < end) {
    if (page.isClosed()) throw new PreflightError('cancelled', '浏览器已关闭。');
    if (!await loggedIn(page)) throw new PreflightError('login_required', '公众号登录已失效，请重新运行并登录。');
    if ((await capture.get()).length || await publishedPageVisible(page)) return;
    if (!prompted) {
      log('未识别到唯一的已发表入口，请在刚打开的浏览器里点击自己的「已发表 / 发表记录」；程序会自动继续。');
      prompted = true;
    }
    await page.waitForTimeout(700);
  }
  throw new PreflightError('needs_attention', '未识别到已发表列表。没有猜测后台接口；请确认账号和列表页面。');
}

async function nextPage(page) {
  const selectors = [
    page.getByRole('button', { name: /^下一页$/u }),
    page.getByRole('link', { name: /^下一页$/u }),
    page.locator('a.weui-desktop-pagination__nav, button.weui-desktop-pagination__nav').filter({ hasText: /下一页/u }),
    page.locator('[aria-label="下一页"], [title="下一页"], .weui-desktop-pagination__next'),
  ];
  for (const locator of selectors) {
    if (await locator.count() !== 1 || !await locator.isVisible()) continue;
    if (await locator.isDisabled() || await locator.getAttribute('aria-disabled') === 'true') return null;
    if (/disabled/u.test(await locator.getAttribute('class') || '')) return null;
    return locator;
  }
  return null;
}

export async function scanPublished(page, capture, { maxPages = 3, manualTimeout = 120000, log = console.log } = {}) {
  await enterPublished(page, capture, log, manualTimeout);
  let articles = [];
  let pagesScanned = 0;
  let previousSignature = '';
  let boundary = 'pagination_not_identified';
  for (let index = 0; index < maxPages; index++) {
    // A bounded settle period allows the real page's XHR and DOM to update.
    await page.waitForTimeout(1800);
    if (!await loggedIn(page)) throw new PreflightError('login_required', '读取列表时登录失效。');
    const fromResponse = await capture.get();
    const fromDOM = await domArticles(page);
    articles = mergeArticles(mergeArticles(articles, fromResponse), fromDOM);
    pagesScanned++;
    log(`已检查第 ${pagesScanned} 页，累计发现 ${articles.length} 篇候选文章。`);
    const signature = JSON.stringify(fromDOM.map(item => item.url)) + JSON.stringify(fromResponse.map(item => item.url));
    if (index && signature === previousSignature) { boundary = 'page_did_not_advance'; break; }
    previousSignature = signature;
    const next = await nextPage(page);
    if (!next) break;
    if (index + 1 === maxPages) { boundary = 'max_pages'; break; }
    await next.click();
    await page.waitForLoadState('domcontentloaded').catch(() => {});
  }
  return { articles, pages_scanned: pagesScanned, scan_boundary: boundary, coverage: 'scanned_pages_only' };
}

export async function verifyArticle(context, candidate, { expectedAccount = '', expectedDate = '' } = {}) {
  const url = articleURL(candidate.url);
  if (!url) throw new PreflightError('unavailable', '不是允许的公开微信文章地址，或包含后台/预览凭据。');
  const page = await context.newPage();
  try {
    await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 45000 });
    try { await page.locator('#activity-name').waitFor({ state: 'visible', timeout: 20000 }); }
    catch {
      const body = await page.locator('body').innerText().catch(() => '');
      const status = /验证|访问过于频繁|环境异常/u.test(body) ? 'needs_attention' : 'unavailable';
      throw new PreflightError(status, '目标页未出现可验证的文章标题；可能需要人工验证、文章已删除或访问受限。');
    }
    const actualTitle = text(await page.locator('#activity-name').textContent());
    const account = text(await page.locator('#js_name, #profileBt .profile_nickname, .profile_nickname').first().textContent({ timeout: 3000 }).catch(() => ''));
    const content = text(await page.locator('#js_content').textContent({ timeout: 10000 }).catch(() => ''));
    const images = await page.locator('#js_content img, #js_content video, #js_content audio').count();
    const date = dateString(await page.locator('#publish_time').textContent({ timeout: 1500 }).catch(() => ''));
    const finalURL = articleURL(page.url());
    const canonical = articleURL(await page.locator('link[rel="canonical"]').getAttribute('href', { timeout: 500 }).catch(() => ''));
    if (!finalURL || actualTitle !== text(candidate.title)) throw new PreflightError('identity_mismatch', '目标文章的最终地址或标题与列表候选不一致。');
    const original = new URL(url);
    const final = new URL(finalURL);
    const bothShort = original.pathname.startsWith('/s/') && final.pathname.startsWith('/s/');
    const hasGroupID = target => target.searchParams.has('__biz') && (target.searchParams.has('mid') || target.searchParams.has('appmsgid')) && target.searchParams.has('idx');
    if ((bothShort || (hasGroupID(original) && hasGroupID(final))) && articleKey(url) !== articleKey(finalURL)) {
      throw new PreflightError('identity_mismatch', '最终文章的稳定地址标识与所选文章不一致，未仅凭同名标题判定成功。');
    }
    if (!account || (expectedAccount && account !== text(expectedAccount))) throw new PreflightError('identity_mismatch', '目标页公众号未识别，或与预期公众号名称不一致。');
    if (!content && !images) throw new PreflightError('unavailable', '目标文章正文为空，不能标记为已匹配。');
    if (expectedDate && date !== expectedDate) throw new PreflightError('identity_mismatch', '目标页发表日期未识别或与预期不一致。');
    // A second bound Page verifies the final address without relying on active tabs.
    const reopened = await context.newPage();
    try {
      await reopened.goto(finalURL, { waitUntil: 'domcontentloaded', timeout: 45000 });
      const reopenedTitle = text(await reopened.locator('#activity-name').textContent({ timeout: 20000 }));
      const reopenedAccount = text(await reopened.locator('#js_name, #profileBt .profile_nickname, .profile_nickname').first().textContent({ timeout: 3000 }));
      if (reopenedTitle !== actualTitle || reopenedAccount !== account || !articleURL(reopened.url())) throw new PreflightError('identity_mismatch', '文章链接重新打开后的身份核对失败。');
    } finally { await reopened.close(); }
    return { status: 'matched', article_url: url, final_url: finalURL, canonical_url: canonical, actual_title: actualTitle, account, date, body_characters: content.length, media_count: images, reopened: true };
  } catch (error) {
    if (error instanceof PreflightError) throw error;
    throw new PreflightError('timeout', '目标文章加载或身份核对超时；未将 HTTP 成功当作文章匹配成功。');
  } finally { await page.close().catch(() => {}); }
}
