package cmd

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewLoginCmdRegistersLoginFlags(t *testing.T) {
	command := newLoginCmd()
	for _, flag := range []string{"profile", "region", "no-browser", "code-in-url", "remote", "endpoint-url"} {
		if command.Flags().Lookup(flag) == nil {
			t.Fatalf("flag --%s was not registered", flag)
		}
	}
}

// --remote shipped in released versions, so old scripts must keep parsing
// without hitting "unknown flag". The notice has to stay on stderr so that
// scripts consuming stdout are unaffected.
func TestNewLoginCmdKeepsRemoteAsHiddenNoOp(t *testing.T) {
	command := newLoginCmd()
	if err := command.ParseFlags([]string{"--remote", "--region", "cn-beijing"}); err != nil {
		t.Fatalf("parsing --remote returned error: %v", err)
	}
	if !command.Flags().Lookup("remote").Hidden {
		t.Fatal("--remote must be hidden from help output")
	}

	var stdout string
	stderr := captureConsoleLoginStderr(t, func() {
		stdout = captureConsoleLoginStdout(t, func() {
			warnDeprecatedRemoteFlag(command)
		})
	})
	if !strings.Contains(stderr, "--remote") {
		t.Fatalf("stderr = %q, want a --remote deprecation warning", stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty so scripts parsing stdout stay unaffected", stdout)
	}
}

func TestNewLoginCmdStaysQuietWithoutRemote(t *testing.T) {
	command := newLoginCmd()
	if err := command.ParseFlags([]string{"--region", "cn-beijing"}); err != nil {
		t.Fatalf("parsing flags returned error: %v", err)
	}

	stderr := captureConsoleLoginStderr(t, func() {
		warnDeprecatedRemoteFlag(command)
	})
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
}

func TestNewLoginCmdRejectsUnreleasedDeviceCodeFlag(t *testing.T) {
	command := newLoginCmd()
	err := command.ParseFlags([]string{"--use-device-code"})
	if err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Fatalf("error = %v, want unknown flag", err)
	}
}

func TestNewLoginCmdAcceptsNoBrowserOnItsOwn(t *testing.T) {
	command := newLoginCmd()
	if err := command.ParseFlags([]string{"--no-browser", "--region", "cn-beijing"}); err != nil {
		t.Fatalf("parsing --no-browser returned error: %v", err)
	}
	noBrowser, err := command.Flags().GetBool("no-browser")
	if err != nil {
		t.Fatalf("reading --no-browser returned error: %v", err)
	}
	if !noBrowser {
		t.Fatal("--no-browser must take effect without any companion flag")
	}
}

func TestDeviceCodeAuthorizeSlowDownThenSuccess(t *testing.T) {
	var tokenAttempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case consoleDeviceAuthorizationPath:
			_ = json.NewEncoder(w).Encode(ConsoleDeviceAuthorizationResponse{
				DeviceCode:      "device-code",
				UserCode:        "USER-CODE",
				VerificationURI: "https://example.com/device",
				ExpiresIn:       300,
				Interval:        5,
			})
		case consoleTokenPath:
			tokenAttempts++
			if tokenAttempts == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"slow_down"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(ConsoleTokenResponse{
				AccessToken:  `{"access_key_id":"ak","secret_access_key":"sk","session_token":"st"}`,
				TokenType:    "sts",
				ExpiresIn:    900,
				RefreshToken: "refresh-token",
				IDToken:      "id-token",
			})
		default:
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	var waits []time.Duration
	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(string) error { return nil },
		func(_ context.Context, wait time.Duration) error {
			waits = append(waits, wait)
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
		EndpointURL: server.URL,
		HTTPClient:  server.Client(),
	})
	login := &ConsoleLogin{}
	resp, err := login.deviceCodeAuthorize(context.Background(), client)
	if err != nil {
		t.Fatalf("deviceCodeAuthorize returned error: %v", err)
	}
	if resp.RefreshToken != "refresh-token" {
		t.Fatalf("response = %+v", resp)
	}
	if len(waits) != 2 || waits[0] != 5*time.Second || waits[1] != 10*time.Second {
		t.Fatalf("waits = %v, want [5s 10s]", waits)
	}
}

