// Package docs implements unsigned access to the public Volcengine
// documentation search service.
package docs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/volcengine/volcengine-cli/internal/clientid"
	"github.com/volcengine/volcengine-cli/util"
)

const (
	apiBase              = "https://docs-api.cn-beijing.volces.com/api/v2/knowledge"
	requestTimeout       = 15 * time.Second
	DefaultSearchLimit   = 10
	MaxSearchLimit       = 50
	DefaultSnippetLength = 600
	DefaultFetchLength   = 5000
	MaxFetchLength       = 30000
)

var excessBlankLines = regexp.MustCompile(`\n{3,}`)

// Module is the public documentation search interface used by the command
// adapter. Authentication, profiles and regions are deliberately absent.
type Module interface {
	Search(context.Context, SearchOptions) (SearchResult, error)
	Fetch(context.Context, FetchOptions) (FetchResult, error)
}

// SearchOptions controls one documentation search.
type SearchOptions struct {
	Query         string
	Limit         int
	SnippetLength int
}

// SearchDocument is one normalized search result.
type SearchDocument struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

// SearchResult is the stable structured output of Search.
type SearchResult struct {
	RequestID string           `json:"request_id"`
	Documents []SearchDocument `json:"documents"`
}

// FetchOptions controls one documentation fetch. Pages are served by the
// knowledge API and indexed by Unicode code point.
type FetchOptions struct {
	URL        string
	StartIndex int
	MaxLength  int
}

// FetchResult is the stable structured output of Fetch.
type FetchResult struct {
	RequestID           string `json:"request_id"`
	Title               string `json:"title"`
	URL                 string `json:"url"`
	Content             string `json:"content"`
	StartIndex          int    `json:"start_index"`
	NextStartIndex      *int   `json:"next_start_index"`
	RemainingCharacters int    `json:"remaining_characters"`
	HasMore             bool   `json:"has_more"`
	HasContent          bool   `json:"has_content"`
}

// UpstreamError reports a business error returned by the documentation service.
type UpstreamError struct {
	Code       string
	Message    string
	RequestID  string
	HTTPStatus int
}

func (e *UpstreamError) Error() string {
	detail := strings.TrimSpace(e.Code)
	if message := strings.TrimSpace(e.Message); message != "" {
		if detail != "" {
			detail += ": "
		}
		detail += message
	}
	if detail == "" {
		detail = "unknown error"
	}
	if e.RequestID != "" {
		return fmt.Sprintf("documentation service error: %s (RequestId: %s)", detail, e.RequestID)
	}
	return "documentation service error: " + detail
}

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type module struct {
	client         httpDoer
	redirectClient httpDoer
	baseURL        string
	userAgent      string
	clientID       func() (string, error)
}

// New creates a production documentation module. The client uses the standard
// Go transport (including its proxy environment support), but never signs a
// request or loads CLI credentials. The local client ID is loaded lazily, only
// when a validated search/fetch request is about to be sent.
func New(userAgent string) Module {
	client := &http.Client{Timeout: requestTimeout}
	return newModule(client, apiBase, userAgent, loadClientID)
}

func newModule(client httpDoer, baseURL, userAgent string, clientID func() (string, error)) *module {
	return &module{
		client:         client,
		redirectClient: withoutRedirects(client),
		baseURL:        strings.TrimRight(baseURL, "/"),
		userAgent:      strings.TrimSpace(userAgent),
		clientID:       clientID,
	}
}

func loadClientID() (string, error) {
	directory, err := util.GetConfigFileDir()
	if err != nil {
		return "", err
	}
	return clientid.LoadOrCreate(directory)
}

func withoutRedirects(client httpDoer) httpDoer {
	if httpClient, ok := client.(*http.Client); ok {
		clone := *httpClient
		clone.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}
		return &clone
	}
	return client
}

// Search searches public Volcengine documentation and normalizes each hit.
func (m *module) Search(ctx context.Context, options SearchOptions) (SearchResult, error) {
	if m == nil {
		return SearchResult{}, fmt.Errorf("documentation module is not configured")
	}
	query, err := validateSearchOptions(options)
	if err != nil {
		return SearchResult{}, err
	}
	return m.searchDocuments(ctx, query, options)
}

func validateSearchOptions(options SearchOptions) (string, error) {
	query := strings.TrimSpace(options.Query)
	if query == "" {
		return "", fmt.Errorf("search text must not be empty")
	}
	if options.Limit <= 0 {
		return "", fmt.Errorf("limit must be a positive integer")
	}
	if options.Limit > MaxSearchLimit {
		return "", fmt.Errorf("limit must be between 1 and %d", MaxSearchLimit)
	}
	if options.SnippetLength <= 0 {
		return "", fmt.Errorf("snippet-length must be a positive integer")
	}
	return query, nil
}

// Fetch retrieves one public documentation article.
func (m *module) Fetch(ctx context.Context, options FetchOptions) (FetchResult, error) {
	if m == nil {
		return FetchResult{}, fmt.Errorf("documentation module is not configured")
	}
	cleanURL, err := validateFetchOptions(options)
	if err != nil {
		return FetchResult{}, err
	}

	// Resolving a legacy numeric URL makes an additional request to the
	// documentation website. Load the stable client ID first so no network
	// request is sent when local client identity storage is unavailable.
	clientID, err := m.clientIDValue()
	if err != nil {
		return FetchResult{}, err
	}
	if isNumericDocumentURL(cleanURL) {
		cleanURL, err = m.resolveNumericDocumentURL(ctx, cleanURL)
		if err != nil {
			return FetchResult{}, err
		}
	}
	return m.fetchDocument(ctx, cleanURL, options, clientID)
}

