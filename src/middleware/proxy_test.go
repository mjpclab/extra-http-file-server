package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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
