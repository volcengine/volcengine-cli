package docs

import (
	"bytes"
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
	"sync"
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
    {"rank_order":1,"type":"doc","title":"外层标题","url":"https://docs.volcengine.com/docs/tos/1","context":"<b>甲&amp;乙</b>丙"},
    {"rank_order":2,"type":"doc","title":"","url":"https://www.volcengine.com/docs/tos/3","context":"正文\n\n \n\n尾"},
    {"rank_order":3,"type":"doc","title":"原串","url":"https://www.volcengine.com/docs/tos/5","context":"<i>原始&amp;值</i>"}
  ]
}`)
	}))
	defer server.Close()

	module := newModule(server.Client(), server.URL, "test-user-agent", fixedClientID)
	result, err := module.Search(context.Background(), SearchOptions{
		Query:         "  对象存储  ",
		Limit:         3,
		SnippetLength: 3,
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
	if got := result.Documents[0]; got.Title != "外层标题" || got.Snippet != "甲&乙" || !utf8.ValidString(got.Snippet) {
		t.Errorf("first document = %#v", got)
	}
	if got := result.Documents[1]; got.Title != "" || got.Snippet != "正文\n" {
		t.Errorf("second document = %#v", got)
	}
	if got := result.Documents[2]; got.Snippet != "原始&" {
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
		if payload["start_index"] == float64(0) {
			io.WriteString(writer, `{"request_id":"req-prefix","url":"https://www.volcengine.com/docs/tos/article","title":"文章","content":"甲","total_length":5,"start_index":0,"end_index":1,"truncated":true}`)
			return
		}
		io.WriteString(writer, `{"request_id":"req-fetch","url":"https://www.volcengine.com/docs/tos/article","title":"文章","content":"<b>乙</b>丙","total_length":5,"start_index":1,"end_index":3,"truncated":true}`)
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
	if len(payloads) != 2 || !reflect.DeepEqual(payloads[0], wantPayload) {
		t.Fatalf("payloads = %#v, want primary %#v", payloads, wantPayload)
	}
	wantPrefixPayload := map[string]interface{}{
		"url":         "https://www.volcengine.com/docs/tos/article",
		"start_index": float64(0),
		"max_length":  float64(1),
	}
	if !reflect.DeepEqual(payloads[1], wantPrefixPayload) {
		t.Fatalf("prefix payload = %#v, want %#v", payloads[1], wantPrefixPayload)
	}
	if result.Content != "乙丙" || result.RemainingCharacters != 2 || !result.HasMore || result.NextStartIndex == nil || *result.NextStartIndex != 3 {
		t.Fatalf("pagination result = %#v", result)
	}
	if !result.HasContent || result.StartIndex != 1 || result.URL != wantPayload["url"] {
		t.Fatalf("fetch metadata = %#v", result)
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

func TestCleanMarkdownPreservesCodeAndPlaceholders(t *testing.T) {
	input := "  ```go\r\nList<String> // <br>\r\n```\r\n\r\n| `T` | <bucket-name> |\r\n| --- |\r\n| first<br>second |  "
	want := "```go\nList<String> // <br>\n```\n\n| `T` | <bucket-name> |\n| --- |\n| first second |"
	if got := cleanMarkdown(input); got != want {
		t.Fatalf("cleanMarkdown = %q, want %q", got, want)
	}
}

