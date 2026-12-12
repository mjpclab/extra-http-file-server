package middleware

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"mjpclab.dev/ghfs/src/middleware"
)

type upstreamRequest struct {
	method        string
	host          string
	uri           string
	contentLength int64
	body          string
	header        http.Header
}

func newUpstream(t *testing.T) (*httptest.Server, <-chan upstreamRequest, *atomic.Int32) {
	t.Helper()
	received := make(chan upstreamRequest, 1)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		received <- upstreamRequest{
			method:        r.Method,
			host:          r.Host,
			uri:           r.RequestURI,
			contentLength: r.ContentLength,
			body:          string(body),
			header:        r.Header.Clone(),
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	return server, received, &calls
}

func mustProxyMiddleware(t *testing.T, upstreamURL string) middleware.Middleware {
	t.Helper()
	mid, err := getProxyMiddleware([2]string{`^/api(/.*)`, upstreamURL + "$1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return mid
}

func TestProxy_ForwardsRequestBody(t *testing.T) {
	tests := []struct {
		name          string
		method        string
		contentLength int64
	}{
		{"POST with content length", http.MethodPost, 5},
		{"PUT with content length", http.MethodPut, 5},
		{"POST chunked", http.MethodPost, -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream, received, _ := newUpstream(t)
			mid := mustProxyMiddleware(t, upstream.URL)

			w := httptest.NewRecorder()
			r := httptest.NewRequest(tt.method, "/api/upload", strings.NewReader("hello"))
			r.ContentLength = tt.contentLength
			result := mid(w, r, &middleware.Context{})

			if result != middleware.Outputted {
				t.Errorf("result = %v, want Outputted", result)
			}
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
			}
			got := <-received
			if got.method != tt.method {
				t.Errorf("method = %q, want %q", got.method, tt.method)
			}
			if got.body != "hello" {
				t.Errorf("body = %q, want %q", got.body, "hello")
			}
			if tt.contentLength >= 0 && got.contentLength != tt.contentLength {
				t.Errorf("content length = %d, want %d", got.contentLength, tt.contentLength)
			}
		})
	}
}

func TestProxy_TargetURLAndHost(t *testing.T) {
	upstream, received, _ := newUpstream(t)
	upstreamURL, _ := url.Parse(upstream.URL)
	mid := mustProxyMiddleware(t, upstream.URL)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/items?id=1", nil)
	mid(w, r, &middleware.Context{})

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}
	got := <-received
	if got.uri != "/items?id=1" {
		t.Errorf("uri = %q, want %q", got.uri, "/items?id=1")
	}
	if got.host != upstreamURL.Host {
		t.Errorf("host = %q, want %q", got.host, upstreamURL.Host)
	}
}

func TestProxy_CanceledRequestNotForwarded(t *testing.T) {
	upstream, _, calls := newUpstream(t)
	mid := mustProxyMiddleware(t, upstream.URL)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/items", nil).WithContext(ctx)
	mid(w, r, &middleware.Context{})

	if w.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadGateway)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("upstream calls = %d, want 0", n)
	}
}

func TestProxy_NotMatched(t *testing.T) {
	upstream, _, calls := newUpstream(t)
	mid := mustProxyMiddleware(t, upstream.URL)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/other", nil)
	result := mid(w, r, &middleware.Context{})

	if result != middleware.GoNext {
		t.Errorf("result = %v, want GoNext", result)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("upstream calls = %d, want 0", n)
	}
}

