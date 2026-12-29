package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

var (
	ErrObjectNotFound = errors.New("object not found")
	ErrR2Unconfigured = errors.New("R2 object storage is not configured")
)

// ObjectStore abstracts private Cloudflare R2 (or S3-compatible) object operations.
type ObjectStore interface {
	PutObject(ctx context.Context, key, contentType string, data []byte) error
	GetObject(ctx context.Context, key string) (data []byte, contentType string, err error)
	HeadObject(ctx context.Context, key string) (exists bool, size int64, err error)
	DeleteObject(ctx context.Context, key string) error
}

// R2Store implements S3-compatible AWS Signature Version 4 requests for Cloudflare R2.
type R2Store struct {
	endpoint         string
	bucket           string
	accessKeyID      string
	secretAccessKey  string
	region           string
	client           *http.Client
	now              func() time.Time
	localCredentials func() (string, string, error)
}

func NewR2Store(endpoint, bucket, accessKeyID, secretAccessKey, region string) *R2Store {
	if region == "" {
		region = "auto"
	}
	return &R2Store{
		endpoint:        strings.TrimRight(endpoint, "/"),
		bucket:          bucket,
		accessKeyID:     accessKeyID,
		secretAccessKey: secretAccessKey,
		region:          region,
		client:          &http.Client{Timeout: 30 * time.Second},
		now:             time.Now,
	}
}

func (s *R2Store) objectURL(key string) (string, string, error) {
	u, err := url.Parse(s.endpoint)
	if err != nil {
		return "", "", err
	}
	cleanKey := strings.TrimLeft(path.Clean("/"+key), "/")
	escapedParts := []string{url.PathEscape(s.bucket)}
	for _, seg := range strings.Split(cleanKey, "/") {
		escapedParts = append(escapedParts, url.PathEscape(seg))
	}
	canonicalURI := "/" + strings.Join(escapedParts, "/")
	fullURL := fmt.Sprintf("%s://%s%s", u.Scheme, u.Host, canonicalURI)
	return fullURL, canonicalURI, nil
}

func (s *R2Store) signRequest(req *http.Request, canonicalURI string, payload []byte) {
	now := s.now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := SHA256Hex(payload)

	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		req.URL.Host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		req.URL.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		SHA256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.secretAccessKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.accessKeyID, credentialScope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

// Sign a request-local copy so parallel image requests never share mutable
// credential fields. No credential is placed in the process environment.
func (s *R2Store) send(req *http.Request, uri string, payload []byte) (*http.Response, error) {
	signer := *s
	if s.localCredentials != nil {
		if req.Method != http.MethodGet && req.Method != http.MethodHead && req.Method != http.MethodPut {
			return nil, errors.New("operation disabled in manual media mode")
		}
		id, secret, err := s.localCredentials()
		if err != nil || id == "" || secret == "" {
			return nil, errors.New("local R2 credential unavailable")
		}
		signer.accessKeyID, signer.secretAccessKey = id, secret
	}
	signer.signRequest(req, uri, payload)
	return s.client.Do(req)
}

func (s *R2Store) PutObject(ctx context.Context, key, contentType string, data []byte) error {
	fullURL, canonicalURI, err := s.objectURL(key)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, fullURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(data))
	if s.localCredentials != nil {
		// Another blog database may already use this content-addressed key.
		req.Header.Set("If-None-Match", "*")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := s.send(req, canonicalURI, data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if s.localCredentials != nil && resp.StatusCode == http.StatusPreconditionFailed {
		// The manual upload still requires HEAD and a full read-back hash check.
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("r2 put %s failed with HTTP %d", key, resp.StatusCode)
	}
	return nil
}

func (s *R2Store) GetObject(ctx context.Context, key string) ([]byte, string, error) {
	fullURL, canonicalURI, err := s.objectURL(key)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := s.send(req, canonicalURI, nil)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", ErrObjectNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("r2 get %s failed with HTTP %d", key, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxExternalImageSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > MaxExternalImageSize {
		return nil, "", ErrTooLarge
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func (s *R2Store) HeadObject(ctx context.Context, key string) (bool, int64, error) {
	fullURL, canonicalURI, err := s.objectURL(key)
	if err != nil {
		return false, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, fullURL, nil)
	if err != nil {
		return false, 0, err
	}
	resp, err := s.send(req, canonicalURI, nil)
	if err != nil {
		return false, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, 0, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, 0, fmt.Errorf("r2 head %s failed with HTTP %d", key, resp.StatusCode)
	}
	return true, resp.ContentLength, nil
}

func (s *R2Store) DeleteObject(ctx context.Context, key string) error {
	fullURL, canonicalURI, err := s.objectURL(key)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, fullURL, nil)
	if err != nil {
		return err
	}
	resp, err := s.send(req, canonicalURI, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("r2 delete %s failed with HTTP %d", key, resp.StatusCode)
	}
	return nil
}

// CachePurger purges revoked public URLs from an upstream CDN (e.g. Cloudflare).
type CachePurger interface {
	PurgeURLs(ctx context.Context, urls []string) error
}

type CloudflarePurger struct {
	zoneID   string
	apiToken string
	endpoint string
	client   *http.Client
}

func NewCloudflarePurger(zoneID, apiToken string) *CloudflarePurger {
	if zoneID == "" || apiToken == "" {
		return nil
	}
	return &CloudflarePurger{
		zoneID:   zoneID,
		apiToken: apiToken,
		endpoint: fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/purge_cache", url.PathEscape(zoneID)),
		client:   &http.Client{Timeout: 10 * time.Second},
	}
}

func (p *CloudflarePurger) PurgeURLs(ctx context.Context, urls []string) error {
	if p == nil {
		return fmt.Errorf("cloudflare purge not configured")
	}
	if len(urls) == 0 {
		return nil
	}
	body, err := json.Marshal(map[string][]string{"files": urls})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("cloudflare cache purge failed with HTTP %d", resp.StatusCode)
	}
	var result struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil || !result.Success {
		return fmt.Errorf("cloudflare did not confirm cache purge")
	}
	return nil
}

// R2ObjectKey builds a deterministic content-addressed object key from SHA-256.
func R2ObjectKey(sha256Hex, ext string) string {
	prefix := "00"
	if len(sha256Hex) >= 2 {
		prefix = sha256Hex[:2]
	}
	return "media/" + prefix + "/" + sha256Hex + ext
}