func TestCleanMarkdownListAndBlockquoteFences(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "unordered dash list fence with blank line",
			input: "- ```html\n  <b>x</b>\n\n  <i>y</i>\n  ```\n<b>after</b>",
			want:  "- ```html\n  <b>x</b>\n\n  <i>y</i>\n  ```\nafter",
		},
		{
			name:  "unordered star and plus list fences",
			input: "* ~~~html\n  <b>a</b>\n\n  <i>b</i>\n  ~~~\n+ ```html\n  <span>c</span>\n  ```\n<b>end</b>",
			want:  "* ~~~html\n  <b>a</b>\n\n  <i>b</i>\n  ~~~\n+ ```html\n  <span>c</span>\n  ```\nend",
		},
		{
			name:  "ordered list fences dot and paren",
			input: "1. ```html\n   <b>x</b>\n\n   <i>y</i>\n   ```\n12) ~~~html\n    <div>z</div>\n    ~~~\n<p>tail</p>",
			want:  "1. ```html\n   <b>x</b>\n\n   <i>y</i>\n   ```\n12) ~~~html\n    <div>z</div>\n    ~~~\ntail",
		},
		{
			name:  "blockquote fence with blank line",
			input: "> ```html\n> <b>x</b>\n>\n> <i>y</i>\n> ```\n> <b>after</b>",
			want:  "> ```html\n> <b>x</b>\n>\n> <i>y</i>\n> ```\n> after",
		},
		{
			name:  "nested blockquote and list fences",
			input: "> - ```html\n>   <b>x</b>\n>\n>   <i>y</i>\n>   ```\n> - <b>after</b>\n- > ```html\n  > <i>z</i>\n  > ```\n- > <b>done</b>",
			want:  "> - ```html\n>   <b>x</b>\n>\n>   <i>y</i>\n>   ```\n> - after\n- > ```html\n  > <i>z</i>\n  > ```\n- > done",
		},
		{
			name:  "ordinary blockquote without fence still cleans HTML",
			input: "> <b>quoted</b> &amp; <bucket-name>",
			want:  "> quoted & <bucket-name>",
		},
		{
			name:  "ordinary fence ignores inner quoted or list closing lookalikes",
			input: "```markdown\n> ```\n- ```\n<b>inside</b>\n```\n<b>outside</b>",
			want:  "```markdown\n> ```\n- ```\n<b>inside</b>\n```\noutside",
		},
		{
			name:  "list item inline triple backticks do not open fence",
			input: "- ```<b>code</b>```\n<b>after</b>",
			want:  "- ```<b>code</b>```\nafter",
		},
		{
			name:  "missing space after list marker does not open fence",
			input: "-```html\n<b>cleaned</b>",
			want:  "-```html\ncleaned",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := cleanMarkdown(test.input); got != test.want {
				t.Fatalf("cleanMarkdown = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCleanMarkdownPaginationSplitsAllBoundaries(t *testing.T) {
	inputs := []struct {
		name  string
		input string
	}{
		{name: "unknown placeholder tag", input: "x <bucket-name> y"},
		{name: "amp entity", input: "A &amp; B"},
		{name: "multiple named legacy and numeric entities", input: "A &amp; &lt;b&gt; &notin; &notit; &#60; &#x3C; &amp&lt; B"},
		{name: "known html tags and br", input: "x <b>bold</b> and first<br>second <span class=\"k\">v</span> y"},
		{name: "comments and doctype", input: "a <!-- hidden > comment --> b <!DOCTYPE html> c"},
		{name: "inline code spans", input: "before `<b>x</b>` and ``<b>`y`</b>`` after"},
		{name: "multiline paired inline code and paragraph", input: "a `<b>x\n   </b>` b\n\n<b>y</b>"},
		{name: "list fence with blank line and tags", input: "- ```html\n  <b>x</b>\n\n  <i>y</i>\n  ```\n<b>after</b> &amp; <bucket-name>"},
		{name: "ordered tilde list fence", input: "1. ~~~html\n   <b>x</b>\n\n   <i>y</i>\n   ~~~\n<b>after</b>"},
		{name: "blockquote fence and tags", input: "> ```html\n> <b>x</b>\n>\n> <i>y</i>\n> ```\n> <b>after</b> &amp; <bucket-name>"},
		{name: "crlf boundaries", input: "line1\r\n<b>x</b> &amp;\r\n<bucket-name>\r\n\r\nline2"},
		{name: "literals and trailing angle bracket", input: "a < 5 & b > 3 &unknown; end <"},
		{name: "rawtext script element", input: "a <script>if (x < 1) { s = '&amp;'; }</script> b"},
		{name: "multibyte utf8 runes", input: "中文 <b>加粗</b> &amp; <存储桶> 结尾"},
	}

	for _, tc := range inputs {
		t.Run(tc.name, func(t *testing.T) {
			wantPage := cleanMarkdownPage(tc.input)
			wantTrimmed := cleanMarkdown(tc.input)
			runes := []rune(tc.input)
			for split := 0; split <= len(runes); split++ {
				firstRaw := string(runes[:split])
				secondRaw := string(runes[split:])
				first := cleanMarkdownPageWithPrefix("", firstRaw, true)
				second := cleanMarkdownPageWithPrefix(firstRaw, secondRaw, false)
				got := first + second
				if got != wantPage {
					t.Fatalf("split=%d (%q | %q):\n  first =%q\n  second=%q\n  got   =%q\n  want  =%q",
						split, firstRaw, secondRaw, first, second, got, wantPage)
				}
				if strings.TrimSpace(got) != wantTrimmed {
					t.Fatalf("split=%d trimmed=%q, want %q", split, strings.TrimSpace(got), wantTrimmed)
				}
			}
			// Also verify 1-rune incremental multi-page streaming never duplicates or corrupts.
			var streamed strings.Builder
			for i := 0; i < len(runes); i++ {
				prefix := string(runes[:i])
				page := string(runes[i : i+1])
				hasMore := i+1 < len(runes)
				streamed.WriteString(cleanMarkdownPageWithPrefix(prefix, page, hasMore))
			}
			if got := streamed.String(); got != wantPage {
				t.Fatalf("1-rune streamed = %q, want %q", got, wantPage)
			}
		})
	}
}

func TestFetchPaginationAcrossHTMLTagsAndEntities(t *testing.T) {
	article := "x <bucket-name> y\nA &amp; B &notin; <b>bold</b> first<br>second\n- ```html\n  <b>code</b>\n\n  <i>keep</i>\n  ```\n<b>end</b>"
	articleRunes := []rune(article)
	total := len(articleRunes)
	want := cleanMarkdownPage(article)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			URL        string `json:"url"`
			StartIndex int    `json:"start_index"`
			MaxLength  int    `json:"max_length"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		start := payload.StartIndex
		if start > total {
			start = total
		}
		end := start + payload.MaxLength
		if end > total {
			end = total
		}
		truncated := end < total
		resp := map[string]interface{}{
			"request_id":   "req-page",
			"url":          payload.URL,
			"title":        "分页文章",
			"content":      string(articleRunes[start:end]),
			"total_length": total,
			"start_index":  start,
			"end_index":    end,
			"truncated":    truncated,
		}
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode(resp); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	}))
	defer server.Close()

	module := newModule(server.Client(), server.URL, "ua", fixedClientID)
	for _, chunkSize := range []int{1, 2, 3, 5, 11, 29} {
		var combined strings.Builder
		start := 0
		for {
			res, err := module.Fetch(context.Background(), FetchOptions{
				URL:        "https://www.volcengine.com/docs/tos/article",
				StartIndex: start,
				MaxLength:  chunkSize,
			})
			if err != nil {
				t.Fatalf("chunkSize=%d start=%d: Fetch error: %v", chunkSize, start, err)
			}
			if res.StartIndex != start {
				t.Fatalf("chunkSize=%d start=%d: StartIndex=%d", chunkSize, start, res.StartIndex)
			}
			if !res.HasContent {
				t.Fatalf("chunkSize=%d start=%d: HasContent=false", chunkSize, start)
			}
			combined.WriteString(res.Content)
			if !res.HasMore {
				if res.NextStartIndex != nil || res.RemainingCharacters != 0 {
					t.Fatalf("chunkSize=%d final page metadata=%#v", chunkSize, res)
				}
				break
			}
			if res.NextStartIndex == nil || *res.NextStartIndex <= start {
				t.Fatalf("chunkSize=%d start=%d invalid NextStartIndex=%v", chunkSize, start, res.NextStartIndex)
			}
			if res.RemainingCharacters != total-*res.NextStartIndex {
				t.Fatalf("chunkSize=%d remaining=%d, want %d", chunkSize, res.RemainingCharacters, total-*res.NextStartIndex)
			}
			start = *res.NextStartIndex
		}
		if got := combined.String(); got != want {
			t.Fatalf("chunkSize=%d combined=%q, want %q", chunkSize, got, want)
		}
	}
}

func TestCleanMarkdownUnclosedBacktickPaginationProgress(t *testing.T) {
	t.Run("unclosed backtick streams steadily without empty pages or prefix replay", func(t *testing.T) {
		input := "before ` unmatched start " + strings.Repeat("x", 80) + " tail"
		runes := []rune(input)
		want := cleanMarkdownPage(input)

		for _, pageSize := range []int{20, 50} {
			var combined strings.Builder
			for start := 0; start < len(runes); start += pageSize {
				end := start + pageSize
				if end > len(runes) {
					end = len(runes)
				}
				prefix := string(runes[:start])
				page := string(runes[start:end])
				hasMore := end < len(runes)
				got := cleanMarkdownPageWithPrefix(prefix, page, hasMore)
				if got == "" {
					t.Fatalf("pageSize=%d start=%d: unexpected empty page content", pageSize, start)
				}
				gotRunes := len([]rune(got))
				if gotRunes > end-start {
					t.Fatalf("pageSize=%d start=%d: replayed prefix content (got %d runes > page %d runes): %q",
						pageSize, start, gotRunes, end-start, got)
				}
				combined.WriteString(got)
			}
			if combined.String() != want {
				t.Fatalf("pageSize=%d combined=%q, want %q", pageSize, combined.String(), want)
			}
		}
	})

	t.Run("unclosed backtick paragraph does not break following paragraph cleaning", func(t *testing.T) {
		input := "before ` unmatched " + strings.Repeat("x", 60) + "\n\n<b>bold</b> &amp; <bucket-name>"
		runes := []rune(input)
		want := cleanMarkdownPage(input)
		pageSize := 20
		consecutiveEmpty := 0
		var combined strings.Builder

		for start := 0; start < len(runes); start += pageSize {
			end := start + pageSize
			if end > len(runes) {
				end = len(runes)
			}
			got := cleanMarkdownPageWithPrefix(string(runes[:start]), string(runes[start:end]), end < len(runes))
			if got == "" {
				consecutiveEmpty++
				if consecutiveEmpty > 1 {
					t.Fatalf("start=%d: %d consecutive empty pages", start, consecutiveEmpty)
				}
			} else {
				consecutiveEmpty = 0
			}
			// Only a short trailing HTML tag/entity boundary may carry into the next page.
			if gotRunes := len([]rune(got)); gotRunes > pageSize+16 {
				t.Fatalf("start=%d: excessive prefix replay (%d runes): %q", start, gotRunes, got)
			}
			combined.WriteString(got)
		}
		if combined.String() != want {
			t.Fatalf("combined=%q, want %q", combined.String(), want)
		}
	})

	t.Run("long paired cross-page inline code still preserves HTML without stalling", func(t *testing.T) {
		input := "before `" + strings.Repeat("x", 60) + " <b>keep</b>` after &amp; <bucket-name>"
		runes := []rune(input)
		want := cleanMarkdownPage(input)
		pageSize := 20
		var combined strings.Builder

		for start := 0; start < len(runes); start += pageSize {
			end := start + pageSize
			if end > len(runes) {
				end = len(runes)
			}
			got := cleanMarkdownPageWithPrefix(string(runes[:start]), string(runes[start:end]), end < len(runes))
			if got == "" {
				t.Fatalf("start=%d: unexpected empty page content", start)
			}
			if gotRunes := len([]rune(got)); gotRunes > pageSize+16 {
				t.Fatalf("start=%d: excessive prefix replay (%d runes): %q", start, gotRunes, got)
			}
			combined.WriteString(got)
		}
		if combined.String() != want {
			t.Fatalf("combined=%q, want %q", combined.String(), want)
		}
	})
}

