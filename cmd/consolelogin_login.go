package cmd

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/volcengine/volcengine-cli/util"
	"github.com/volcengine/volcengine-go-sdk/volcengine/credentials/clicreds"
)

const scopeAllAll = "Console:All:All"
const loginCacheDirectoryEnv = "VOLCENGINE_LOGIN_CACHE_DIRECTORY"
const defaultConsoleLoginRegion = "cn-beijing"
const consoleDeviceInfo = "Volcengine CLI"

var (
	consoleLoginOpenBrowser               = util.OpenBrowser
	consoleDeviceAuthorizationSleep       = sleepWithContext
	consoleDeviceAuthorizationCurrentTime = time.Now
)

// ConsoleLogin holds runtime state for the volcengine login flow.
type ConsoleLogin struct {
	Profile     string // profile name, default "default"
	Region      string
	NoBrowser   bool   // true = do not automatically open a browser during authorization
	CodeInURL   bool   // true = print and open a verification URL that already carries the user code
	EndpointURL string // default "https://signin.volcengine.com"
}

// LoginTokenCache represents the cached login token data persisted to disk.
type LoginTokenCache struct {
	LoginSession string          `json:"login_session"`
	AccessToken  json.RawMessage `json:"access_token"`
	RefreshToken string          `json:"refresh_token,omitempty"`
	IDToken      string          `json:"id_token,omitempty"`
	Scope        string          `json:"scope"`
	ClientID     string          `json:"client_id"`
	EndpointURL  string          `json:"endpoint_url,omitempty"`
	IssuedAt     string          `json:"issued_at"`
	ExpiresIn    int             `json:"expires_in"`
	TokenType    string          `json:"token_type"`
}

// ---------------------------------------------------------------------------
// Login orchestrates the full console login flow.
// ---------------------------------------------------------------------------

func (cl *ConsoleLogin) Login() error {
	// Apply defaults.
	if cl.Profile == "" {
		cl.Profile = "default"
	}

	if cl.EndpointURL == "" {
		cl.EndpointURL = "https://signin.volcengine.com"
	}

	// Load existing profile values from the in-memory runtime config first.
	cfg := runtimeConfig()
	if cfg == nil {
		cfg = &Configure{
			Profiles: make(map[string]*Profile),
		}
		setRuntimeConfig(cfg)
	}
	if cfg.Profiles == nil {
		cfg.Profiles = make(map[string]*Profile)
	}
	resolvedRegion, err := resolveConsoleLoginRegion(os.Stdin, os.Stdout, cl.Region)
	if err != nil {
		return trErrorf("resolving login region: %w", err)
	}
	cl.Region = resolvedRegion

	oauthClient := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
		EndpointURL: cl.EndpointURL,
	})

	tokenResp, err := cl.deviceCodeAuthorize(context.Background(), oauthClient)
	if err != nil {
		return err
	}

	// Validate STS credentials from access_token.
	if _, err := ParseSTSCredentials(tokenResp.AccessToken); err != nil {
		return trErrorf("parsing STS credentials: %w", err)
	}

	// Extract login_session from id_token.
	loginSession, err := extractLoginSession(tokenResp.IDToken)
	if err != nil {
		return trErrorf("extracting login session from id_token: %w", err)
	}

	// Confirm replacement when the profile is already bound to another login_session.
	profile, exists := cfg.Profiles[cl.Profile]
	if !exists || profile == nil {
		disableSSL := false
		profile = &Profile{
			Name:       cl.Profile,
			DisableSSL: &disableSSL,
		}
	}
	if profile.LoginSession != "" && profile.LoginSession != loginSession {
		confirmed, err := confirmLoginSessionReplacement(os.Stdin, os.Stdout, cl.Profile, profile.LoginSession, loginSession)
		if err != nil {
			return trErrorf("confirming login session replacement: %w", err)
		}
		if !confirmed {
			return trErrorf("login canceled: existing login_session was not replaced")
		}
	}

	// Cache the token to disk.
	accessTokenRaw := json.RawMessage(tokenResp.AccessToken)
	cache := &LoginTokenCache{
		LoginSession: loginSession,
		AccessToken:  accessTokenRaw,
		RefreshToken: tokenResp.RefreshToken,
		IDToken:      tokenResp.IDToken,
		Scope:        scopeAllAll,
		ClientID:     ConsoleClientIDCrossDevice,
		EndpointURL:  cl.EndpointURL,
		IssuedAt:     time.Now().UTC().Format(time.RFC3339),
		ExpiresIn:    tokenResp.ExpiresIn,
		TokenType:    tokenResp.TokenType,
	}
	if err := writeLoginCache(cache); err != nil {
		return trErrorf("writing login cache: %w", err)
	}

	// Update the CLI config profile.
	profile.Mode = ModeConsoleLogin
	if cl.Region != "" {
		profile.Region = cl.Region
	}
	profile.LoginSession = loginSession

	cfg.Profiles[cl.Profile] = profile
	if cfg.Current == "" {
		cfg.Current = cl.Profile
	}

	if err := WriteConfigToFile(cfg); err != nil {
		return trErrorf("writing config: %w", err)
	}
	setRuntimeConfig(cfg)

	// Print success message.
	fmt.Println("\n" + tr("Successfully logged in!"))
	fmt.Printf(tr("Credentials cached for profile: %s\n"), cl.Profile)
	issuedAt, _ := time.Parse(time.RFC3339, cache.IssuedAt)
	expiresAt := issuedAt.Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
	fmt.Printf(tr("STS credentials expire at: %s\n"), expiresAt.Local().Format("2006-01-02 15:04:05"))
	return nil
}