func TestProxy_OriginAndReferer(t *testing.T) {
	const upstreamOrigin = "{upstream}"

	tests := []struct {
		name        string
		tls         bool
		origin      string
		referer     string
		wantOrigin  string
		wantReferer string
	}{
		{name: "absent headers stay absent"},
		{
			name:        "same origin is mapped to upstream",
			origin:      "http://example.com",
			referer:     "http://example.com/page?a=1",
			wantOrigin:  upstreamOrigin,
			wantReferer: upstreamOrigin + "/page?a=1",
		},
		{
			name:        "same origin compared case-insensitively",
			origin:      "HTTP://Example.com",
			referer:     "HTTP://Example.com/page",
			wantOrigin:  upstreamOrigin,
			wantReferer: upstreamOrigin + "/page",
		},
		{
			name:        "same origin over TLS is mapped to upstream",
			tls:         true,
			origin:      "https://example.com",
			referer:     "https://example.com/page",
			wantOrigin:  upstreamOrigin,
			wantReferer: upstreamOrigin + "/page",
		},
		{
			name:        "foreign origin is kept",
			origin:      "https://evil.example",
			referer:     "https://evil.example/attack",
			wantOrigin:  "https://evil.example",
			wantReferer: "https://evil.example/attack",
		},
		{
			name:        "scheme mismatch is kept",
			tls:         true,
			origin:      "http://example.com",
			referer:     "http://example.com/page",
			wantOrigin:  "http://example.com",
			wantReferer: "http://example.com/page",
		},
		{
			name:        "port mismatch is kept",
			origin:      "http://example.com:8080",
			referer:     "http://example.com:8080/page",
			wantOrigin:  "http://example.com:8080",
			wantReferer: "http://example.com:8080/page",
		},
		{
			name:       "null origin is kept",
			origin:     "null",
			wantOrigin: "null",
		},
		{
			name:        "invalid referer is kept",
			referer:     "://bad",
			wantReferer: "://bad",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream, received, _ := newUpstream(t)
			mid := mustProxyMiddleware(t, upstream.URL)
			wantOrigin := strings.ReplaceAll(tt.wantOrigin, upstreamOrigin, upstream.URL)
			wantReferer := strings.ReplaceAll(tt.wantReferer, upstreamOrigin, upstream.URL)

			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/items", nil)
			if tt.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			if tt.referer != "" {
				r.Header.Set("Referer", tt.referer)
			}
			mid(w, r, &middleware.Context{})

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
			}
			got := <-received
			assertHeader(t, got.header, "Origin", wantOrigin)
			assertHeader(t, got.header, "Referer", wantReferer)
		})
	}
}

// assertHeader treats an empty want as "header must be absent".
func assertHeader(t *testing.T, header http.Header, key, want string) {
	t.Helper()
	values, ok := header[key]
	if want == "" {
		if ok {
			t.Errorf("%s = %q, want absent", key, values)
		}
		return
	}
	if got := header.Get(key); got != want {
		t.Errorf("%s = %q, want %q", key, got, want)
	}
}

// serveProxy runs the proxy middleware behind a real server, so 1xx responses
// and header copying behave as in production.
func serveProxy(t *testing.T, upstreamURL string, headerMids ...middleware.Middleware) *httptest.Server {
	t.Helper()
	mid, err := getProxyMiddleware([2]string{`^/api(/.*)`, upstreamURL + "$1"}, headerMids)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := 0
		mid(w, r, &middleware.Context{Status: &status})
	}))
	t.Cleanup(front.Close)
	return front
}

func mustHeaderMiddleware(t *testing.T, set bool, match, name, value string) middleware.Middleware {
	t.Helper()
	arg := [3]string{match, name, value}
	var mid middleware.Middleware
	var err error
	if set {
		mid, err = getHeaderSetMiddleware(arg)
	} else {
		mid, err = getHeaderAddMiddleware(arg)
	}
	if err != nil {
		t.Fatal(err)
	}
	return mid
}

func TestProxy_ResponseHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/early-hints" {
			w.Header().Set("Link", "</style.css>; rel=preload")
			w.WriteHeader(http.StatusEarlyHints)
			w.Header().Del("Link")
		}
		w.Header().Set("X-Set", "upstream")
		w.Header().Set("X-Add", "upstream")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	front := serveProxy(t, upstream.URL,
		mustHeaderMiddleware(t, true, `^/api/`, "X-Set", "proxy"),
		mustHeaderMiddleware(t, true, `^/api/`, "X-New", "proxy"),
		mustHeaderMiddleware(t, false, `^/api/`, "X-Add", "proxy"),
		mustHeaderMiddleware(t, true, `^/api/other`, "X-Unmatched", "proxy"),
	)

	tests := []struct {
		name string
		path string
	}{
		{"final response", "/api/items"},
		{"after 1xx response", "/api/early-hints"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := http.Get(front.URL + tt.path)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
			}
			assertHeaderValues(t, resp.Header, "X-Set", "proxy")
			assertHeaderValues(t, resp.Header, "X-New", "proxy")
			assertHeaderValues(t, resp.Header, "X-Add", "upstream", "proxy")
			assertHeaderValues(t, resp.Header, "X-Unmatched")
		})
	}
}

func TestProxy_ResponseHeadersOnUpstreamError(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	upstreamURL := upstream.URL
	upstream.Close()

	front := serveProxy(t, upstreamURL, mustHeaderMiddleware(t, true, `^/api/`, "X-Set", "proxy"))

	resp, err := http.Get(front.URL + "/api/items")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusBadGateway)
	}
	assertHeaderValues(t, resp.Header, "X-Set", "proxy")
}

func assertHeaderValues(t *testing.T, header http.Header, key string, want ...string) {
	t.Helper()
	got := header.Values(key)
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", key, got, want)
	}
}