type countingDoer struct {
	calls int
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
			_, _, err := m.fetchDocumentPage(context.Background(), fetchPageRequest{
				url:        "https://docs.volcengine.com/docs/tos/article",
				startIndex: 0,
				maxLength:  10,
				clientID:   "cid",
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestFetchDocumentPrefixCacheInvalidationAndTimeout(t *testing.T) {
	t.Run("sequential pagination reuses cached prefix with O(N) requests", func(t *testing.T) {
		article := "```html\n<b>inside</b>\n```\n正文 <b>加粗</b> &amp; <id> 结束"
		runes := []rune(article)
		total := len(runes)
		var requestCount int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&requestCount, 1)
			var payload struct {
				URL        string `json:"url"`
				StartIndex int    `json:"start_index"`
				MaxLength  int    `json:"max_length"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			end := payload.StartIndex + payload.MaxLength
			if end > total {
				end = total
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"request_id":   "req",
				"url":          payload.URL,
				"title":        "缓存测试",
				"content":      string(runes[payload.StartIndex:end]),
				"total_length": total,
				"start_index":  payload.StartIndex,
				"end_index":    end,
				"truncated":    end < total,
			})
		}))
		defer server.Close()

		m := newModule(server.Client(), server.URL, "ua", fixedClientID)
		var combined strings.Builder
		pages := 0
		for start := 0; ; {
			res, err := m.Fetch(context.Background(), FetchOptions{
				URL:        "https://docs.volcengine.com/docs/tos/cached",
				StartIndex: start,
				MaxLength:  7,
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
		if int(atomic.LoadInt32(&requestCount)) != pages {
			t.Fatalf("upstream requests = %d, want %d (1 per page with prefix cache)", requestCount, pages)
		}
		if got, want := combined.String(), cleanMarkdownPage(article); got != want {
			t.Fatalf("combined = %q, want %q", got, want)
		}
	})

	t.Run("partial cache hit fetches only missing gap", func(t *testing.T) {
		article := "0123456789abcdefghijKLMNO"
		runes := []rune(article)
		total := len(runes)
		var starts []int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				URL        string `json:"url"`
				StartIndex int    `json:"start_index"`
				MaxLength  int    `json:"max_length"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			starts = append(starts, payload.StartIndex)
			end := payload.StartIndex + payload.MaxLength
			if end > total {
				end = total
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"request_id":   "req",
				"url":          payload.URL,
				"content":      string(runes[payload.StartIndex:end]),
				"total_length": total,
				"start_index":  payload.StartIndex,
				"end_index":    end,
				"truncated":    end < total,
			})
		}))
		defer server.Close()

		m := newModule(server.Client(), server.URL, "ua", fixedClientID)
		if _, err := m.Fetch(context.Background(), FetchOptions{
			URL: "https://docs.volcengine.com/docs/tos/gap", StartIndex: 0, MaxLength: 10,
		}); err != nil {
			t.Fatal(err)
		}
		// Jump to start=20: prefix [0,10) is cached, so only [10,20) should be fetched.
		if _, err := m.Fetch(context.Background(), FetchOptions{
			URL: "https://docs.volcengine.com/docs/tos/gap", StartIndex: 20, MaxLength: 5,
		}); err != nil {
			t.Fatal(err)
		}
		wantStarts := []int{0, 20, 10}
		if !reflect.DeepEqual(starts, wantStarts) {
			t.Fatalf("fetched start indices = %v, want %v", starts, wantStarts)
		}
	})

	t.Run("totalLength change invalidates cache and reports protocol error on mismatch", func(t *testing.T) {
		articleURL := "https://docs.volcengine.com/docs/tos/changing"
		mode := "initial"
		var prefixRequests int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				StartIndex int `json:"start_index"`
				MaxLength  int `json:"max_length"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			switch mode {
			case "initial":
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"url": articleURL, "content": "0123456789", "total_length": 20,
					"start_index": 0, "end_index": 10, "truncated": true,
				})
			case "changed_consistent":
				if payload.StartIndex == 0 {
					atomic.AddInt32(&prefixRequests, 1)
					_ = json.NewEncoder(w).Encode(map[string]interface{}{
						"url": articleURL, "content": "ABCDEFGHIJ", "total_length": 25,
						"start_index": 0, "end_index": 10, "truncated": true,
					})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"url": articleURL, "content": "KLMNO", "total_length": 25,
					"start_index": 10, "end_index": 15, "truncated": true,
				})
			case "changed_mid_prefix":
				if payload.StartIndex == 0 {
					_ = json.NewEncoder(w).Encode(map[string]interface{}{
						"url": articleURL, "content": "0123456789", "total_length": 20,
						"start_index": 0, "end_index": 10, "truncated": true,
					})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"url": articleURL, "content": "KLMNO", "total_length": 30,
					"start_index": 10, "end_index": 15, "truncated": true,
				})
			}
		}))
		defer server.Close()

		m := newModule(server.Client(), server.URL, "ua", fixedClientID)
		if _, err := m.Fetch(context.Background(), FetchOptions{URL: articleURL, StartIndex: 0, MaxLength: 10}); err != nil {
			t.Fatal(err)
		}

		// Total length changed from 20 -> 25: cache entry invalidated and prefix refetched.
		mode = "changed_consistent"
		res, err := m.Fetch(context.Background(), FetchOptions{URL: articleURL, StartIndex: 10, MaxLength: 5})
		if err != nil {
			t.Fatalf("Fetch after consistent resize: %v", err)
		}
		if res.Content != "KLMNO" || atomic.LoadInt32(&prefixRequests) != 1 {
			t.Fatalf("res=%#v prefixRequests=%d, want 1", res, prefixRequests)
		}

		// Prefix disagrees with page's total_length (20 != 30): invalidate cache & return protocol error.
		mode = "changed_mid_prefix"
		_, err = m.Fetch(context.Background(), FetchOptions{URL: articleURL, StartIndex: 10, MaxLength: 5})
		if err == nil || !strings.Contains(err.Error(), "document length changed during pagination") {
			t.Fatalf("error = %v, want document length changed", err)
		}
		if _, _, hit := m.prefixCache.getPrefix(articleURL, 10, 25); hit {
			t.Fatalf("stale cache entry was not invalidated after length mismatch")
		}
	})

	t.Run("prefix protocol range errors and total timeout budget", func(t *testing.T) {
		articleURL := "https://docs.volcengine.com/docs/tos/prefix-err"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				StartIndex int `json:"start_index"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if payload.StartIndex == 0 {
				// Invalid prefix range: returns start_index=1 when 0 was requested.
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"url": articleURL, "content": "abc", "total_length": 20,
					"start_index": 1, "end_index": 4, "truncated": true,
				})
				return
			}
		}))
		defer server.Close()

		m := newModule(server.Client(), server.URL, "ua", fixedClientID)
		_, err := m.fetchDocumentPrefix(context.Background(), prefixFetchRequest{
			url: articleURL, targetEnd: 10, expectedTotal: 20, clientID: "cid",
		})
		if err == nil || !strings.Contains(err.Error(), "invalid prefix range") {
			t.Fatalf("error = %v, want invalid prefix range", err)
		}

		slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(150 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"url": articleURL, "content": "a", "total_length": 100,
				"start_index": 0, "end_index": 1, "truncated": true,
			})
		}))
		defer slowServer.Close()

		slowModule := newModule(slowServer.Client(), slowServer.URL, "ua", fixedClientID)
		slowModule.prefixTimeout = 40 * time.Millisecond
		_, err = slowModule.fetchDocumentPrefix(context.Background(), prefixFetchRequest{
			url: articleURL, targetEnd: 50, expectedTotal: 100, clientID: "cid",
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want context.DeadlineExceeded", err)
		}
	})

	t.Run("prefix cache bounds, TTL expiration, and concurrency", func(t *testing.T) {
		now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		cache := newDocPrefixCache(2, 10, 5*time.Minute, func() time.Time { return now })

		cache.store(prefixCacheChunk{url: "u1", start: 0, end: 4, total: 20, content: "aaaa"})
		now = now.Add(time.Second)
		cache.store(prefixCacheChunk{url: "u2", start: 0, end: 4, total: 20, content: "bbbb"})
		now = now.Add(time.Second)
		cache.store(prefixCacheChunk{url: "u3", start: 0, end: 4, total: 20, content: "cccc"}) // exceeds maxEntries=2 and maxBytes=10 -> evicts u1

		if _, _, ok := cache.getPrefix("u1", 4, 20); ok {
			t.Fatal("expected oldest entry u1 to be evicted")
		}
		if got, end, ok := cache.getPrefix("u3", 4, 20); !ok || got != "cccc" || end != 4 {
			t.Fatalf("u3 = (%q, %d, %v)", got, end, ok)
		}

		now = now.Add(6 * time.Minute)
		if _, _, ok := cache.getPrefix("u3", 4, 20); ok {
			t.Fatal("expected expired entry u3 to be evicted after TTL")
		}

		// Oversized single entry is not retained.
		cache.store(prefixCacheChunk{url: "big", start: 0, end: 12, total: 12, content: "123456789012"})
		if _, _, ok := cache.getPrefix("big", 12, 12); ok {
			t.Fatal("expected oversized entry not to be cached")
		}

		// Concurrent access must remain race-free and bounded.
		concurrentCache := newDocPrefixCache(16, 4<<20, 5*time.Minute, time.Now)
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				key := fmt.Sprintf("https://docs.volcengine.com/docs/tos/doc-%d", id)
				concurrentCache.store(prefixCacheChunk{url: key, start: 0, end: 5, total: 20, content: "hello"})
				concurrentCache.store(prefixCacheChunk{url: key, start: 5, end: 10, total: 20, content: "world"})
				_, _, _ = concurrentCache.getPrefix(key, 10, 20)
				_, _, _ = concurrentCache.getRange(key, 5, 5, 20)
			}(i)
		}
		wg.Wait()
	})
}

