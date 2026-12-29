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
	page, found, err := m.fetchDocumentPage(ctx, cleanURL, options.StartIndex, options.MaxLength, clientID, true)
	if err != nil {
		return FetchResult{}, err
	}
	if !found {
		// The v1 service represented missing articles as an empty successful
		// result. Preserve that CLI contract only for an explicit not_found.
		return FetchResult{
			RequestID:  page.requestID,
			URL:        cleanURL,
			HasContent: false,
		}, nil
	}

	prefix := ""
	if page.start > 0 && page.content != "" {
		prefix, err = m.fetchDocumentPrefix(ctx, page.url, page.start, page.total, clientID)
		if err != nil {
			return FetchResult{}, err
		}
	}

	remaining := page.total - page.end
	content := cleanMarkdownPageWithPrefix(prefix, page.content, page.truncated)
	result := FetchResult{
		RequestID:           page.requestID,
		Title:               page.title,
		URL:                 page.url,
		Content:             content,
		StartIndex:          page.start,
		RemainingCharacters: remaining,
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
	return result, nil
}

func (m *module) fetchDocumentPage(ctx context.Context, cleanURL string, startIndex, maxLength int, clientID string, allowNotFound bool) (fetchedDocumentPage, bool, error) {
	payload := struct {
		URL        string `json:"url"`
		StartIndex int    `json:"start_index"`
		MaxLength  int    `json:"max_length"`
	}{
		URL:        cleanURL,
		StartIndex: startIndex,
		MaxLength:  maxLength,
	}
	var response v2FetchResponse
	if err := m.postWithClientID(ctx, "fetch", payload, &response, clientID); err != nil {
		var upstream *UpstreamError
		if allowNotFound && errors.As(err, &upstream) && upstream.HTTPStatus == http.StatusNotFound && upstream.Code == "not_found" {
			return fetchedDocumentPage{
				requestID: upstream.RequestID,
				url:       cleanURL,
			}, false, nil
		}
		return fetchedDocumentPage{}, false, err
	}
	if response.Content == nil || response.TotalLength == nil || response.StartIndex == nil ||
		response.EndIndex == nil || response.Truncated == nil {
		return fetchedDocumentPage{}, false, fmt.Errorf("documentation protocol error: fetch response is missing required fields")
	}

	total := *response.TotalLength
	start := *response.StartIndex
	end := *response.EndIndex
	truncated := *response.Truncated
	if total < 0 || start < 0 || start > total || end < start || end > total {
		return fetchedDocumentPage{}, false, fmt.Errorf("documentation protocol error: invalid fetch range start=%d end=%d total=%d", start, end, total)
	}
	if truncated {
		if end <= start || end >= total {
			return fetchedDocumentPage{}, false, fmt.Errorf("documentation protocol error: invalid continuation range start=%d end=%d total=%d", start, end, total)
		}
	} else if end != total {
		return fetchedDocumentPage{}, false, fmt.Errorf("documentation protocol error: truncated=false but end=%d total=%d", end, total)
	}

	resultURL := cleanURL
	if strings.TrimSpace(response.URL) != "" {
		normalized, err := normalizeDocumentURL(response.URL)
		if err != nil {
			return fetchedDocumentPage{}, false, fmt.Errorf("documentation protocol error: invalid response URL: %w", err)
		}
		resultURL = normalized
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
	}, true, nil
}

// fetchDocumentPrefix retrieves the raw document text preceding a continuation
// page so Markdown code fences and inline code spanning page boundaries are
// recognized consistently across stateless CLI and MCP calls.
func (m *module) fetchDocumentPrefix(ctx context.Context, cleanURL string, targetEnd, expectedTotal int, clientID string) (string, error) {
	var prefix strings.Builder
	for offset := 0; offset < targetEnd; {
		chunkMax := targetEnd - offset
		if chunkMax > MaxFetchLength {
			chunkMax = MaxFetchLength
		}
		chunk, _, err := m.fetchDocumentPage(ctx, cleanURL, offset, chunkMax, clientID, false)
		if err != nil {
			return "", fmt.Errorf("fetch documentation prefix at %d: %w", offset, err)
		}
		if chunk.total != expectedTotal {
			return "", fmt.Errorf("documentation protocol error: document length changed during pagination (%d != %d)", chunk.total, expectedTotal)
		}
		if chunk.start != offset || chunk.end <= offset || chunk.end > targetEnd {
			return "", fmt.Errorf("documentation protocol error: invalid prefix range start=%d end=%d want_start=%d max_end=%d", chunk.start, chunk.end, offset, targetEnd)
		}
		prefix.WriteString(chunk.content)
		offset = chunk.end
		if !chunk.truncated && offset < targetEnd {
			return "", fmt.Errorf("documentation protocol error: prefix ended early at %d before %d", offset, targetEnd)
		}
	}
	return prefix.String(), nil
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
