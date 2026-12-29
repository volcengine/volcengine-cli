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
	apiBase                = "https://docs-api.cn-beijing.volces.com/api/v2/knowledge"
	requestTimeout         = 15 * time.Second
	prefixFetchTimeout     = 30 * time.Second
	prefixCacheMaxEntries  = 16
	prefixCacheMaxBytes    = 4 << 20
	prefixCacheTTL         = 5 * time.Minute
	inlineCodeLookaheadMax = 4096
	DefaultSearchLimit     = 10
	MaxSearchLimit         = 50
	DefaultSnippetLength   = 600
	DefaultFetchLength     = 5000
	MaxFetchLength         = 30000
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
	prefixCache    *docPrefixCache
	prefixTimeout  time.Duration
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
		prefixCache:    newDocPrefixCache(prefixCacheMaxEntries, prefixCacheMaxBytes, prefixCacheTTL, time.Now),
		prefixTimeout:  prefixFetchTimeout,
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

// strippedHTMLTags lists presentational and document HTML tags removed outside
// Markdown code regions. Placeholder-prone words (such as id, name, type,
// value, action, method, target, content, title, param, object, source,
// header, input, output, command, data, time) are intentionally excluded.
var strippedHTMLTags = map[string]struct{}{
	"a": {}, "b": {}, "i": {}, "u": {}, "s": {}, "p": {},
	"br": {}, "hr": {}, "em": {}, "strong": {}, "span": {}, "div": {},
	"code": {}, "pre": {}, "sup": {}, "sub": {}, "small": {}, "big": {},
	"del": {}, "ins": {}, "mark": {}, "font": {}, "center": {}, "blockquote": {},
	"ul": {}, "ol": {}, "li": {}, "dl": {}, "dt": {}, "dd": {},
	"table": {}, "thead": {}, "tbody": {}, "tfoot": {}, "tr": {}, "td": {}, "th": {},
	"caption": {}, "colgroup": {}, "col": {},
	"h1": {}, "h2": {}, "h3": {}, "h4": {}, "h5": {}, "h6": {},
	"img": {}, "details": {}, "summary": {}, "figure": {}, "figcaption": {},
	"section": {}, "article": {}, "script": {}, "style": {},
}

var strippedHTMLTagPrefixes = buildTagPrefixes(strippedHTMLTags)

func buildTagPrefixes(tags map[string]struct{}) map[string]struct{} {
	prefixes := make(map[string]struct{}, len(tags)*3)
	for tag := range tags {
		for i := 1; i <= len(tag); i++ {
			prefixes[tag[:i]] = struct{}{}
		}
	}
	return prefixes
}

func isWhitelistedTag(name string) bool {
	_, ok := strippedHTMLTags[name]
	return ok
}