func TestCleanMarkdownPreservesUnclosedAnglesAndPlaceholders(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "unclosed less-than comparison", input: "if a<b then ok", want: "if a<b then ok"},
		{name: "chinese comparisons", input: "当 x<y 且 y<z 时执行", want: "当 x<y 且 y<z 时执行"},
		{name: "unclosed comparison before blank line", input: "if a<b then ok\n\nnext", want: "if a<b then ok\n\nnext"},
		{name: "unclosed comparison before inline code", input: "if a<b then `ok`", want: "if a<b then `ok`"},
		{name: "unclosed placeholder tag", input: "use <bucket-name", want: "use <bucket-name"},
		{name: "chinese boolean comparison not treated as b tag", input: "当 a<b 且 c>d 时执行", want: "当 a<b 且 c>d 时执行"},
		{name: "logical and comparison not treated as b tag", input: "a<b && c>d", want: "a<b && c>d"},
		{name: "title placeholder does not trigger RCDATA", input: "设置 <title> 字段后，<b>加粗</b> 文本", want: "设置 <title> 字段后，加粗 文本"},
		{
			name:  "placeholder tags excluded from whitelist are preserved",
			input: "<id> <name> <type> <value> <action> <method> <target> <content> <size> <list> <pattern> <default> <min> <max> <lang> <scope> <kind> <start> <step> <open> <src> <href> <rel> <width> <height> <title> <param> <object> <source> <header> <input> <output> <command> <data> <time>",
			want:  "<id> <name> <type> <value> <action> <method> <target> <content> <size> <list> <pattern> <default> <min> <max> <lang> <scope> <kind> <start> <step> <open> <src> <href> <rel> <width> <height> <title> <param> <object> <source> <header> <input> <output> <command> <data> <time>",
		},
		{name: "br variants and closing br", input: "a<br>b<br/>c<br />d</br>e", want: "a b c de"},
		{name: "unclosed comment preserved", input: "before <!-- unclosed comment", want: "before <!-- unclosed comment"},
		{name: "unclosed doctype preserved", input: "before <!DOCTYPE html", want: "before <!DOCTYPE html"},
		{name: "unclosed script does not swallow body", input: "before <script><b>bold</b> tail\n\n<i>after</i>", want: "before <b>bold</b> tail\n\nafter"},
		{name: "paired style preserves rawtext", input: "a <style>.c { content: '&amp;'; }</style> b", want: "a .c { content: '&amp;'; } b"},
		{name: "valid whitelisted tag with attributes stripped", input: `<a href="https://example.com?x=1&y=2" data-id="a>b">link</a>`, want: "link"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanMarkdown(tc.input); got != tc.want {
				t.Fatalf("cleanMarkdown(%q) = %q, want %q", tc.input, got, tc.want)
			}
			// Verify all 2-page split boundaries and 1-rune streaming match cleanMarkdownPage.
			wantPage := cleanMarkdownPage(tc.input)
			runes := []rune(tc.input)
			for split := 0; split <= len(runes); split++ {
				firstRaw := string(runes[:split])
				secondRaw := string(runes[split:])
				got := cleanMarkdownPageWithPrefix("", firstRaw, true) + cleanMarkdownPageWithPrefix(firstRaw, secondRaw, false)
				if got != wantPage {
					t.Fatalf("split=%d (%q | %q): got %q, want %q", split, firstRaw, secondRaw, got, wantPage)
				}
			}
			var streamed strings.Builder
			for i := 0; i < len(runes); i++ {
				streamed.WriteString(cleanMarkdownPageWithPrefix(string(runes[:i]), string(runes[i:i+1]), i+1 < len(runes)))
			}
			if got := streamed.String(); got != wantPage {
				t.Fatalf("1-rune streamed = %q, want %q", got, wantPage)
			}
		})
	}
}

