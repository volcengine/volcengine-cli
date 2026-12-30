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
			Snippet: truncateRunes(normalizeMarkdown(document.Context, true), options.SnippetLength),
		})
	}
	return result, nil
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

func (m *module) fetchDocument(ctx context.Context, cleanURL string, options FetchOptions, clientID string) (FetchResult, error) {
	page, found, err := m.fetchDocumentPage(ctx, cleanURL, options, clientID)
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

	content := normalizeMarkdown(page.content, false)
	return buildFetchResult(page, content), nil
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
		// truncated leading page with whitespace-only content does not mean the
		// article has no content; only an un-truncated empty first page means
		// no readable article content.
		HasContent: page.total > 0 && (page.start > 0 || page.truncated || strings.TrimSpace(content) != ""),
	}
	if page.truncated {
		next := page.end
		result.NextStartIndex = &next
	}
	return result
}

func (m *module) fetchDocumentPage(ctx context.Context, cleanURL string, options FetchOptions, clientID string) (fetchedDocumentPage, bool, error) {
	payload := struct {
		URL        string `json:"url"`
		StartIndex int    `json:"start_index"`
		MaxLength  int    `json:"max_length"`
	}{
		URL:        cleanURL,
		StartIndex: options.StartIndex,
		MaxLength:  options.MaxLength,
	}
	var response v2FetchResponse
	if err := m.postWithClientID(ctx, "fetch", payload, &response, clientID); err != nil {
		if notFoundPage, ok := asNotFoundPage(err, cleanURL); ok {
			return notFoundPage, false, nil
		}
		return fetchedDocumentPage{}, false, err
	}
	page, err := validateFetchResponse(cleanURL, response)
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
