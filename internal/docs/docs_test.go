package docs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/volcengine/volcengine-cli/internal/clientid"
)

func TestNewUsesFixedEndpointTimeoutAndUserAgent(t *testing.T) {
	created, ok := New("  cli-user-agent  ").(*module)
	if !ok {
		t.Fatalf("New returned %T, want *module", New("ua"))
	}
	client, ok := created.client.(*http.Client)
	if !ok {
		t.Fatalf("client = %T, want *http.Client", created.client)
	}
	if client.Timeout != 15*time.Second || created.baseURL != apiBase || created.userAgent != "cli-user-agent" {
		t.Fatalf("module config: timeout=%s baseURL=%q userAgent=%q", client.Timeout, created.baseURL, created.userAgent)
	}
}

func TestSearchSendsExactPayloadAndNormalizesDocuments(t *testing.T) {
	var gotPayload map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", request.Method)
		}
		if request.URL.Path != "/search" {
			t.Errorf("path = %s, want /search", request.URL.Path)
		}
		if got := request.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		if got := request.Header.Get("User-Agent"); got != "test-user-agent" {
			t.Errorf("User-Agent = %q", got)
		}
		if got := request.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization must be absent, got %q", got)
		}
		if err := json.NewDecoder(request.Body).Decode(&gotPayload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		writer.Header().Set("Content-Type", "application/json")
		io.WriteString(writer, `{
  "request_id":"req-search",
  "results":[
    {"rank_order":1,"type":"doc","title":"外层标题","url":"https://docs.volcengine.com/docs/tos/1","context":"  甲乙丙丁  "},
    {"rank_order":2,"type":"doc","title":"","url":"https://www.volcengine.com/docs/tos/3","context":"正文\r\n\r\n\r\n尾"},
    {"rank_order":3,"type":"doc","title":"原串","url":"https://www.volcengine.com/docs/tos/5","context":"<id> & <b>tag</b>"}
  ]
}`)
	}))
	defer server.Close()

	module := newModule(server.Client(), server.URL, "test-user-agent", fixedClientID)
	result, err := module.Search(context.Background(), SearchOptions{
		Query:         "  对象存储  ",
		Limit:         3,
		SnippetLength: 6,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	wantPayload := map[string]interface{}{
		"search_phrase": "对象存储",
		"limit":         float64(3),
	}
	if !reflect.DeepEqual(gotPayload, wantPayload) {
		t.Fatalf("payload = %#v, want %#v", gotPayload, wantPayload)
	}
	if result.RequestID != "req-search" || len(result.Documents) != 3 {
		t.Fatalf("result = %#v", result)
	}
	if got := result.Documents[0]; got.Title != "外层标题" || got.Snippet != "甲乙丙丁" || !utf8.ValidString(got.Snippet) {
		t.Errorf("first document = %#v", got)
	}
	if got := result.Documents[1]; got.Title != "" || got.Snippet != "正文\n\n尾" {
		t.Errorf("second document = %#v", got)
	}
	if got := result.Documents[2]; got.Snippet != "<id> &" {
		t.Errorf("third document = %#v", got)
	}
}

func TestSearchEmptyResultsReturnsNonNilDocuments(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		io.WriteString(writer, `{"request_id":"r","results":[]}`)
	}))
	defer server.Close()

	result, err := newModule(server.Client(), server.URL, "ua", fixedClientID).Search(context.Background(), SearchOptions{
		Query: "query", Limit: 1, SnippetLength: 1,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if result.Documents == nil || len(result.Documents) != 0 {
		t.Fatalf("documents = %#v, want non-nil empty slice", result.Documents)
	}
}

func TestSearchRejectsLimitAboveAPILimit(t *testing.T) {
	doer := &countingDoer{}
	idCalls := 0
	module := newModule(doer, "https://example.com", "ua", func() (string, error) {
		idCalls++
		return fixedClientID()
	})
	_, err := module.Search(context.Background(), SearchOptions{
		Query:         "tos",
		Limit:         MaxSearchLimit + 1,
		SnippetLength: 100,
	})
	if err == nil || !strings.Contains(err.Error(), "limit must be between 1 and 50") {
		t.Fatalf("error = %v", err)
	}
	if doer.calls != 0 || idCalls != 0 {
		t.Fatalf("calls: transport=%d clientID=%d, want 0/0", doer.calls, idCalls)
	}
}

func TestFetchSendsCleanURLAndServerPagination(t *testing.T) {
	var payloads []map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/fetch" {
			t.Errorf("path = %s, want /fetch", request.URL.Path)
		}
		var payload map[string]interface{}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		payloads = append(payloads, payload)
		io.WriteString(writer, `{"request_id":"req-fetch","url":"https://www.volcengine.com/docs/tos/article","title":"文章","content":" 乙\r\n\r\n\r\n丙 ","total_length":5,"start_index":1,"end_index":3,"truncated":true}`)
	}))
	defer server.Close()

	result, err := newModule(server.Client(), server.URL, "ua", fixedClientID).Fetch(context.Background(), FetchOptions{
		URL:        "https://www.volcengine.com/docs/tos/article?lang=zh#part",
		StartIndex: 1,
		MaxLength:  2,
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	wantPayload := map[string]interface{}{
		"url":         "https://www.volcengine.com/docs/tos/article",
		"start_index": float64(1),
		"max_length":  float64(2),
	}
	if len(payloads) != 1 || !reflect.DeepEqual(payloads[0], wantPayload) {
		t.Fatalf("payloads = %#v, want single request %#v", payloads, wantPayload)
	}
	if result.Content != " 乙\n\n丙 " || result.RemainingCharacters != 2 || !result.HasMore || result.NextStartIndex == nil || *result.NextStartIndex != 3 {
		t.Fatalf("pagination result = %#v", result)
	}
	if !result.HasContent || result.StartIndex != 1 || result.URL != wantPayload["url"] {
		t.Fatalf("fetch metadata = %#v", result)
	}
}

func TestFetchContinuationUsesSingleUpstreamRequest(t *testing.T) {
	article := "```go\nif a<b { fmt.Println(\"<BucketName>\") }\n```\n\n<id> <b>raw</b> first<br>second"
	runes := []rune(article)
	total := len(runes)
	var requestCount int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/fetch" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		atomic.AddInt32(&requestCount, 1)
		var payload struct {
			URL        string `json:"url"`
			StartIndex int    `json:"start_index"`
			MaxLength  int    `json:"max_length"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		start := payload.StartIndex
		if start > total {
			start = total
		}
		end := start + payload.MaxLength
		if end > total {
			end = total
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"request_id":   "req-page",
			"url":          payload.URL,
			"title":        "续页测试",
			"content":      string(runes[start:end]),
			"total_length": total,
			"start_index":  start,
			"end_index":    end,
			"truncated":    end < total,
		})
	}))
	defer server.Close()

	m := newModule(server.Client(), server.URL, "ua", fixedClientID)

	// Direct jump to start_index > 0 must trigger strictly 1 POST (no prefix fetch).
	mid, err := m.Fetch(context.Background(), FetchOptions{
		URL:        "https://docs.volcengine.com/docs/tos/paged",
		StartIndex: 20,
		MaxLength:  15,
	})
	if err != nil {
		t.Fatalf("Fetch(start=20): %v", err)
	}
	if got := atomic.LoadInt32(&requestCount); got != 1 {
		t.Fatalf("continuation request count = %d, want 1", got)
	}
	if mid.Content != string(runes[20:35]) {
		t.Fatalf("mid content = %q, want %q", mid.Content, string(runes[20:35]))
	}

	// Sequential pagination across the entire article must use exactly 1 POST per page.
	atomic.StoreInt32(&requestCount, 0)
	var combined strings.Builder
	pages := 0
	for start := 0; ; {
		res, err := m.Fetch(context.Background(), FetchOptions{
			URL:        "https://docs.volcengine.com/docs/tos/paged",
			StartIndex: start,
			MaxLength:  17,
		})
		if err != nil {
			t.Fatalf("Fetch(start=%d): %v", start, err)
		}
		pages++
		combined.WriteString(res.Content)
		if !res.HasMore {
			break
		}
		start = *res.NextStartIndex
	}
	if got := int(atomic.LoadInt32(&requestCount)); got != pages {
		t.Fatalf("total requests = %d, want %d (1 per page)", got, pages)
	}
	if combined.String() != article {
		t.Fatalf("combined = %q, want %q", combined.String(), article)
	}
}

func TestNormalizeMarkdownPassthroughAndNewlines(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		trimSpace bool
		want      string
	}{
		{
			name:      "normalizes CRLF and CR and collapses 3+ blank lines",
			input:     "  line1\r\n\r\n\r\nline2\r\r\r\rline3  ",
			trimSpace: true,
			want:      "line1\n\nline2\n\nline3",
		},
		{
			name:      "fetch mode preserves leading and trailing whitespace",
			input:     "  prefix\r\n\r\n\r\nsuffix  \n",
			trimSpace: false,
			want:      "  prefix\n\nsuffix  \n",
		},
		{
			name:      "preserves fenced code, inline code, angle placeholders, inequalities, and raw HTML",
			input:     "```go\r\nList<String> // <br>\r\n```\r\n\r\n`<code>` <id> <name> <BucketName> <bucket-name>\nif a<b then ok\n当 x<y 且 y<z 时执行\nuse <bucket-name\n<b>bold</b> first<br>second &amp;",
			trimSpace: false,
			want:      "```go\nList<String> // <br>\n```\n\n`<code>` <id> <name> <BucketName> <bucket-name>\nif a<b then ok\n当 x<y 且 y<z 时执行\nuse <bucket-name\n<b>bold</b> first<br>second &amp;",
		},
		{
			name:      "empty input stays empty",
			input:     "",
			trimSpace: true,
			want:      "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeMarkdown(tc.input, tc.trimSpace); got != tc.want {
				t.Fatalf("normalizeMarkdown = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFetchRejectsMaxLengthAboveAPILimit(t *testing.T) {
	doer := &countingDoer{}
	module := newModule(doer, "https://example.com", "ua", fixedClientID)
	_, err := module.Fetch(context.Background(), FetchOptions{
		URL:        "https://www.volcengine.com/docs/tos/article",
		StartIndex: 1,
		MaxLength:  int(^uint(0) >> 1),
	})
	if err == nil || !strings.Contains(err.Error(), "max-length must be between 1 and 30000") {
		t.Fatalf("error = %v", err)
	}
	if doer.calls != 0 {
		t.Fatalf("transport calls = %d, want 0", doer.calls)
	}
}

func TestFetchCanonicalizesDocumentHostCase(t *testing.T) {
	var gotURL string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		gotURL = payload.URL
		io.WriteString(writer, `{"request_id":"r","title":"t","content":"c","total_length":1,"start_index":0,"end_index":1,"truncated":false}`)
	}))
	defer server.Close()

	_, err := newModule(server.Client(), server.URL, "ua", fixedClientID).Fetch(context.Background(), FetchOptions{
		URL: "HTTPS://WWW.VOLCENGINE.COM/docs/tos/article?x=1#y", MaxLength: 1,
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if gotURL != "https://www.volcengine.com/docs/tos/article" {
		t.Fatalf("clean URL = %q", gotURL)
	}
}

func TestFetchPastEndAndEmptyArticleAreSuccessful(t *testing.T) {
	responses := []string{
		`{"request_id":"past","title":"短文","content":"","total_length":2,"start_index":2,"end_index":2,"truncated":false}`,
		`{"request_id":"empty","title":"","content":"  ","total_length":0,"start_index":0,"end_index":0,"truncated":false}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		io.WriteString(writer, responses[0])
		responses = responses[1:]
	}))
	defer server.Close()
	module := newModule(server.Client(), server.URL, "ua", fixedClientID)

	past, err := module.Fetch(context.Background(), FetchOptions{URL: "https://docs.volcengine.com/docs/tos/article", StartIndex: 9, MaxLength: 2})
	if err != nil {
		t.Fatalf("Fetch past end: %v", err)
	}
	if past.Content != "" || past.HasMore || past.NextStartIndex != nil || past.RemainingCharacters != 0 || !past.HasContent {
		t.Fatalf("past-end result = %#v", past)
	}
	empty, err := module.Fetch(context.Background(), FetchOptions{URL: "https://www.volcengine.com/docs/6349", MaxLength: 5})
	if err != nil {
		t.Fatalf("Fetch navigation page: %v", err)
	}
	if empty.HasContent || empty.HasMore || empty.NextStartIndex != nil {
		t.Fatalf("empty article = %#v", empty)
	}
}

func TestBusinessErrorPreservesCodeMessageAndRequestID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusBadRequest)
		io.WriteString(writer, `{"request_id":"req-error","error":{"code":"invalid_request","message":"query is required"}}`)
	}))
	defer server.Close()

	_, err := newModule(server.Client(), server.URL, "ua", fixedClientID).Search(context.Background(), SearchOptions{Query: "q", Limit: 1, SnippetLength: 1})
	var upstream *UpstreamError
	if !errors.As(err, &upstream) {
		t.Fatalf("error = %v, want UpstreamError", err)
	}
	if upstream.Code != "invalid_request" || upstream.Message != "query is required" || upstream.RequestID != "req-error" || upstream.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("upstream error = %#v", upstream)
	}
	for _, expected := range []string{"invalid_request", "query is required", "req-error"} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("error %q missing %q", err, expected)
		}
	}
}

func TestTransportAndProtocolFailuresAreNotEmptyResults(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       string
	}{
		{name: "non 2xx", statusCode: http.StatusBadGateway, body: "upstream down", want: "HTTP 502"},
		{name: "empty", statusCode: http.StatusOK, body: " ", want: "empty response body"},
		{name: "invalid json", statusCode: http.StatusOK, body: "not-json", want: "not valid JSON"},
		{name: "missing results", statusCode: http.StatusOK, body: `{"request_id":"r"}`, want: "results is missing"},
		{name: "null results", statusCode: http.StatusOK, body: `{"request_id":"r","results":null}`, want: "results is missing"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(test.statusCode)
				io.WriteString(writer, test.body)
			}))
			defer server.Close()
			_, err := newModule(server.Client(), server.URL, "ua", fixedClientID).Search(context.Background(), SearchOptions{Query: "q", Limit: 1, SnippetLength: 1})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestNetworkFailurePreservesTransportCause(t *testing.T) {
	cause := errors.New("dial failed")
	module := newModule(doerFunc(func(*http.Request) (*http.Response, error) {
		return nil, cause
	}), "https://example.com", "ua", fixedClientID)
	_, err := module.Search(context.Background(), SearchOptions{Query: "q", Limit: 1, SnippetLength: 1})
	if err == nil || !strings.Contains(err.Error(), "documentation request failed") {
		t.Fatalf("error = %v", err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("error %v does not preserve transport cause", err)
	}
}

func TestInputValidationHappensBeforeTransport(t *testing.T) {
	doer := &countingDoer{}
	idCalls := 0
	module := newModule(doer, "https://example.com", "ua", func() (string, error) {
		idCalls++
		return fixedClientID()
	})
	searchCases := []SearchOptions{
		{Query: " ", Limit: 1, SnippetLength: 1},
		{Query: "q", Limit: 0, SnippetLength: 1},
		{Query: "q", Limit: 1, SnippetLength: 0},
	}
	for _, options := range searchCases {
		if _, err := module.Search(context.Background(), options); err == nil {
			t.Errorf("Search(%#v) succeeded", options)
		}
	}
	invalidURLs := []string{
		"http://www.volcengine.com/docs/1/2",
		"https://example.com/docs/1/2",
		"https://www.volcengine.com/other/1/2",
		"https://www.volcengine.com/docs/",
		"not-a-url",
	}
	for _, rawURL := range invalidURLs {
		if _, err := module.Fetch(context.Background(), FetchOptions{URL: rawURL, MaxLength: 1}); err == nil {
			t.Errorf("Fetch(%q) succeeded", rawURL)
		}
	}
	for _, options := range []FetchOptions{
		{URL: "https://www.volcengine.com/docs/1/2", StartIndex: -1, MaxLength: 1},
		{URL: "https://www.volcengine.com/docs/1/2", StartIndex: 0, MaxLength: 0},
	} {
		if _, err := module.Fetch(context.Background(), options); err == nil {
			t.Errorf("Fetch(%#v) succeeded", options)
		}
	}
	if doer.calls != 0 {
		t.Fatalf("transport calls = %d, want 0", doer.calls)
	}
	if idCalls != 0 {
		t.Fatalf("invalid input loaded the client ID %d times", idCalls)
	}
}

func TestSearchAndFetchSharePersistedClientID(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "client")
	var ids []string
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids = append(ids, r.Header.Get("X-Client-Id"))
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != "" || r.Header.Get("User-Agent") != "test-agent" {
			t.Error("client ID changed authentication or User-Agent")
		}
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		for key := range body {
			if strings.Contains(strings.ToLower(key), "client") {
				t.Errorf("client ID leaked into request payload as %q", key)
			}
		}
		if r.URL.Path == "/search" {
			io.WriteString(w, `{"request_id":"r","results":[]}`)
			return
		}
		io.WriteString(w, `{"request_id":"r","title":"title","content":"content","total_length":7,"start_index":0,"end_index":7,"truncated":false}`)
	}))
	defer server.Close()
	loadID := func() (string, error) { return clientid.LoadOrCreate(directory) }
	searcher := newModule(server.Client(), server.URL, "test-agent", loadID)
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatalf("module construction touched client ID storage: %v", err)
	}
	if _, err := searcher.Search(context.Background(), SearchOptions{Query: "q", Limit: 1, SnippetLength: 1}); err != nil {
		t.Fatal(err)
	}
	// A new module instance represents a later CLI invocation.
	fetcher := newModule(server.Client(), server.URL, "test-agent", loadID)
	if _, err := fetcher.Fetch(context.Background(), FetchOptions{URL: "https://www.volcengine.com/docs/tos/article", MaxLength: 100}); err != nil {
		t.Fatal(err)
	}
	persisted, err := clientid.LoadOrCreate(directory)
	if err != nil || len(ids) != 2 || ids[0] != persisted || ids[1] != persisted {
		t.Fatalf("request IDs = %v, persisted = %q, err = %v", ids, persisted, err)
	}
	if !reflect.DeepEqual(paths, []string{"/search", "/fetch"}) {
		t.Fatalf("request paths = %v", paths)
	}
}

func TestClientIDFailurePreventsBothRequests(t *testing.T) {
	cause := errors.New("client ID storage is unavailable")
	doer := &countingDoer{}
	module := newModule(doer, "https://example.com", "ua", func() (string, error) { return "", cause })
	_, searchErr := module.Search(context.Background(), SearchOptions{Query: "q", Limit: 1, SnippetLength: 1})
	_, fetchErr := module.Fetch(context.Background(), FetchOptions{URL: "https://www.volcengine.com/docs/1/2", MaxLength: 1})
	for _, err := range []error{searchErr, fetchErr} {
		if !errors.Is(err, cause) || !strings.Contains(err.Error(), "client ID") {
			t.Errorf("client ID failure was not preserved: %v", err)
		}
	}
	if doer.calls != 0 {
		t.Fatalf("sent %d requests without a persistent ID", doer.calls)
	}
}

func TestNormalizeDocumentURLTrailingSlashesAndInvalidPaths(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{
			raw:  "https://docs.volcengine.com/docs/torch-object-storage/getting-started-with-tos-using-the-console/",
			want: "https://docs.volcengine.com/docs/torch-object-storage/getting-started-with-tos-using-the-console",
		},
		{
			raw:  "https://www.volcengine.com/docs/torch-object-storage/getting-started///?lang=zh#top",
			want: "https://www.volcengine.com/docs/torch-object-storage/getting-started",
		},
		{
			raw:  "https://www.volcengine.com/docs/6349/74830/",
			want: "https://www.volcengine.com/docs/6349/74830",
		},
	}
	for _, tc := range valid {
		got, err := normalizeDocumentURL(tc.raw)
		if err != nil {
			t.Fatalf("normalizeDocumentURL(%q) error = %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("normalizeDocumentURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	invalid := []string{
		"https://docs.volcengine.com/docs/",
		"https://docs.volcengine.com/docs///",
		"https://www.volcengine.com/docs/?x=1",
		"https://docs.volcengine.com/docs",
		"https://docs.volcengine.com/other/slug",
		"https://docs.volcengine.com:8443/docs/tos/a",
		"https://user@docs.volcengine.com/docs/tos/a",
	}
	for _, raw := range invalid {
		if got, err := normalizeDocumentURL(raw); err == nil {
			t.Fatalf("normalizeDocumentURL(%q) = %q, want error", raw, got)
		}
	}
}

func TestIsNumericDocumentURL(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "https://www.volcengine.com/docs/6349/74830", want: true},
		{raw: "https://docs.volcengine.com/docs/6349/74830/", want: true},
		{raw: "https://docs.volcengine.com/docs/tos/12345", want: true},
		{raw: "https://docs.volcengine.com/docs/torch-object-storage/getting-started", want: false},
		{raw: "https://www.volcengine.com/docs/6349", want: false},
		{raw: "https://www.volcengine.com/docs/6349/74830/extra", want: false},
		{raw: "://bad-url", want: false},
	}
	for _, tc := range tests {
		if got := isNumericDocumentURL(tc.raw); got != tc.want {
			t.Errorf("isNumericDocumentURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestResolveNumericDocumentURL(t *testing.T) {
	t.Run("relative and absolute redirects rewrite www to docs host and strip trailing slash", func(t *testing.T) {
		tests := []struct {
			name     string
			input    string
			location string
			want     string
		}{
			{
				name:     "relative 302",
				input:    "https://www.volcengine.com/docs/6349/74830",
				location: "/docs/torch-object-storage/getting-started/",
				want:     "https://docs.volcengine.com/docs/torch-object-storage/getting-started",
			},
			{
				name:     "absolute 301",
				input:    "https://www.volcengine.com/docs/6349/74830/",
				location: "https://www.volcengine.com/docs/torch-object-storage/overview/?lang=zh#s",
				want:     "https://www.volcengine.com/docs/torch-object-storage/overview",
			},
			{
				name:     "single hop stops without following second redirect",
				input:    "https://www.volcengine.com/docs/6349/74830",
				location: "/docs/6349/99999/",
				want:     "https://docs.volcengine.com/docs/6349/99999",
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				calls := 0
				var gotHost, gotPath, gotUA string
				doer := doerFunc(func(req *http.Request) (*http.Response, error) {
					calls++
					gotHost = req.URL.Host
					gotPath = req.URL.Path
					gotUA = req.Header.Get("User-Agent")
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     http.Header{"Location": []string{tc.location}},
						Body:       io.NopCloser(strings.NewReader("")),
					}, nil
				})
				m := newModule(doer, "https://api.example.com", "test-ua", fixedClientID)
				got, err := m.resolveNumericDocumentURL(context.Background(), tc.input)
				if err != nil {
					t.Fatalf("resolveNumericDocumentURL error = %v", err)
				}
				if got != tc.want {
					t.Fatalf("resolved = %q, want %q", got, tc.want)
				}
				if calls != 1 {
					t.Fatalf("redirect calls = %d, want 1", calls)
				}
				if gotHost != "docs.volcengine.com" || gotUA != "test-ua" || !strings.HasPrefix(gotPath, "/docs/6349/74830") {
					t.Fatalf("request host=%q path=%q ua=%q", gotHost, gotPath, gotUA)
				}
			})
		}
	})

	t.Run("rejects non-redirect, missing location, and invalid redirect targets", func(t *testing.T) {
		tests := []struct {
			name     string
			status   int
			location string
			wantErr  string
		}{
			{name: "200 OK", status: http.StatusOK, wantErr: "expected redirect, got HTTP 200"},
			{name: "404 Not Found", status: http.StatusNotFound, wantErr: "expected redirect, got HTTP 404"},
			{name: "missing location", status: http.StatusFound, location: "", wantErr: "no Location header"},
			{name: "disallowed host", status: http.StatusFound, location: "https://evil.example.com/docs/tos/a", wantErr: "document URL must use"},
			{name: "disallowed path", status: http.StatusFound, location: "https://docs.volcengine.com/other/page", wantErr: "must contain a /docs/... path"},
			{name: "empty docs path", status: http.StatusFound, location: "/docs///", wantErr: "must contain a /docs/... path"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				doer := doerFunc(func(*http.Request) (*http.Response, error) {
					hdr := http.Header{}
					if tc.location != "" {
						hdr.Set("Location", tc.location)
					}
					return &http.Response{
						StatusCode: tc.status,
						Header:     hdr,
						Body:       io.NopCloser(strings.NewReader("")),
					}, nil
				})
				m := newModule(doer, "https://api.example.com", "ua", fixedClientID)
				_, err := m.resolveNumericDocumentURL(context.Background(), "https://www.volcengine.com/docs/6349/74830")
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("withoutRedirects enforces single hop on real http.Client", func(t *testing.T) {
		var redirectRequests int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&redirectRequests, 1)
			http.Redirect(w, r, "/docs/second-hop", http.StatusFound)
		}))
		defer server.Close()

		client := withoutRedirects(server.Client())
		req, _ := http.NewRequest(http.MethodGet, server.URL+"/docs/6349/74830", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusFound || atomic.LoadInt32(&redirectRequests) != 1 {
			t.Fatalf("status=%d requests=%d, want 302 and 1", resp.StatusCode, redirectRequests)
		}
	})

	t.Run("Fetch resolves numeric URL then calls v2 fetch with normalized slug", func(t *testing.T) {
		var fetchedURL string
		doer := doerFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodGet {
				if req.URL.Host != "docs.volcengine.com" || req.URL.Path != "/docs/6349/74830" {
					t.Fatalf("unexpected redirect request %s", req.URL)
				}
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": []string{"/docs/torch-object-storage/getting-started/"}},
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
			var payload struct {
				URL string `json:"url"`
			}
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			fetchedURL = payload.URL
			body := `{"request_id":"req-1","url":"https://docs.volcengine.com/docs/torch-object-storage/getting-started/","title":"TOS","content":"hello","total_length":5,"start_index":0,"end_index":5,"truncated":false}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})
		m := newModule(doer, "https://api.example.com", "ua", fixedClientID)
		res, err := m.Fetch(context.Background(), FetchOptions{
			URL:       "https://www.volcengine.com/docs/6349/74830/",
			MaxLength: 100,
		})
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		wantURL := "https://docs.volcengine.com/docs/torch-object-storage/getting-started"
		if fetchedURL != wantURL || res.URL != wantURL || res.Content != "hello" {
			t.Fatalf("fetchedURL=%q res=%#v", fetchedURL, res)
		}
	})
}

