package beatport

import (
	"encoding/base64"
	"fmt"
	"testing"
	"time"
)

func testJWT(exp int64) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp)))
	return "header." + payload + ".signature"
}

func TestAccessTokenExpiry(t *testing.T) {
	want := time.Now().Add(10 * time.Minute).Unix()
	got, ok := accessTokenExpiry(testJWT(want))
	if !ok || got != want {
		t.Fatalf("accessTokenExpiry() = %d, %v; want %d, true", got, ok, want)
	}
}

func TestSetTokenPairUsesJWTExpiry(t *testing.T) {
	now := time.Now().Unix()
	auth := NewAuth("", "", "/tmp/unused-token-cache.json")
	auth.SetTokenPair(testJWT(now+600), "", 0)

	auth.mutex.RLock()
	expiresIn := auth.tokenPair.ExpiresIn
	auth.mutex.RUnlock()
	if expiresIn < 595 || expiresIn > 600 {
		t.Fatalf("ExpiresIn = %d; want approximately 600", expiresIn)
	}
}

func TestExpiredTokenWithoutRefreshReturnsHelpfulError(t *testing.T) {
	auth := NewAuth("", "", "/tmp/unused-token-cache.json")
	auth.SetTokenPair(testJWT(time.Now().Add(-time.Minute).Unix()), "", 0)
	if err := auth.Check(&Beatport{}); err != ErrTokenExpired {
		t.Fatalf("Check() error = %v; want ErrTokenExpired", err)
	}
}