func TestDeviceCodeAuthorizeToleratesTransientErrorsThenSucceeds(t *testing.T) {
	var tokenAttempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case consoleDeviceAuthorizationPath:
			_ = json.NewEncoder(w).Encode(ConsoleDeviceAuthorizationResponse{
				DeviceCode:      "device-code",
				UserCode:        "USER-CODE",
				VerificationURI: "https://example.com/device",
				ExpiresIn:       300,
				Interval:        5,
			})
		case consoleTokenPath:
			tokenAttempts++
			switch tokenAttempts {
			case 1:
				// Structured transient failure (upstream 5xx).
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"server_error"}`))
			case 2:
				// Documented transient failure: service temporarily unavailable (503).
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"temporarily_unavailable"}`))
			case 3:
				// Non-structured failure: 5xx with an unparseable body.
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`gateway down`))
			default:
				_ = json.NewEncoder(w).Encode(ConsoleTokenResponse{
					AccessToken:  `{"access_key_id":"ak","secret_access_key":"sk","session_token":"st"}`,
					TokenType:    "sts",
					ExpiresIn:    900,
					RefreshToken: "refresh-token",
					IDToken:      "id-token",
				})
			}
		default:
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	var waits []time.Duration
	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(string) error { return nil },
		func(_ context.Context, wait time.Duration) error {
			waits = append(waits, wait)
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
		EndpointURL: server.URL,
		HTTPClient:  server.Client(),
	})
	resp, err := (&ConsoleLogin{NoBrowser: true}).deviceCodeAuthorize(context.Background(), client)
	if err != nil {
		t.Fatalf("deviceCodeAuthorize returned error: %v", err)
	}
	if resp.RefreshToken != "refresh-token" {
		t.Fatalf("response = %+v", resp)
	}
	if tokenAttempts != 4 {
		t.Fatalf("token attempts = %d, want 4 (three transient, one success)", tokenAttempts)
	}
	if len(waits) != 4 {
		t.Fatalf("waits = %v, want 4 entries", waits)
	}
	for i, wait := range waits {
		if wait != 5*time.Second {
			t.Fatalf("waits[%d] = %v, want 5s; non-timeout transients must not change interval", i, wait)
		}
	}
}

