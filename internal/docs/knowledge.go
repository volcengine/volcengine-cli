package docs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var numericDocumentPath = regexp.MustCompile(`^/docs/[^/]+/[0-9]+/?$`)

type v2SearchResponse struct {
	RequestID string `json:"request_id"`
	Results   *[]struct {
		RankOrder int    `json:"rank_order"`
		Type      string `json:"type"`
		Title     string `json:"title"`
		URL       string `json:"url"`
		Context   string `json:"context"`
	} `json:"results"`
}

type v2FetchResponse struct {
	RequestID   string  `json:"request_id"`
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Content     *string `json:"content"`
	TotalLength *int    `json:"total_length"`
	StartIndex  *int    `json:"start_index"`
	EndIndex    *int    `json:"end_index"`
	Truncated   *bool   `json:"truncated"`
}

func (m *module) searchDocuments(ctx context.Context, query string, options SearchOptions) (SearchResult, error) {
	payload := struct {
		SearchPhrase string `json:"search_phrase"`
		Limit        int    `json:"limit"`
	}{
		SearchPhrase: query,
		Limit:        options.Limit,
	}
	var response v2SearchResponse
	if err := m.post(ctx, "search", payload, &response); err != nil {
		return SearchResult{}, err
	}
	if response.Results == nil {
		return SearchResult{}, fmt.Errorf("documentation protocol error: results is missing")
	}

	result := SearchResult{
		RequestID: response.RequestID,
		Documents: make([]SearchDocument, 0, len(*response.Results)),
	}
	for _, document := range *response.Results {
		result.Documents = append(result.Documents, SearchDocument{
			Title:   document.Title,
			URL:     document.URL,
			Snippet: truncateRunes(cleanMarkdown(document.Context), options.SnippetLength),
		})
	}
	return result, nil
}

type fetchPageRequest struct {
	url           string
	startIndex    int
	maxLength     int
	clientID      string
	allowNotFound bool
}

type fetchedDocumentPage struct {
	requestID string
	url       string
	title     string
	content   string
	total     int
	start     int
	end       int
	truncated bool
}

type prefixFetchRequest struct {
	url           string
	targetEnd     int
	expectedTotal int
	clientID      string
}

func (m *module) fetchDocument(ctx context.Context, cleanURL string, options FetchOptions, clientID string) (FetchResult, error) {
	page, found, err := m.fetchDocumentPage(ctx, fetchPageRequest{
		url:           cleanURL,
		startIndex:    options.StartIndex,
		maxLength:     options.MaxLength,
		clientID:      clientID,
		allowNotFound: true,
	})
	if err != nil {
		return FetchResult{}, err
	}
	if !found {
		// The v1 service represented missing articles as an empty successful
		// result. Preserve that CLI contract only for an explicit not_found.
		return FetchResult{
			RequestID:  page.requestID,
			URL:        cleanURL,
			StartIndex: options.StartIndex,
			HasContent: false,
		}, nil
	}

	prefix, err := m.loadPrefixAndCachePage(ctx, page, clientID)
	if err != nil {
		return FetchResult{}, err
	}

	unclosedLiteral, err := m.resolveTrailingBacktick(ctx, page, prefix, clientID)
	if err != nil {
		return FetchResult{}, err
	}

	content := cleanMarkdownPageWithBacktickHint(prefix, page.content, page.truncated, unclosedLiteral)
	return buildFetchResult(page, content), nil
}

func (m *module) loadPrefixAndCachePage(ctx context.Context, page fetchedDocumentPage, clientID string) (string, error) {
	if page.start == 0 {
		m.prefixCache.store(prefixChunkFromPage(page))
		return "", nil
	}
	if page.content == "" {
		return "", nil
	}
	prefix, err := m.fetchDocumentPrefix(ctx, prefixFetchRequest{
		url:           page.url,
		targetEnd:     page.start,
		expectedTotal: page.total,
		clientID:      clientID,
	})
	if err != nil {
		return "", err
	}
	m.prefixCache.store(prefixChunkFromPage(page))
	return prefix, nil
}

func prefixChunkFromPage(page fetchedDocumentPage) prefixCacheChunk {
	return prefixCacheChunk{
		url:     page.url,
		start:   page.start,
		end:     page.end,
		total:   page.total,
		content: page.content,
	}
}

