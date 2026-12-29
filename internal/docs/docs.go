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
	"strings"
	"time"

	"github.com/volcengine/volcengine-cli/internal/clientid"
	"github.com/volcengine/volcengine-cli/util"
	"golang.org/x/net/html"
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
	query := strings.TrimSpace(options.Query)
	if query == "" {
		return SearchResult{}, fmt.Errorf("search text must not be empty")
	}
	if options.Limit <= 0 {
		return SearchResult{}, fmt.Errorf("limit must be a positive integer")
	}
	if options.Limit > MaxSearchLimit {
		return SearchResult{}, fmt.Errorf("limit must be between 1 and %d", MaxSearchLimit)
	}
	if options.SnippetLength <= 0 {
		return SearchResult{}, fmt.Errorf("snippet-length must be a positive integer")
	}
	return m.searchDocuments(ctx, query, options)
}

// Fetch retrieves one public documentation article.
func (m *module) Fetch(ctx context.Context, options FetchOptions) (FetchResult, error) {
	if m == nil {
		return FetchResult{}, fmt.Errorf("documentation module is not configured")
	}
	cleanURL, err := normalizeDocumentURL(options.URL)
	if err != nil {
		return FetchResult{}, err
	}
	if options.StartIndex < 0 {
		return FetchResult{}, fmt.Errorf("start-index must be greater than or equal to zero")
	}
	if options.MaxLength <= 0 {
		return FetchResult{}, fmt.Errorf("max-length must be a positive integer")
	}
	if options.MaxLength > MaxFetchLength {
		return FetchResult{}, fmt.Errorf("max-length must be between 1 and %d", MaxFetchLength)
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
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode documentation request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, m.baseURL+"/"+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create documentation request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if m.userAgent != "" {
		request.Header.Set("User-Agent", m.userAgent)
	}
	request.Header.Set(clientid.HeaderName, clientID)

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
				HTTPStatus: httpResponse.StatusCode,
			}
		}
		return fmt.Errorf("documentation request failed with HTTP %d: %s", httpResponse.StatusCode, truncateRunes(strings.TrimSpace(string(raw)), 200))
	}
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
	if !strings.EqualFold(parsed.Scheme, "https") || parsed.User != nil || parsed.Port() != "" || (host != "www.volcengine.com" && host != "docs.volcengine.com") {
		return "", fmt.Errorf("document URL must use https://www.volcengine.com/docs/... or https://docs.volcengine.com/docs/...")
	}
	if !strings.HasPrefix(parsed.EscapedPath(), "/docs/") || strings.TrimPrefix(parsed.EscapedPath(), "/docs/") == "" {
		return "", fmt.Errorf("document URL must contain a /docs/... path")
	}
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	parsed.RawFragment = ""
	parsed.Scheme = "https"
	parsed.Host = host
	return parsed.String(), nil
}

func cleanMarkdown(input string) string {
	return cleanMarkdownText(input, true)
}

// cleanMarkdownPage preserves leading and trailing whitespace at page boundaries so
// adjacent v2 pages can be concatenated without losing separator characters.
func cleanMarkdownPage(input string) string {
	return cleanMarkdownText(input, false)
}

// cleanMarkdownPageWithPrefix cleans page using the preceding raw document text
// to establish Markdown code fence, inline code, and HTML tag state across
// server-side pagination boundaries.
func cleanMarkdownPageWithPrefix(prefix, page string) string {
	if page == "" {
		return ""
	}
	if prefix == "" {
		return cleanMarkdownPage(page)
	}
	if strings.HasSuffix(prefix, "\r") && strings.HasPrefix(page, "\n") {
		page = page[1:]
		if page == "" {
			return ""
		}
	}
	normalizedPrefix := normalizeLineEndings(prefix)
	normalizedPage := normalizeLineEndings(page)
	return cleanMarkdownSegmentsFrom(normalizedPrefix+normalizedPage, len(normalizedPrefix))
}

func cleanMarkdownText(input string, trimSpace bool) string {
	if input == "" {
		return ""
	}
	cleaned := cleanMarkdownSegmentsFrom(normalizeLineEndings(input), 0)
	if trimSpace {
		return strings.TrimSpace(cleaned)
	}
	return cleaned
}

func normalizeLineEndings(input string) string {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	return strings.ReplaceAll(normalized, "\r", "\n")
}