func TestDeviceCodeAuthorizeAbortsAfterSustainedTransientErrors(t *testing.T) {
	var tokenAttempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case consoleDeviceAuthorizationPath:
			_ = json.NewEncoder(w).Encode(ConsoleDeviceAuthorizationResponse{
				DeviceCode:      "device-code",
				UserCode:        "USER-CODE",
				VerificationURI: "https://example.com/device",
				ExpiresIn:       3600,
				Interval:        5,
			})
		case consoleTokenPath:
			tokenAttempts++
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"server_error"}`))
		default:
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(string) error { return nil },
		func(_ context.Context, wait time.Duration) error {
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
		EndpointURL: server.URL,
		HTTPClient:  server.Client(),
	})
	_, err := (&ConsoleLogin{NoBrowser: true}).deviceCodeAuthorize(context.Background(), client)
	if err == nil || !strings.Contains(err.Error(), "polling device authorization token") {
		t.Fatalf("error = %v, want polling failure", err)
	}
	// Budget is consoleDeviceCodeMaxTransientErrors tolerated + 1 that trips the abort.
	if tokenAttempts != consoleDeviceCodeMaxTransientErrors+1 {
		t.Fatalf("token attempts = %d, want %d", tokenAttempts, consoleDeviceCodeMaxTransientErrors+1)
	}
}

func TestDeviceCodeAuthorizeNoBrowser(t *testing.T) {
	server := newSuccessfulDeviceCodeServer(t)
	defer server.Close()

	browserCalls := 0
	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(string) error {
			browserCalls++
			return nil
		},
		func(_ context.Context, wait time.Duration) error {
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	output := captureConsoleLoginStdout(t, func() {
		client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
			EndpointURL: server.URL,
			HTTPClient:  server.Client(),
		})
		_, err := (&ConsoleLogin{NoBrowser: true}).deviceCodeAuthorize(context.Background(), client)
		if err != nil {
			t.Fatalf("deviceCodeAuthorize returned error: %v", err)
		}
	})

	if browserCalls != 0 {
		t.Fatalf("browser calls = %d, want 0", browserCalls)
	}
	for _, expected := range []string{
		"Browser will not be automatically opened.",
		"https://example.com/device",
		"USER-CODE",
		"300",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q does not contain %q", output, expected)
		}
	}
}

func TestDeviceCodeAuthorizeBrowserFailureContinues(t *testing.T) {
	server := newSuccessfulDeviceCodeServer(t)
	defer server.Close()

	browserCalls := 0
	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(gotURL string) error {
			browserCalls++
			if gotURL != "https://example.com/device?user_code=USER-CODE" {
				t.Fatalf("browser URL = %q", gotURL)
			}
			return errors.New("browser unavailable")
		},
		func(_ context.Context, wait time.Duration) error {
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	output := captureConsoleLoginStdout(t, func() {
		client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
			EndpointURL: server.URL,
			HTTPClient:  server.Client(),
		})
		_, err := (&ConsoleLogin{}).deviceCodeAuthorize(context.Background(), client)
		if err != nil {
			t.Fatalf("deviceCodeAuthorize returned error: %v", err)
		}
	})

	if browserCalls != 1 {
		t.Fatalf("browser calls = %d, want 1", browserCalls)
	}
	for _, expected := range []string{
		"Attempting to open your default browser.",
		"https://example.com/device",
		"USER-CODE",
		"browser unavailable",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q does not contain %q", output, expected)
		}
	}
}

func TestDeviceCodeAuthorizeTerminalErrors(t *testing.T) {
	tests := []struct {
		code    string
		wantErr string
	}{
		{code: "access_denied", wantErr: "was denied"},
		{code: "expired_token", wantErr: "invalid or expired"},
		{code: "invalid_device_code", wantErr: "invalid or expired"},
		{code: "invalid_client", wantErr: "invalid_client"},
	}

	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case consoleDeviceAuthorizationPath:
					_ = json.NewEncoder(w).Encode(ConsoleDeviceAuthorizationResponse{
						DeviceCode:      "device-code",
						UserCode:        "USER-CODE",
						VerificationURI: "https://example.com/device",
						ExpiresIn:       300,
						Interval:        5,
					})
				case consoleTokenPath:
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"` + tt.code + `"}`))
				}
			}))
			defer server.Close()

			now := time.Unix(1000, 0)
			restore := setConsoleDeviceAuthorizationHooks(
				t,
				func(string) error { return nil },
				func(_ context.Context, wait time.Duration) error {
					now = now.Add(wait)
					return nil
				},
				func() time.Time { return now },
			)
			defer restore()

			client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
				EndpointURL: server.URL,
				HTTPClient:  server.Client(),
			})
			_, err := (&ConsoleLogin{NoBrowser: true}).deviceCodeAuthorize(context.Background(), client)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestDeviceCodeAuthorizeTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != consoleDeviceAuthorizationPath {
			t.Fatalf("unexpected token request after timeout: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(ConsoleDeviceAuthorizationResponse{
			DeviceCode:      "device-code",
			UserCode:        "USER-CODE",
			VerificationURI: "https://example.com/device",
			ExpiresIn:       3,
			Interval:        5,
		})
	}))
	defer server.Close()

	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(string) error { return nil },
		func(_ context.Context, wait time.Duration) error {
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
		EndpointURL: server.URL,
		HTTPClient:  server.Client(),
	})
	_, err := (&ConsoleLogin{NoBrowser: true}).deviceCodeAuthorize(context.Background(), client)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("error = %v, want timeout", err)
	}
}

