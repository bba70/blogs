package importer

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bba70/blogs/internal/module/blog"
	"github.com/bba70/blogs/internal/module/media"
)

type Store interface {
	Save(context.Context, *Preview) error
	Get(context.Context, string) (*Preview, error)
	Confirm(context.Context, string, string, string, string, *blog.Post) (*Confirmed, error)
	Cleanup(context.Context) error
}
type ImageStorage interface {
	media.Storage
	Remove(string) error
}
type Service struct {
	repo    Store
	storage ImageStorage
	images  *media.Service
}

func NewService(repo Store, storage ImageStorage) *Service {
	return &Service{repo: repo, storage: storage, images: media.NewService(storage)}
}
func (s *Service) Preview(ctx context.Context, owner bool, name string, data []byte) (*Preview, error) {
	if !owner {
		return nil, ErrUnauthorized
	}
	p, err := Parse(name, data)
	if err != nil {
		return nil, err
	}
	p.ExpiresAt = time.Now().UTC().Add(time.Hour)
	if err = s.repo.Save(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}
func (s *Service) Get(ctx context.Context, owner bool, id string) (*Preview, error) {
	if !owner {
		return nil, ErrUnauthorized
	}
	p, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Status != "confirmed" && time.Now().After(p.ExpiresAt) {
		return nil, ErrExpired
	}
	return p, nil
}
func (s *Service) Confirm(ctx context.Context, owner bool, id string, req ConfirmRequest) (result *Confirmed, err error) {
	if !owner {
		return nil, ErrUnauthorized
	}
	if req.IdempotencyKey == "" || len(req.IdempotencyKey) > 200 {
		return nil, ErrInvalid
	}
	p, err := s.Get(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	if p.Version != req.PreviewVersion {
		return nil, ErrConflict
	}
	if len(p.BlockingErrors) > 0 {
		return nil, ErrBlocked
	}
	for _, warning := range p.Warnings {
		if warning == "external_images_require_confirmation" && !req.AcceptExternalImages {
			return nil, ErrBlocked
		}
	}
	if req.Title == "" {
		req.Title = p.Manifest.Title
	}
	if req.Summary == "" {
		req.Summary = p.Manifest.Summary
	}
	if req.Tags == nil {
		req.Tags = p.Manifest.Tags
	}
	if req.Slug == "" {
		req.Slug = "import-" + p.Version[:20]
	}
	tags := []string{}
	seen := map[string]bool{}
	if len(req.Tags) > 50 {
		return nil, ErrInvalid
	}
	for _, tag := range req.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || utf8.RuneCountInString(tag) > 100 || strings.ContainsAny(tag, "\r\n\t") {
			return nil, ErrInvalid
		}
		for _, character := range tag {
			if unicode.IsControl(character) {
				return nil, ErrInvalid
			}
		}
		if !seen[tag] {
			tags = append(tags, tag)
			seen[tag] = true
		}
	}
	if strings.ContainsAny(req.Slug, "/\\?#\r\n\t ") {
		return nil, ErrInvalid
	}
	normalized := blog.CreatePostReq{Title: req.Title, Slug: req.Slug, Summary: req.Summary, Kind: blog.KindArticle, Status: blog.StatusDraft, Tags: tags}
	if err = normalized.Validate(); err != nil {
		return nil, ErrInvalid
	}
	options, _ := json.Marshal(struct {
		Version, Title, Slug, Summary string
		Tags                          []string
	}{p.Version, req.Title, req.Slug, req.Summary, tags})
	confirmedVersion := hash(options)
	if p.Status == "confirmed" {
		// An idempotent readback must still work when image storage is full or
		// unavailable; it must not create another temporary upload.
		return s.repo.Confirm(ctx, id, p.Version, req.IdempotencyKey, confirmedVersion, &blog.Post{})
	}
	// Each saved image gets a new unguessable name, so compensating a failed or
	// duplicate confirmation can only remove files owned by this call.
	saved := []string{}
	committed := false
	defer func() {
		if !committed {
			for _, u := range saved {
				_ = s.storage.Remove(u)
			}
		}
	}()
	replacements := map[string]string{}
	for _, asset := range p.Assets {
		u, uploadErr := s.images.Upload(ctx, true, asset.Content)
		if uploadErr != nil {
			return nil, uploadErr
		}
		saved = append(saved, u)
		replacements[asset.Path] = u
	}
	content, err := rewriteImages([]byte(p.Markdown), replacements)
	if err != nil {
		return nil, err
	}
	post := &blog.Post{Title: req.Title, Slug: req.Slug, Content: content, Summary: req.Summary, Status: blog.StatusDraft, Kind: blog.KindArticle, Tags: tags, CoverURL: replacements[p.Manifest.CoverPath]}
	result, err = s.repo.Confirm(ctx, id, p.Version, req.IdempotencyKey, confirmedVersion, post)
	if err == nil && !result.Duplicate {
		committed = true
	}
	return result, err
}
