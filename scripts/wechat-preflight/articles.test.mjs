import test from 'node:test';
import assert from 'node:assert/strict';
import { articleURL, articleKey, publishedArticles, mergeArticles, matchArticles } from './articles.mjs';

const first = 'https://mp.weixin.qq.com/s?__biz=account&mid=123&idx=1&sn=signature';
const second = 'https://mp.weixin.qq.com/s?__biz=account&mid=123&idx=2&sn=second';

test('reports only public article URLs and preserves signatures and article index', () => {
  assert.equal(articleURL(first.replaceAll('&', '&amp;')), first);
  for (const bad of ['https://mp.weixin.qq.com/cgi-bin/appmsg?token=secret', 'https://mp.weixin.qq.com/s?mid=1&token=secret', 'https://mp.weixin.qq.com/s?mid=1&tempkey=secret', 'https://mp.weixin.qq.com.evil.test/s/abc', 'javascript:alert(1)', 'https://evil.test/s/abc']) assert.equal(articleURL(bad), null);
  assert.notEqual(articleKey(first), articleKey(second));
});

test('extracts each article from nested JSON published groups, never drafts', () => {
  const body = { base_resp: { ret: 0 }, publish_page: JSON.stringify({ publish_list: [{ publish_info: JSON.stringify({ publish_time: 1727740800, appmsgex: [{ title: '文章一', link: first }, { title: '文章二', link: second }] }) }] }) };
  assert.deepEqual(publishedArticles(body).map(a => [a.title, a.url, a.date]), [['文章一', first, '2024-10-01'], ['文章二', second, '2024-10-01']]);
  assert.deepEqual(publishedArticles({ app_msg_list: [{ title: '草稿', link: first }] }), []);
  assert.deepEqual(publishedArticles({ ...body, base_resp: { ret: 200003 } }), []);
  assert.deepEqual(publishedArticles({ publish_page: 'broken json' }), []);
  assert.deepEqual(publishedArticles({ publish_list: [null, { appmsgex: [null, { title: '有效文章', link: first }] }] }).map(a => a.title), ['有效文章']);
});

test('tracking parameters do not duplicate grouped articles and DOM cannot replace list title', () => {
  const original = { title: '准确标题', url: first, date: '2026-10-18', source: 'published_response' };
  const merged = mergeArticles([original], [{ title: '准确标题 已发表', url: first + '&scene=1', source: 'published_dom' }, { title: '第二篇', url: second, source: 'published_dom' }]);
  assert.equal(merged.length, 2);
  assert.equal(merged[0].title, original.title);
});

test('same title is ambiguous; date disambiguates; absence never returns a random article', () => {
  const articles = [{ title: '同名', date: '2026-10-17', url: first }, { title: '同名', date: '2026-10-18', url: second }];
  assert.equal(matchArticles(articles, { title: '同名' }).status, 'ambiguous');
  assert.equal(matchArticles(articles, { title: '同名', date: '2026-10-18' }).candidates[0].url, second);
  assert.equal(matchArticles(articles, { title: '不存在' }).status, 'not_found_in_scan');
});