func TestConsoleLoginDeviceCodePersistsProfileAndCache(t *testing.T) {
	configDir := tempDirForTest(t)
	defer cleanupDirForTest(configDir)()
	defer withConfigDirForTest(configDir)()
	defer setenvForTest(t, loginCacheDirectoryEnv, filepath.Join(configDir, "login-cache"))()

	oldConfig := config
	oldContextConfig := ctx.config
	defer func() {
		config = oldConfig
		ctx.config = oldContextConfig
	}()
	setRuntimeConfig(&Configure{Profiles: map[string]*Profile{}})

	loginSession := "trn:volcengine:iam:cn-beijing:2100123456:user/Admin"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case consoleDeviceAuthorizationPath:
			_ = json.NewEncoder(w).Encode(ConsoleDeviceAuthorizationResponse{
				DeviceCode:      "device-code",
				UserCode:        "USER-CODE",
				VerificationURI: "https://example.com/device",
				ExpiresIn:       300,
				Interval:        5,
			})
		case consoleTokenPath:
			_ = json.NewEncoder(w).Encode(ConsoleTokenResponse{
				AccessToken:  `{"access_key_id":"ak","secret_access_key":"sk","session_token":"st"}`,
				TokenType:    "sts",
				ExpiresIn:    900,
				RefreshToken: "refresh-token",
				IDToken: mustBuildUnsignedIDToken(t, map[string]string{
					"trn": loginSession,
				}),
				Scope: scopeAllAll,
			})
		default:
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(string) error { return nil },
		func(_ context.Context, wait time.Duration) error {
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	err := (&ConsoleLogin{
		Profile:     "device-profile",
		Region:      "cn-beijing",
		NoBrowser:   true,
		EndpointURL: server.URL,
	}).Login()
	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}

	cfg := runtimeConfig()
	profile := cfg.Profiles["device-profile"]
	if profile == nil {
		t.Fatal("device profile was not created")
	}
	if profile.Mode != ModeConsoleLogin || profile.Region != "cn-beijing" || profile.LoginSession != loginSession {
		t.Fatalf("profile = %+v", profile)
	}

	cache, err := readLoginCache(loginSession)
	if err != nil {
		t.Fatalf("readLoginCache returned error: %v", err)
	}
	if cache.ClientID != ConsoleClientIDCrossDevice {
		t.Fatalf("cache client ID = %q", cache.ClientID)
	}
	if cache.Scope != scopeAllAll {
		t.Fatalf("cache scope = %q", cache.Scope)
	}
	if cache.EndpointURL != server.URL {
		t.Fatalf("cache endpoint = %q", cache.EndpointURL)
	}
	if cache.RefreshToken != "refresh-token" {
		t.Fatalf("cache refresh token = %q", cache.RefreshToken)
	}
}

func TestNewLoginCmdCodeInURLDefaultsToOff(t *testing.T) {
	command := newLoginCmd()
	if err := command.ParseFlags([]string{"--region", "cn-beijing"}); err != nil {
		t.Fatalf("parsing flags returned error: %v", err)
	}
	codeInURL, err := command.Flags().GetBool("code-in-url")
	if err != nil {
		t.Fatalf("reading --code-in-url returned error: %v", err)
	}
	if codeInURL {
		t.Fatal("--code-in-url must be off unless requested, so existing output stays unchanged")
	}
}

func TestConsoleVerificationURLWithUserCode(t *testing.T) {
	cases := []struct {
		name            string
		verificationURI string
		userCode        string
		want            string
	}{
		{
			name:            "keeps the trace_id the signin service returns",
			verificationURI: "https://signin.volcengine.com/authorize/oauth/device?trace_id=abc123",
			userCode:        "AB1C-2D3E",
			want:            "https://signin.volcengine.com/authorize/oauth/device?trace_id=abc123&user_code=AB1C-2D3E",
		},
		{
			name:            "adds the query when there is none",
			verificationURI: "https://example.com/device",
			userCode:        "USER-CODE",
			want:            "https://example.com/device?user_code=USER-CODE",
		},
		{
			name:            "replaces a user_code already in the URL",
			verificationURI: "https://example.com/device?user_code=OLD&trace_id=t",
			userCode:        "NEW-CODE",
			want:            "https://example.com/device?trace_id=t&user_code=NEW-CODE",
		},
		{
			name:            "keeps the fragment after the query",
			verificationURI: "https://example.com/device?trace_id=t#step",
			userCode:        "USER-CODE",
			want:            "https://example.com/device?trace_id=t&user_code=USER-CODE#step",
		},
		{
			name:            "escapes characters that are not URL safe",
			verificationURI: "https://example.com/device",
			userCode:        "A B&C",
			want:            "https://example.com/device?user_code=A+B%26C",
		},
		{
			name:            "trims surrounding whitespace",
			verificationURI: "  https://example.com/device  ",
			userCode:        " USER-CODE ",
			want:            "https://example.com/device?user_code=USER-CODE",
		},
		{
			name:            "empty user code",
			verificationURI: "https://example.com/device",
			userCode:        "  ",
			want:            "",
		},
		{
			name:            "relative verification URI",
			verificationURI: "/authorize/oauth/device?trace_id=t",
			userCode:        "USER-CODE",
			want:            "",
		},
		{
			name:            "unparsable verification URI",
			verificationURI: "https://example.com/%zz",
			userCode:        "USER-CODE",
			want:            "",
		},
		{
			name:            "unparsable query",
			verificationURI: "https://example.com/device?trace_id=%zz",
			userCode:        "USER-CODE",
			want:            "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := consoleVerificationURLWithUserCode(tc.verificationURI, tc.userCode)
			if got != tc.want {
				t.Fatalf("consoleVerificationURLWithUserCode(%q, %q) = %q, want %q", tc.verificationURI, tc.userCode, got, tc.want)
			}
		})
	}
}