func isWhitelistedTagOrPrefix(name string) bool {
	_, ok := strippedHTMLTagPrefixes[name]
	return ok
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
// server-side pagination boundaries. When hasMore is true, incomplete trailing
// HTML tags and entities are withheld so the next page emits them cleanly
// without duplication or corruption, while unclosed inline code spans are
// emitted provisionally up to any incomplete trailing HTML boundary so
// pagination keeps making forward progress without mangling tags.
func cleanMarkdownPageWithPrefix(prefix, page string, hasMore bool) string {
	return cleanMarkdownPageWithBacktickHint(prefix, page, hasMore, false)
}

func cleanMarkdownPageWithBacktickHint(prefix, page string, hasMore, unclosedBacktickIsLiteral bool) string {
	if prefix == "" {
		if page == "" {
			return ""
		}
		cleaned, _ := cleanMarkdownSegmentsFrom(normalizeLineEndings(page), 0, hasMore, unclosedBacktickIsLiteral)
		return cleaned
	}
	page = trimCrossPageCRLF(prefix, page)
	if page == "" && hasMore {
		return ""
	}
	normalizedPrefix := normalizeLineEndings(prefix)
	normalizedPage := normalizeLineEndings(page)
	_, emitStart := cleanMarkdownSegmentsFrom(normalizedPrefix, len(normalizedPrefix), true, unclosedBacktickIsLiteral)
	cleaned, _ := cleanMarkdownSegmentsFrom(normalizedPrefix+normalizedPage, emitStart, hasMore, unclosedBacktickIsLiteral)
	return cleaned
}

func trimCrossPageCRLF(prefix, page string) string {
	if strings.HasSuffix(prefix, "\r") && strings.HasPrefix(page, "\n") {
		return page[1:]
	}
	return page
}

func cleanMarkdownText(input string, trimSpace bool) string {
	if input == "" {
		return ""
	}
	cleaned, _ := cleanMarkdownSegmentsFrom(normalizeLineEndings(input), 0, false, false)
	if trimSpace {
		return strings.TrimSpace(cleaned)
	}
	return cleaned
}

func normalizeLineEndings(input string) string {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	return strings.ReplaceAll(normalized, "\r", "\n")
}

type markdownCleaner struct {
	input                     string
	emitStart                 int
	hasMore                   bool
	unclosedBacktickIsLiteral bool

	output          strings.Builder
	fenceChar       byte
	fenceLength     int
	fenceQuoteDepth int
	ordinaryStart   int
	safeEnd         int
}

// cleanMarkdownSegmentsFrom keeps Markdown, code and unknown angle-bracket
// literals intact while removing whitelisted presentational HTML outside code
// regions. Only output corresponding to bytes at or after emitStart is emitted.
// When hasMore is true, incomplete trailing tokens are withheld and the
// returned boundary marks the byte offset up to which output is finalized.
func cleanMarkdownSegmentsFrom(input string, emitStart int, hasMore, unclosedBacktickIsLiteral bool) (string, int) {
	cleaner := markdownCleaner{
		input:                     input,
		emitStart:                 emitStart,
		hasMore:                   hasMore,
		unclosedBacktickIsLiteral: unclosedBacktickIsLiteral,
		ordinaryStart:             -1,
		safeEnd:                   len(input),
	}
	cleaner.run()
	return cleaner.output.String(), cleaner.safeEnd
}

func (c *markdownCleaner) run() {
	for lineStart := 0; lineStart < len(c.input); {
		lineEnd, hasNewline := nextLineEnd(c.input, lineStart)
		c.processLine(lineStart, lineEnd, hasNewline)
		lineStart = lineEnd
	}
	c.flushOrdinary(len(c.input), c.hasMore)
}

func (c *markdownCleaner) processLine(lineStart, lineEnd int, hasNewline bool) {
	line := c.input[lineStart:lineEnd]
	content := strings.TrimSuffix(line, "\n")
	if c.fenceChar != 0 {
		writeSliceFrom(&c.output, line, lineStart, c.emitStart)
		if isMarkdownFenceClosing(content, c.fenceChar, c.fenceLength, c.fenceQuoteDepth) {
			c.fenceChar = 0
			c.fenceQuoteDepth = 0
		}
		return
	}
	if char, length, quoteDepth, ok := markdownFenceOpening(content); ok && !(c.hasMore && !hasNewline && char == '`') {
		c.flushOrdinary(lineStart, false)
		c.fenceChar = char
		c.fenceLength = length
		c.fenceQuoteDepth = quoteDepth
		writeSliceFrom(&c.output, line, lineStart, c.emitStart)
		return
	}
	if c.ordinaryStart < 0 {
		c.ordinaryStart = lineStart
	}
	// Flush at blank lines so inline code spans cannot cross paragraph
	// boundaries and prefix paragraphs before emitStart are skipped cheaply.
	if strings.TrimSpace(content) == "" && (hasNewline || !c.hasMore) {
		c.flushOrdinary(lineEnd, false)
	}
}

func (c *markdownCleaner) flushOrdinary(ordinaryEnd int, segmentHasMore bool) {
	if c.ordinaryStart < 0 {
		return
	}
	if ordinaryEnd > c.emitStart || segmentHasMore {
		localEmit := maxInt(0, c.emitStart-c.ordinaryStart)
		cleaned, localSafeEnd := cleanInlineCodeAndHTMLFrom(
			c.input[c.ordinaryStart:ordinaryEnd],
			localEmit,
			segmentHasMore,
			c.unclosedBacktickIsLiteral,
		)
		c.output.WriteString(cleaned)
		if segmentHasMore {
			c.safeEnd = c.ordinaryStart + localSafeEnd
		}
	}
	c.ordinaryStart = -1
}

func nextLineEnd(input string, lineStart int) (int, bool) {
	if newline := strings.IndexByte(input[lineStart:], '\n'); newline >= 0 {
		return lineStart + newline + 1, true
	}
	return len(input), false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// trailingUnclosedBacktickSpan reports whether normalized prefix+page ends
// inside an unclosed inline code span in its final non-fenced paragraph.
// When true, it returns the final paragraph text, the byte offset of the
// opening backtick run within that paragraph, and the run length.
func trailingUnclosedBacktickSpan(prefix, page string) (string, int, int) {
	combined := normalizeLineEndings(prefix) + normalizeLineEndings(trimCrossPageCRLF(prefix, page))
	paragraph, ok := finalOrdinaryParagraph(combined)
	if !ok || paragraph == "" {
		return "", 0, 0
	}
	return findUnclosedBacktickInParagraph(paragraph)
}

type paragraphTracker struct {
	fenceChar       byte
	fenceLength     int
	fenceQuoteDepth int
	ordinaryStart   int
}

func finalOrdinaryParagraph(input string) (string, bool) {
	tracker := paragraphTracker{ordinaryStart: -1}
	for lineStart := 0; lineStart < len(input); {
		lineEnd, hasNewline := nextLineEnd(input, lineStart)
		tracker.advance(input[lineStart:lineEnd], lineStart, hasNewline)
		lineStart = lineEnd
	}
	if tracker.fenceChar != 0 || tracker.ordinaryStart < 0 {
		return "", false
	}
	return input[tracker.ordinaryStart:], true
}

func (t *paragraphTracker) advance(line string, lineStart int, hasNewline bool) {
	content := strings.TrimSuffix(line, "\n")
	if t.fenceChar != 0 {
		if isMarkdownFenceClosing(content, t.fenceChar, t.fenceLength, t.fenceQuoteDepth) {
			t.fenceChar = 0
			t.fenceQuoteDepth = 0
		}
		return
	}
	if char, length, quoteDepth, ok := markdownFenceOpening(content); ok && !(char == '`' && !hasNewline) {
		t.ordinaryStart = -1
		t.fenceChar = char
		t.fenceLength = length
		t.fenceQuoteDepth = quoteDepth
		return
	}
	if t.ordinaryStart < 0 {
		t.ordinaryStart = lineStart
	}
	if strings.TrimSpace(content) == "" && hasNewline {
		t.ordinaryStart = -1
	}
}

func findUnclosedBacktickInParagraph(paragraph string) (string, int, int) {
	for pos := 0; pos < len(paragraph); {
		rel := strings.IndexByte(paragraph[pos:], '`')
		if rel < 0 {
			return "", 0, 0
		}
		pos += rel
		runLen := countLeadingByte(paragraph[pos:], '`')
		codeEnd := findInlineCodeSpanEnd(paragraph, pos+runLen, runLen)
		if codeEnd < 0 {
			return paragraph, pos, runLen
		}
		pos = codeEnd
	}
	return "", 0, 0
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

func markdownFenceOpening(line string) (byte, int, int, bool) {
	trimmed, quoteDepth := stripMarkdownFenceOpeningPrefix(line)
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, 0, false
	}
	char := trimmed[0]
	length := countLeadingByte(trimmed, char)
	if length < 3 {
		return 0, 0, 0, false
	}
	if char == '`' && strings.ContainsRune(trimmed[length:], '`') {
		return 0, 0, 0, false
	}
	return char, length, quoteDepth, true
}

func stripMarkdownFenceOpeningPrefix(line string) (string, int) {
	rest := line
	quoteDepth := 0
	for {
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			return "", quoteDepth
		}
		if rest[0] == '>' {
			quoteDepth++
			rest = rest[1:]
			continue
		}
		if next, ok := stripMarkdownListMarker(rest); ok {
			rest = next
			continue
		}
		return rest, quoteDepth
	}
}

func stripMarkdownListMarker(line string) (string, bool) {
	if len(line) < 2 {
		return "", false
	}
	if isUnorderedListMarker(line[0]) && isSpaceOrTab(line[1]) {
		return line[2:], true
	}
	digits := countLeadingDigits(line, 9)
	if digits == 0 || digits+1 >= len(line) {
		return "", false
	}
	if (line[digits] == '.' || line[digits] == ')') && isSpaceOrTab(line[digits+1]) {
		return line[digits+2:], true
	}
	return "", false
}

func isUnorderedListMarker(b byte) bool {
	return b == '-' || b == '+' || b == '*'
}

func isSpaceOrTab(b byte) bool {
	return b == ' ' || b == '\t'
}

func countLeadingDigits(s string, maxDigits int) int {
	n := 0
	for n < len(s) && n < maxDigits && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

func isMarkdownFenceClosing(line string, char byte, minimumLength, quoteDepth int) bool {
	rest, quotes := stripQuotePrefix(line)
	if quotes != quoteDepth || len(rest) < minimumLength || rest[0] != char {
		return false
	}
	length := countLeadingByte(rest, char)
	return length >= minimumLength && strings.TrimSpace(rest[length:]) == ""
}

func stripQuotePrefix(line string) (string, int) {
	rest := line
	quotes := 0
	for {
		trimmed := strings.TrimLeft(rest, " \t")
		if !strings.HasPrefix(trimmed, ">") {
			return trimmed, quotes
		}
		quotes++
		rest = trimmed[1:]
	}
}

func countLeadingByte(s string, target byte) int {
	n := 0
	for n < len(s) && s[n] == target {
		n++
	}
	return n
}

func cleanInlineCodeAndHTMLFrom(input string, emitStart int, hasMore, unclosedBacktickIsLiteral bool) (string, int) {
	var output strings.Builder
	safeEnd := len(input)
	for position := 0; position < len(input); {
		if input[position] != '`' {
			nextPos, nextSafe := cleanNonBacktickSegment(&output, input, position, emitStart, hasMore)
			if nextSafe >= 0 {
				safeEnd = nextSafe
			}
			position = nextPos
			continue
		}
		nextPos, provisionalEnd, done := cleanBacktickRun(&output, input, position, emitStart, hasMore && !unclosedBacktickIsLiteral)
		if done {
			return output.String(), provisionalEnd
		}
		position = nextPos
	}
	return output.String(), safeEnd
}

func cleanNonBacktickSegment(output *strings.Builder, input string, position, emitStart int, hasMore bool) (int, int) {
	segmentEnd := nextBacktickEnd(input, position)
	segmentHasMore := hasMore && segmentEnd == len(input)
	if segmentEnd <= emitStart && !segmentHasMore {
		return segmentEnd, -1
	}
	localEmit := maxInt(0, emitStart-position)
	cleaned, localSafeEnd := cleanHTMLSegmentFrom(input[position:segmentEnd], localEmit, segmentHasMore)
	output.WriteString(cleaned)
	if segmentHasMore {
		return segmentEnd, position + localSafeEnd
	}
	return segmentEnd, -1
}

func cleanBacktickRun(output *strings.Builder, input string, position, emitStart int, provisional bool) (int, int, bool) {
	runLength := countLeadingByte(input[position:], '`')
	codeEnd := findInlineCodeSpanEnd(input, position+runLength, runLength)
	if codeEnd >= 0 {
		writeSliceFrom(output, input[position:codeEnd], position, emitStart)
		return codeEnd, 0, false
	}
	if provisional {
		// Protect trailing incomplete HTML tags/entities so the next page
		// cannot receive a half-emitted tag (e.g. "<b" + ">bold").
		safeTail := safeTrailingHTMLBoundary(input[position+runLength:])
		provisionalEnd := position + runLength + safeTail
		writeSliceFrom(output, input[position:provisionalEnd], position, emitStart)
		return len(input), provisionalEnd, true
	}
	writeSliceFrom(output, input[position:position+runLength], position, emitStart)
	return position + runLength, 0, false
}

func nextBacktickEnd(input string, position int) int {
	if rel := strings.IndexByte(input[position:], '`'); rel >= 0 {
		return position + rel
	}
	return len(input)
}

type tagParseStatus uint8

const (
	tagNone tagParseStatus = iota
	tagIncomplete
	tagMatched
)

type htmlTagKind uint8

const (
	tagKindStrip htmlTagKind = iota
	tagKindBR
	tagKindRawText
	tagKindComment
	tagKindDoctype
)

type parsedHTMLTag struct {
	status  tagParseStatus
	kind    htmlTagKind
	name    string
	end     int
	isEnd   bool
	selfEnd bool
}

func cleanHTMLSegmentFrom(input string, emitStart int, hasMore bool) (string, int) {
	if input == "" || (emitStart >= len(input) && !hasMore) {
		return "", len(input)
	}
	var output strings.Builder
	textStart := 0
	pos := 0
	for pos < len(input) {
		rel := strings.IndexByte(input[pos:], '<')
		if rel < 0 {
			pos = len(input)
			break
		}
		ltPos := pos + rel
		tag := parseHTMLTag(input, ltPos, hasMore)
		if tag.status == tagNone {
			pos = ltPos + 1
			continue
		}
		emitDecodedPlainText(&output, input[textStart:ltPos], textStart, emitStart, false)
		if tag.status == tagIncomplete {
			return output.String(), ltPos
		}
		nextPos, stoppedAt, stopped := applyMatchedHTMLTag(&output, input, tag, emitStart, hasMore)
		if stopped {
			return output.String(), stoppedAt
		}
		pos = nextPos
		textStart = nextPos
	}
	safeEnd := emitDecodedPlainText(&output, input[textStart:], textStart, emitStart, hasMore)
	return output.String(), safeEnd
}

func applyMatchedHTMLTag(output *strings.Builder, input string, tag parsedHTMLTag, emitStart int, hasMore bool) (int, int, bool) {
	if tag.kind == tagKindBR && tag.end > emitStart {
		output.WriteByte(' ')
		return tag.end, 0, false
	}
	if tag.kind == tagKindRawText {
		return handleRawTextElement(output, input, tag, emitStart, hasMore)
	}
	return tag.end, 0, false
}

func handleRawTextElement(output *strings.Builder, input string, tag parsedHTMLTag, emitStart int, hasMore bool) (int, int, bool) {
	closeStart, closeEnd, status := findRawTextClose(input, tag.end, tag.name, hasMore)
	if status == tagMatched {
		writeSliceFrom(output, input[tag.end:closeStart], tag.end, emitStart)
		return closeEnd, 0, false
	}
	if status == tagIncomplete {
		writeSliceFrom(output, input[tag.end:closeStart], tag.end, emitStart)
		return len(input), closeStart, true
	}
	// Unclosed <script>/<style> when !hasMore: strip the opening tag and emit
	// the remaining paragraph text verbatim without swallowing it, matching
	// streaming rawtext behavior across pagination splits.
	writeSliceFrom(output, input[tag.end:], tag.end, emitStart)
	return len(input), len(input), true
}

func emitDecodedPlainText(output *strings.Builder, text string, textStart, emitStart int, atEOF bool) int {
	effectiveLen := len(text)
	if atEOF {
		effectiveLen = safePlainTextEnd(text)
	}
	effectiveEnd := textStart + effectiveLen
	if effectiveEnd <= emitStart {
		return effectiveEnd
	}
	localStart := maxInt(0, emitStart-textStart)
	if localStart < effectiveLen {
		output.WriteString(html.UnescapeString(text[localStart:effectiveLen]))
	}
	return effectiveEnd
}

func safePlainTextEnd(text string) int {
	if lastAmp := strings.LastIndexByte(text, '&'); lastAmp >= 0 && isIncompleteHTMLEntity(text[lastAmp:]) {
		return lastAmp
	}
	return len(text)
}

func safeTrailingHTMLBoundary(tail string) int {
	textStart := 0
	for pos := 0; pos < len(tail); {
		rel := strings.IndexByte(tail[pos:], '<')
		if rel < 0 {
			break
		}
		ltPos := pos + rel
		tag := parseHTMLTag(tail, ltPos, true)
		if tag.status == tagNone {
			pos = ltPos + 1
			continue
		}
		if tag.status == tagIncomplete {
			return ltPos
		}
		if tag.kind == tagKindRawText {
			closeStart, closeEnd, status := findRawTextClose(tail, tag.end, tag.name, true)
			if status == tagIncomplete {
				return closeStart
			}
			pos = closeEnd
			textStart = closeEnd
			continue
		}
		pos = tag.end
		textStart = tag.end
	}
	return textStart + safePlainTextEnd(tail[textStart:])
}

func parseHTMLTag(input string, pos int, hasMore bool) parsedHTMLTag {
	if pos+1 >= len(input) {
		if hasMore {
			return parsedHTMLTag{status: tagIncomplete}
		}
		return parsedHTMLTag{status: tagNone}
	}
	next := input[pos+1]
	if next == '!' {
		return parseHTMLCommentOrDoctype(input, pos, hasMore)
	}
	if next == '/' {
		return parseHTMLEndTag(input, pos, hasMore)
	}
	if isASCIIAlpha(next) {
		return parseHTMLStartTag(input, pos, hasMore)
	}
	return parsedHTMLTag{status: tagNone}
}

func parseHTMLCommentOrDoctype(input string, pos int, hasMore bool) parsedHTMLTag {
	rem := input[pos:]
	if strings.HasPrefix(rem, "<!--") {
		if rel := strings.Index(rem[4:], "-->"); rel >= 0 {
			return parsedHTMLTag{status: tagMatched, kind: tagKindComment, end: pos + 4 + rel + 3}
		}
		return incompleteOrNone(hasMore)
	}
	if hasMore && strings.HasPrefix("<!--", rem) {
		return parsedHTMLTag{status: tagIncomplete}
	}
	return parseHTMLDoctype(input, pos, hasMore)
}

func parseHTMLDoctype(input string, pos int, hasMore bool) parsedHTMLTag {
	const prefix = "<!doctype"
	rem := input[pos:]
	if len(rem) < len(prefix) {
		if hasMore && strings.EqualFold(rem, prefix[:len(rem)]) {
			return parsedHTMLTag{status: tagIncomplete}
		}
		return parsedHTMLTag{status: tagNone}
	}
	if !strings.EqualFold(rem[:len(prefix)], prefix) {
		return parsedHTMLTag{status: tagNone}
	}
	if len(rem) == len(prefix) {
		return incompleteOrNone(hasMore)
	}
	if rem[len(prefix)] != '>' && !isASCIIWhitespace(rem[len(prefix)]) {
		return parsedHTMLTag{status: tagNone}
	}
	if rel := strings.IndexByte(rem[len(prefix):], '>'); rel >= 0 {
		return parsedHTMLTag{status: tagMatched, kind: tagKindDoctype, end: pos + len(prefix) + rel + 1}
	}
	return incompleteOrNone(hasMore)
}

func parseHTMLEndTag(input string, pos int, hasMore bool) parsedHTMLTag {
	i := pos + 2
	if i == len(input) {
		return incompleteOrNone(hasMore)
	}
	if !isASCIIAlpha(input[i]) {
		return parsedHTMLTag{status: tagNone}
	}
	name, nextIdx := scanASCIIAlnumLower(input, i)
	if nextIdx == len(input) {
		return incompleteOrNone(hasMore && isWhitelistedTagOrPrefix(name))
	}
	if !isWhitelistedTag(name) {
		return parsedHTMLTag{status: tagNone}
	}
	nextIdx = skipASCIIWhitespace(input, nextIdx)
	if nextIdx == len(input) {
		return incompleteOrNone(hasMore)
	}
	if input[nextIdx] != '>' {
		return parsedHTMLTag{status: tagNone}
	}
	return parsedHTMLTag{status: tagMatched, kind: tagKindStrip, name: name, end: nextIdx + 1, isEnd: true}
}

func parseHTMLStartTag(input string, pos int, hasMore bool) parsedHTMLTag {
	name, i := scanASCIIAlnumLower(input, pos+1)
	if i == len(input) {
		return incompleteOrNone(hasMore && isWhitelistedTagOrPrefix(name))
	}
	if !isWhitelistedTag(name) {
		return parsedHTMLTag{status: tagNone}
	}
	if input[i] != '>' && input[i] != '/' && !isASCIIWhitespace(input[i]) {
		return parsedHTMLTag{status: tagNone}
	}
	end, selfClosing, status := scanHTMLTagAttributes(input, i, hasMore)
	if status != tagMatched {
		return parsedHTMLTag{status: status}
	}
	kind := classifyStartTagKind(name, selfClosing)
	return parsedHTMLTag{status: tagMatched, kind: kind, name: name, end: end, selfEnd: selfClosing}
}

func classifyStartTagKind(name string, selfClosing bool) htmlTagKind {
	if name == "br" {
		return tagKindBR
	}
	if !selfClosing && (name == "script" || name == "style") {
		return tagKindRawText
	}
	return tagKindStrip
}

func scanHTMLTagAttributes(input string, i int, hasMore bool) (int, bool, tagParseStatus) {
	for {
		i = skipASCIIWhitespace(input, i)
		if i == len(input) {
			return 0, false, incompleteStatus(hasMore)
		}
		if input[i] == '>' {
			return i + 1, false, tagMatched
		}
		if input[i] == '/' {
			return scanSelfClosingEnd(input, i, hasMore)
		}
		nextIdx, status := scanOneHTMLAttribute(input, i, hasMore)
		if status != tagMatched {
			return 0, false, status
		}
		i = nextIdx
	}
}

func scanSelfClosingEnd(input string, i int, hasMore bool) (int, bool, tagParseStatus) {
	if i+1 == len(input) {
		return 0, false, incompleteStatus(hasMore)
	}
	if input[i+1] == '>' {
		return i + 2, true, tagMatched
	}
	return 0, false, tagNone
}

func scanOneHTMLAttribute(input string, i int, hasMore bool) (int, tagParseStatus) {
	if !isAttrNameStart(input[i]) {
		return 0, tagNone
	}
	i++
	for i < len(input) && isAttrNameChar(input[i]) {
		i++
	}
	afterName := skipASCIIWhitespace(input, i)
	if afterName == len(input) {
		return 0, incompleteStatus(hasMore)
	}
	if input[afterName] != '=' {
		if afterName == i && input[afterName] != '>' && input[afterName] != '/' {
			return 0, tagNone
		}
		return afterName, tagMatched
	}
	return scanHTMLAttributeValue(input, afterName+1, hasMore)
}

func scanHTMLAttributeValue(input string, i int, hasMore bool) (int, tagParseStatus) {
	i = skipASCIIWhitespace(input, i)
	if i == len(input) {
		return 0, incompleteStatus(hasMore)
	}
	if input[i] == '"' || input[i] == '\'' {
		quote := input[i]
		rel := strings.IndexByte(input[i+1:], quote)
		if rel < 0 {
			return 0, incompleteStatus(hasMore)
		}
		return i + 1 + rel + 1, tagMatched
	}
	valStart := i
	for i < len(input) && isUnquotedAttrValueChar(input[i]) {
		i++
	}
	if i == valStart {
		return 0, tagNone
	}
	if i == len(input) {
		return 0, incompleteStatus(hasMore)
	}
	if !isASCIIWhitespace(input[i]) && input[i] != '>' {
		return 0, tagNone
	}
	return i, tagMatched
}

func findRawTextClose(input string, start int, tagName string, hasMore bool) (int, int, tagParseStatus) {
	for pos := start; pos < len(input); {
		rel := strings.IndexByte(input[pos:], '<')
		if rel < 0 {
			break
		}
		idx := pos + rel
		end, status := matchRawTextCloseTag(input, idx, tagName, hasMore)
		if status == tagMatched {
			return idx, end, tagMatched
		}
		if status == tagIncomplete {
			return idx, len(input), tagIncomplete
		}
		pos = idx + 1
	}
	if hasMore {
		return len(input), len(input), tagIncomplete
	}
	return 0, 0, tagNone
}

func matchRawTextCloseTag(input string, pos int, tagName string, hasMore bool) (int, tagParseStatus) {
	i := pos + 1
	if i == len(input) {
		return len(input), incompleteStatus(hasMore)
	}
	if input[i] != '/' {
		return 0, tagNone
	}
	i++
	for k := 0; k < len(tagName); k++ {
		if i == len(input) {
			return len(input), incompleteStatus(hasMore)
		}
		if asciiLower(input[i]) != tagName[k] {
			return 0, tagNone
		}
		i++
	}
	i = skipASCIIWhitespace(input, i)
	if i == len(input) {
		return len(input), incompleteStatus(hasMore)
	}
	if input[i] == '>' {
		return i + 1, tagMatched
	}
	return 0, tagNone
}

func incompleteOrNone(allowIncomplete bool) parsedHTMLTag {
	return parsedHTMLTag{status: incompleteStatus(allowIncomplete)}
}

func incompleteStatus(allowIncomplete bool) tagParseStatus {
	if allowIncomplete {
		return tagIncomplete
	}
	return tagNone
}

func scanASCIIAlnumLower(input string, start int) (string, int) {
	i := start
	for i < len(input) && isASCIIAlnum(input[i]) {
		i++
	}
	return strings.ToLower(input[start:i]), i
}

func skipASCIIWhitespace(input string, i int) int {
	for i < len(input) && isASCIIWhitespace(input[i]) {
		i++
	}
	return i
}

func isIncompleteHTMLEntity(tail string) bool {
	if len(tail) == 0 || tail[0] != '&' {
		return false
	}
	if len(tail) == 1 {
		return true
	}
	if tail[1] == '#' {
		return isIncompleteNumericEntity(tail[2:])
	}
	if !isASCIIAlpha(tail[1]) || len(tail)-1 > 32 {
		return false
	}
	for i := 1; i < len(tail); i++ {
		if !isASCIIAlnum(tail[i]) {
			return false
		}
	}
	return true
}

func isIncompleteNumericEntity(rest string) bool {
	if len(rest) == 0 {
		return true
	}
	if rest[0] == 'x' || rest[0] == 'X' {
		for i := 1; i < len(rest); i++ {
			if !isASCIIHexDigit(rest[i]) {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return false
		}
	}
	return true
}

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIAlnum(b byte) bool {
	return isASCIIAlpha(b) || (b >= '0' && b <= '9')
}

func isASCIIHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isAttrNameStart(b byte) bool {
	return isASCIIAlpha(b) || b == '_' || b == ':'
}

func isAttrNameChar(b byte) bool {
	return isASCIIAlnum(b) || b == '_' || b == '.' || b == ':' || b == '-'
}

func isUnquotedAttrValueChar(b byte) bool {
	return !isASCIIWhitespace(b) && b != '<' && b != '>' && b != '"' && b != '\'' && b != '`'
}

func findInlineCodeSpanEnd(input string, start, runLength int) int {
	for position := start; position < len(input); {
		nextBacktick := strings.IndexByte(input[position:], '`')
		if nextBacktick < 0 {
			return -1
		}
		position += nextBacktick
		length := countLeadingByte(input[position:], '`')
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