func buildFetchResult(page fetchedDocumentPage, content string) FetchResult {
	result := FetchResult{
		RequestID:           page.requestID,
		Title:               page.title,
		URL:                 page.url,
		Content:             content,
		StartIndex:          page.start,
		RemainingCharacters: page.total - page.end,
		HasMore:             page.truncated,
		// total_length describes the whole article. A page past the end or a
		// truncated leading page that cleans to empty does not mean the article
		// has no content; only an un-truncated empty first page means no readable
		// article content.
		HasContent: page.total > 0 && (page.start > 0 || page.truncated || strings.TrimSpace(content) != ""),
	}
	if page.truncated {
		next := page.end
		result.NextStartIndex = &next
	}
	return result
}

func (m *module) fetchDocumentPage(ctx context.Context, req fetchPageRequest) (fetchedDocumentPage, bool, error) {
	payload := struct {
		URL        string `json:"url"`
		StartIndex int    `json:"start_index"`
		MaxLength  int    `json:"max_length"`
	}{
		URL:        req.url,
		StartIndex: req.startIndex,
		MaxLength:  req.maxLength,
	}
	var response v2FetchResponse
	if err := m.postWithClientID(ctx, "fetch", payload, &response, req.clientID); err != nil {
		if req.allowNotFound {
			if notFoundPage, ok := asNotFoundPage(err, req.url); ok {
				return notFoundPage, false, nil
			}
		}
		return fetchedDocumentPage{}, false, err
	}
	page, err := validateFetchResponse(req.url, response)
	if err != nil {
		return fetchedDocumentPage{}, false, err
	}
	return page, true, nil
}

func asNotFoundPage(err error, cleanURL string) (fetchedDocumentPage, bool) {
	var upstream *UpstreamError
	if errors.As(err, &upstream) && upstream.HTTPStatus == http.StatusNotFound && upstream.Code == "not_found" {
		return fetchedDocumentPage{
			requestID: upstream.RequestID,
			url:       cleanURL,
		}, true
	}
	return fetchedDocumentPage{}, false
}

func validateFetchResponse(cleanURL string, response v2FetchResponse) (fetchedDocumentPage, error) {
	if response.Content == nil || response.TotalLength == nil || response.StartIndex == nil ||
		response.EndIndex == nil || response.Truncated == nil {
		return fetchedDocumentPage{}, fmt.Errorf("documentation protocol error: fetch response is missing required fields")
	}
	total := *response.TotalLength
	start := *response.StartIndex
	end := *response.EndIndex
	truncated := *response.Truncated
	if err := validateFetchRange(start, end, total, truncated); err != nil {
		return fetchedDocumentPage{}, err
	}
	resultURL, err := resolveFetchResponseURL(cleanURL, response.URL)
	if err != nil {
		return fetchedDocumentPage{}, err
	}
	return fetchedDocumentPage{
		requestID: response.RequestID,
		url:       resultURL,
		title:     response.Title,
		content:   *response.Content,
		total:     total,
		start:     start,
		end:       end,
		truncated: truncated,
	}, nil
}

func validateFetchRange(start, end, total int, truncated bool) error {
	if total < 0 || start < 0 || start > total || end < start || end > total {
		return fmt.Errorf("documentation protocol error: invalid fetch range start=%d end=%d total=%d", start, end, total)
	}
	if truncated {
		if end <= start || end >= total {
			return fmt.Errorf("documentation protocol error: invalid continuation range start=%d end=%d total=%d", start, end, total)
		}
		return nil
	}
	if end != total {
		return fmt.Errorf("documentation protocol error: truncated=false but end=%d total=%d", end, total)
	}
	return nil
}

func resolveFetchResponseURL(fallbackURL, responseURL string) (string, error) {
	if strings.TrimSpace(responseURL) == "" {
		return fallbackURL, nil
	}
	normalized, err := normalizeDocumentURL(responseURL)
	if err != nil {
		return "", fmt.Errorf("documentation protocol error: invalid response URL: %w", err)
	}
	return normalized, nil
}

