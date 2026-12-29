package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"
)

// TokenSigner issues and verifies short-lived HMAC-SHA256 signatures for private
// media asset URLs.
type TokenSigner struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewTokenSigner(secret string, ttl time.Duration) *TokenSigner {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &TokenSigner{
		secret: []byte(secret),
		ttl:    ttl,
		now:    time.Now,
	}
}

func (s *TokenSigner) SignPrivate(assetID, refID int64) (exp int64, sig string) {
	exp = s.now().Add(s.ttl).Unix()
	sig = s.compute(assetID, refID, exp)
	return exp, sig
}

func (s *TokenSigner) VerifyPrivate(assetID, refID, exp int64, sig string) bool {
	if assetID <= 0 || exp <= 0 || sig == "" {
		return false
	}
	if s.now().Unix() > exp {
		return false
	}
	expected := s.compute(assetID, refID, exp)
	return hmac.Equal([]byte(expected), []byte(sig))
}

func (s *TokenSigner) PrivateURL(assetID, refID int64) string {
	exp, sig := s.SignPrivate(assetID, refID)
	return fmt.Sprintf("/api/v1/media/private/%d?ref=%d&exp=%d&sig=%s", assetID, refID, exp, sig)
}

func (s *TokenSigner) compute(assetID, refID, exp int64) string {
	mac := hmac.New(sha256.New, s.secret)
	_, _ = mac.Write([]byte("private:"))
	_, _ = mac.Write([]byte(strconv.FormatInt(assetID, 10)))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(strconv.FormatInt(refID, 10)))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}
