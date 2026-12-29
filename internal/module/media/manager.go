package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bba70/blogs/internal/config"
	"github.com/bba70/blogs/internal/pkg/markdownmedia"
)

var retryBackoffs = []time.Duration{
	1 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	1 * time.Hour,
	6 * time.Hour,
}

type Manager struct {
	repo        *Repository
	local       *LocalStorage
	r2          ObjectStore
	purger      CachePurger
	fetcher     *SafeFetcher
	cache       *MemoryCache
	signer      *TokenSigner
	cfg         config.MediaConfig
	wakeCh      chan struct{}
	now         func() time.Time
	migrationMu sync.Mutex
	purgeMu     sync.Mutex
}

func NewManager(repo *Repository, local *LocalStorage, cfg config.MediaConfig) (*Manager, error) {
	fetcher, err := NewSafeFetcher(cfg.ProxyURL)
	if err != nil {
		return nil, err
	}
	var r2 ObjectStore
	if cfg.ManualOnly {
		if cfg.LocalCredentials == nil || cfg.R2Endpoint == "" || cfg.R2Bucket == "" {
			return nil, ErrR2Unconfigured
		}
		store := NewR2Store(cfg.R2Endpoint, cfg.R2Bucket, "", "", cfg.R2Region)
		store.localCredentials = cfg.LocalCredentials
		store.client.Transport = &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}
		store.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		r2 = store
		repo.manualOnly = true
	} else if cfg.R2Configured() {
		r2 = NewR2Store(cfg.R2Endpoint, cfg.R2Bucket, cfg.R2AccessKeyID, cfg.R2SecretAccessKey, cfg.R2Region)
	}
	var purger CachePurger
	if cfg.CFZoneID != "" && cfg.CFAPIToken != "" {
		purger = NewCloudflarePurger(cfg.CFZoneID, cfg.CFAPIToken)
	}
	cache := NewMemoryCache(cfg.CacheMaxBytes, time.Duration(cfg.CacheTTLSeconds)*time.Second)
	signer := NewTokenSigner(cfg.SigningSecret, time.Duration(cfg.PrivateTokenTTLSeconds)*time.Second)
	return &Manager{
		repo:    repo,
		local:   local,
		r2:      r2,
		purger:  purger,
		fetcher: fetcher,
		cache:   cache,
		signer:  signer,
		cfg:     cfg,
		wakeCh:  make(chan struct{}, 1),
		now:     time.Now,
	}, nil
}

func (m *Manager) Fetcher() *SafeFetcher { return m.fetcher }
func (m *Manager) Cache() *MemoryCache   { return m.cache }
func (m *Manager) R2Configured() bool    { return m.r2 != nil }

func (m *Manager) WakeWorker() {
	if m.cfg.ManualOnly {
		return
	}
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *Manager) PublicAssetURL(token string) string {
	if token == "" {
		return ""
	}
	if m.cfg.R2PublicBaseURL != "" {
		return m.cfg.R2PublicBaseURL + "/" + token
	}
	return "/api/v1/media/public/" + token
}

func (m *Manager) FullPurgeURL(token string) string {
	pathOrURL := m.PublicAssetURL(token)
	if strings.HasPrefix(pathOrURL, "http://") || strings.HasPrefix(pathOrURL, "https://") {
		return pathOrURL
	}
	if m.cfg.SitePublicOrigin != "" {
		return m.cfg.SitePublicOrigin + pathOrURL
	}
	return pathOrURL
}

// Run starts background workers for async R2 mirroring, CDN purge retries, and
// 30-day unreferenced asset recycling.
func (m *Manager) Run(ctx context.Context) {
	if m.cfg.ManualOnly {
		return
	}
	if m.repo == nil {
		return
	}
	if settings, err := m.repo.GetSettings(ctx); err == nil {
		m.cache.Configure(settings.CacheMaxBytes, time.Duration(settings.CacheTTLSeconds)*time.Second)
	}

	taskTicker := time.NewTicker(15 * time.Second)
	purgeTicker := time.NewTicker(1 * time.Minute)
	recycleTicker := time.NewTicker(1 * time.Hour)
	defer taskTicker.Stop()
	defer purgeTicker.Stop()
	defer recycleTicker.Stop()

	for {
		m.drainMirrorTasks(ctx, 10)
		select {
		case <-ctx.Done():
			return
		case <-m.wakeCh:
		case <-taskTicker.C:
		case <-purgeTicker.C:
			m.ProcessPendingPurges(ctx)
		case <-recycleTicker.C:
			m.RunRecyclePass(ctx)
		}
	}
}

// SyncPostReferences reconciles media references after creating or updating a post,
// invalidates related proxy memory cache, recomputes public access, and wakes the worker.
func (m *Manager) SyncPostReferences(ctx context.Context, postID int64, coverURL, content string) {
	if m.repo == nil || postID <= 0 {
		return
	}
	m.cache.InvalidateTag(fmt.Sprintf("post:%d", postID))
	items := make([]OwnerSlotURL, 0, 8)
	if c := strings.TrimSpace(coverURL); c != "" {
		items = append(items, OwnerSlotURL{Slot: "cover", SourceURL: c})
	}
	for _, raw := range markdownmedia.URLs([]byte(content)) {
		if u := strings.TrimSpace(raw); u != "" {
			items = append(items, OwnerSlotURL{Slot: "body", SourceURL: u})
		}
	}
	settings, err := m.repo.GetSettings(ctx)
	maxAttempts := 5
	if err == nil && settings.RetryMaxAttempts > 0 {
		maxAttempts = settings.RetryMaxAttempts
	}
	affectedAssets, enqueued, err := m.repo.ReconcileOwnerReferences(ctx, "post", postID, items, maxAttempts)
	if err != nil {
		slog.Warn("reconcile post media references failed", "post_id", postID, "error", err)
		return
	}
	m.recomputeAssets(ctx, affectedAssets)
	if len(enqueued) > 0 {
		m.WakeWorker()
	}
}

func (m *Manager) OnPostDeleted(ctx context.Context, postID int64) {
	if m.repo == nil || postID <= 0 {
		return
	}
	m.cache.InvalidateTag(fmt.Sprintf("post:%d", postID))
	affectedAssets, err := m.repo.DeleteOwnerReferences(ctx, "post", postID)
	if err != nil {
		slog.Warn("delete post media references failed", "post_id", postID, "error", err)
		return
	}
	m.recomputeAssets(ctx, affectedAssets)
}

func (m *Manager) SyncMomentReferences(ctx context.Context, momentID int64, imageURLs []string) {
	if m.repo == nil || momentID <= 0 {
		return
	}
	m.cache.InvalidateTag(fmt.Sprintf("moment:%d", momentID))
	items := make([]OwnerSlotURL, 0, len(imageURLs))
	for _, raw := range imageURLs {
		if u := strings.TrimSpace(raw); u != "" {
			items = append(items, OwnerSlotURL{Slot: "moment_image", SourceURL: u})
		}
	}
	settings, err := m.repo.GetSettings(ctx)
	maxAttempts := 5
	if err == nil && settings.RetryMaxAttempts > 0 {
		maxAttempts = settings.RetryMaxAttempts
	}
	affectedAssets, enqueued, err := m.repo.ReconcileOwnerReferences(ctx, "moment", momentID, items, maxAttempts)
	if err != nil {
		slog.Warn("reconcile moment media references failed", "moment_id", momentID, "error", err)
		return
	}
	m.recomputeAssets(ctx, affectedAssets)
	if len(enqueued) > 0 {
		m.WakeWorker()
	}
}

