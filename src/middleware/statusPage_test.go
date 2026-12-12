package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"mjpclab.dev/ghfs/src/middleware"
)

const (
	statusPageContent   = "<h1>forbidden</h1>"
	statusPageGzContent = "gzipped-forbidden"
)

func writeStatusPage(t *testing.T, withGz bool) string {
	t.Helper()
	dir := t.TempDir()
	page := filepath.Join(dir, "403.html")
	if err := os.WriteFile(page, []byte(statusPageContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if withGz {
		if err := os.WriteFile(page+".gz", []byte(statusPageGzContent), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return page
}

func isClosed(file *os.File) bool {
	_, err := file.Stat()
	return errors.Is(err, os.ErrClosed)
}

func TestStatusPage(t *testing.T) {
	tests := []struct {
		name         string
		ghfsFile     bool // ghfs has opened the requested file (post stage)
		gzipStatic   bool
		withGz       bool
		acceptGzip   bool
		method       string
		wantBody     string
		wantEncoding string
	}{
		{name: "pre stage plain", method: http.MethodGet, wantBody: statusPageContent},
		{name: "post stage plain", ghfsFile: true, method: http.MethodGet, wantBody: statusPageContent},
		{
			name: "pre stage gzip", gzipStatic: true, withGz: true, acceptGzip: true,
			method: http.MethodGet, wantBody: statusPageGzContent, wantEncoding: "gzip",
		},
		{
			name: "post stage gzip", ghfsFile: true, gzipStatic: true, withGz: true, acceptGzip: true,
			method: http.MethodGet, wantBody: statusPageGzContent, wantEncoding: "gzip",
		},
		{
			name: "gzip not accepted", ghfsFile: true, gzipStatic: true, withGz: true,
			method: http.MethodGet, wantBody: statusPageContent,
		},
		{
			name: "gz file missing", gzipStatic: true, acceptGzip: true,
			method: http.MethodGet, wantBody: statusPageContent,
		},
		{
			name: "head request", ghfsFile: true, gzipStatic: true, withGz: true, acceptGzip: true,
			method: http.MethodHead, wantEncoding: "gzip",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := writeStatusPage(t, tt.withGz)
			mid, err := getStatusPageMiddleware([2]string{"403", page}, tt.gzipStatic)
			if err != nil {
				t.Fatal(err)
			}

			status := http.StatusForbidden
			context := &middleware.Context{Status: &status}
			var ghfsFile *os.File
			if tt.ghfsFile {
				ghfsFile, err = os.Open(page)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { ghfsFile.Close() })
				context.File = &ghfsFile
			}

			w := httptest.NewRecorder()
			r := httptest.NewRequest(tt.method, "/secret", nil)
			if tt.acceptGzip {
				r.Header.Set("Accept-Encoding", "gzip")
			}
			result := mid(w, r, context)

			if result != middleware.Outputted {
				t.Errorf("result = %v, want Outputted", result)
			}
			if w.Code != http.StatusForbidden {
				t.Errorf("status = %d, want %d", w.Code, http.StatusForbidden)
			}
			if got := w.Body.String(); got != tt.wantBody {
				t.Errorf("body = %q, want %q", got, tt.wantBody)
			}
			wantLength := len(statusPageContent)
			if tt.wantEncoding == "gzip" {
				wantLength = len(statusPageGzContent)
			}
			if got := w.Header().Get("Content-Length"); got != strconv.Itoa(wantLength) {
				t.Errorf("Content-Length = %s, want %d", got, wantLength)
			}
			if got := w.Header().Get("Content-Encoding"); got != tt.wantEncoding {
				t.Errorf("Content-Encoding = %q, want %q", got, tt.wantEncoding)
			}

			// In post stage ghfs closes *context.File itself; otherwise the middleware must.
			finalFile := *context.File
			if tt.ghfsFile {
				if isClosed(finalFile) {
					t.Error("file handed back to ghfs is closed")
				}
				finalFile.Close()
			} else if !isClosed(finalFile) {
				t.Error("file opened by middleware is left open")
			}
		})
	}
}

func TestStatusPage_OtherStatus(t *testing.T) {
	mid, err := getStatusPageMiddleware([2]string{"403", writeStatusPage(t, false)}, false)
	if err != nil {
		t.Fatal(err)
	}

	status := http.StatusNotFound
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/missing", nil)
	result := mid(w, r, &middleware.Context{Status: &status})

	if result != middleware.GoNext {
		t.Errorf("result = %v, want GoNext", result)
	}
	if w.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", w.Body.String())
	}
}
