package middleware

import (
	"mjpclab.dev/ghfs/src/middleware"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRewrite(t *testing.T) {
	mid, err := getRewriteMiddleware([2]string{`^/doc(/.*)?`, "/api$1"}, middleware.SkipRests)
	if err != nil {
		t.FailNow()
	}

	var w *httptest.ResponseRecorder
	var r *http.Request
	var result middleware.ProcessResult

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/abc", nil)
	result = mid(w, r, &middleware.Context{})
	if result != middleware.GoNext {
		t.Error(result)
	}
	if w.Code != 200 {
		t.Error(w.Code)
	}
	if r.URL.Path != "/abc" {
		t.Error(r.URL.Path)
	}

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/doc", nil)
	result = mid(w, r, &middleware.Context{})
	if result != middleware.SkipRests {
		t.Error(result)
	}
	if w.Code != 200 {
		t.Error(w.Code)
	}
	if r.URL.Path != "/api" {
		t.Error(r.URL.Path)
	}

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/doc/net/http", nil)
	r.URL.RawPath = "/foo/bar/doc/net/http"
	result = mid(w, r, &middleware.Context{})
	if result != middleware.SkipRests {
		t.Error(result)
	}
	if w.Code != 200 {
		t.Error(w.Code)
	}
	if r.URL.Path != "/api/net/http" {
		t.Error(r.URL.Path)
	}
	if r.URL.RawPath != "/foo/bar/api/net/http" {
		t.Error(r.URL.RawPath)
	}

}

func TestRewrite_Prefix(t *testing.T) {
	tests := []struct {
		name        string
		rawPath     string // request path seen by client
		path        string // request path with prefix stripped by ghfs
		rules       [][2]string
		wantPath    string
		wantRawPath string
	}{
		{"sub path", "/pre/doc", "/doc", [][2]string{{"^/doc", "/api"}}, "/api", "/pre/api"},
		{"prefix dir", "/pre/", "/", [][2]string{{"^/$", "/api/"}}, "/api/", "/pre/api/"},
		{"prefix itself", "/pre", "/", [][2]string{{"^/$", "/api/"}}, "/api/", "/pre/api/"},
		{"no prefix", "/doc", "/doc", [][2]string{{"^/doc", "/api"}}, "/api", "/api"},
		{
			"chained rules", "/pre", "/", [][2]string{{"^/$", "/doc"}, {"^/doc", "/api"}},
			"/api", "/pre/api",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, tt.rawPath, nil)
			// mimic ghfs pathTransformHandler
			r.URL.RawPath = tt.rawPath
			r.URL.Path = tt.path

			for _, rule := range tt.rules {
				mid, err := getRewriteMiddleware(rule, middleware.GoNext)
				if err != nil {
					t.Fatal(err)
				}
				if result := mid(httptest.NewRecorder(), r, &middleware.Context{}); result != middleware.GoNext {
					t.Errorf("rule %v: result = %v, want GoNext", rule, result)
				}
			}

			if r.URL.Path != tt.wantPath {
				t.Errorf("Path = %q, want %q", r.URL.Path, tt.wantPath)
			}
			if r.URL.RawPath != tt.wantRawPath {
				t.Errorf("RawPath = %q, want %q", r.URL.RawPath, tt.wantRawPath)
			}
		})
	}
}
