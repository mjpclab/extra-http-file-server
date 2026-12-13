package middleware

import (
	"mjpclab.dev/ghfs/src/middleware"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRedirect(t *testing.T) {
	mid, err := getRedirectMiddleware([3]string{`\?goto=(.*)`, "$1", "307"})
	if err != nil {
		t.FailNow()
	}

	var w *httptest.ResponseRecorder
	var r *http.Request
	var result middleware.ProcessResult
	var location string

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/abc", nil)
	result = mid(w, r, &middleware.Context{})
	if result != middleware.GoNext {
		t.Error(result)
	}
	if w.Code != 200 {
		t.Error(w.Code)
	}
	location = w.Header().Get("Location")
	if location != "" {
		t.Error(location)
	}

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/abc?goto=/", nil)
	result = mid(w, r, &middleware.Context{})
	if result != middleware.Outputted {
		t.Error(result)
	}
	if w.Code != 307 {
		t.Error(w.Code)
	}
	location = w.Header().Get("Location")
	if location != "/" {
		t.Error(location)
	}

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/abc?goto=http://www.example.com/", nil)
	result = mid(w, r, &middleware.Context{})
	if result != middleware.Outputted {
		t.Error(result)
	}
	if w.Code != 307 {
		t.Error(w.Code)
	}
	location = w.Header().Get("Location")
	if location != "http://www.example.com/" {
		t.Error(location)
	}
}

func TestRedirect_Prefix(t *testing.T) {
	tests := []struct {
		name         string
		prefixPath   string // request path seen by client
		vhostPath    string // request path with prefix stripped by ghfs
		target       string
		wantLocation string
	}{
		{"absolute path", "/pre/sub/abc", "/sub/abc", "/foo", "/pre/foo"},
		{"relative path", "/pre/sub/abc", "/sub/abc", "foo", "/pre/sub/foo"},
		{"parent relative path", "/pre/sub/abc", "/sub/abc", "../foo", "/pre/foo"},
		{"query only", "/pre/sub/abc", "/sub/abc", "?x=1", "/pre/sub/abc?x=1"},
		{"request is prefix itself", "/pre", "/", "/foo", "/pre/foo"},
		{"request is prefix dir", "/pre/", "/", "foo", "/pre/foo"},
		{"external url", "/pre/sub/abc", "/sub/abc", "http://www.example.com/foo", "http://www.example.com/foo"},
		{"no prefix relative path", "/sub/abc", "/sub/abc", "foo", "/sub/foo"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mid, err := getRedirectMiddleware([3]string{"^/", tt.target, "302"})
			if err != nil {
				t.Fatal(err)
			}

			r := httptest.NewRequest(http.MethodGet, tt.prefixPath, nil)
			// mimic ghfs pathTransformHandler
			r.URL.RawPath = tt.prefixPath
			r.URL.Path = tt.vhostPath
			context := &middleware.Context{PrefixReqPath: tt.prefixPath, VhostReqPath: tt.vhostPath}
			w := httptest.NewRecorder()
			result := mid(w, r, context)

			if result != middleware.Outputted {
				t.Errorf("result = %v, want Outputted", result)
			}
			if w.Code != http.StatusFound {
				t.Errorf("status = %d, want %d", w.Code, http.StatusFound)
			}
			if got := w.Header().Get("Location"); got != tt.wantLocation {
				t.Errorf("Location = %q, want %q", got, tt.wantLocation)
			}
		})
	}
}