func (cl *ConsoleLogin) deviceCodeAuthorize(
	ctx context.Context,
	oauthClient *ConsoleOAuthClient,
) (*ConsoleTokenResponse, error) {
	authResp, err := oauthClient.StartDeviceAuthorization(ctx, &ConsoleDeviceAuthorizationRequest{
		ClientID:   ConsoleClientIDCrossDevice,
		Scope:      scopeAllAll,
		DeviceInfo: consoleDeviceInfo,
	})
	if err != nil {
		return nil, trErrorf("starting device authorization: %w", err)
	}

	// completeURL is the verification URL that already carries the user code.
	// The signin service may return it as verification_uri_complete; when it
	// does not, --code-in-url builds it from verification_uri, whose page reads
	// the user_code query parameter.
	completeURL := strings.TrimSpace(authResp.VerificationURIComplete)
	if cl.CodeInURL && completeURL == "" {
		completeURL = consoleVerificationURLWithUserCode(authResp.VerificationURI, authResp.UserCode)
	}
	hasCompleteURL := completeURL != "" && completeURL != authResp.VerificationURI

	browserURL := completeURL
	if browserURL == "" {
		browserURL = authResp.VerificationURI
	}

	if cl.NoBrowser {
		fmt.Println(tr("Browser will not be automatically opened."))
	} else {
		fmt.Println(tr("Attempting to open your default browser."))
	}
	fmt.Println(tr("Open the following URL to authorize this device:"))
	fmt.Println()
	if cl.CodeInURL && hasCompleteURL {
		// The code is still printed: the page shows it, so the user can check
		// that the page belongs to this login before approving.
		fmt.Println(completeURL)
		fmt.Println()
		fmt.Printf(tr("The page opens with the code filled in. Check that it shows:\n\n%s\n"), authResp.UserCode)
	} else {
		fmt.Println(authResp.VerificationURI)
		fmt.Println()
		fmt.Printf(tr("Then enter the code:\n\n%s\n"), authResp.UserCode)
		if hasCompleteURL {
			fmt.Println()
			fmt.Println(tr("Alternatively, open the following URL to prefill the code:"))
			fmt.Println()
			fmt.Println(completeURL)
		}
	}
	fmt.Printf(tr("This device code expires in %d seconds.\n"), authResp.ExpiresIn)

	if !cl.NoBrowser {
		if err := consoleLoginOpenBrowser(browserURL); err != nil {
			fmt.Printf(tr("Failed to open the browser automatically: %v\n"), err)
		}
	}

	poll := newDeviceCodePollControl(authResp.Interval)
	deadline := consoleDeviceAuthorizationCurrentTime().Add(time.Duration(authResp.ExpiresIn) * time.Second)
	for {
		now := consoleDeviceAuthorizationCurrentTime()
		if !now.Before(deadline) {
			return nil, trErrorf("device authorization timed out; please run 've login' again")
		}

		wait := poll.interval
		if remaining := deadline.Sub(now); wait > remaining {
			wait = remaining
		}
		if err := consoleDeviceAuthorizationSleep(ctx, wait); err != nil {
			return nil, trErrorf("waiting for device authorization: %w", err)
		}
		if !consoleDeviceAuthorizationCurrentTime().Before(deadline) {
			return nil, trErrorf("device authorization timed out; please run 've login' again")
		}

		// Poll with a single HTTP attempt: the loop itself owns the RFC 8628
		// interval / slow_down backpressure, so the transport-level retry must
		// not fire extra sub-second requests here.
		tokenResp, err := oauthClient.exchangeToken(ctx, &ConsoleTokenRequest{
			GrantType:  deviceCodeGrantType,
			DeviceCode: authResp.DeviceCode,
			ClientID:   ConsoleClientIDCrossDevice,
			Scope:      scopeAllAll,
		}, 1)
		if err == nil {
			return tokenResp, nil
		}
		if pollErr := poll.handleTokenError(err); pollErr != nil {
			return nil, pollErr
		}
	}
}