// runDeviceCodeAuthorizeForOutput runs deviceCodeAuthorize against a signin
// server that answers with authResp and returns what was printed and which
// URLs were handed to the browser.
func runDeviceCodeAuthorizeForOutput(
	t *testing.T,
	login *ConsoleLogin,
	authResp ConsoleDeviceAuthorizationResponse,
) (string, []string) {
	t.Helper()
	server := newDeviceCodeServer(t, authResp)
	defer server.Close()

	var browserURLs []string
	now := time.Unix(1000, 0)
	restore := setConsoleDeviceAuthorizationHooks(
		t,
		func(gotURL string) error {
			browserURLs = append(browserURLs, gotURL)
			return nil
		},
		func(_ context.Context, wait time.Duration) error {
			now = now.Add(wait)
			return nil
		},
		func() time.Time { return now },
	)
	defer restore()

	output := captureConsoleLoginStdout(t, func() {
		client := NewConsoleOAuthClient(&ConsoleOAuthClientConfig{
			EndpointURL: server.URL,
			HTTPClient:  server.Client(),
		})
		if _, err := login.deviceCodeAuthorize(context.Background(), client); err != nil {
			t.Fatalf("deviceCodeAuthorize returned error: %v", err)
		}
	})
	return output, browserURLs
}

// The production signin service returns verification_uri with a trace_id and
// no verification_uri_complete.
func productionLikeDeviceAuthorization() ConsoleDeviceAuthorizationResponse {
	return ConsoleDeviceAuthorizationResponse{
		DeviceCode:      "device-code",
		UserCode:        "AB1C-2D3E",
		VerificationURI: "https://example.com/authorize/oauth/device?trace_id=abc123",
		ExpiresIn:       300,
		Interval:        5,
	}
}

func TestDeviceCodeAuthorizeCodeInURLBuildsCompleteURL(t *testing.T) {
	const wantURL = "https://example.com/authorize/oauth/device?trace_id=abc123&user_code=AB1C-2D3E"

	output, browserURLs := runDeviceCodeAuthorizeForOutput(t, &ConsoleLogin{CodeInURL: true}, productionLikeDeviceAuthorization())

	if len(browserURLs) != 1 || browserURLs[0] != wantURL {
		t.Fatalf("browser URLs = %q, want [%q]", browserURLs, wantURL)
	}
	for _, expected := range []string{
		"Open the following URL to authorize this device:",
		"\n" + wantURL + "\n",
		"The page opens with the code filled in. Check that it shows:\n\nAB1C-2D3E\n",
		"300",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q does not contain %q", output, expected)
		}
	}
	for _, unexpected := range []string{
		"Then enter the code:",
		"Alternatively, open the following URL",
		"device?trace_id=abc123\n",
	} {
		if strings.Contains(output, unexpected) {
			t.Fatalf("output %q must not contain %q: --code-in-url prints one URL that carries the code", output, unexpected)
		}
	}
}

func TestDeviceCodeAuthorizeCodeInURLWithNoBrowser(t *testing.T) {
	const wantURL = "https://example.com/authorize/oauth/device?trace_id=abc123&user_code=AB1C-2D3E"

	output, browserURLs := runDeviceCodeAuthorizeForOutput(
		t,
		&ConsoleLogin{CodeInURL: true, NoBrowser: true},
		productionLikeDeviceAuthorization(),
	)

	if len(browserURLs) != 0 {
		t.Fatalf("browser URLs = %q, want none with --no-browser", browserURLs)
	}
	for _, expected := range []string{
		"Browser will not be automatically opened.",
		"\n" + wantURL + "\n",
		"AB1C-2D3E",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q does not contain %q", output, expected)
		}
	}
}