func (m *Manager) OnMomentDeleted(ctx context.Context, momentID int64) {
	if m.repo == nil || momentID <= 0 {
		return
	}
	m.cache.InvalidateTag(fmt.Sprintf("moment:%d", momentID))
	affectedAssets, err := m.repo.DeleteOwnerReferences(ctx, "moment", momentID)
	if err != nil {
		slog.Warn("delete moment media references failed", "moment_id", momentID, "error", err)
		return
	}
	m.recomputeAssets(ctx, affectedAssets)
}

// OnMomentsPublicChanged immediately recomputes public access for all assets
// referenced by moments whenever the global moments toggle flips.
func (m *Manager) OnMomentsPublicChanged(ctx context.Context, _ bool) {
	if m.repo == nil {
		return
	}
	m.cache.InvalidateTag("moments:all")
	assetIDs, err := m.repo.ListMomentReferencedAssetIDs(ctx)
	if err != nil {
		slog.Warn("list moment assets on visibility change failed", "error", err)
		return
	}
	m.recomputeAssets(ctx, assetIDs)
}

func (m *Manager) recomputeAssets(ctx context.Context, assetIDs []int64) {
	seen := make(map[int64]struct{}, len(assetIDs))
	for _, id := range assetIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		revokedToken, err := m.repo.RecomputeAssetState(ctx, id, m.FullPurgeURL)
		if err != nil {
			slog.Warn("recompute asset state failed", "asset_id", id, "error", err)
			continue
		}
		if revokedToken != "" {
			m.cache.InvalidateTag(fmt.Sprintf("asset:%d", id))
			m.cache.InvalidateTag("public:" + revokedToken)
			if m.cfg.ManualOnly {
				continue
			}
			go func() {
				purgeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				m.ProcessPendingPurges(purgeCtx)
			}()
		}
	}
}

// Resolve builds the ordered delivery tier plan for each requested URL after
// verifying owner/visitor visibility and reference existence.
func (m *Manager) Resolve(ctx context.Context, isOwner bool, req ResolveRequest) (ResolveResponse, error) {
	resp := ResolveResponse{Items: make([]ResolveItem, 0, len(req.URLs))}
	if len(req.URLs) == 0 {
		return resp, nil
	}
	if len(req.URLs) > 100 {
		req.URLs = req.URLs[:100]
	}

	settings, err := m.repo.GetSettings(ctx)
	if err != nil {
		return resp, err
	}
	usage, err := m.repo.GetProxyUsage(ctx, m.now(), settings)
	if err != nil {
		return resp, err
	}
	proxyExhausted := usage.Exhausted()

	if req.OwnerType == "preview" {
		if !isOwner {
			for _, u := range req.URLs {
				resp.Items = append(resp.Items, ResolveItem{
					SourceURL:  u,
					Authorized: false,
					Status:     "unauthorized",
					Tiers:      []DeliveryTier{},
				})
			}
			return resp, nil
		}
		for _, raw := range req.URLs {
			trimmed := strings.TrimSpace(raw)
			tiers := make([]DeliveryTier, 0, 3)
			if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
				tiers = append(tiers, DeliveryTier{Kind: "local", URL: trimmed})
			} else {
				if IsWhitelistedProxyURL(trimmed) && !proxyExhausted {
					tiers = append(tiers, DeliveryTier{
						Kind: "proxy",
						URL:  "/api/v1/media/preview-proxy?src=" + url.QueryEscape(trimmed),
					})
				}
				if direct := DirectDisplayURL(trimmed); direct != "" {
					tiers = append(tiers, DeliveryTier{Kind: "direct", URL: direct})
				}
			}
			resp.Items = append(resp.Items, ResolveItem{
				SourceURL:  trimmed,
				Authorized: true,
				Status:     "ok",
				Public:     false,
				Tiers:      tiers,
			})
		}
		return resp, nil
	}

	var (
		ownerInfo ContentOwnerInfo
		validRefs map[string]struct{}
	)
	switch req.OwnerType {
	case "post":
		ownerInfo, validRefs, err = m.repo.CheckPostAccess(ctx, isOwner, req.OwnerID, req.OwnerSlug)
	case "moment":
		ownerInfo, validRefs, err = m.repo.CheckMomentAccess(ctx, isOwner, req.OwnerID)
	default:
		return resp, fmt.Errorf("unsupported owner_type")
	}
	if err != nil {
		return resp, err
	}

	if !ownerInfo.Exists || (!isOwner && !ownerInfo.IsPublic) {
		status := "not_found"
		if ownerInfo.Exists && !isOwner {
			status = "unauthorized"
		}
		for _, raw := range req.URLs {
			resp.Items = append(resp.Items, ResolveItem{
				SourceURL:  strings.TrimSpace(raw),
				Authorized: false,
				Status:     status,
				Tiers:      []DeliveryTier{},
			})
		}
		return resp, nil
	}

	refRows, err := m.repo.GetReferencesByOwner(ctx, req.OwnerType, ownerInfo.OwnerID)
	if err != nil {
		return resp, err
	}
	refByURL := make(map[string]Reference, len(refRows))
	for _, ref := range refRows {
		refByURL[ref.SourceURL] = ref
	}

	for _, raw := range req.URLs {
		trimmed := strings.TrimSpace(raw)
		if _, ok := validRefs[trimmed]; !ok {
			resp.Items = append(resp.Items, ResolveItem{
				SourceURL:  trimmed,
				Authorized: false,
				Status:     "not_found",
				Tiers:      []DeliveryTier{},
			})
			continue
		}

		tiers := make([]DeliveryTier, 0, 4)
		ref, hasRef := refByURL[trimmed]
		var asset *Asset
		if hasRef && ref.AssetID != nil {
			if a, aErr := m.repo.GetAssetByID(ctx, *ref.AssetID); aErr == nil {
				asset = a
			}
		} else if strings.HasPrefix(trimmed, URLPrefix) {
			if a, aErr := m.repo.GetLegacyAliasAsset(ctx, trimmed); aErr == nil {
				asset = a
			}
		}

		// Tier 1: R2 / managed asset copy
		if asset != nil && ((asset.StorageBackend == "r2" && m.r2 != nil) || ref.ManualOverride) {
			if ownerInfo.IsPublic && asset.PublicEnabled {
				tiers = append(tiers, DeliveryTier{
					Kind: "r2",
					URL:  m.PublicAssetURL(asset.PublicToken),
				})
			} else if isOwner {
				tiers = append(tiers, DeliveryTier{
					Kind: "r2",
					URL:  m.signer.PrivateURL(asset.ID, ref.ID),
				})
			}
		}

		// A manual replacement supersedes its original, including on failure.
		if ref.ManualOverride {
			resp.Items = append(resp.Items, ResolveItem{SourceURL: trimmed, Authorized: true, Status: "ok", Public: ownerInfo.IsPublic, Tiers: tiers})
			continue
		}

		// Tier 2: Whitelisted Google Drive proxy (skip if quota exhausted)
		if IsWhitelistedProxyURL(trimmed) && !proxyExhausted {
			q := url.Values{}
			q.Set("owner_type", req.OwnerType)
			q.Set("owner_id", strconv.FormatInt(ownerInfo.OwnerID, 10))
			q.Set("src", trimmed)
			tiers = append(tiers, DeliveryTier{
				Kind: "proxy",
				URL:  "/api/v1/media/proxy?" + q.Encode(),
			})
		}

		// Tier 3: Local stored copy (for unmigrated local uploads or moment blobs)
		if strings.HasPrefix(trimmed, "/api/v1/media/") || strings.HasPrefix(trimmed, "/api/v1/moments/images/") {
			tiers = append(tiers, DeliveryTier{Kind: "local", URL: trimmed})
		}

		// Tier 4: Direct external URL (for both public visitors and authorized owner;
		// never for local paths or expiring Notion temporary URLs).
		if direct := DirectDisplayURL(trimmed); direct != "" {
			tiers = append(tiers, DeliveryTier{Kind: "direct", URL: direct})
		}

		resp.Items = append(resp.Items, ResolveItem{
			SourceURL:  trimmed,
			Authorized: true,
			Status:     "ok",
			Public:     ownerInfo.IsPublic,
			Tiers:      tiers,
		})
	}
	return resp, nil
}

