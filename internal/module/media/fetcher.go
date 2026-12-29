package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

const (
	ErrorCategoryTransient           = "transient"
	ErrorCategoryAuthRequired        = "auth_required"
	ErrorCategoryNotFound            = "not_found"
	ErrorCategoryInvalidImage        = "invalid_image"
	ErrorCategoryQuotaExceeded       = "quota_exceeded"
	ErrorCategoryStorageUnconfigured = "storage_unconfigured"
)

// FetchError describes an upstream image fetch failure with classification and
// author-actionable guidance for the Media Library.
type FetchError struct {
	Category   string
	Message    string
	ActionHint string
	StatusCode int
}

func (e *FetchError) Error() string { return e.Message }

type FetchedImage struct {
	Data         []byte
	ContentType  string
	Extension    string
	Width        int
	Height       int
	ETag         string
	LastModified string
}

type flightCall struct {
	wg  sync.WaitGroup
	res FetchedImage
	err error
}

// SafeFetcher retrieves remote images with strict SSRF protection, redirect hop
// validation, optional private outbound proxy (e.g. V2Ray/Mihomo), concurrency
// caps, singleflight deduplication, and image validation.
type SafeFetcher struct {
	client          *http.Client
	proxyConfigured bool
	sem             chan struct{}
	flightsMu       sync.Mutex
	flights         map[string]*flightCall
	allowPrivate    bool // only set true in local httptest unit tests
}

func NewSafeFetcher(proxyURL string) (*SafeFetcher, error) {
	transport := &http.Transport{
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
	}

	proxyConfigured := false
	if trimmed := strings.TrimSpace(proxyURL); trimmed != "" {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid media proxy URL: %w", err)
		}
		scheme := strings.ToLower(parsed.Scheme)
		switch scheme {
		case "http", "https":
			transport.Proxy = http.ProxyURL(parsed)
			proxyConfigured = true
		case "socks5", "socks5h":
			dialer, err := proxy.FromURL(parsed, proxy.Direct)
			if err != nil {
				return nil, fmt.Errorf("init socks5 media proxy: %w", err)
			}
			if ctxDialer, ok := dialer.(proxy.ContextDialer); ok {
				transport.DialContext = ctxDialer.DialContext
			} else {
				transport.DialContext = func(_ context.Context, network, addr string) (net.Conn, error) {
					return dialer.Dial(network, addr)
				}
			}
			proxyConfigured = true
		default:
			return nil, fmt.Errorf("unsupported media proxy scheme %q", scheme)
		}
	}

	f := &SafeFetcher{
		proxyConfigured: proxyConfigured,
		sem:             make(chan struct{}, 8),
		flights:         make(map[string]*flightCall),
	}

	if !proxyConfigured {
		transport.DialContext = f.safeDialContext
	}

	f.client = &http.Client{
		Transport: transport,
		Timeout:   20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return f, nil
}

func (f *SafeFetcher) safeDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if f.allowPrivate {
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, address)
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	for _, ip := range ips {
		if isPublicIP(ip) {
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), port))
		}
	}
	return nil, &FetchError{
		Category:   ErrorCategoryInvalidImage,
		Message:    "目标地址不允许访问",
		ActionHint: "请确认图片来源为公网可访问的链接。",
	}
}

func isPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip.Is4() {
		b := ip.As4()
		if b[0] == 0 || b[0] >= 224 {
			return false
		}
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return false
		}
		if b[0] == 198 && (b[1] == 18 || b[1] == 19) {
			return false
		}
		if b[0] == 192 && b[1] == 0 && b[2] == 0 {
			return false
		}
	}
	return true
}

func isAllowedDriveRedirectHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "accounts.google.com" {
		return false
	}
	if h == "drive.google.com" || h == "docs.google.com" || h == "drive.usercontent.google.com" {
		return true
	}
	return strings.HasSuffix(h, ".googleusercontent.com")
}

