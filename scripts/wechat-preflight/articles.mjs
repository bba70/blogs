// Only public article addresses are allowed in reports. Never return admin URLs.
export function articleURL(value) {
  try {
    const url = new URL(String(value).replaceAll('&amp;', '&'), 'https://mp.weixin.qq.com');
    if (url.protocol !== 'https:' || url.hostname !== 'mp.weixin.qq.com' || url.port || url.username || url.password) return null;
    if (!/^\/s(?:\/[^/]+|\/?)$/.test(url.pathname)) return null;
    if (['token', 'ticket', 'tempkey', 'key', 'pass_ticket'].some(key => url.searchParams.has(key))) return null;
    if (url.searchParams.get('preview') === '1') return null;
    if (/^\/s\/?$/.test(url.pathname) && !['mid', 'appmsgid'].some(key => url.searchParams.has(key))) return null;
    url.hash = '';
    return url.href;
  } catch { return null; }
}

export function articleKey(value) {
  const url = new URL(value);
  const biz = url.searchParams.get('__biz');
  const mid = url.searchParams.get('mid') || url.searchParams.get('appmsgid');
  const idx = url.searchParams.get('idx');
  // Do not assume a missing article index means the first item in a group.
  if (biz && mid && idx) return `${biz}:${mid}:${idx}`;
  if (url.pathname.startsWith('/s/')) return url.pathname;
  return url.href;
}

export function text(value) {
  return String(value ?? '').replace(/\s+/gu, ' ').trim();
}

function object(value) {
  if (typeof value === 'string') {
    try { return JSON.parse(value); } catch { return null; }
  }
  return value && typeof value === 'object' ? value : null;
}

export function dateString(value) {
  if (typeof value === 'number' || /^\d{10,13}$/.test(String(value))) {
    const milliseconds = Number(value) * (Number(value) < 1e12 ? 1000 : 1);
    if (!Number.isFinite(milliseconds) || Number.isNaN(new Date(milliseconds).getTime())) return '';
    return new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(milliseconds);
  }
  const match = String(value ?? '').match(/(\d{4})[年/.-](\d{1,2})[月/.-](\d{1,2})/u);
  return match ? `${match[1]}-${match[2].padStart(2, '0')}-${match[3].padStart(2, '0')}` : '';
}

export function publishedArticles(body) {
  const root = object(body);
  if (!root || (root.base_resp?.ret != null && Number(root.base_resp.ret) !== 0)) return [];
  const page = object(root.publish_page);
  const groups = page?.publish_list ?? root.publish_list ?? root.free_publish_list;
  // Drafts and generic material responses intentionally do not count as published.
  if (!Array.isArray(groups)) return [];
  const articles = [];
  for (const group of groups) {
    if (!group || typeof group !== 'object') continue;
    const info = object(group.publish_info) ?? group;
    const items = info.appmsgex ?? info.news_item ?? info.appmsg_info ?? (info.title ? [info] : []);
    if (!Array.isArray(items)) continue;
    for (const item of items) {
      if (!item || typeof item !== 'object') continue;
      if (item.is_deleted === true || item.is_deleted === 1) continue;
      const url = articleURL(item.link ?? item.url ?? item.content_url);
      const title = text(item.title);
      if (url && title) articles.push({
        title, url,
        date: dateString(item.publish_time ?? info.publish_time ?? info.sent_info?.time ?? group.publish_time ?? item.create_time),
        source: 'published_response',
      });
    }
  }
  return articles;
}

export function mergeArticles(existing, incoming) {
  const result = new Map(existing.map(article => [articleKey(article.url), article]));
  for (const article of incoming) {
    const url = articleURL(article.url);
    if (!url || !text(article.title)) continue;
    const key = articleKey(url);
    const previous = result.get(key);
    // Prefer structured list metadata over DOM labels which may include status text.
    if (previous?.source === 'published_response' && article.source !== 'published_response') continue;
    result.set(key, { ...previous, ...article, title: text(article.title), url, date: article.date || previous?.date || '' });
  }
  return [...result.values()];
}

export function matchArticles(articles, { title, date } = {}) {
  const candidates = articles.filter(article => (!title || text(article.title) === text(title)) && (!date || article.date === date));
  return { status: !candidates.length ? 'not_found_in_scan' : candidates.length > 1 ? 'ambiguous' : 'candidate', candidates };
}