// ServeProxy serves a whitelisted Google Drive image for a verified content reference.
// Always validates content visibility & reference existence BEFORE touching memory cache.
func (m *Manager) ServeProxy(ctx context.Context, isOwner bool, ownerType string, ownerID int64, sourceURL string) (CachedImage, bool, error) {
	trimmed := strings.TrimSpace(sourceURL)
	if !IsWhitelistedProxyURL(trimmed) {
		return CachedImage{}, false, &FetchError{Category: ErrorCategoryInvalidImage, Message: "url not in proxy whitelist"}
	}

	var (
		ownerInfo ContentOwnerInfo
		validRefs map[string]struct{}
		err       error
	)
	switch ownerType {
	case "post":
		ownerInfo, validRefs, err = m.repo.CheckPostAccess(ctx, isOwner, ownerID, "")
	case "moment":
		ownerInfo, validRefs, err = m.repo.CheckMomentAccess(ctx, isOwner, ownerID)
	default:
		return CachedImage{}, false, ErrNotFound
	}
	if err != nil {
		return CachedImage{}, false, err
	}
	if !ownerInfo.Exists {
		return CachedImage{}, false, ErrNotFound
	}
	if !isOwner && !ownerInfo.IsPublic {
		return CachedImage{}, false, ErrUnauthorized
	}
	if _, ok := validRefs[trimmed]; !ok {
		return CachedImage{}, false, ErrNotFound
	}

	cacheKey := fmt.Sprintf("proxy:%s:%d:%s", ownerType, ownerInfo.OwnerID, trimmed)
	if cached, hit := m.cache.Get(cacheKey); hit {
		return cached, ownerInfo.IsPublic, nil
	}

	settings, err := m.repo.GetSettings(ctx)
	if err != nil {
		return CachedImage{}, false, err
	}
	usage, err := m.repo.GetProxyUsage(ctx, m.now(), settings)
	if err != nil {
		return CachedImage{}, false, err
	}
	if usage.Exhausted() {
		return CachedImage{}, false, &FetchError{Category: ErrorCategoryQuotaExceeded, Message: "proxy quota exhausted"}
	}

	fetched, err := m.fetcher.Fetch(ctx, trimmed, true)
	if err != nil {
		return CachedImage{}, false, err
	}
	_ = m.repo.AddProxyUsage(ctx, m.now(), int64(len(fetched.Data)))
	img := CachedImage{
		Data:        fetched.Data,
		ContentType: fetched.ContentType,
		StoredAt:    m.now(),
	}
	tags := []string{
		fmt.Sprintf("%s:%d", ownerType, ownerInfo.OwnerID),
		"url:" + trimmed,
	}
	if ownerType == "moment" {
		tags = append(tags, "moments:all")
	}
	m.cache.Set(cacheKey, img, tags...)
	return img, ownerInfo.IsPublic, nil
}

// ServePreviewProxy serves a whitelisted Google Drive image for unsaved editor/composer preview (owner only).
func (m *Manager) ServePreviewProxy(ctx context.Context, isOwner bool, sourceURL string) (CachedImage, error) {
	if !isOwner {
		return CachedImage{}, ErrUnauthorized
	}
	trimmed := strings.TrimSpace(sourceURL)
	if !IsWhitelistedProxyURL(trimmed) {
		return CachedImage{}, &FetchError{Category: ErrorCategoryInvalidImage, Message: "url not in proxy whitelist"}
	}
	cacheKey := "preview:" + trimmed
	if cached, hit := m.cache.Get(cacheKey); hit {
		return cached, nil
	}
	settings, err := m.repo.GetSettings(ctx)
	if err != nil {
		return CachedImage{}, err
	}
	usage, err := m.repo.GetProxyUsage(ctx, m.now(), settings)
	if err != nil {
		return CachedImage{}, err
	}
	if usage.Exhausted() {
		return CachedImage{}, &FetchError{Category: ErrorCategoryQuotaExceeded, Message: "proxy quota exhausted"}
	}
	fetched, err := m.fetcher.Fetch(ctx, trimmed, true)
	if err != nil {
		return CachedImage{}, err
	}
	_ = m.repo.AddProxyUsage(ctx, m.now(), int64(len(fetched.Data)))
	img := CachedImage{Data: fetched.Data, ContentType: fetched.ContentType, StoredAt: m.now()}
	m.cache.Set(cacheKey, img, "preview", "url:"+trimmed)
	return img, nil
}

// ServePublicAsset serves a public R2/managed asset by its stable public_token.
// Always checks DB public_enabled BEFORE serving from cache.
func (m *Manager) ServePublicAsset(ctx context.Context, token string) (CachedImage, *Asset, error) {
	asset, err := m.repo.GetPublicAssetByToken(ctx, token)
	if err != nil {
		return CachedImage{}, nil, err
	}
	img, err := m.readAssetBytes(ctx, asset, "public:"+token)
	return img, asset, err
}

// ServePrivateAsset verifies the short-lived HMAC signature and owner identity
// (or valid active reference for that signed token) before reading from cache/R2.
func (m *Manager) ServePrivateAsset(ctx context.Context, isOwner bool, assetID, refID, exp int64, sig string) (CachedImage, *Asset, error) {
	if !m.signer.VerifyPrivate(assetID, refID, exp, sig) {
		return CachedImage{}, nil, ErrUnauthorized
	}
	if !isOwner {
		return CachedImage{}, nil, ErrUnauthorized
	}
	asset, err := m.repo.GetAssetByID(ctx, assetID)
	if err != nil {
		return CachedImage{}, nil, err
	}
	if refID > 0 {
		ref, err := m.repo.GetReferenceByID(ctx, refID)
		if err != nil || ref.AssetID == nil || *ref.AssetID != assetID {
			return CachedImage{}, nil, ErrNotFound
		}
	}
	img, err := m.readAssetBytes(ctx, asset, fmt.Sprintf("private:%d", assetID))
	return img, asset, err
}