// fetchDocumentPrefix retrieves the raw document text preceding a continuation
// page so Markdown code fences and inline code spanning page boundaries are
// recognized consistently across stateless CLI and MCP calls. It reuses any
// cached contiguous prefix with a matching total_length and enforces a total
// timeout budget across all prefix chunks.
func (m *module) fetchDocumentPrefix(ctx context.Context, req prefixFetchRequest) (string, error) {
	cached, offset, _ := m.prefixCache.getPrefix(req.url, req.targetEnd, req.expectedTotal)
	if offset == req.targetEnd {
		return cached, nil
	}

	prefixCtx, cancel := context.WithTimeout(ctx, m.prefixTimeoutDuration())
	defer cancel()

	var prefix strings.Builder
	prefix.WriteString(cached)
	for offset < req.targetEnd {
		chunk, err := m.fetchPrefixChunk(prefixCtx, req, offset)
		if err != nil {
			return "", err
		}
		prefix.WriteString(chunk.content)
		m.prefixCache.store(prefixChunkFromPage(chunk))
		offset = chunk.end
		if !chunk.truncated && offset < req.targetEnd {
			return "", fmt.Errorf("documentation protocol error: prefix ended early at %d before %d", offset, req.targetEnd)
		}
	}
	return prefix.String(), nil
}

func (m *module) fetchPrefixChunk(ctx context.Context, req prefixFetchRequest, offset int) (fetchedDocumentPage, error) {
	chunkMax := req.targetEnd - offset
	if chunkMax > MaxFetchLength {
		chunkMax = MaxFetchLength
	}
	chunk, _, err := m.fetchDocumentPage(ctx, fetchPageRequest{
		url:        req.url,
		startIndex: offset,
		maxLength:  chunkMax,
		clientID:   req.clientID,
	})
	if err != nil {
		return fetchedDocumentPage{}, fmt.Errorf("fetch documentation prefix at %d: %w", offset, err)
	}
	if chunk.total != req.expectedTotal {
		m.prefixCache.delete(req.url)
		return fetchedDocumentPage{}, fmt.Errorf("documentation protocol error: document length changed during pagination (%d != %d)", chunk.total, req.expectedTotal)
	}
	if chunk.start != offset || chunk.end <= offset || chunk.end > req.targetEnd {
		return fetchedDocumentPage{}, fmt.Errorf("documentation protocol error: invalid prefix range start=%d end=%d want_start=%d max_end=%d", chunk.start, chunk.end, offset, req.targetEnd)
	}
	return chunk, nil
}

func (m *module) prefixTimeoutDuration() time.Duration {
	if m.prefixTimeout > 0 {
		return m.prefixTimeout
	}
	return prefixFetchTimeout
}

type backtickLookaheadState uint8

const (
	backtickUnknown backtickLookaheadState = iota
	backtickClosed
	backtickUnclosed
)

// resolveTrailingBacktick performs a bounded lookahead when a truncated page
// ends inside an unclosed inline code span, distinguishing truly paired
// cross-page inline code from an unmatched stray backtick.
func (m *module) resolveTrailingBacktick(ctx context.Context, page fetchedDocumentPage, prefix, clientID string) (bool, error) {
	if !page.truncated || page.end >= page.total {
		return false, nil
	}
	paragraph, openPos, runLen := trailingUnclosedBacktickSpan(prefix, page.content)
	if runLen == 0 || !strings.ContainsAny(paragraph[openPos+runLen:], "<&") {
		return false, nil
	}

	lookahead, coveredEnd, err := m.fetchBacktickLookahead(ctx, page, clientID)
	if err != nil {
		return false, err
	}
	if lookahead == "" {
		return false, nil
	}
	lastRaw := page.content
	if lastRaw == "" {
		lastRaw = prefix
	}
	normalizedLookahead := normalizeLineEndings(trimCrossPageCRLF(lastRaw, lookahead))
	state := evaluateBacktickLookahead(paragraph, openPos, runLen, normalizedLookahead, coveredEnd >= page.total)
	return state == backtickUnclosed, nil
}