// When the signin service already returns verification_uri_complete, that URL
// is authoritative: --code-in-url prints it instead of building its own.
func TestDeviceCodeAuthorizeCodeInURLPrefersServerCompleteURL(t *testing.T) {
	authResp := productionLikeDeviceAuthorization()
	authResp.VerificationURIComplete = "https://example.com/authorize/oauth/device/complete?code=AB1C-2D3E"

	output, browserURLs := runDeviceCodeAuthorizeForOutput(t, &ConsoleLogin{CodeInURL: true}, authResp)

	if len(browserURLs) != 1 || browserURLs[0] != authResp.VerificationURIComplete {
		t.Fatalf("browser URLs = %q, want [%q]", browserURLs, authResp.VerificationURIComplete)
	}
	if !strings.Contains(output, "\n"+authResp.VerificationURIComplete+"\n") {
		t.Fatalf("output %q does not contain the server's verification_uri_complete", output)
	}
	if strings.Contains(output, "user_code=") {
		t.Fatalf("output %q must not contain a URL built by the CLI", output)
	}
	if strings.Contains(output, "Then enter the code:") {
		t.Fatalf("output %q must not ask the user to type the code", output)
	}
}

// When the code cannot be put in the URL, login must still be completable:
// the CLI falls back to printing the URL and the code separately.
func TestDeviceCodeAuthorizeCodeInURLFallsBackWhenURLCannotBeBuilt(t *testing.T) {
	authResp := productionLikeDeviceAuthorization()
	authResp.VerificationURI = "example.com/device"

	output, browserURLs := runDeviceCodeAuthorizeForOutput(t, &ConsoleLogin{CodeInURL: true}, authResp)

	if len(browserURLs) != 1 || browserURLs[0] != "example.com/device" {
		t.Fatalf("browser URLs = %q, want the verification URI as returned", browserURLs)
	}
	for _, expected := range []string{
		"\nexample.com/device\n",
		"Then enter the code:\n\nAB1C-2D3E\n",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q does not contain %q", output, expected)
		}
	}
	if strings.Contains(output, "The page opens with the code filled in.") {
		t.Fatalf("output %q claims the code is filled in although the URL does not carry it", output)
	}
}

// Without --code-in-url the output and the browser URL stay as released:
// the code never appears in a URL unless the signin service put it there.
func TestDeviceCodeAuthorizeWithoutCodeInURLKeepsCodeOutOfURL(t *testing.T) {
	output, browserURLs := runDeviceCodeAuthorizeForOutput(t, &ConsoleLogin{}, productionLikeDeviceAuthorization())

	const wantURL = "https://example.com/authorize/oauth/device?trace_id=abc123"
	if len(browserURLs) != 1 || browserURLs[0] != wantURL {
		t.Fatalf("browser URLs = %q, want [%q]", browserURLs, wantURL)
	}
	for _, expected := range []string{
		"\n" + wantURL + "\n",
		"Then enter the code:\n\nAB1C-2D3E\n",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q does not contain %q", output, expected)
		}
	}
	for _, unexpected := range []string{"user_code=", "The page opens with the code filled in."} {
		if strings.Contains(output, unexpected) {
			t.Fatalf("output %q must not contain %q", output, unexpected)
		}
	}
}

// Without --code-in-url, a verification_uri_complete from the signin service
// is still offered as an alternative and opened in the browser, as released.
func TestDeviceCodeAuthorizeWithoutCodeInURLKeepsServerCompleteURLAsAlternative(t *testing.T) {
	authResp := productionLikeDeviceAuthorization()
	authResp.VerificationURIComplete = authResp.VerificationURI + "&user_code=AB1C-2D3E"

	output, browserURLs := runDeviceCodeAuthorizeForOutput(t, &ConsoleLogin{}, authResp)

	if len(browserURLs) != 1 || browserURLs[0] != authResp.VerificationURIComplete {
		t.Fatalf("browser URLs = %q, want [%q]", browserURLs, authResp.VerificationURIComplete)
	}
	for _, expected := range []string{
		"\n" + authResp.VerificationURI + "\n",
		"Then enter the code:\n\nAB1C-2D3E\n",
		"Alternatively, open the following URL to prefill the code:\n\n" + authResp.VerificationURIComplete + "\n",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output %q does not contain %q", output, expected)
		}
	}
}

func newSuccessfulDeviceCodeServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newDeviceCodeServer(t, ConsoleDeviceAuthorizationResponse{
		DeviceCode:              "device-code",
		UserCode:                "USER-CODE",
		VerificationURI:         "https://example.com/device",
		VerificationURIComplete: "https://example.com/device?user_code=USER-CODE",
		ExpiresIn:               300,
		Interval:                5,
	})
}

// newDeviceCodeServer answers device authorization with authResp and the first
// token poll with a successful token response.
func newDeviceCodeServer(t *testing.T, authResp ConsoleDeviceAuthorizationResponse) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case consoleDeviceAuthorizationPath:
			_ = json.NewEncoder(w).Encode(authResp)
		case consoleTokenPath:
			_ = json.NewEncoder(w).Encode(ConsoleTokenResponse{
				AccessToken:  `{"access_key_id":"ak","secret_access_key":"sk","session_token":"st"}`,
				TokenType:    "sts",
				ExpiresIn:    900,
				RefreshToken: "refresh-token",
				IDToken:      "id-token",
			})
		default:
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
	}))
}

func setConsoleDeviceAuthorizationHooks(
	t *testing.T,
	openBrowser func(string) error,
	sleep func(context.Context, time.Duration) error,
	now func() time.Time,
) func() {
	t.Helper()
	oldOpenBrowser := consoleLoginOpenBrowser
	oldSleep := consoleDeviceAuthorizationSleep
	oldCurrentTime := consoleDeviceAuthorizationCurrentTime
	consoleLoginOpenBrowser = openBrowser
	consoleDeviceAuthorizationSleep = sleep
	consoleDeviceAuthorizationCurrentTime = now
	return func() {
		consoleLoginOpenBrowser = oldOpenBrowser
		consoleDeviceAuthorizationSleep = oldSleep
		consoleDeviceAuthorizationCurrentTime = oldCurrentTime
	}
}

func captureConsoleLoginStdout(t *testing.T, fn func()) string {
	t.Helper()
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stdout pipe: %v", err)
	}
	os.Stdout = writer
	// Restore os.Stdout and release the pipe even if fn() aborts via t.Fatal
	// (runtime.Goexit skips non-deferred cleanup), otherwise a leaked writer
	// corrupts stdout for every subsequent test in the package.
	restore := func() {
		os.Stdout = oldStdout
		_ = writer.Close()
		_ = reader.Close()
	}
	defer restore()

	fn()

	_ = writer.Close()
	os.Stdout = oldStdout
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	return string(output)
}

// captureConsoleLoginStderr mirrors captureConsoleLoginStdout for os.Stderr,
// which is where cobra sends flag deprecation notices.
func captureConsoleLoginStderr(t *testing.T, fn func()) string {
	t.Helper()
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stderr pipe: %v", err)
	}
	os.Stderr = writer
	restore := func() {
		os.Stderr = oldStderr
		_ = writer.Close()
		_ = reader.Close()
	}
	defer restore()

	fn()

	_ = writer.Close()
	os.Stderr = oldStderr
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	return string(output)
}