// ServeLegacyURL resolves a migrated /api/v1/media/{name} URL via media_legacy_aliases.
// Returns (found, image, isPublic, err).
func (m *Manager) ServeLegacyURL(ctx context.Context, isOwner bool, legacyURL string) (bool, CachedImage, bool, error) {
	if m.repo == nil {
		return false, CachedImage{}, false, nil
	}
	asset, err := m.repo.GetLegacyAliasAsset(ctx, legacyURL)
	if errors.Is(err, ErrNotFound) {
		return false, CachedImage{}, false, nil
	}
	if err != nil {
		return false, CachedImage{}, false, err
	}
	if !asset.PublicEnabled && !isOwner {
		return true, CachedImage{}, false, ErrNotFound
	}
	img, err := m.readAssetBytes(ctx, asset, "legacy:"+legacyURL)
	if err != nil {
		return true, CachedImage{}, asset.PublicEnabled, err
	}
	return true, img, asset.PublicEnabled, nil
}

func (m *Manager) readAssetBytes(ctx context.Context, asset *Asset, extraTag string) (CachedImage, error) {
	cacheKey := fmt.Sprintf("asset:%d:%s", asset.ID, asset.SHA256)
	if cached, hit := m.cache.Get(cacheKey); hit {
		return cached, nil
	}
	var (
		data []byte
		ct   = asset.MIMEType
		err  error
	)
	if asset.StorageBackend == "r2" {
		if m.r2 == nil {
			return CachedImage{}, ErrR2Unconfigured
		}
		var r2CT string
		data, r2CT, err = m.r2.GetObject(ctx, asset.ObjectKey)
		if err != nil {
			return CachedImage{}, err
		}
		if ct == "" && r2CT != "" {
			ct = r2CT
		}
	} else {
		f, openErr := m.local.Open(asset.ObjectKey)
		if openErr != nil {
			return CachedImage{}, openErr
		}
		defer f.Content.Close()
		data, err = io.ReadAll(io.LimitReader(f.Content, MaxExternalImageSize+1))
		if err != nil {
			return CachedImage{}, err
		}
	}
	if SHA256Hex(data) != asset.SHA256 {
		return CachedImage{}, errors.New("asset integrity mismatch")
	}
	img := CachedImage{Data: data, ContentType: ct, StoredAt: m.now()}
	m.cache.Set(cacheKey, img, fmt.Sprintf("asset:%d", asset.ID), extraTag)
	return img, nil
}

// StoreBytesToR2 deduplicates bytes by SHA-256, uploads to R2 if absent, verifies
// presence, and returns the persisted Asset row.
func (m *Manager) StoreBytesToR2(ctx context.Context, data []byte) (*Asset, error) {
	if m.r2 == nil {
		return nil, ErrR2Unconfigured
	}
	mimeType, ext, w, h, err := ValidateAnyImage(data, MaxExternalImageSize)
	if err != nil {
		return nil, err
	}
	sum := SHA256Hex(data)
	key := R2ObjectKey(sum, ext)

	existing, lookupErr := m.repo.GetAssetBySHA256(ctx, sum)
	if lookupErr != nil && !errors.Is(lookupErr, ErrNotFound) {
		return nil, lookupErr
	}
	if existing != nil && existing.StorageBackend == "r2" {
		exists, _, headErr := m.r2.HeadObject(ctx, existing.ObjectKey)
		if headErr != nil {
			return nil, headErr
		}
		if exists {
			return existing, nil
		}
	}

	if err := m.r2.PutObject(ctx, key, mimeType, data); err != nil {
		return nil, err
	}
	exists, size, err := m.r2.HeadObject(ctx, key)
	if err != nil || !exists || (size >= 0 && size != int64(len(data))) {
		return nil, fmt.Errorf("r2 verification failed after upload for %s", key)
	}

	asset, _, err := m.repo.UpsertAssetBySHA256(ctx, Asset{
		SHA256:         sum,
		MIMEType:       mimeType,
		Extension:      ext,
		SizeBytes:      int64(len(data)),
		Width:          w,
		Height:         h,
		StorageBackend: "r2",
		ObjectKey:      key,
	})
	return asset, err
}

// StoreBytesDeduplicated stores to R2 when configured, otherwise saves to LocalStorage
// and creates/reuses the SHA-256 deduplicated Asset row.
func (m *Manager) StoreBytesDeduplicated(ctx context.Context, data []byte) (*Asset, error) {
	if m.r2 != nil {
		return m.StoreBytesToR2(ctx, data)
	}
	mimeType, ext, w, h, err := ValidateAnyImage(data, MaxExternalImageSize)
	if err != nil {
		return nil, err
	}
	sum := SHA256Hex(data)
	if existing, err := m.repo.GetAssetBySHA256(ctx, sum); err == nil {
		return existing, nil
	}
	localExt := ext
	if localExt == ".webp" {
		return nil, ErrInvalidImage
	}
	savedURL, err := m.local.Save(ctx, data, localExt)
	if err != nil {
		return nil, err
	}
	name, _ := mediaFileName(savedURL)
	asset, _, err := m.repo.UpsertAssetBySHA256(ctx, Asset{
		SHA256:         sum,
		MIMEType:       mimeType,
		Extension:      ext,
		SizeBytes:      int64(len(data)),
		Width:          w,
		Height:         h,
		StorageBackend: "local",
		ObjectKey:      name,
	})
	return asset, err
}

func (m *Manager) drainMirrorTasks(ctx context.Context, maxBatch int) {
	for i := 0; i < maxBatch; i++ {
		if ctx.Err() != nil {
			return
		}
		task, err := m.repo.ClaimNextMirrorTask(ctx)
		if err != nil || task == nil {
			return
		}
		m.executeMirrorTask(ctx, task)
	}
}

// StoreAttachment verifies the upload before Notion commits the new article.
// A failed import must not remove shared objects. Unlinked assets expire normally.
func (m *Manager) StoreAttachment(ctx context.Context, data []byte) (string, error) {
	ext, err := ValidateImage(data)
	if err != nil {
		return "", err
	}
	asset, err := m.StoreBytesToR2(ctx, data)
	if err != nil {
		return "", err
	}
	if err := m.verifyCopy(ctx, asset); err != nil {
		return "", err
	}
	id, err := randomHex(16)
	if err != nil {
		return "", err
	}
	source := URLPrefix + id + ext
	return source, m.repo.UpsertLegacyAlias(ctx, source, asset.ID, true)
}

