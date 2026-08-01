package beatport

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	webClientId   = "eHToND3lsv1Xdpa645DdF4wwBUceBniuKPT2dUB1"
	tokenEndpoint = "/auth/o/token/"
)

var (
	ErrLoginIDMismatch = errors.New("login id does not match")
	ErrTokenExpired    = errors.New("access token expired; copy a fresh bearer token and restart BeatportDL")
)

type Auth struct {
	username  string
	password  string
	tokenPair *tokenPair
	cacheFile string
	clientID  string
	mutex     sync.RWMutex
}

type tokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	LoginID      string `json:"login_id"`
	IssuedAt     int64  `json:"issued_at"`
}

func NewAuth(username, password, cacheFile string) *Auth {
	return &Auth{
		username:  username,
		password:  password,
		cacheFile: cacheFile,
		clientID:  webClientId,
	}
}

func (a *Auth) SetTokenPair(accessToken, refreshToken string, tokenExpiresAt int64) {
	now := time.Now().Unix()
	expiresIn := int64(600)
	if tokenExpiresAt > now+30 {
		expiresIn = tokenExpiresAt - now
	} else if jwtExpiresAt, ok := accessTokenExpiry(accessToken); ok {
		expiresIn = jwtExpiresAt - now
		if expiresIn < 0 {
			expiresIn = 0
		}
	}

	a.mutex.Lock()
	a.tokenPair = &tokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    expiresIn,
		TokenType:    "Bearer",
		LoginID:      a.loginId(),
		IssuedAt:     now,
	}
	a.mutex.Unlock()
}

func (a *Auth) AccessToken() string {
	a.mutex.RLock()
	defer a.mutex.RUnlock()
	if a.tokenPair == nil {
		return ""
	}
	return a.tokenPair.AccessToken
}

func (a *Auth) LoadCache() error {
	data, err := os.ReadFile(a.cacheFile)
	if err != nil {
		return fmt.Errorf("failed to read token file: %w", err)
	}

	var loadedToken tokenPair
	if err := json.Unmarshal(data, &loadedToken); err != nil {
		return fmt.Errorf("failed to unmarshal token data: %w", err)
	}

	if loadedToken.LoginID != a.loginId() {
		return ErrLoginIDMismatch
	}

	a.mutex.Lock()
	a.tokenPair = &loadedToken
	a.mutex.Unlock()
	return nil
}

func (a *Auth) WriteCache() error {
	a.mutex.RLock()
	token := *a.tokenPair
	a.mutex.RUnlock()
	data, err := json.MarshalIndent(&token, "", " ")
	if err != nil {
		return fmt.Errorf("failed to marshal tokenPair: %w", err)
	}

	if err := os.MkdirAll(path.Dir(a.cacheFile), 0700); err != nil {
		return fmt.Errorf("could not create folder for cache file: %w", err)
	}

	if err := os.WriteFile(a.cacheFile, data, 0600); err != nil {
		return fmt.Errorf("failed to write token to cache: %w", err)
	}

	return nil
}

func (a *Auth) Check(inst *Beatport) error {
	if a.tokenPair == nil {
		return a.Init(inst)
	}

	currentTime := time.Now().Unix()
	a.mutex.RLock()
	tokenExpirationTime := a.tokenPair.IssuedAt + a.tokenPair.ExpiresIn
	a.mutex.RUnlock()

	if currentTime+30 < tokenExpirationTime {
		return nil
	}

	if !a.CanReauthorize() {
		return ErrTokenExpired
	}
	fmt.Println("Refreshing token")
	if _, err := a.refresh(inst); err != nil {
		return fmt.Errorf("refresh access token: %w", err)
	}
	return nil
}

func (a *Auth) Invalidate() {
	a.mutex.Lock()
	if a.tokenPair != nil {
		a.tokenPair.IssuedAt = 0
	}
	a.mutex.Unlock()
}

func (a *Auth) CanReauthorize() bool {
	a.mutex.RLock()
	defer a.mutex.RUnlock()
	return a.tokenPair != nil && a.tokenPair.RefreshToken != ""
}

func (a *Auth) Init(inst *Beatport) error {
	return a.authorizeViaBrowser(inst)
}

func (a *Auth) EnsureValidToken(inst *Beatport) error {
	if a.tokenPair == nil {
		if err := a.LoadCache(); err != nil {
			if err := a.Init(inst); err != nil {
				return err
			}
			return nil
		}
	}
	return a.Check(inst)
}

func (a *Auth) refresh(inst *Beatport) (*tokenPair, error) {
	a.mutex.RLock()
	refreshToken := a.tokenPair.RefreshToken
	loginID := a.tokenPair.LoginID
	a.mutex.RUnlock()
	payload := map[string]string{
		"client_id":     webClientId,
		"refresh_token": refreshToken,
		"grant_type":    "refresh_token",
	}

	res, err := inst.fetch("POST", tokenEndpoint, payload, "application/x-www-form-urlencoded")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	response := &tokenPair{}
	if err = json.NewDecoder(res.Body).Decode(response); err != nil {
		return nil, err
	}

	a.mutex.Lock()
	a.tokenPair = response
	a.tokenPair.IssuedAt = time.Now().Unix()
	a.tokenPair.LoginID = loginID
	a.mutex.Unlock()
	if err = a.WriteCache(); err != nil {
		return nil, err
	}

	return response, nil
}