func TestConfirmLoginSessionReplacement(t *testing.T) {
	tests := []struct {
		name                string
		input               string
		profileName         string
		currentLoginSession string
		newLoginSession     string
		wantConfirmed       bool
		wantErr             bool
		wantPrompt          bool
	}{
		{
			name:                "empty current session skips prompt",
			profileName:         "default",
			currentLoginSession: "",
			newLoginSession:     "new-session",
			wantConfirmed:       true,
			wantPrompt:          false,
		},
		{
			name:                "same session skips prompt",
			profileName:         "default",
			currentLoginSession: "same-session",
			newLoginSession:     "same-session",
			wantConfirmed:       true,
			wantPrompt:          false,
		},
		{
			name:                "yes confirms replacement",
			input:               "yes\n",
			profileName:         "default",
			currentLoginSession: "old-session",
			newLoginSession:     "new-session",
			wantConfirmed:       true,
			wantPrompt:          true,
		},
		{
			name:                "empty input rejects replacement",
			input:               "\n",
			profileName:         "default",
			currentLoginSession: "old-session",
			newLoginSession:     "new-session",
			wantConfirmed:       false,
			wantPrompt:          true,
		},
		{
			name:                "no without newline rejects replacement",
			input:               "no",
			profileName:         "default",
			currentLoginSession: "old-session",
			newLoginSession:     "new-session",
			wantConfirmed:       false,
			wantPrompt:          true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer

			confirmed, err := confirmLoginSessionReplacement(strings.NewReader(tt.input), &output, tt.profileName, tt.currentLoginSession, tt.newLoginSession)
			if tt.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if confirmed != tt.wantConfirmed {
				t.Fatalf("confirmed = %v, want %v", confirmed, tt.wantConfirmed)
			}

			gotPrompt := output.Len() > 0
			if gotPrompt != tt.wantPrompt {
				t.Fatalf("prompt output present = %v, want %v; output=%q", gotPrompt, tt.wantPrompt, output.String())
			}
			if tt.wantPrompt {
				if !strings.Contains(output.String(), tt.currentLoginSession) {
					t.Fatalf("prompt output %q does not include current session %q", output.String(), tt.currentLoginSession)
				}
				if !strings.Contains(output.String(), tt.newLoginSession) {
					t.Fatalf("prompt output %q does not include new session %q", output.String(), tt.newLoginSession)
				}
			}
		})
	}
}

func TestConfirmLoginSessionReplacementNilInput(t *testing.T) {
	var output bytes.Buffer

	confirmed, err := confirmLoginSessionReplacement(nil, &output, "default", "old-session", "new-session")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if confirmed {
		t.Fatal("expected confirmation to be false")
	}
}

func TestResolveConsoleLoginRegion(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		commandRegion string
		wantRegion    string
		wantPrompt    bool
		wantDefault   string
	}{
		{
			name:          "command region skips prompt",
			commandRegion: " cn-shanghai ",
			wantRegion:    "cn-shanghai",
			wantPrompt:    false,
		},
		{
			name:        "empty input uses console login default region",
			input:       "\n",
			wantRegion:  defaultConsoleLoginRegion,
			wantPrompt:  true,
			wantDefault: defaultConsoleLoginRegion,
		},
		{
			name:        "typed region overrides default",
			input:       "cn-guangzhou\n",
			wantRegion:  "cn-guangzhou",
			wantPrompt:  true,
			wantDefault: defaultConsoleLoginRegion,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer

			gotRegion, err := resolveConsoleLoginRegion(strings.NewReader(tt.input), &output, tt.commandRegion)
			if err != nil {
				t.Fatalf("resolveConsoleLoginRegion returned error: %v", err)
			}
			if gotRegion != tt.wantRegion {
				t.Fatalf("region = %q, want %q", gotRegion, tt.wantRegion)
			}

			gotPrompt := output.Len() > 0
			if gotPrompt != tt.wantPrompt {
				t.Fatalf("prompt output present = %v, want %v; output=%q", gotPrompt, tt.wantPrompt, output.String())
			}
			if tt.wantPrompt && !strings.Contains(output.String(), tt.wantDefault) {
				t.Fatalf("prompt output %q does not include default region %q", output.String(), tt.wantDefault)
			}
		})
	}
}

func TestExtractLoginSessionUsesTRNClaim(t *testing.T) {
	idToken := mustBuildUnsignedIDToken(t, map[string]string{
		"sub": "2100123456",
		"trn": "trn:volcengine:iam:cn-beijing:2100123456:user/Admin",
	})

	loginSession, err := extractLoginSession(idToken)
	if err != nil {
		t.Fatalf("extractLoginSession returned error: %v", err)
	}

	want := "trn:volcengine:iam:cn-beijing:2100123456:user/Admin"
	if loginSession != want {
		t.Fatalf("loginSession = %q, want %q", loginSession, want)
	}
}

func mustBuildUnsignedIDToken(t *testing.T, claims map[string]string) string {
	t.Helper()

	header, err := json.Marshal(map[string]string{
		"alg": "none",
		"typ": "JWT",
	})
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}

	return base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + "."
}