func (m *module) fetchBacktickLookahead(ctx context.Context, page fetchedDocumentPage, clientID string) (string, int, error) {
	limit := inlineCodeLookaheadMax
	if remaining := page.total - page.end; remaining < limit {
		limit = remaining
	}
	if limit <= 0 {
		return "", page.end, nil
	}
	if cached, coveredEnd, ok := m.prefixCache.getRange(page.url, page.end, limit, page.total); ok {
		return cached, coveredEnd, nil
	}
	lookaheadCtx, cancel := context.WithTimeout(ctx, m.prefixTimeoutDuration())
	defer cancel()

	chunk, _, err := m.fetchDocumentPage(lookaheadCtx, fetchPageRequest{
		url:        page.url,
		startIndex: page.end,
		maxLength:  limit,
		clientID:   clientID,
	})
	if err != nil {
		// Fall back to safe provisional mode if optional lookahead fails.
		return "", page.end, nil
	}
	if chunk.total != page.total {
		m.prefixCache.delete(page.url)
		return "", 0, fmt.Errorf("documentation protocol error: document length changed during pagination (%d != %d)", chunk.total, page.total)
	}
	if chunk.start != page.end || chunk.end <= page.end {
		return "", page.end, nil
	}
	m.prefixCache.store(prefixChunkFromPage(chunk))
	return chunk.content, chunk.end, nil
}

func evaluateBacktickLookahead(paragraph string, openPos, runLen int, lookahead string, reachedEOF bool) backtickLookaheadState {
	combined := paragraph + lookahead
	sameParagraphEnd, paragraphEnded, openedFence := scanParagraphEndInLookahead(combined, len(paragraph), reachedEOF)
	if openedFence {
		return backtickClosed
	}
	if findInlineCodeSpanEnd(combined[:sameParagraphEnd], openPos+runLen, runLen) >= 0 {
		return backtickClosed
	}
	if paragraphEnded || reachedEOF {
		return backtickUnclosed
	}
	return backtickUnknown
}

func scanParagraphEndInLookahead(combined string, paragraphLen int, reachedEOF bool) (int, bool, bool) {
	for lineStart := 0; lineStart < len(combined); {
		lineEnd, hasNewline := nextLineEnd(combined, lineStart)
		if lineEnd <= paragraphLen {
			lineStart = lineEnd
			continue
		}
		content := strings.TrimSuffix(combined[lineStart:lineEnd], "\n")
		if lineStart < paragraphLen {
			if lineStart == 0 && hasMarkdownFenceOpening(content) {
				return 0, false, true
			}
			lineStart = lineEnd
			continue
		}
		if isLookaheadParagraphBoundary(content, hasNewline, reachedEOF) {
			return lineStart, true, false
		}
		lineStart = lineEnd
	}
	return len(combined), false, false
}

func hasMarkdownFenceOpening(content string) bool {
	_, _, _, ok := markdownFenceOpening(content)
	return ok
}

func isLookaheadParagraphBoundary(content string, hasNewline, reachedEOF bool) bool {
	if strings.TrimSpace(content) == "" && (hasNewline || reachedEOF) {
		return true
	}
	return hasMarkdownFenceOpening(content)
}

// docPrefixCache caches contiguous raw document prefixes [0, endIndex) per URL
// with bounded entry count, bounded total byte size, and a short TTL so
// sequential pagination runs in O(N) upstream calls instead of O(N^2).
type docPrefixCache struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int
	ttl        time.Duration
	now        func() time.Time
	entries    map[string]*docPrefixEntry
	totalBytes int
}

type docPrefixEntry struct {
	url         string
	totalLength int
	endIndex    int
	content     string
	boundaries  map[int]int
	updatedAt   time.Time
}

func newDocPrefixCache(maxEntries, maxBytes int, ttl time.Duration, now func() time.Time) *docPrefixCache {
	if now == nil {
		now = time.Now
	}
	return &docPrefixCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		ttl:        ttl,
		now:        now,
		entries:    make(map[string]*docPrefixEntry),
	}
}