func validateHopURL(u *url.URL, driveWhitelistOnly bool, allowHTTP bool) error {
	if u == nil || u.Host == "" || u.User != nil {
		return &FetchError{
			Category:   ErrorCategoryInvalidImage,
			Message:    "图片链接格式无效",
			ActionHint: "请检查图片链接是否完整且不包含凭据信息。",
		}
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(allowHTTP && scheme == "http") {
		return &FetchError{
			Category:   ErrorCategoryInvalidImage,
			Message:    "图片链接必须使用 HTTPS 协议",
			ActionHint: "请将图片地址替换为有效的 HTTPS 链接。",
		}
	}
	if port := u.Port(); port != "" && !allowHTTP && port != "443" {
		return &FetchError{
			Category:   ErrorCategoryInvalidImage,
			Message:    "图片链接使用了非标准端口",
			ActionHint: "请使用标准 443 端口的 HTTPS 链接。",
		}
	}
	host := strings.ToLower(u.Hostname())
	if host == "accounts.google.com" {
		return &FetchError{
			Category:   ErrorCategoryAuthRequired,
			Message:    "上游要求登录 Google 账号",
			ActionHint: "请在 Google Drive 中将该图片权限设为「知道链接的任何人可查看」后手动重试。",
		}
	}
	if driveWhitelistOnly && !isAllowedDriveRedirectHost(host) {
		return &FetchError{
			Category:   ErrorCategoryAuthRequired,
			Message:    "图片跳转到非白名单域名",
			ActionHint: "请确认 Google Drive 分享链接有效且已开放匿名查看权限。",
		}
	}
	return nil
}

// Fetch retrieves and validates an external image.
// When driveWhitelistOnly is true, only whitelisted Google Drive URLs and their
// Google image CDN redirects are permitted (used for public proxy and Drive fetches).
func (f *SafeFetcher) Fetch(ctx context.Context, rawURL string, driveWhitelistOnly bool) (FetchedImage, error) {
	targetURL := strings.TrimSpace(rawURL)
	if driveWhitelistOnly {
		if !f.allowPrivate {
			normalized, ok := NormalizeGoogleDriveFetchURL(targetURL)
			if !ok {
				return FetchedImage{}, &FetchError{
					Category:   ErrorCategoryInvalidImage,
					Message:    "仅支持白名单中的 Google Drive 图片代理",
					ActionHint: "该来源不在代理白名单中。",
				}
			}
			targetURL = normalized
		}
	}

	flightKey := fmt.Sprintf("%v:%s", driveWhitelistOnly, targetURL)
	f.flightsMu.Lock()
	if existing, ok := f.flights[flightKey]; ok {
		f.flightsMu.Unlock()
		existing.wg.Wait()
		return existing.res, existing.err
	}
	call := &flightCall{}
	call.wg.Add(1)
	f.flights[flightKey] = call
	f.flightsMu.Unlock()

	defer func() {
		call.wg.Done()
		f.flightsMu.Lock()
		delete(f.flights, flightKey)
		f.flightsMu.Unlock()
	}()

	select {
	case f.sem <- struct{}{}:
		defer func() { <-f.sem }()
	case <-ctx.Done():
		call.err = &FetchError{Category: ErrorCategoryTransient, Message: "请求已取消"}
		return FetchedImage{}, call.err
	}

	res, err := f.doFetch(ctx, targetURL, driveWhitelistOnly)
	call.res = res
	call.err = err
	return res, err
}

func (f *SafeFetcher) doFetch(ctx context.Context, startURL string, driveWhitelistOnly bool) (FetchedImage, error) {
	currentURL := startURL
	const maxRedirects = 5

	for hop := 0; hop <= maxRedirects; hop++ {
		parsed, err := url.Parse(currentURL)
		if err != nil {
			return FetchedImage{}, &FetchError{Category: ErrorCategoryInvalidImage, Message: "图片链接无法解析"}
		}
		if err := validateHopURL(parsed, driveWhitelistOnly && !f.allowPrivate, f.allowPrivate); err != nil {
			return FetchedImage{}, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, currentURL, nil)
		if err != nil {
			return FetchedImage{}, &FetchError{Category: ErrorCategoryInvalidImage, Message: "图片请求构造失败"}
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; BlogsMediaProxy/1.0)")
		req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/gif,*/*;q=0.5")

		resp, err := f.client.Do(req)
		if err != nil {
			var fe *FetchError
			if errors.As(err, &fe) {
				return FetchedImage{}, fe
			}
			return FetchedImage{}, &FetchError{
				Category:   ErrorCategoryTransient,
				Message:    "上游图片请求失败或超时",
				ActionHint: "请检查网络或代理通道是否正常，系统将自动退避重试。",
			}
		}

		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if loc == "" || hop == maxRedirects {
				return FetchedImage{}, &FetchError{
					Category:   ErrorCategoryTransient,
					Message:    "上游图片重定向次数过多或目标为空",
					ActionHint: "请检查原图链接是否仍然有效。",
				}
			}
			nextURL, err := parsed.Parse(loc)
			if err != nil {
				return FetchedImage{}, &FetchError{Category: ErrorCategoryInvalidImage, Message: "重定向地址无效"}
			}
			currentURL = nextURL.String()
			continue
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, MaxExternalImageSize+1))
		resp.Body.Close()

		switch resp.StatusCode {
		case http.StatusOK:
			// handled below
		case http.StatusUnauthorized, http.StatusForbidden:
			return FetchedImage{}, &FetchError{
				Category:   ErrorCategoryAuthRequired,
				StatusCode: resp.StatusCode,
				Message:    fmt.Sprintf("上游拒绝访问（HTTP %d）", resp.StatusCode),
				ActionHint: "请检查原图分享权限（如 Google Drive 是否对「知道链接的任何人」开放查看），调整后点击重试。",
			}
		case http.StatusNotFound, http.StatusGone:
			return FetchedImage{}, &FetchError{
				Category:   ErrorCategoryNotFound,
				StatusCode: resp.StatusCode,
				Message:    fmt.Sprintf("上游图片不存在或已失效（HTTP %d）", resp.StatusCode),
				ActionHint: "来源文件可能已删除或权限变更；已有副本将继续保留，必要时可在媒体库批量替换。",
			}
		default:
			return FetchedImage{}, &FetchError{
				Category:   ErrorCategoryTransient,
				StatusCode: resp.StatusCode,
				Message:    fmt.Sprintf("上游返回异常状态（HTTP %d）", resp.StatusCode),
				ActionHint: "上游暂时不可用，系统将自动退避重试。",
			}
		}

		if readErr != nil {
			return FetchedImage{}, &FetchError{
				Category:   ErrorCategoryTransient,
				Message:    "读取上游图片数据中断",
				ActionHint: "网络波动导致读取失败，系统将自动重试。",
			}
		}

		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") {
			return FetchedImage{}, &FetchError{
				Category:   ErrorCategoryAuthRequired,
				Message:    "上游返回了网页或登录页，而非图片内容",
				ActionHint: "请确认 Google Drive 链接已设为公开可读且未触发登录校验。",
			}
		}

		mimeType, ext, w, h, valErr := ValidateAnyImage(data, MaxExternalImageSize)
		if valErr != nil {
			if errors.Is(valErr, ErrTooLarge) {
				return FetchedImage{}, &FetchError{
					Category:   ErrorCategoryInvalidImage,
					Message:    "图片体积超过 10 MiB 限制",
					ActionHint: "请压缩原图后重新上传或替换。",
				}
			}
			return FetchedImage{}, &FetchError{
				Category:   ErrorCategoryInvalidImage,
				Message:    "返回内容不是受支持的有效图片（JPEG/PNG/GIF/WebP）",
				ActionHint: "请检查来源链接是否指向真实图片文件。",
			}
		}

		return FetchedImage{
			Data:         data,
			ContentType:  mimeType,
			Extension:    ext,
			Width:        w,
			Height:       h,
			ETag:         resp.Header.Get("ETag"),
			LastModified: resp.Header.Get("Last-Modified"),
		}, nil
	}

	return FetchedImage{}, &FetchError{Category: ErrorCategoryTransient, Message: "图片请求超过最大跳转次数"}
}
