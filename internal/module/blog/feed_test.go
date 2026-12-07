package blog

import (
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRSSIncludesOnlyPublishedArticles(t *testing.T) {
	store := newFakeStore()
	published := time.Date(2026, time.November, 18, 10, 30, 0, 0, time.UTC)
	store.seedPost(Post{Title: "Go & 中文", Slug: "中文", Summary: "<script> & 正文", Kind: KindArticle, Status: StatusPublished, PublishedAt: &published})
	store.seedPost(Post{Title: "草稿", Slug: "draft", Kind: KindArticle, Status: StatusDraft})
	store.seedPost(Post{Title: "仅作者随笔", Slug: "essay", Kind: KindEssay, Status: StatusPublished})
	env := newAuthzEnvWithStore(t, store)

	for _, cookie := range []string{"", env.ownerCookie(t)} {
		res := env.do(t, http.MethodGet, "/api/v1/rss.xml?kind=essay&status=all", "", cookie)
		if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/rss+xml; charset=utf-8" {
			t.Fatalf("unexpected response: %d %s", res.Code, res.Header().Get("Content-Type"))
		}
		var feed rssFeed
		if err := xml.Unmarshal(res.Body.Bytes(), &feed); err != nil {
			t.Fatal(err)
		}
		if feed.Version != "2.0" || len(feed.Channel.Items) != 1 {
			t.Fatalf("unexpected feed: %+v", feed)
		}
		if req := store.lastListReq; req.PerPage != 20 || !req.OrderByPublished {
			t.Fatalf("unexpected feed query: %+v", req)
		}
		item := feed.Channel.Items[0]
		if item.Title != "Go & 中文" || item.Link != feedSiteURL+"posts/%E4%B8%AD%E6%96%87" || item.GUID != item.Link || item.PublishedAt != published.Format(time.RFC1123Z) || strings.Contains(item.Description, "<script>") {
			t.Fatalf("unexpected feed item: %+v", item)
		}
	}
}