// consoleVerificationURLWithUserCode returns verificationURI with the user code
// set as its user_code query parameter, keeping parameters the signin service
// already put there (such as trace_id). It returns "" when verificationURI is
// not an absolute URL or the user code is empty, so the caller falls back to
// showing the URL and the code separately.
func consoleVerificationURLWithUserCode(verificationURI, userCode string) string {
	userCode = strings.TrimSpace(userCode)
	if userCode == "" {
		return ""
	}
	parsed, err := url.Parse(strings.TrimSpace(verificationURI))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return ""
	}
	query.Set("user_code", userCode)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func confirmLoginSessionReplacement(input io.Reader, output io.Writer, profileName, currentLoginSession, newLoginSession string) (bool, error) {
	if currentLoginSession == "" || currentLoginSession == newLoginSession {
		return true, nil
	}
	if input == nil {
		return false, trErrorf("nil input reader")
	}
	if output == nil {
		output = io.Discard
	}

	reader := bufio.NewReader(input)
	fmt.Fprintf(output, tr("Profile %q is currently using login_session %q.\n"), profileName, currentLoginSession)
	fmt.Fprintf(output, tr("The new login would replace it with %q.\n"), newLoginSession)
	fmt.Fprint(output, tr("Replace the existing login_session? [y/N]: "))

	response, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return false, err
	}

	answer := strings.ToLower(strings.TrimSpace(response))
	return answer == "y" || answer == "yes", nil
}

// resolveConsoleLoginRegion 解析 Console Login 需要写入 profile 的 Region。
// 命令行显式传入 Region 时直接使用；未传时进入交互提示，并将空输入固定解释为
// cn-beijing，避免登录成功后 profile 缺少 Region，导致后续发起 SDK 请求报错。
func resolveConsoleLoginRegion(input io.Reader, output io.Writer, commandRegion string) (string, error) {
	commandRegion = strings.TrimSpace(commandRegion)
	if commandRegion != "" {
		return commandRegion, nil
	}
	return promptForConsoleLoginRegion(input, output, defaultConsoleLoginRegion)
}

// promptForConsoleLoginRegion 引导用户输入 Region，并允许直接回车使用默认值。
// 当前默认值为 cn-beijing，保证新登录 profile 一定具备可用区域。
func promptForConsoleLoginRegion(input io.Reader, output io.Writer, defaultRegion string) (string, error) {
	if input == nil {
		return "", trErrorf("nil input reader")
	}
	if output == nil {
		output = io.Discard
	}

	defaultRegion = strings.TrimSpace(defaultRegion)
	if defaultRegion == "" {
		defaultRegion = defaultConsoleLoginRegion
	}

	fmt.Fprintf(output, tr("Please enter region [%s]: "), defaultRegion)
	reader := bufio.NewReader(input)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}

	line = strings.TrimSpace(line)
	if line == "" {
		return defaultRegion, nil
	}
	return line, nil
}

// ---------------------------------------------------------------------------
// Cache management
// ---------------------------------------------------------------------------

// getLoginCacheDir returns the login token cache directory, creating the
// directory tree if it does not exist.
func getLoginCacheDir() (string, error) {
	if customCacheDir := os.Getenv(loginCacheDirectoryEnv); customCacheDir != "" {
		// 允许用户通过环境变量显式指定令牌缓存目录。这里直接使用用户传入的目录，
		// 避免再追加 login/cache 导致实际路径与文档和用户预期不一致。
		if err := os.MkdirAll(customCacheDir, 0700); err != nil {
			return "", trErrorf("creating custom cache directory %s: %w", customCacheDir, err)
		}
		return customCacheDir, nil
	}

	configDir, err := configFileDirFunc()
	if err != nil {
		return "", trErrorf("getting config directory: %w", err)
	}
	cacheDir := filepath.Join(configDir, "login", "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		return "", trErrorf("creating cache directory %s: %w", cacheDir, err)
	}
	return cacheDir, nil
}