// cleanMarkdownSegmentsFrom keeps Markdown, code and unknown angle-bracket
// literals intact while removing presentational HTML outside code regions.
// Only output corresponding to bytes at or after emitStart is emitted. v2 uses
// <br> inside table cells; replacing those tags with a space keeps list items
// readable without introducing a newline that breaks the table row.
func cleanMarkdownSegmentsFrom(input string, emitStart int) string {
	var output strings.Builder
	var fenceChar byte
	var fenceLength int
	ordinaryStart := -1

	flushOrdinary := func(ordinaryEnd int) {
		if ordinaryStart < 0 {
			return
		}
		if ordinaryEnd > emitStart {
			localEmit := 0
			if emitStart > ordinaryStart {
				localEmit = emitStart - ordinaryStart
			}
			output.WriteString(cleanInlineCodeAndHTMLFrom(input[ordinaryStart:ordinaryEnd], localEmit))
		}
		ordinaryStart = -1
	}

	for lineStart := 0; lineStart < len(input); {
		lineEnd := len(input)
		if newline := strings.IndexByte(input[lineStart:], '\n'); newline >= 0 {
			lineEnd = lineStart + newline + 1
		}
		line := input[lineStart:lineEnd]
		content := strings.TrimSuffix(line, "\n")
		if fenceChar != 0 {
			writeSliceFrom(&output, line, lineStart, emitStart)
			if isMarkdownFenceClosing(content, fenceChar, fenceLength) {
				fenceChar = 0
			}
			lineStart = lineEnd
			continue
		}
		if char, length, ok := markdownFenceOpening(content); ok {
			flushOrdinary(lineStart)
			fenceChar = char
			fenceLength = length
			writeSliceFrom(&output, line, lineStart, emitStart)
			lineStart = lineEnd
			continue
		}
		if ordinaryStart < 0 {
			ordinaryStart = lineStart
		}
		// Flush at blank lines so inline code spans cannot cross paragraph
		// boundaries and prefix paragraphs before emitStart are skipped cheaply.
		if strings.TrimSpace(content) == "" {
			flushOrdinary(lineEnd)
		}
		lineStart = lineEnd
	}
	flushOrdinary(len(input))
	return output.String()
}

func writeSliceFrom(output *strings.Builder, segment string, segmentStart, emitStart int) {
	segmentEnd := segmentStart + len(segment)
	if segmentEnd <= emitStart {
		return
	}
	if segmentStart >= emitStart {
		output.WriteString(segment)
		return
	}
	output.WriteString(segment[emitStart-segmentStart:])
}

func markdownFenceOpening(line string) (byte, int, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, false
	}
	char := trimmed[0]
	length := 0
	for length < len(trimmed) && trimmed[length] == char {
		length++
	}
	if length < 3 {
		return 0, 0, false
	}
	if char == '`' && strings.ContainsRune(trimmed[length:], '`') {
		return 0, 0, false
	}
	return char, length, true
}

func isMarkdownFenceClosing(line string, char byte, minimumLength int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < minimumLength || trimmed[0] != char {
		return false
	}
	length := 0
	for length < len(trimmed) && trimmed[length] == char {
		length++
	}
	return length >= minimumLength && strings.TrimSpace(trimmed[length:]) == ""
}

func cleanInlineCodeAndHTMLFrom(input string, emitStart int) string {
	var output strings.Builder
	for position := 0; position < len(input); {
		if input[position] != '`' {
			nextBacktick := strings.IndexByte(input[position:], '`')
			segmentEnd := len(input)
			if nextBacktick >= 0 {
				segmentEnd = position + nextBacktick
			}
			if segmentEnd > emitStart {
				localEmit := 0
				if emitStart > position {
					localEmit = emitStart - position
				}
				output.WriteString(cleanHTMLSegmentFrom(input[position:segmentEnd], localEmit))
			}
			position = segmentEnd
			continue
		}

		runLength := 0
		for position+runLength < len(input) && input[position+runLength] == '`' {
			runLength++
		}
		codeEnd := findInlineCodeSpanEnd(input, position+runLength, runLength)
		if codeEnd < 0 {
			writeSliceFrom(&output, input[position:position+runLength], position, emitStart)
			position += runLength
			continue
		}
		writeSliceFrom(&output, input[position:codeEnd], position, emitStart)
		position = codeEnd
	}
	return output.String()
}

func cleanHTMLSegmentFrom(input string, emitStart int) string {
	if input == "" || emitStart >= len(input) {
		return ""
	}
	tokenizer := html.NewTokenizer(strings.NewReader(input))
	var output strings.Builder
	pos := 0
	for {
		tokenType := tokenizer.Next()
		if tokenType == html.ErrorToken {
			break
		}
		raw := append([]byte(nil), tokenizer.Raw()...)
		tokStart := pos
		tokEnd := pos + len(raw)
		pos = tokEnd
		if tokEnd <= emitStart {
			continue
		}
		switch tokenType {
		case html.TextToken:
			if tokStart < emitStart {
				output.WriteString(html.UnescapeString(string(raw[emitStart-tokStart:])))
			} else {
				// Token.Data contains decoded entities such as &amp; and &lt;.
				output.WriteString(tokenizer.Token().Data)
			}
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			token := tokenizer.Token()
			name := strings.ToLower(token.Data)
			if token.DataAtom == 0 {
				// Custom names and placeholders such as <bucket-name> are content,
				// not known HTML elements. Preserve their original spelling.
				output.Write(raw)
				continue
			}
			if name == "br" && tokenType != html.EndTagToken {
				output.WriteByte(' ')
			}
		}
	}
	return output.String()
}

func findInlineCodeSpanEnd(input string, start, runLength int) int {
	for position := start; position < len(input); {
		nextBacktick := strings.IndexByte(input[position:], '`')
		if nextBacktick < 0 {
			return -1
		}
		position += nextBacktick
		length := 0
		for position+length < len(input) && input[position+length] == '`' {
			length++
		}
		if length == runLength {
			return position + length
		}
		position += length
	}
	return -1
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