// Open serves the existing export reader after local files have been offloaded.
func (m *Manager) Open(name string) (*ImageFile, error) {
	if !imageName.MatchString(name) {
		return nil, os.ErrNotExist
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	found, img, _, err := m.ServeLegacyURL(ctx, true, URLPrefix+name)
	if err != nil {
		return nil, err
	}
	if !found {
		return m.local.Open(name)
	}
	return &ImageFile{Name: name, Content: memoryFile{bytes.NewReader(img.Data)}}, nil
}

type memoryFile struct{ *bytes.Reader }

func (memoryFile) Close() error { return nil }

func (m *Manager) verifyCopy(ctx context.Context, asset *Asset) error {
	data, _, err := m.r2.GetObject(ctx, asset.ObjectKey)
	if err != nil || SHA256Hex(data) != asset.SHA256 {
		return errors.New("R2 副本校验失败，已保留原文件")
	}
	return nil
}

// Called only after read-back verification and a committed reference switch.
func (m *Manager) cleanupSource(ctx context.Context, kind, source string, asset *Asset, original []byte) (bool, error) {
	if kind != SourceLocalUpload && kind != SourceMomentBlob {
		return false, nil
	}
	ready, err := m.repo.CleanupReady(ctx, source, asset.ID)
	if err != nil || !ready {
		return false, err
	}
	found, img, _, err := m.ServeLegacyURL(ctx, true, source)
	if err != nil || !found || !bytes.Equal(img.Data, original) {
		return false, errors.New("旧地址读取校验失败")
	}
	if kind == SourceLocalUpload {
		err = m.local.DeleteURL(ctx, source)
	} else {
		matches := momentImageRe.FindStringSubmatch(source)
		if len(matches) != 2 {
			return false, ErrInvalidImage
		}
		id, parseErr := strconv.ParseInt(matches[1], 10, 64)
		if parseErr != nil {
			return false, parseErr
		}
		err = m.repo.ClearMomentBlob(ctx, id, original)
	}
	if err != nil {
		return false, err
	}
	return kind == SourceLocalUpload, m.repo.MarkLegacyAliasLocalDeleted(ctx, source)
}

func (m *Manager) executeMirrorTask(ctx context.Context, task *MirrorTask) {
	ref, err := m.repo.GetReferenceByID(ctx, task.ReferenceID)
	if err != nil {
		return
	}
	// Immutable local URLs already verified and offloaded need no second upload.
	if ref.AssetID != nil && (ref.SourceKind == SourceLocalUpload || ref.SourceKind == SourceMomentBlob) {
		if done, err := m.repo.IsOffloaded(ctx, ref.SourceURL, *ref.AssetID); err == nil && done {
			_ = m.repo.CompleteMirrorTaskFailure(ctx, task.ID, "succeeded", "", "", "", m.now())
			return
		}
	}
	if ref.Strategy != StrategyMirrorR2 || ref.ManualOverride {
		_ = m.repo.CompleteMirrorTaskFailure(ctx, task.ID, "succeeded", "", "", "", m.now())
		return
	}
	if m.r2 == nil {
		_ = m.repo.CompleteMirrorTaskFailure(ctx, task.ID, "needs_action", ErrorCategoryStorageUnconfigured,
			"尚未配置 Cloudflare R2 对象存储", "请在环境变量中配置 R2_ENDPOINT、R2_BUCKET、R2_ACCESS_KEY_ID 和 R2_SECRET_ACCESS_KEY 后手动重试。", m.now().Add(24*time.Hour))
		return
	}

	data, etag, lastMod, fetchErr := m.loadSourceBytes(ctx, ref)
	if fetchErr != nil {
		m.handleTaskFailure(ctx, task, fetchErr)
		return
	}

	asset, err := m.StoreBytesToR2(ctx, data)
	if err != nil {
		m.handleTaskFailure(ctx, task, &FetchError{
			Category:   ErrorCategoryTransient,
			Message:    "写入 R2 对象存储失败",
			ActionHint: "请检查 R2 凭据、存储桶权限与网络连接后重试。",
		})
		return
	}

	if ref.SourceKind == SourceLocalUpload || ref.SourceKind == SourceMomentBlob {
		if err := m.verifyCopy(ctx, asset); err != nil {
			m.handleTaskFailure(ctx, task, &FetchError{Category: ErrorCategoryTransient, Message: err.Error()})
			return
		}
	}
	oldAssetID, err := m.repo.CompleteMirrorTaskSuccess(ctx, task.ID, ref.ID, asset.ID, etag, lastMod)
	if err != nil {
		if errors.Is(err, ErrManifestChanged) {
			_ = m.repo.CompleteMirrorTaskFailure(ctx, task.ID, "succeeded", "", "", "", m.now())
		} else {
			m.handleTaskFailure(ctx, task, &FetchError{Category: ErrorCategoryTransient, Message: "更新图片引用失败"})
		}
		m.recomputeAssets(ctx, []int64{asset.ID})
		return
	}

	affected := []int64{asset.ID}
	if oldAssetID != nil && *oldAssetID != asset.ID {
		affected = append(affected, *oldAssetID)
	}
	m.recomputeAssets(ctx, affected)
	if _, err := m.cleanupSource(ctx, ref.SourceKind, ref.SourceURL, asset, data); err != nil {
		m.handleTaskFailure(ctx, task, &FetchError{Category: ErrorCategoryTransient, Message: "服务器副本清理失败"})
	}
	m.cache.InvalidateTag(fmt.Sprintf("%s:%d", ref.OwnerType, ref.OwnerID))
}

func (m *Manager) loadSourceBytes(ctx context.Context, ref *Reference) ([]byte, string, string, error) {
	switch ref.SourceKind {
	case SourceLocalUpload:
		name, ok := mediaFileName(ref.SourceURL)
		if !ok {
			return nil, "", "", &FetchError{Category: ErrorCategoryInvalidImage, Message: "本地图片地址格式无效"}
		}
		f, err := m.local.Open(name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				// Already migrated & cleaned? Check legacy alias!
				if aliasAsset, aErr := m.repo.GetLegacyAliasAsset(ctx, ref.SourceURL); aErr == nil && aliasAsset.StorageBackend == "r2" && m.r2 != nil {
					data, _, gErr := m.r2.GetObject(ctx, aliasAsset.ObjectKey)
					if gErr == nil {
						return data, "", "", nil
					}
				}
				return nil, "", "", &FetchError{
					Category:   ErrorCategoryNotFound,
					Message:    "本地上传文件不存在",
					ActionHint: "旧文件已不存在；如已有 R2 副本将继续保留，必要时可在媒体库替换。",
				}
			}
			return nil, "", "", &FetchError{Category: ErrorCategoryTransient, Message: "读取本地图片失败"}
		}
		defer f.Content.Close()
		data, err := io.ReadAll(io.LimitReader(f.Content, MaxExternalImageSize+1))
		if err != nil {
			return nil, "", "", &FetchError{Category: ErrorCategoryTransient, Message: "读取本地图片中断"}
		}
		return data, "", f.Modified.UTC().Format(time.RFC1123), nil

	case SourceMomentBlob:
		matches := momentImageRe.FindStringSubmatch(ref.SourceURL)
		if len(matches) != 2 {
			return nil, "", "", &FetchError{Category: ErrorCategoryInvalidImage, Message: "动态图片编号无效"}
		}
		imgID, _ := strconv.ParseInt(matches[1], 10, 64)
		_, data, err := m.repo.ReadMomentImageBlob(ctx, imgID)
		if err == nil && len(data) == 0 {
			_, img, _, readErr := m.ServeLegacyURL(ctx, true, ref.SourceURL)
			if readErr != nil || len(img.Data) == 0 {
				return nil, "", "", &FetchError{Category: ErrorCategoryTransient, Message: "动态图片副本暂不可用"}
			}
			return img.Data, "", "", nil
		}
		if err != nil {
			return nil, "", "", &FetchError{Category: ErrorCategoryNotFound, Message: "动态图片记录不存在"}
		}
		return data, "", "", nil

	case SourceGoogleDrive:
		fetched, err := m.fetcher.Fetch(ctx, ref.SourceURL, true)
		if err != nil {
			return nil, "", "", err
		}
		return fetched.Data, fetched.ETag, fetched.LastModified, nil

	default:
		fetched, err := m.fetcher.Fetch(ctx, ref.SourceURL, false)
		if err != nil {
			return nil, "", "", err
		}
		return fetched.Data, fetched.ETag, fetched.LastModified, nil
	}
}