func TestCleanMarkdownUnclosedBacktickWithHTMLPagination(t *testing.T) {
	t.Run("pure cleaner never emits mangled tags across split boundaries", func(t *testing.T) {
		cases := []struct {
			name      string
			input     string
			forbidden []string
		}{
			{
				name:      "bold tag after unclosed backtick",
				input:     "before ` unmatched <b>bold</b> &amp; tail",
				forbidden: []string{"<bbold", "bold</b ", "&am;"},
			},
			{
				name:      "br tag after unclosed backtick",
				input:     "before ` unmatched first<br>second",
				forbidden: []string{"<br second", "<b second"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				runes := []rune(tc.input)
				for split := 0; split <= len(runes); split++ {
					firstRaw := string(runes[:split])
					secondRaw := string(runes[split:])
					got := cleanMarkdownPageWithPrefix("", firstRaw, true) + cleanMarkdownPageWithPrefix(firstRaw, secondRaw, false)
					for _, bad := range tc.forbidden {
						if strings.Contains(got, bad) {
							t.Fatalf("split=%d (%q | %q): output %q contains mangled fragment %q", split, firstRaw, secondRaw, got, bad)
						}
					}
					if !strings.Contains(got, "before ` unmatched ") {
						t.Fatalf("split=%d: lost leading text in %q", split, got)
					}
				}
			})
		}
		// Specific boundary regression assertions.
		gotBold := cleanMarkdownPageWithPrefix("", "before ` unmatched <b", true) +
			cleanMarkdownPageWithPrefix("before ` unmatched <b", ">bold</b> &amp; tail", false)
		if gotBold != "before ` unmatched bold & tail" {
			t.Fatalf("split at <b = %q, want %q", gotBold, "before ` unmatched bold & tail")
		}
		gotBR := cleanMarkdownPageWithPrefix("", "before ` unmatched first<br", true) +
			cleanMarkdownPageWithPrefix("before ` unmatched first<br", ">second", false)
		if gotBR != "before ` unmatched first second" {
			t.Fatalf("split at <br = %q, want %q", gotBR, "before ` unmatched first second")
		}
	})

	t.Run("Fetch lookahead resolves unclosed backticks vs paired inline code cleanly", func(t *testing.T) {
		articles := []struct {
			name    string
			content string
		}{
			{name: "unclosed backtick with bold br and entity", content: "before ` unmatched <b>bold</b> first<br>second &amp; tail"},
			{name: "unclosed backtick followed by blank line", content: "before ` unmatched <b>bold</b>\n\n<i>next</i> &amp; <id>"},
			{name: "paired cross-page inline code with HTML", content: "before `code <b>keep</b> first<br>second` after <b>strip</b> &amp;"},
		}
		for _, tc := range articles {
			t.Run(tc.name, func(t *testing.T) {
				runes := []rune(tc.content)
				total := len(runes)
				want := cleanMarkdownPage(tc.content)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
						"request_id":   "req",
						"url":          payload.URL,
						"title":        "doc",
						"content":      string(runes[start:end]),
						"total_length": total,
						"start_index":  start,
						"end_index":    end,
						"truncated":    end < total,
					})
				}))
				defer server.Close()

				for _, chunkSize := range []int{1, 2, 3, 5, 11, 29} {
					m := newModule(server.Client(), server.URL, "ua", fixedClientID)
					var combined bytes.Buffer
					for start := 0; ; {
						res, err := m.Fetch(context.Background(), FetchOptions{
							URL:        "https://docs.volcengine.com/docs/tos/backtick",
							StartIndex: start,
							MaxLength:  chunkSize,
						})
						if err != nil {
							t.Fatalf("chunkSize=%d start=%d: %v", chunkSize, start, err)
						}
						combined.WriteString(res.Content)
						if !res.HasMore {
							break
						}
						start = *res.NextStartIndex
					}
					if got := combined.String(); got != want {
						t.Fatalf("chunkSize=%d combined=%q, want %q", chunkSize, got, want)
					}
				}
			})
		}
	})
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
