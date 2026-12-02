package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/bba70/blogs/internal/module/blog"
	"github.com/bba70/blogs/internal/module/media"
	"github.com/bba70/blogs/internal/pkg/markdownmedia"
)

type Store interface {
	Enqueue(context.Context, *Job) (*Job, error)
	Get(context.Context, string) (*Job, error)
	List(context.Context, int, int) ([]Job, int64, error)
	Heartbeat(context.Context, Worker) error
	Status(context.Context, string) (map[string]any, error)
	Claim(context.Context, Worker) (*Claim, error)
	Apply(context.Context, string, Event, *Result) error
	Retry(context.Context, string) (*Job, error)
}
type PostReader interface {
	GetPostByID(context.Context, int64) (*blog.Post, error)
}
type Service struct {
	repo              Store
	posts             PostReader
	images            media.Reader
	account, executor string
}

func NewService(repo Store, posts PostReader, images media.Reader, account, executor string) *Service {
	return &Service{repo: repo, posts: posts, images: images, account: account, executor: executor}
}
func authorize(p Principal) error {
	if !p.IsOwner {
		return ErrUnauthorized
	}
	return nil
}
func (s *Service) Create(ctx context.Context, p Principal, req CreateRequest) (*Job, error) {
	return s.create(ctx, p, req, false)
}
func (s *Service) create(ctx context.Context, p Principal, req CreateRequest, versionOnly bool) (*Job, error) {
	if err := authorize(p); err != nil {
		return nil, err
	}
	if !validDirection(req.Direction) || !safeKey(req.IdempotencyKey) || (req.OutputMode != "debug" && req.OutputMode != "deploy") || (req.Engine != "extension" && req.Engine != "web_editor") {
		return nil, ErrInvalid
	}
	j := &Job{ID: newID(), Direction: req.Direction, AccountKey: s.account, OutputMode: req.OutputMode, Engine: req.Engine, IdempotencyKey: req.IdempotencyKey, Status: "queued"}
	if req.Direction == "blog_to_wechat" {
		if req.PostID <= 0 || req.SourceURL != "" {
			return nil, ErrInvalid
		}
		post, err := s.posts.GetPostByID(ctx, req.PostID)
		if err != nil {
			return nil, err
		}
		if post == nil || post.Status != blog.StatusPublished || post.Kind != blog.KindArticle {
			return nil, ErrNotFound
		}
		snapshot := Snapshot{Title: post.Title, Markdown: post.Content, CoverURL: post.CoverURL, ConverterVersion: "markdown-v1", Media: []MediaRef{}}
		// Media file names are immutable. Hash actual bytes rather than mutable URLs.
		references := map[string]bool{}
		for _, imageURL := range markdownmedia.URLs([]byte(post.Content)) {
			references[imageURL] = true
		}
		if post.CoverURL != "" {
			references[post.CoverURL] = true
		}
		urls := make([]string, 0, len(references))
		for u := range references {
			urls = append(urls, u)
		}
		sort.Strings(urls)
		if len(urls) > 30 {
			return nil, ErrInvalid
		}
		for _, u := range urls {
			if !strings.HasPrefix(u, "/api/v1/media/") || strings.ContainsAny(u, "?#") {
				return nil, ErrInvalid
			}
			file, err := s.images.Open(strings.TrimPrefix(u, "/api/v1/media/"))
			if err != nil {
				return nil, ErrInvalid
			}
			data, readErr := io.ReadAll(io.LimitReader(file.Content, media.MaxImageSize+1))
			closeErr := file.Content.Close()
			if readErr != nil || closeErr != nil || len(data) > media.MaxImageSize {
				return nil, ErrInvalid
			}
			snapshot.Media = append(snapshot.Media, MediaRef{URL: u, SHA256: digest(data)})
		}
		j.Snapshot, _ = json.Marshal(snapshot)
		j.SourceVersion = digest(j.Snapshot)
		j.SourceKey = fmt.Sprintf("post:%d", post.ID)
		j.PostID = &post.ID
		j.Kind = "export"
		if !versionOnly && (req.SourceVersion == "" || req.SourceVersion != j.SourceVersion) {
			return nil, ErrConflict
		}
	} else {
		if req.PostID != 0 {
			return nil, ErrInvalid
		}
		key, u, err := sourceKey(req.SourceURL)
		if err != nil {
			return nil, err
		}
		j.SourceKey = key
		j.Kind = "import"
		j.SourceVersion = digest([]byte(key))
		j.Snapshot, _ = json.Marshal(Snapshot{SourceURL: u, ConverterVersion: "markdown-v1", Media: []MediaRef{}})
	}
	if versionOnly {
		return j, nil
	}
	return s.repo.Enqueue(ctx, j)
}
func (s *Service) PostStatus(ctx context.Context, p Principal, id int64) (map[string]any, error) {
	if err := authorize(p); err != nil {
		return nil, err
	}
	j, err := s.create(ctx, p, CreateRequest{Direction: "blog_to_wechat", PostID: id, IdempotencyKey: "version-probe", OutputMode: "debug", Engine: "extension"}, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"post_id": id, "source_version": j.SourceVersion, "eligible": true}, nil
}
func (s *Service) Scan(ctx context.Context, p Principal, key string) (*Job, error) {
	if err := authorize(p); err != nil {
		return nil, err
	}
	if !safeKey(key) {
		return nil, ErrInvalid
	}
	return s.repo.Enqueue(ctx, &Job{ID: newID(), Kind: "scan", Direction: "wechat_to_blog", AccountKey: s.account, SourceKey: "published-list", SourceVersion: key, OutputMode: "deploy", Engine: "extension", Snapshot: json.RawMessage(`{}`), IdempotencyKey: key})
}
func (s *Service) Get(ctx context.Context, p Principal, id string) (*Job, error) {
	if err := authorize(p); err != nil {
		return nil, err
	}
	return s.repo.Get(ctx, id)
}
func (s *Service) List(ctx context.Context, p Principal, page, per int) ([]Job, int64, error) {
	if err := authorize(p); err != nil {
		return nil, 0, err
	}
	if page < 1 || page > 1000000 || per < 1 || per > 50 {
		return nil, 0, ErrInvalid
	}
	return s.repo.List(ctx, page, per)
}
func (s *Service) Status(ctx context.Context, p Principal) (map[string]any, error) {
	if err := authorize(p); err != nil {
		return nil, err
	}
	return s.repo.Status(ctx, s.executor)
}
func (s *Service) Retry(ctx context.Context, p Principal, id string) (*Job, error) {
	if err := authorize(p); err != nil {
		return nil, err
	}
	return s.repo.Retry(ctx, id)
}
func (s *Service) validWorker(w Worker) bool {
	if w.ExecutorID != s.executor || w.AccountKey != s.account || !safeKey(w.InstanceID) {
		return false
	}
	for _, c := range w.Capabilities {
		if c != "extension" && c != "web_editor" {
			return false
		}
	}
	return true
}
func (s *Service) Heartbeat(ctx context.Context, w Worker) error {
	if !s.validWorker(w) {
		return ErrLease
	}
	switch w.WechatStatus {
	case "checking", "ready", "waiting_scan", "qr_expired", "needs_attention", "account_mismatch", "network_error", "timeout":
	default:
		return ErrInvalid
	}
	if w.BrowserStatus != "running" && w.BrowserStatus != "stopped" {
		return ErrInvalid
	}
	if w.ExtensionStatus != "connected" && w.ExtensionStatus != "disconnected" {
		return ErrInvalid
	}
	return s.repo.Heartbeat(ctx, w)
}
func (s *Service) Claim(ctx context.Context, w Worker) (*Claim, error) {
	if !s.validWorker(w) {
		return nil, ErrLease
	}
	return s.repo.Claim(ctx, w)
}
func (s *Service) Event(ctx context.Context, id string, e Event, result *Result) error {
	if !s.validWorker(e.Worker) || e.Sequence < 1 || e.Generation < 1 {
		return ErrLease
	}
	if result != nil {
		switch result.ErrorCode {
		case "", "network_error", "login_required", "account_mismatch", "conversion_failed", "media_failed", "write_unknown", "verification_failed", "executor_error":
		default:
			return ErrInvalid
		}
		if len(result.Warnings) > 20 {
			return ErrInvalid
		}
		for _, w := range result.Warnings {
			if w != "format_degraded" && w != "table_plaintext" && w != "formula_plaintext" {
				return ErrInvalid
			}
		}
	}
	return s.repo.Apply(ctx, id, e, result)
}