// loginCacheFilePath returns the full path for a cached token file.
// The filename is the hex-encoded SHA-1 of the loginSession string.
func loginCacheFilePath(loginSession string) (string, error) {
	cacheDir, err := getLoginCacheDir()
	if err != nil {
		return "", err
	}
	h := sha1.New()
	h.Write([]byte(loginSession))
	name := fmt.Sprintf("%x.json", h.Sum(nil))
	return filepath.Join(cacheDir, name), nil
}

// writeLoginCache writes the token cache to disk with 0600 permissions,
// following the shared token cache protocol implemented by the SDK (cache lock
// + atomic replace), so it never races with SDK refresh write-backs.
func writeLoginCache(cache *LoginTokenCache) error {
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return trErrorf("marshalling login cache: %w", err)
	}

	cachePath, err := loginCacheFilePath(cache.LoginSession)
	if err != nil {
		return err
	}
	if err := clicreds.SaveTokenCacheFile(cachePath, data); err != nil {
		return trErrorf("writing login cache %s: %w", cachePath, err)
	}
	return nil
}

// readLoginCache reads and parses a cached token file identified by
// loginSession.
func readLoginCache(loginSession string) (*LoginTokenCache, error) {
	cachePath, err := loginCacheFilePath(loginSession)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(cachePath)
	if err != nil {
		return nil, trErrorf("reading cache file %s: %w", cachePath, err)
	}

	var cache LoginTokenCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, trErrorf("parsing cache file %s: %w", cachePath, err)
	}
	return &cache, nil
}

// extractLoginSession decodes the JWT payload (second segment) and returns the
// "trn" claim which serves as the authoritative login_session identifier.
// No signature verification is performed because the token is obtained
// directly from the trusted signin server over TLS.
func extractLoginSession(idToken string) (string, error) {
	if idToken == "" {
		return "", trErrorf("id_token is empty")
	}

	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return "", trErrorf("id_token does not have a valid JWT structure")
	}

	payload := parts[1]
	// JWT base64url encoding may lack padding; add it back.
	switch len(payload) % 4 {
	case 2:
		payload += "=="
	case 3:
		payload += "="
	}

	decoded, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return "", trErrorf("base64-decoding JWT payload: %w", err)
	}

	var claims struct {
		TRN string `json:"trn"`
	}
	if err := json.Unmarshal(decoded, &claims); err != nil {
		return "", trErrorf("parsing JWT payload JSON: %w", err)
	}
	if claims.TRN == "" {
		return "", trErrorf("id_token JWT payload does not contain a \"trn\" claim")
	}
	return claims.TRN, nil
}

// ---------------------------------------------------------------------------
// EnsureValidLoginToken returns usable STS credentials for the given profile.
// Reading, refreshing and writing back the login cache is delegated to the SDK
// (shared token cache protocol), so ve and other CLIs built on the SDK share
// one cache without refreshing it independently.
// ---------------------------------------------------------------------------

func EnsureValidLoginToken(cfg *Configure, profileName string) (*STSCredentials, error) {
	if cfg == nil || cfg.Profiles == nil {
		return nil, trErrorf("no configuration loaded")
	}

	profile, ok := cfg.Profiles[profileName]
	if !ok || profile == nil {
		return nil, trErrorf("profile %q not found in config", profileName)
	}
	if profile.LoginSession == "" {
		return nil, trErrorf("profile %q does not have a login_session; run 've login' first", profileName)
	}

	cachePath, err := loginCacheFilePath(profile.LoginSession)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(cachePath); err != nil {
		return nil, trErrorf("no active session. Please run 've login' first")
	}

	result, err := clicreds.RefreshConsoleLoginToken(filepath.Dir(cachePath), profile.LoginSession)
	if err != nil {
		return nil, trErrorf(
			"failed to refresh session token. Please run 've login' to re-authenticate. %w", err,
		)
	}
	warnLoginCachePersistError(result.PersistErr)
	return &STSCredentials{
		AccessKeyID:     result.Value.AccessKeyID,
		SecretAccessKey: result.Value.SecretAccessKey,
		SessionToken:    result.Value.SessionToken,
	}, nil
}

// warnLoginCachePersistError reports a failed write-back of refreshed
// credentials; the credentials themselves remain usable.
func warnLoginCachePersistError(err error) {
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, tr("Warning: failed to update login cache: %v\n"), err)
}

// warnSsoCachePersistError reports a failed write-back of a refreshed SSO
// token; the credentials themselves remain usable.
func warnSsoCachePersistError(err error) {
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, tr("Warning: failed to update SSO token cache: %v\n"), err)
}