func accessTokenExpiry(accessToken string) (int64, bool) {
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return 0, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, false
	}
	var claims struct {
		ExpiresAt int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.ExpiresAt == 0 {
		return 0, false
	}
	return claims.ExpiresAt, true
}

func (a *Auth) loginId() string {
	if a.username == "" && a.password == "" {
		return "config-token"
	}

	hash := fnv.New64a()
	data := fmt.Sprintf("%s:%s", a.username, a.password)
	hash.Write([]byte(data))
	hashBytes := hash.Sum(nil)
	return hex.EncodeToString(hashBytes)
}

func (a *Auth) authorizeViaBrowser(inst *Beatport) error {
	fmt.Println("Opening browser for Beatport login...")

	verifier, err := randomString(64)
	if err != nil {
		return err
	}
	state, err := randomString(32)
	if err != nil {
		return err
	}

	// Beatport only accepts their own post-message endpoint as redirect_uri.
	redirectURI := "https://api.beatport.com/v4/auth/o/post-message/?target=https://api.beatport.com"

	authURL := &url.URL{
		Scheme: "https",
		Host:   "api.beatport.com",
		Path:   "/v4/auth/o/authorize/",
	}
	params := authURL.Query()
	params.Set("client_id", webClientId)
	params.Set("response_type", "code")
	params.Set("redirect_uri", redirectURI)
	params.Set("code_challenge", pkceChallenge(verifier))
	params.Set("code_challenge_method", "S256")
	params.Set("state", state)
	authURL.RawQuery = params.Encode()

	if err := openBrowser(authURL.String()); err != nil {
		fmt.Println("Could not open browser automatically. Open this URL manually:")
		fmt.Println(authURL.String())
	}

	fmt.Println("")
	fmt.Println("After logging in, your browser will show a page at:")
	fmt.Println("  https://api.beatport.com/v4/auth/o/post-message/?code=...")
	fmt.Println("")
	fmt.Println("Copy the full URL from the browser address bar and paste it here:")
	fmt.Print("> ")

	var rawInput string
	if _, scanErr := fmt.Scanln(&rawInput); scanErr != nil || rawInput == "" {
		return errors.New("no URL entered")
	}

	parsed, parseErr := url.Parse(rawInput)
	if parseErr != nil {
		return fmt.Errorf("could not parse pasted URL: %w", parseErr)
	}
	code := parsed.Query().Get("code")
	if code == "" {
		return errors.New("no code found in pasted URL — make sure to copy the full URL after login")
	}

	return a.exchangeAuthorizationCode(inst, code, verifier, redirectURI)
}

func (a *Auth) exchangeAuthorizationCode(inst *Beatport, code, verifier, redirectURI string) error {
	values := url.Values{}
	values.Set("grant_type", "authorization_code")
	values.Set("client_id", webClientId)
	values.Set("code", code)
	values.Set("code_verifier", verifier)
	values.Set("redirect_uri", redirectURI)

	endpoints := []string{
		"https://account.beatport.com/o/token/",
		inst.baseURL() + tokenEndpoint,
	}
	var lastErr error
	for _, endpoint := range endpoints {
		req, err := http.NewRequest("POST", endpoint, strings.NewReader(values.Encode()))
		if err != nil {
			lastErr = err
			continue
		}

		for key, value := range inst.headers {
			req.Header.Set(key, value)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		res, err := inst.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			lastErr = fmt.Errorf("oauth token exchange failed (%d): %s", res.StatusCode, strings.TrimSpace(string(body)))
			continue
		}

		response := &tokenPair{}
		if err := json.Unmarshal(body, response); err != nil {
			lastErr = err
			continue
		}
		if response.AccessToken == "" {
			lastErr = errors.New("oauth token exchange returned empty access token")
			continue
		}

		a.mutex.Lock()
		a.tokenPair = response
		a.tokenPair.IssuedAt = time.Now().Unix()
		a.tokenPair.LoginID = a.loginId()
		a.mutex.Unlock()

		return a.WriteCache()
	}

	if lastErr == nil {
		lastErr = errors.New("oauth token exchange failed")
	}
	return lastErr
}

func randomString(length int) (string, error) {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~"
	var sb strings.Builder
	sb.Grow(length)
	max := big.NewInt(int64(len(chars)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(chars[n.Int64()])
	}
	return sb.String(), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func openBrowser(targetURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
	default:
		cmd = exec.Command("xdg-open", targetURL)
	}
	return cmd.Start()
}