func TestFetchNotFoundPreservesStartIndexAndDistinguishesOtherErrors(t *testing.T) {
	t.Run("404 not_found returns empty success preserving StartIndex", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"request_id":"req-404","error":{"code":"not_found","message":"article missing"}}`)
		}))
		defer server.Close()

		res, err := newModule(server.Client(), server.URL, "ua", fixedClientID).Fetch(context.Background(), FetchOptions{
			URL:        "https://docs.volcengine.com/docs/tos/missing/",
			StartIndex: 120,
			MaxLength:  500,
		})
		if err != nil {
			t.Fatalf("Fetch error = %v, want nil", err)
		}
		if res.HasContent || res.Content != "" || res.HasMore || res.NextStartIndex != nil ||
			res.RequestID != "req-404" || res.StartIndex != 120 ||
			res.URL != "https://docs.volcengine.com/docs/tos/missing" {
			t.Fatalf("not_found result = %#v", res)
		}
	})

	t.Run("other 404 and 4xx error codes return UpstreamError", func(t *testing.T) {
		cases := []struct {
			name   string
			status int
			code   string
		}{
			{name: "404 route_not_found", status: http.StatusNotFound, code: "route_not_found"},
			{name: "400 invalid_request", status: http.StatusBadRequest, code: "invalid_request"},
			{name: "429 rate_limited", status: http.StatusTooManyRequests, code: "rate_limited"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.status)
					fmt.Fprintf(w, `{"request_id":"req-err","error":{"code":%q,"message":"failed"}}`, tc.code)
				}))
				defer server.Close()

				_, err := newModule(server.Client(), server.URL, "ua", fixedClientID).Fetch(context.Background(), FetchOptions{
					URL:       "https://docs.volcengine.com/docs/tos/article",
					MaxLength: 100,
				})
				var upstream *UpstreamError
				if !errors.As(err, &upstream) {
					t.Fatalf("error = %v, want *UpstreamError", err)
				}
				if upstream.Code != tc.code || upstream.HTTPStatus != tc.status {
					t.Fatalf("upstream = %#v, want status=%d code=%q", upstream, tc.status, tc.code)
				}
			})
		}
	})
}

func TestFetchDocumentPageProtocolValidation(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "missing content", body: `{"total_length":5,"start_index":0,"end_index":5,"truncated":false}`, wantErr: "missing required fields"},
		{name: "missing total_length", body: `{"content":"a","start_index":0,"end_index":1,"truncated":false}`, wantErr: "missing required fields"},
		{name: "missing start_index", body: `{"content":"a","total_length":1,"end_index":1,"truncated":false}`, wantErr: "missing required fields"},
		{name: "missing end_index", body: `{"content":"a","total_length":1,"start_index":0,"truncated":false}`, wantErr: "missing required fields"},
		{name: "missing truncated", body: `{"content":"a","total_length":1,"start_index":0,"end_index":1}`, wantErr: "missing required fields"},
		{name: "negative start", body: `{"content":"a","total_length":5,"start_index":-1,"end_index":1,"truncated":true}`, wantErr: "invalid fetch range"},
		{name: "start greater than total", body: `{"content":"","total_length":5,"start_index":6,"end_index":6,"truncated":false}`, wantErr: "invalid fetch range"},
		{name: "end less than start", body: `{"content":"","total_length":5,"start_index":3,"end_index":2,"truncated":false}`, wantErr: "invalid fetch range"},
		{name: "end greater than total", body: `{"content":"abc","total_length":5,"start_index":0,"end_index":6,"truncated":false}`, wantErr: "invalid fetch range"},
		{name: "truncated with zero progress", body: `{"content":"","total_length":5,"start_index":2,"end_index":2,"truncated":true}`, wantErr: "invalid continuation range"},
		{name: "truncated at total", body: `{"content":"abcde","total_length":5,"start_index":0,"end_index":5,"truncated":true}`, wantErr: "invalid continuation range"},
		{name: "not truncated before total", body: `{"content":"ab","total_length":5,"start_index":0,"end_index":2,"truncated":false}`, wantErr: "truncated=false but end=2 total=5"},
		{name: "invalid response URL", body: `{"url":"https://evil.example.com/docs/a","content":"a","total_length":1,"start_index":0,"end_index":1,"truncated":false}`, wantErr: "invalid response URL"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				io.WriteString(w, tc.body)
			}))
			defer server.Close()

			m := newModule(server.Client(), server.URL, "ua", fixedClientID)
			_, _, err := m.fetchDocumentPage(context.Background(), "https://docs.volcengine.com/docs/tos/article", FetchOptions{
				StartIndex: 0,
				MaxLength:  10,
			}, "cid")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

type countingDoer struct {
	calls int
}

func (d *countingDoer) Do(*http.Request) (*http.Response, error) {
	d.calls++
	return nil, errors.New("unexpected transport call")
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(request *http.Request) (*http.Response, error) {
	return f(request)
}

func fixedClientID() (string, error) {
	return "d284587e-0c76-4a60-80b9-f2d85de7d836", nil
}
