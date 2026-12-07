package blog

import (
	"encoding/xml"
	"html"
	"net/http"
	"net/url"
	"time"
)

const feedSiteURL = "https://bba70.cloud/"

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description,omitempty"`
	PublishedAt string `xml:"pubDate"`
}

func (h *Handler) RSS(w http.ResponseWriter, r *http.Request) {
	// Always use public visibility, even when the reader sends an author's cookie.
	posts, _, err := h.svc.ListPosts(r.Context(), Viewer{}, ListPostsReq{
		Page: 1, PerPage: 20, Status: StatusPublished, Kind: KindArticle, OrderByPublished: true,
	})
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}

	channel := rssChannel{
		Title: "逃跑计划", Link: feedSiteURL, Description: "代码、产品与生活的记录。",
	}
	for _, post := range posts {
		link := feedSiteURL + "posts/" + url.PathEscape(post.Slug)
		published := post.CreatedAt
		if post.PublishedAt != nil {
			published = *post.PublishedAt
		}
		channel.Items = append(channel.Items, rssItem{
			Title: post.Title, Link: link, GUID: link,
			Description: html.EscapeString(post.Summary),
			PublishedAt: published.UTC().Format(time.RFC1123Z),
		})
	}

	body, err := xml.Marshal(rssFeed{Version: "2.0", Channel: channel})
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write(append([]byte(xml.Header), body...))
}