func (m *Manager) handleTaskFailure(ctx context.Context, task *MirrorTask, err error) {
	category := ErrorCategoryTransient
	msg := err.Error()
	hint := "系统将按退避间隔自动重试，你也可以处理问题后点击手动重试。"
	var fe *FetchError
	if errors.As(err, &fe) {
		category = fe.Category
		msg = fe.Message
		if fe.ActionHint != "" {
			hint = fe.ActionHint
		}
	}

	status := "failed"
	if category == ErrorCategoryAuthRequired || category == ErrorCategoryInvalidImage || category == ErrorCategoryNotFound || category == ErrorCategoryStorageUnconfigured {
		status = "needs_action"
	} else if task.Attempts >= task.MaxAttempts {
		status = "needs_action"
		hint = "已达到自动重试上限，请检查来源可用性或网络配置后手动重试。"
	}

	backoff := retryBackoffs[len(retryBackoffs)-1]
	idx := task.Attempts - 1
	if idx >= 0 && idx < len(retryBackoffs) {
		backoff = retryBackoffs[idx]
	}
	nextRetry := m.now().Add(backoff)
	_ = m.repo.CompleteMirrorTaskFailure(ctx, task.ID, status, category, msg, hint, nextRetry)
}

func (m *Manager) ProcessPendingPurges(ctx context.Context) {
	if m.cfg.ManualOnly {
		return
	}
	if m.repo == nil {
		return
	}
	m.purgeMu.Lock()
	defer m.purgeMu.Unlock()
	pending, err := m.repo.ListPendingPurges(ctx, 20)
	if err != nil {
		return
	}
	for _, a := range pending {
		if ctx.Err() != nil {
			return
		}
		target := a.URL
		if strings.HasPrefix(target, URLPrefix+"public/") {
			target = m.FullPurgeURL(strings.TrimPrefix(target, URLPrefix+"public/"))
		}
		failure := ""
		switch {
		case m.purger == nil || (!strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://")):
			failure = "CDN 清理配置不完整"
		case m.purger.PurgeURLs(ctx, []string{target}) != nil:
			failure = "CDN 清理失败，等待重试"
		}
		if err := m.repo.MarkPurgeResult(ctx, a, failure); err != nil {
			slog.Warn("record CDN purge result failed", "asset_id", a.AssetID)
		}
	}
}

// RunRecyclePass permanently deletes blog-managed R2 copies that have remained
// unreferenced for at least settings.RetentionDays (default 30 days).
// Never deletes Google Drive, Notion, or external originals.
func (m *Manager) RunRecyclePass(ctx context.Context) int {
	if m.cfg.ManualOnly {
		return 0
	}
	if m.repo == nil {
		return 0
	}
	settings, err := m.repo.GetSettings(ctx)
	if err != nil {
		return 0
	}
	days := settings.RetentionDays
	if days <= 0 {
		days = 30
	}
	cutoff := m.now().Add(-time.Duration(days) * 24 * time.Hour)
	candidates, err := m.repo.ListExpiredUnreferencedAssets(ctx, cutoff, 50)
	if err != nil {
		return 0
	}
	deletedCount := 0
	for _, asset := range candidates {
		if ctx.Err() != nil {
			break
		}
		deleted, key, backend, err := m.repo.DeleteAssetIfStillUnreferenced(ctx, asset.ID, cutoff)
		if err != nil || !deleted {
			continue
		}
		m.cache.InvalidateTag(fmt.Sprintf("asset:%d", asset.ID))
		if backend == "r2" && m.r2 != nil {
			if delErr := m.r2.DeleteObject(ctx, key); delErr != nil {
				slog.Warn("r2 delete during recycling failed", "object_key", key, "error", delErr)
			}
		}
		deletedCount++
	}
	return deletedCount
}

// Admin operations

func (m *Manager) GetOverview(ctx context.Context) (Overview, error) {
	settings, err := m.repo.GetSettings(ctx)
	if err != nil {
		return Overview{}, err
	}
	usage, err := m.repo.GetProxyUsage(ctx, m.now(), settings)
	if err != nil {
		return Overview{}, err
	}
	r2Bytes, localBytes, assetCount, recyclingCount, refCount, pendingTasks, failedTasks, err := m.repo.GetStorageCounts(ctx)
	if err != nil {
		return Overview{}, err
	}
	cacheUsed, cacheMax, cacheItems := m.cache.Stats()
	runs, _ := m.repo.ListMigrationRuns(ctx, 1)
	var latestRun *MigrationRun
	if len(runs) > 0 {
		latestRun = &runs[0]
	}

	alerts := make([]AdminAlert, 0)
	if m.cfg.ManualOnly {
		alerts = append(alerts, AdminAlert{Level: "info", Code: "local_manual_r2", Message: "本地 R2 手动模式。上传图片会写入真实存储桶。迁移、自动转存和回收已暂停。已接入仅表示配置就绪。"})
	}
	if pending, err := m.repo.ListPendingPurges(ctx, 1); !m.cfg.ManualOnly && err == nil && len(pending) > 0 {
		alerts = append(alerts, AdminAlert{Level: "warning", Code: "cdn_purge_pending", Message: "公开地址已撤销，仍有 CDN 缓存待清理。系统将自动重试，请检查站点域名和 Cloudflare 清理配置。"})
	}
	if !m.R2Configured() {
		alerts = append(alerts, AdminAlert{
			Level:   "info",
			Code:    "r2_unconfigured",
			Message: "尚未配置 Cloudflare R2，图片目前通过白名单代理、本地存储与外链降级展示；配置 R2 环境变量后可开启异步转存与历史迁移。",
		})
	}
	if usage.DailyExceeded {
		alerts = append(alerts, AdminAlert{
			Level:   "warning",
			Code:    "proxy_daily_quota_exceeded",
			Message: "今日白名单代理额度已耗尽，访客请求已自动跳过代理并进入后续降级步骤；已有 R2 副本不受影响。",
		})
	}
	if usage.MonthlyExceeded {
		alerts = append(alerts, AdminAlert{
			Level:   "warning",
			Code:    "proxy_monthly_quota_exceeded",
			Message: "本月白名单代理额度已耗尽，访客请求已自动跳过代理并进入后续降级步骤；可在下方调整限额。",
		})
	}
	if settings.R2StorageLimitBytes > 0 && r2Bytes >= settings.R2StorageLimitBytes {
		alerts = append(alerts, AdminAlert{
			Level:   "warning",
			Code:    "r2_storage_limit_exceeded",
			Message: "R2 已用容量达到设定上限，已有副本仍可正常访问，建议清理回收期资源或调高上限。",
		})
	}
	if failedTasks > 0 {
		alerts = append(alerts, AdminAlert{
			Level:   "error",
			Code:    "mirror_tasks_failed",
			Message: fmt.Sprintf("有 %d 项图片转存或来源检查任务失败或需人工处理，请在「转存任务」中查看原因并重试。", failedTasks),
		})
	}

	return Overview{
		ManualOnly:         m.cfg.ManualOnly,
		R2Configured:       m.R2Configured(),
		ProxyConfigured:    m.fetcher.proxyConfigured,
		CFPurgeConfigured:  m.purger != nil,
		R2UsedBytes:        r2Bytes,
		LocalUsedBytes:     localBytes,
		AssetCount:         assetCount,
		RecyclingCount:     recyclingCount,
		ReferenceCount:     refCount,
		PendingTaskCount:   pendingTasks,
		FailedTaskCount:    failedTasks,
		CacheUsedBytes:     cacheUsed,
		CacheMaxBytes:      cacheMax,
		CacheItemCount:     cacheItems,
		ProxyUsage:         usage,
		Settings:           settings,
		Alerts:             alerts,
		LatestMigrationRun: latestRun,
	}, nil
}

func (m *Manager) UpdateSettings(ctx context.Context, s Settings) (Settings, error) {
	if s.ProxyDailyLimitBytes < 0 || s.ProxyMonthlyLimitBytes < 0 || s.R2StorageLimitBytes < 0 ||
		s.CacheMaxBytes < 0 || s.CacheTTLSeconds < 0 || s.RetryMaxAttempts < 1 || s.RetryMaxAttempts > 20 ||
		s.RetentionDays < 1 || s.RetentionDays > 3650 {
		return Settings{}, fmt.Errorf("invalid media settings values")
	}
	updated, err := m.repo.UpdateSettings(ctx, s)
	if err != nil {
		return Settings{}, err
	}
	m.cache.Configure(updated.CacheMaxBytes, time.Duration(updated.CacheTTLSeconds)*time.Second)
	return updated, nil
}

func (m *Manager) ListAssets(ctx context.Context, filter, query string) ([]AssetView, []ReferenceItem, error) {
	settings, err := m.repo.GetSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	assets, unlinked, err := m.repo.ListAssetsWithReferences(ctx, filter, query)
	if err != nil {
		return nil, nil, err
	}
	now := m.now()
	for i := range assets {
		a := &assets[i]
		if a.PublicEnabled {
			a.PublicURL = m.PublicAssetURL(a.PublicToken)
			a.PreviewURL = a.PublicURL
		} else {
			a.PreviewURL = m.signer.PrivateURL(a.ID, 0)
		}
		if a.UnreferencedSince != nil {
			deadline := a.UnreferencedSince.Add(time.Duration(settings.RetentionDays) * 24 * time.Hour)
			remaining := int(math.Ceil(deadline.Sub(now).Hours() / 24))
			if remaining < 0 {
				remaining = 0
			}
			a.DaysUntilPurge = &remaining
		}
	}
	return assets, unlinked, nil
}

func (m *Manager) UpdateReferenceStrategy(ctx context.Context, refID int64, strategy string) (*Reference, error) {
	if strategy != StrategyMirrorR2 && strategy != StrategyExternalOnly {
		return nil, fmt.Errorf("strategy must be %q or %q", StrategyMirrorR2, StrategyExternalOnly)
	}
	settings, err := m.repo.GetSettings(ctx)
	maxAttempts := 5
	if err == nil && settings.RetryMaxAttempts > 0 {
		maxAttempts = settings.RetryMaxAttempts
	}
	ref, err := m.repo.UpdateReferenceStrategy(ctx, refID, strategy, maxAttempts)
	if err != nil {
		return nil, err
	}
	if strategy == StrategyMirrorR2 {
		m.WakeWorker()
	}
	return ref, nil
}

func (m *Manager) ListTasks(ctx context.Context) ([]MirrorTask, error) {
	return m.repo.ListTasks(ctx, 200)
}

func (m *Manager) RetryTask(ctx context.Context, taskID int64) (*MirrorTask, error) {
	settings, err := m.repo.GetSettings(ctx)
	maxAttempts := 5
	if err == nil && settings.RetryMaxAttempts > 0 {
		maxAttempts = settings.RetryMaxAttempts
	}
	task, err := m.repo.ManualRetryTask(ctx, taskID, maxAttempts)
	if err != nil {
		return nil, err
	}
	m.WakeWorker()
	return task, nil
}

func (m *Manager) PreviewAssetReplacement(ctx context.Context, assetID int64) (ReplacePreview, error) {
	return m.repo.BuildReplacePreview(ctx, assetID)
}

func (m *Manager) ConfirmAssetReplacement(ctx context.Context, oldAssetID int64, manifestHash string, newImageData []byte) (Asset, ReplacePreview, error) {
	if _, _, _, _, err := ValidateAnyImage(newImageData, MaxExternalImageSize); err != nil {
		return Asset{}, ReplacePreview{}, err
	}
	// Check manifest before storing bytes so we avoid unnecessary uploads if already stale.
	currentPreview, err := m.repo.BuildReplacePreview(ctx, oldAssetID)
	if err != nil {
		return Asset{}, ReplacePreview{}, err
	}
	if currentPreview.ManifestHash != manifestHash {
		return Asset{}, currentPreview, ErrManifestChanged
	}

	newAsset, err := m.StoreBytesDeduplicated(ctx, newImageData)
	if err != nil {
		return Asset{}, ReplacePreview{}, err
	}

	if newAsset.StorageBackend == "r2" {
		if err := m.verifyCopy(ctx, newAsset); err != nil {
			return Asset{}, currentPreview, err
		}
	}
	preview, revokedTokens, affectedOwners, err := m.repo.ReplaceAssetReferencesTx(ctx, oldAssetID, newAsset.ID, manifestHash, m.FullPurgeURL)
	if err != nil {
		return Asset{}, preview, err
	}
	m.cache.InvalidateTag(fmt.Sprintf("asset:%d", oldAssetID))
	m.cache.InvalidateTag(fmt.Sprintf("asset:%d", newAsset.ID))
	for _, tok := range revokedTokens {
		m.cache.InvalidateTag("public:" + tok)
	}
	for _, tag := range affectedOwners {
		m.cache.InvalidateTag(tag)
	}
	if len(revokedTokens) > 0 {
		go func() {
			purgeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			m.ProcessPendingPurges(purgeCtx)
		}()
	}
	refreshed, err := m.repo.GetAssetByID(ctx, newAsset.ID)
	if err != nil {
		return *newAsset, preview, nil
	}
	return *refreshed, preview, nil
}

// StartHistoricalMigration kicks off an explicit, author-triggered historical migration
// to Cloudflare R2. It never deletes Drive, Notion, or external originals, and only
// deletes a blog server local file after verifying the R2 copy, persisting the legacy
// alias, verifying old-URL readability, and confirming no active ref/task still needs it.
func (m *Manager) StartHistoricalMigration(ctx context.Context) (*MigrationRun, error) {
	if m.cfg.ManualOnly {
		return nil, errors.New("migration disabled in manual media mode")
	}
	if m.r2 == nil {
		return nil, ErrR2Unconfigured
	}
	run, err := m.repo.CreateMigrationRun(ctx)
	if err != nil {
		return nil, err
	}
	go func() {
		m.runHistoricalMigration(context.Background(), *run)
	}()
	return run, nil
}

func (m *Manager) RunHistoricalMigrationSync(ctx context.Context) (*MigrationRun, error) {
	if m.cfg.ManualOnly {
		return nil, errors.New("migration disabled in manual media mode")
	}
	if m.r2 == nil {
		return nil, ErrR2Unconfigured
	}
	run, err := m.repo.CreateMigrationRun(ctx)
	if err != nil {
		return nil, err
	}
	final := m.runHistoricalMigration(ctx, *run)
	return &final, nil
}

func (m *Manager) ListMigrationRuns(ctx context.Context) ([]MigrationRun, error) {
	return m.repo.ListMigrationRuns(ctx, 20)
}

func (m *Manager) runHistoricalMigration(ctx context.Context, run MigrationRun) MigrationRun {
	m.migrationMu.Lock()
	defer m.migrationMu.Unlock()

	results := make([]MigrationItemResult, 0)
	saveProgress := func(status string, finished *time.Time) {
		payload, _ := json.Marshal(map[string]any{"items": results})
		run.Status = status
		run.Summary = payload
		run.FinishedAt = finished
		_ = m.repo.UpdateMigrationRun(ctx, run)
	}

	// 1. Scan all posts & moments to make sure media_references is completely populated.
	posts, err := m.repo.ListAllPostsForScan(ctx)
	if err != nil {
		now := m.now()
		saveProgress("failed", &now)
		return run
	}
	for _, p := range posts {
		m.SyncPostReferences(ctx, p.ID, p.CoverURL, p.Content)
	}

	momentImages, err := m.repo.ListAllMomentsForScan(ctx)
	if err != nil {
		now := m.now()
		saveProgress("failed", &now)
		return run
	}
	byMoment := make(map[int64][]string)
	for _, mi := range momentImages {
		if mi.ExternalURL != "" {
			byMoment[mi.MomentID] = append(byMoment[mi.MomentID], mi.ExternalURL)
		} else {
			byMoment[mi.MomentID] = append(byMoment[mi.MomentID], fmt.Sprintf("/api/v1/moments/images/%d", mi.ImageID))
		}
	}
	for momentID, urls := range byMoment {
		m.SyncMomentReferences(ctx, momentID, urls)
	}

	// 2. Gather all references with strategy = mirror_r2.
	assets, unlinked, err := m.repo.ListAssetsWithReferences(ctx, "all", "")
	if err != nil {
		now := m.now()
		saveProgress("failed", &now)
		return run
	}

	var allRefs []ReferenceItem
	allRefs = append(allRefs, unlinked...)
	for _, a := range assets {
		allRefs = append(allRefs, a.References...)
	}

	// Deduplicate migration work by source_url while tracking all ref IDs per source_url.
	type migrationTarget struct {
		sourceKind string
		sourceURL  string
		refs       []ReferenceItem
	}
	targetsMap := make(map[string]*migrationTarget)
	for _, rf := range allRefs {
		if rf.Strategy != StrategyMirrorR2 || rf.ManualOverride {
			continue
		}
		t, ok := targetsMap[rf.SourceURL]
		if !ok {
			t = &migrationTarget{sourceKind: rf.SourceKind, sourceURL: rf.SourceURL}
			targetsMap[rf.SourceURL] = t
		}
		t.refs = append(t.refs, rf)
	}

	run.TotalItems = len(targetsMap)
	saveProgress("running", nil)

	for _, target := range targetsMap {
		itemRes := MigrationItemResult{
			SourceType: target.sourceKind,
			SourceURL:  target.sourceURL,
		}
		refSample, err := m.repo.GetReferenceByID(ctx, target.refs[0].ID)
		if err != nil {
			itemRes.Status = "failed"
			itemRes.Detail = "引用记录不存在"
			run.FailedItems++
			results = append(results, itemRes)
			continue
		}

		data, etag, lastMod, err := m.loadSourceBytes(ctx, refSample)
		if err != nil {
			itemRes.Status = "failed"
			itemRes.Detail = err.Error()
			run.FailedItems++
			results = append(results, itemRes)
			continue
		}

		asset, err := m.StoreBytesToR2(ctx, data)
		if err != nil {
			itemRes.Status = "failed"
			itemRes.Detail = err.Error()
			run.FailedItems++
			results = append(results, itemRes)
			continue
		}

		// Verify R2 readability & SHA-256 content integrity.
		if err := m.verifyCopy(ctx, asset); err != nil {
			itemRes.Status = "failed"
			itemRes.Detail = err.Error()
			run.FailedItems++
			results = append(results, itemRes)
			continue
		}

		affectedAssets := []int64{asset.ID}
		for _, rf := range target.refs {
			oldID, linkErr := m.repo.CompleteMirrorTaskSuccess(ctx, 0, rf.ID, asset.ID, etag, lastMod)
			if linkErr != nil {
				itemRes.Status = "failed"
				itemRes.Detail = "引用已变化或更新失败，已保留原文件"
				break
			}
			if oldID != nil && *oldID != asset.ID {
				affectedAssets = append(affectedAssets, *oldID)
			}
		}
		m.recomputeAssets(ctx, affectedAssets)
		if itemRes.Status != "failed" {
			cleaned, cleanupErr := m.cleanupSource(ctx, target.sourceKind, target.sourceURL, asset, data)
			if cleanupErr != nil {
				itemRes.Status = "failed"
				itemRes.Detail = "旧地址校验或服务器副本清理失败，请重试"
			} else if cleaned {
				itemRes.LocalCleaned = true
				run.CleanedLocalFiles++
			}
		}
		if itemRes.Status == "failed" {
			run.FailedItems++
			results = append(results, itemRes)
			continue
		}
		itemRes.Status = "migrated"
		run.MigratedItems++
		results = append(results, itemRes)
		saveProgress("running", nil)
	}

	now := m.now()
	finalStatus := "completed"
	if run.FailedItems > 0 {
		finalStatus = "completed_with_errors"
	}
	saveProgress(finalStatus, &now)
	return run
}
