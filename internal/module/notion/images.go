package notion

import (
	"context"
	"errors"
	"fmt"
	"github.com/bba70/blogs/internal/module/importer"
	"github.com/bba70/blogs/internal/module/media"
	"github.com/bba70/blogs/internal/pkg/markdownmedia"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

func publicIPv4(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	b := ip.As4()
	return b[0] != 0 && b[0] < 224 && !(b[0] == 100 && b[1] >= 64 && b[1] <= 127) && !(b[0] == 198 && (b[1] == 18 || b[1] == 19)) && !(b[0] == 192 && b[1] == 0 && b[2] == 0)
}
func validImageURL(u *url.URL) bool {
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (u.Port() == "" || u.Port() == "443")
}
func newImageClient() *http.Client {
	transport := &http.Transport{IdleConnTimeout: time.Minute, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
		if err != nil {
			return nil, err
		}
		var dial net.Dialer
		for _, ip := range ips {
			if publicIPv4(ip) {
				return dial.DialContext(ctx, "tcp4", net.JoinHostPort(ip.Unmap().String(), port))
			}
		}
		return nil, errors.New("图片地址无法访问")
	}}
	return &http.Client{Transport: transport, Timeout: 25 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 || !validImageURL(req.URL) {
			return errors.New("图片重定向无效")
		}
		return nil
	}}
}

func fetchImage(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil || !validImageURL(req.URL) {
		return nil, errors.New("图片需要公开的 HTTPS 地址")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("图片无法访问")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("图片服务器返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, media.MaxImageSize+1))
	if err != nil {
		return nil, errors.New("图片读取失败")
	}
	return data, nil
}

func prepareImages(ctx context.Context, source string, download func(context.Context, string) ([]byte, error), storage importer.ImageStorage) (string, []string, error) {
	replacements := map[string]string{}
	var saved []string
	var total int
	for i, raw := range markdownmedia.URLs([]byte(source)) {
		if _, done := replacements[raw]; done {
			continue
		}
		if len(saved) >= 30 {
			return "", saved, errors.New("正文图片超过 30 张")
		}
		data, err := download(ctx, raw)
		if err != nil {
			return "", saved, fmt.Errorf("第 %d 张正文图片：%w", i+1, err)
		}
		total += len(data)
		if total > 50<<20 {
			return "", saved, errors.New("正文图片合计超过 50 MiB")
		}
		path, err := media.NewService(storage).Upload(ctx, true, data)
		if err != nil {
			return "", saved, fmt.Errorf("第 %d 张正文图片保存失败，请检查格式、大小及存储空间", i+1)
		}
		replacements[raw] = path
		saved = append(saved, path)
	}
	body, err := importer.RewriteImages([]byte(source), replacements)
	if err != nil {
		return "", saved, errors.New("正文图片地址转换失败")
	}
	return body, saved, nil
}