func (c *docPrefixCache) getPrefix(cleanURL string, targetEnd, expectedTotal int) (string, int, bool) {
	if c == nil || targetEnd <= 0 {
		return "", 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	c.evictExpiredLocked(now)

	entry, ok := c.entries[cleanURL]
	if !ok {
		return "", 0, false
	}
	if entry.totalLength != expectedTotal {
		c.deleteLocked(cleanURL)
		return "", 0, false
	}
	entry.updatedAt = now
	if entry.endIndex <= targetEnd {
		return entry.content, entry.endIndex, entry.endIndex > 0
	}
	if prefix, ok := sliceCachedPrefix(entry, targetEnd); ok {
		return prefix, targetEnd, true
	}
	return "", 0, false
}

func (c *docPrefixCache) getRange(cleanURL string, start, maxRunes, expectedTotal int) (string, int, bool) {
	if c == nil || start < 0 || maxRunes <= 0 {
		return "", 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	c.evictExpiredLocked(now)

	entry, ok := c.entries[cleanURL]
	if !ok {
		return "", 0, false
	}
	if entry.totalLength != expectedTotal {
		c.deleteLocked(cleanURL)
		return "", 0, false
	}
	if entry.endIndex <= start {
		return "", 0, false
	}
	entry.updatedAt = now
	end := start + maxRunes
	if end > entry.endIndex {
		end = entry.endIndex
	}
	startByte, okStart := cachedByteOffset(entry, start)
	endByte, okEnd := cachedByteOffset(entry, end)
	if !okStart || !okEnd || endByte <= startByte {
		return "", 0, false
	}
	return entry.content[startByte:endByte], end, true
}

type prefixCacheChunk struct {
	url     string
	start   int
	end     int
	total   int
	content string
}

func (c *docPrefixCache) store(chunk prefixCacheChunk) {
	if c == nil || chunk.start < 0 || chunk.end < chunk.start || chunk.total < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	c.evictExpiredLocked(now)

	if chunk.start == 0 {
		c.replaceEntryLocked(chunk, now)
		return
	}
	c.appendEntryLocked(chunk, now)
}

func (c *docPrefixCache) delete(cleanURL string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleteLocked(cleanURL)
}

func (c *docPrefixCache) replaceEntryLocked(chunk prefixCacheChunk, now time.Time) {
	c.deleteLocked(chunk.url)
	if len(chunk.content) > c.maxBytes {
		return
	}
	entry := &docPrefixEntry{
		url:         chunk.url,
		totalLength: chunk.total,
		endIndex:    chunk.end,
		content:     chunk.content,
		boundaries:  map[int]int{0: 0, chunk.end: len(chunk.content)},
		updatedAt:   now,
	}
	c.entries[chunk.url] = entry
	c.totalBytes += len(chunk.content)
	c.evictToFitLocked(chunk.url)
}

func (c *docPrefixCache) appendEntryLocked(chunk prefixCacheChunk, now time.Time) {
	entry, ok := c.entries[chunk.url]
	if !ok {
		return
	}
	if entry.totalLength != chunk.total {
		c.deleteLocked(chunk.url)
		return
	}
	if chunk.end <= entry.endIndex || chunk.start > entry.endIndex {
		entry.updatedAt = now
		return
	}
	tail, ok := sliceOverlapTail(chunk.content, chunk.start, chunk.end, entry.endIndex)
	if !ok || len(entry.content)+len(tail) > c.maxBytes {
		return
	}
	entry.content += tail
	entry.endIndex = chunk.end
	entry.boundaries[chunk.end] = len(entry.content)
	entry.updatedAt = now
	c.totalBytes += len(tail)
	c.evictToFitLocked(chunk.url)
}

func (c *docPrefixCache) deleteLocked(cleanURL string) {
	if entry, ok := c.entries[cleanURL]; ok {
		c.totalBytes -= len(entry.content)
		delete(c.entries, cleanURL)
	}
}

func (c *docPrefixCache) evictExpiredLocked(now time.Time) {
	if c.ttl <= 0 {
		return
	}
	for key, entry := range c.entries {
		if now.Sub(entry.updatedAt) > c.ttl {
			c.deleteLocked(key)
		}
	}
}

func (c *docPrefixCache) evictToFitLocked(keepURL string) {
	for len(c.entries) > c.maxEntries || c.totalBytes > c.maxBytes {
		victim := c.oldestEntryKeyLocked(keepURL)
		if victim == "" {
			break
		}
		c.deleteLocked(victim)
	}
}

func (c *docPrefixCache) oldestEntryKeyLocked(exclude string) string {
	var oldestKey string
	var oldestTime time.Time
	for key, entry := range c.entries {
		if key == exclude {
			continue
		}
		if oldestKey == "" || entry.updatedAt.Before(oldestTime) {
			oldestKey = key
			oldestTime = entry.updatedAt
		}
	}
	return oldestKey
}

func sliceCachedPrefix(entry *docPrefixEntry, targetEnd int) (string, bool) {
	offset, ok := cachedByteOffset(entry, targetEnd)
	if !ok {
		return "", false
	}
	return entry.content[:offset], true
}

func cachedByteOffset(entry *docPrefixEntry, runeIndex int) (int, bool) {
	if byteOffset, ok := entry.boundaries[runeIndex]; ok {
		return byteOffset, true
	}
	if utf8.RuneCountInString(entry.content) != entry.endIndex {
		return 0, false
	}
	return byteOffsetForRune(entry.content, runeIndex)
}

func sliceOverlapTail(content string, start, end, existingEnd int) (string, bool) {
	if start == existingEnd {
		return content, true
	}
	skipRunes := existingEnd - start
	if skipRunes <= 0 || utf8.RuneCountInString(content) != end-start {
		return "", false
	}
	byteOffset, ok := byteOffsetForRune(content, skipRunes)
	if !ok {
		return "", false
	}
	return content[byteOffset:], true
}

func byteOffsetForRune(s string, targetRune int) (int, bool) {
	if targetRune < 0 {
		return 0, false
	}
	if targetRune == 0 {
		return 0, true
	}
	count := 0
	for byteIndex := range s {
		if count == targetRune {
			return byteIndex, true
		}
		count++
	}
	if count == targetRune {
		return len(s), true
	}
	return 0, false
}

func isNumericDocumentURL(cleanURL string) bool {
	parsed, err := url.Parse(cleanURL)
	if err != nil {
		return false
	}
	return numericDocumentPath.MatchString(parsed.EscapedPath())
}

// resolveNumericDocumentURL follows the documentation website's single redirect
// from a legacy numeric URL to its slug path. API v2 only resolves slug URLs.
// The caller follows exactly one hop; the resolved URL is sent to fetch as-is.
func (m *module) resolveNumericDocumentURL(ctx context.Context, cleanURL string) (string, error) {
	if m.redirectClient == nil {
		return "", fmt.Errorf("documentation HTTP client is not configured")
	}
	parsed, err := url.Parse(cleanURL)
	if err != nil {
		return "", fmt.Errorf("invalid document URL: %w", err)
	}
	// The www host has inconsistent redirect behavior; docs.volcengine.com
	// resolves the same global document ID deterministically.
	parsed.Host = "docs.volcengine.com"

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", fmt.Errorf("create document URL resolution request: %w", err)
	}
	if m.userAgent != "" {
		request.Header.Set("User-Agent", m.userAgent)
	}
	httpResponse, err := m.redirectClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("resolve numeric document URL: %w", err)
	}
	if httpResponse == nil || httpResponse.Body == nil {
		return "", fmt.Errorf("resolve numeric document URL: empty HTTP response")
	}
	defer httpResponse.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(httpResponse.Body, 4096))

	return parseRedirectLocation(parsed, httpResponse)
}

func parseRedirectLocation(base *url.URL, response *http.Response) (string, error) {
	if !isRedirectStatus(response.StatusCode) {
		return "", fmt.Errorf("resolve numeric document URL: expected redirect, got HTTP %d", response.StatusCode)
	}
	location := strings.TrimSpace(response.Header.Get("Location"))
	if location == "" {
		return "", fmt.Errorf("resolve numeric document URL: redirect has no Location header")
	}
	reference, err := url.Parse(location)
	if err != nil {
		return "", fmt.Errorf("resolve numeric document URL: invalid Location header: %w", err)
	}
	resolved, err := normalizeDocumentURL(base.ResolveReference(reference).String())
	if err != nil {
		return "", fmt.Errorf("resolve numeric document URL: %w", err)
	}
	return resolved, nil
}

func isRedirectStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}