func validateFetchOptions(options FetchOptions) (string, error) {
	cleanURL, err := normalizeDocumentURL(options.URL)
	if err != nil {
		return "", err
	}
	if options.StartIndex < 0 {
		return "", fmt.Errorf("start-index must be greater than or equal to zero")
	}
	if options.MaxLength <= 0 {
		return "", fmt.Errorf("max-length must be a positive integer")
	}
	if options.MaxLength > MaxFetchLength {
		return "", fmt.Errorf("max-length must be between 1 and %d", MaxFetchLength)
	}
	return cleanURL, nil
}

func (m *module) clientIDValue() (string, error) {
	if m.clientID == nil {
		return "", fmt.Errorf("documentation client ID provider is not configured")
	}
	id, err := m.clientID()
	if err != nil {
		return "", fmt.Errorf("load documentation client ID: %w", err)
	}
	return id, nil
}

func (m *module) post(ctx context.Context, path string, payload, response interface{}) error {
	id, err := m.clientIDValue()
	if err != nil {
		return err
	}
	return m.postWithClientID(ctx, path, payload, response, id)
}

func (m *module) postWithClientID(ctx context.Context, path string, payload, response interface{}, clientID string) error {
	if m.client == nil {
		return fmt.Errorf("documentation HTTP client is not configured")
	}
	request, err := m.buildPostRequest(ctx, path, payload, clientID)
	if err != nil {
		return err
	}
	httpResponse, err := m.client.Do(request)
	if err != nil {
		return fmt.Errorf("documentation request failed: %w", err)
	}
	if httpResponse == nil || httpResponse.Body == nil {
		return fmt.Errorf("documentation protocol error: empty HTTP response")
	}
	defer httpResponse.Body.Close()

	raw, err := io.ReadAll(httpResponse.Body)
	if err != nil {
		return fmt.Errorf("read documentation response: %w", err)
	}
	if httpResponse.StatusCode < http.StatusOK || httpResponse.StatusCode >= http.StatusMultipleChoices {
		return decodeUpstreamError(httpResponse.StatusCode, raw)
	}
	return decodeJSONResponse(raw, response)
}

func (m *module) buildPostRequest(ctx context.Context, path string, payload interface{}, clientID string) (*http.Request, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode documentation request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, m.baseURL+"/"+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create documentation request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if m.userAgent != "" {
		request.Header.Set("User-Agent", m.userAgent)
	}
	request.Header.Set(clientid.HeaderName, clientID)
	return request, nil
}

func decodeUpstreamError(statusCode int, raw []byte) error {
	var errorEnvelope struct {
		RequestID string `json:"request_id"`
		Error     *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &errorEnvelope) == nil && errorEnvelope.Error != nil &&
		(strings.TrimSpace(errorEnvelope.Error.Code) != "" || strings.TrimSpace(errorEnvelope.Error.Message) != "") {
		return &UpstreamError{
			Code:       errorEnvelope.Error.Code,
			Message:    errorEnvelope.Error.Message,
			RequestID:  errorEnvelope.RequestID,
			HTTPStatus: statusCode,
		}
	}
	return fmt.Errorf("documentation request failed with HTTP %d: %s", statusCode, truncateRunes(strings.TrimSpace(string(raw)), 200))
}

func decodeJSONResponse(raw []byte, response interface{}) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return fmt.Errorf("documentation protocol error: empty response body")
	}
	if err := json.Unmarshal(raw, response); err != nil {
		return fmt.Errorf("documentation protocol error: response is not valid JSON: %w", err)
	}
	return nil
}

func normalizeDocumentURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid document URL: %w", err)
	}
	host := strings.ToLower(parsed.Hostname())
	if !isAllowedDocumentHost(parsed, host) {
		return "", fmt.Errorf("document URL must use https://www.volcengine.com/docs/... or https://docs.volcengine.com/docs/...")
	}
	escapedPath := parsed.EscapedPath()
	trimmedEscaped := strings.TrimRight(escapedPath, "/")
	if !strings.HasPrefix(escapedPath, "/docs/") || trimmedEscaped == "/docs" || !strings.HasPrefix(trimmedEscaped, "/docs/") {
		return "", fmt.Errorf("document URL must contain a /docs/... path")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	if parsed.RawPath != "" {
		parsed.RawPath = strings.TrimRight(parsed.RawPath, "/")
	}
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	parsed.RawFragment = ""
	parsed.Scheme = "https"
	parsed.Host = host
	return parsed.String(), nil
}

func isAllowedDocumentHost(parsed *url.URL, host string) bool {
	if !strings.EqualFold(parsed.Scheme, "https") || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	return host == "www.volcengine.com" || host == "docs.volcengine.com"
}

func normalizeLineEndings(input string) string {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	return strings.ReplaceAll(normalized, "\r", "\n")
}

func normalizeMarkdown(input string, trimSpace bool) string {
	if input == "" {
		return ""
	}
	normalized := excessBlankLines.ReplaceAllString(normalizeLineEndings(input), "\n\n")
	if trimSpace {
		return strings.TrimSpace(normalized)
	}
	return normalized
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
