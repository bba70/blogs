package moments

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bba70/blogs/internal/module/media"
)

const (
	MaxBodyLength = 2000
	MaxImages     = 4
	MaxUpload     = 5 << 20
	MaxURLLength  = 2048
	pageSize      = 20
)

var (
	ErrNotFound = errors.New("这条动态不存在或未公开。")
	ErrInput    = errors.New("请填写 2000 字以内的文字或添加图片，每条最多 4 张。")
	ErrImages   = errors.New("图片须为有效的 JPEG、PNG 或 GIF，本次上传合计不能超过 5 MB。")
	ErrImageURL = errors.New("图片链接须为有效的 http 或 https 地址。")

	driveFilePathPattern = regexp.MustCompile(`^/(?:file/d|d)/([A-Za-z0-9_-]{10,})(?:/|$)`)
	driveFileIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{10,}$`)
)

type ImageRef struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
}

type Entry struct {
	ID        int64      `json:"id"`
	Body      string     `json:"body"`
	Public    bool       `json:"public"`
	CreatedAt time.Time  `json:"created_at"`
	ImageIDs  []int64    `json:"image_ids"`
	Images    []ImageRef `json:"images"`
}

type Page struct {
	Entries    []Entry `json:"entries"`
	NextBefore int64   `json:"next_before"`
}

type Image struct {
	MIME string
	Data []byte
}

type Draft struct {
	Body       string
	Public     bool
	KeepImages []int64
	Images     [][]byte
	ImageURLs  []string
}

type store interface {
	Public(context.Context) (bool, error)
	SetPublic(context.Context, bool) error
	List(context.Context, bool, int64, int) ([]Entry, error)
	Get(context.Context, bool, int64) (Entry, error)
	GetImage(context.Context, bool, int64) (Image, error)
	Save(context.Context, int64, string, bool, []int64, []Image, []string) (Entry, error)
	Delete(context.Context, int64) error
}

type Service struct{ repo store }

func NewService(repo store) *Service { return &Service{repo: repo} }

func (s *Service) Public(ctx context.Context) (bool, error) { return s.repo.Public(ctx) }

func (s *Service) SetPublic(ctx context.Context, public bool) error {
	return s.repo.SetPublic(ctx, public)
}

func (s *Service) List(ctx context.Context, owner bool, before int64) (Page, error) {
	entries, err := s.repo.List(ctx, owner, before, pageSize+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Entries: entries}
	if len(entries) > pageSize {
		page.Entries = entries[:pageSize]
		page.NextBefore = entries[pageSize-1].ID
	}
	return page, nil
}

func (s *Service) Get(ctx context.Context, owner bool, id int64) (Entry, error) {
	return s.repo.Get(ctx, owner, id)
}

func (s *Service) GetImage(ctx context.Context, owner bool, id int64) (Image, error) {
	return s.repo.GetImage(ctx, owner, id)
}

func (s *Service) Save(ctx context.Context, id int64, draft Draft) (Entry, error) {
	body := strings.TrimSpace(draft.Body)
	count := len(draft.KeepImages) + len(draft.Images) + len(draft.ImageURLs)
	if (body == "" && count == 0) || utf8.RuneCountInString(body) > MaxBodyLength || count > MaxImages || (id == 0 && len(draft.KeepImages) != 0) {
		return Entry{}, ErrInput
	}
	images := make([]Image, 0, len(draft.Images))
	total := 0
	for _, data := range draft.Images {
		total += len(data)
		if total > MaxUpload {
			return Entry{}, ErrImages
		}
		ext, err := media.ValidateImage(data)
		if err != nil {
			return Entry{}, ErrImages
		}
		mime := map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".gif": "image/gif"}[ext]
		images = append(images, Image{MIME: mime, Data: data})
	}
	imageURLs := make([]string, 0, len(draft.ImageURLs))
	for _, raw := range draft.ImageURLs {
		normalized, err := normalizeExternalImageURL(raw)
		if err != nil {
			return Entry{}, err
		}
		imageURLs = append(imageURLs, normalized)
	}
	return s.repo.Save(ctx, id, body, draft.Public, draft.KeepImages, images, imageURLs)
}

func (s *Service) Delete(ctx context.Context, id int64) error { return s.repo.Delete(ctx, id) }

func normalizeExternalImageURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > MaxURLLength || strings.ContainsAny(trimmed, "\\\r\n\t ") {
		return "", ErrImageURL
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.User != nil || u.Host == "" {
		return "", ErrImageURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", ErrImageURL
	}
	if fileID := extractGoogleDriveFileID(u); fileID != "" {
		return "https://drive.google.com/thumbnail?id=" + fileID + "&sz=w1600", nil
	}
	return trimmed, nil
}

func extractGoogleDriveFileID(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	switch host {
	case "drive.google.com", "docs.google.com":
		if m := driveFilePathPattern.FindStringSubmatch(u.Path); len(m) == 2 {
			return m[1]
		}
		if id := u.Query().Get("id"); driveFileIDPattern.MatchString(id) &&
			(u.Path == "/open" || u.Path == "/uc" || u.Path == "/thumbnail") {
			return id
		}
	case "drive.usercontent.google.com":
		if id := u.Query().Get("id"); driveFileIDPattern.MatchString(id) {
			return id
		}
	}
	return ""
}
