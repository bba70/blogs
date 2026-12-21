package notion

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/bba70/blogs/internal/module/importer"
	"github.com/bba70/blogs/internal/module/media"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	repo         repository
	source       client
	images       *http.Client
	storage      importer.ImageStorage
	mediaManager *media.Manager
	mu           sync.RWMutex
	lastPoll     time.Time
	problem      string
}

func New(pool *pgxpool.Pool, storage importer.ImageStorage, token, id string) *Service {
	return &Service{repo: repository{pool}, storage: storage, source: newClient(token, id), images: newImageClient()}
}

func (s *Service) SetMediaManager(manager *media.Manager) {
	s.mediaManager = manager
}
func (s *Service) Run(ctx context.Context) {
	if s.source.token == "" {
		return
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		err := s.source.submissions(ctx, func(item submission) error { return s.process(ctx, item) })
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		s.lastPoll = time.Now()
		s.problem = ""
		if err != nil {
			s.problem = err.Error()
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *Service) process(ctx context.Context, item submission) error {
	ready, err := s.repo.pending(ctx, item)
	if err != nil {
		return errors.New("同步记录暂时无法保存")
	}
	if !ready {
		return nil
	}
	body, err := s.source.markdown(ctx, item)
	var saved []string
	if err == nil {
		body, saved, err = prepareImages(ctx, body, func(ctx context.Context, raw string) ([]byte, error) { return fetchImage(ctx, s.images, raw) }, s.storage, s.mediaManager)
	}
	if err == nil {
		var postID int64
		var coverURL string
		postID, coverURL, err = s.repo.apply(ctx, item, body)
		if err == nil {
			if s.mediaManager != nil && postID > 0 {
				s.mediaManager.SyncPostReferences(ctx, postID, coverURL, body)
			}
			return nil
		}
		if !errors.Is(err, errObsolete) && !errors.Is(err, errDeleted) {
			// A lost commit acknowledgement can still mean the article references these files.
			saved = nil
			err = errors.New("保存博文失败，将在下次轮询重试")
		}
	}
	for _, path := range saved {
		if cleanupErr := s.storage.Remove(path); cleanupErr != nil {
			slog.Warn("notion temporary image cleanup failed")
		}
	}
	if errors.Is(err, errObsolete) {
		return nil
	}
	if dbErr := s.repo.failed(ctx, item, err.Error()); dbErr != nil {
		return errors.New("同步结果暂时无法保存")
	}
	return nil
}

func (s *Service) results(ctx context.Context) (map[string]any, error) {
	rows, err := s.repo.recent(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	last, problem := s.lastPoll, s.problem
	s.mu.RUnlock()
	return map[string]any{"enabled": s.source.token != "", "last_poll": last, "problem": problem, "records": rows}, nil
}
