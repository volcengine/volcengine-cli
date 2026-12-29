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
			Snippet: truncateRunes(cleanMarkdown(document.Context), options.SnippetLength),
		})
	}
	return result, nil
}

func (m *module) fetchDocument(ctx context.Context, cleanURL string, options FetchOptions, clientID string) (FetchResult, error) {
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
		var upstream *UpstreamError
		if errors.As(err, &upstream) && upstream.HTTPStatus == http.StatusNotFound && upstream.Code == "not_found" {
			// The v1 service represented missing articles as an empty successful
			// result. Preserve that CLI contract only for an explicit not_found.
			return FetchResult{
				RequestID:  upstream.RequestID,
				URL:        cleanURL,
				HasContent: false,
			}, nil
		}
		return FetchResult{}, err
	}
	if response.Content == nil || response.TotalLength == nil || response.StartIndex == nil ||
		response.EndIndex == nil || response.Truncated == nil {
		return FetchResult{}, fmt.Errorf("documentation protocol error: fetch response is missing required fields")
	}

	total := *response.TotalLength
	start := *response.StartIndex
	end := *response.EndIndex
	truncated := *response.Truncated
	if total < 0 || start < 0 || start > total || end < start || end > total {
		return FetchResult{}, fmt.Errorf("documentation protocol error: invalid fetch range start=%d end=%d total=%d", start, end, total)
	}
	if truncated {
		if end <= start || end >= total {
			return FetchResult{}, fmt.Errorf("documentation protocol error: invalid continuation range start=%d end=%d total=%d", start, end, total)
		}
	} else if end != total {
		return FetchResult{}, fmt.Errorf("documentation protocol error: truncated=false but end=%d total=%d", end, total)
	}

	resultURL := cleanURL
	if strings.TrimSpace(response.URL) != "" {
		normalized, err := normalizeDocumentURL(response.URL)
		if err != nil {
			return FetchResult{}, fmt.Errorf("documentation protocol error: invalid response URL: %w", err)
		}
		resultURL = normalized
	}
	remaining := total - end
	content := cleanMarkdownPage(*response.Content)
	result := FetchResult{
		RequestID:           response.RequestID,
		Title:               response.Title,
		URL:                 resultURL,
		Content:             content,
		StartIndex:          start,
		RemainingCharacters: remaining,
		HasMore:             truncated,
		// total_length describes the whole article. A page past the end can be
		// empty even though the article itself has content; an empty first page
		// still means no readable article content.
		HasContent: total > 0 && (start > 0 || strings.TrimSpace(content) != ""),
	}
	if truncated {
		next := end
		result.NextStartIndex = &next
	}
	return result, nil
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

	switch httpResponse.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return "", fmt.Errorf("resolve numeric document URL: expected redirect, got HTTP %d", httpResponse.StatusCode)
	}
	location := strings.TrimSpace(httpResponse.Header.Get("Location"))
	if location == "" {
		return "", fmt.Errorf("resolve numeric document URL: redirect has no Location header")
	}
	reference, err := url.Parse(location)
	if err != nil {
		return "", fmt.Errorf("resolve numeric document URL: invalid Location header: %w", err)
	}
	resolved, err := normalizeDocumentURL(parsed.ResolveReference(reference).String())
	if err != nil {
		return "", fmt.Errorf("resolve numeric document URL: %w", err)
	}
	return resolved, nil
}
