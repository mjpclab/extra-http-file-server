package middleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"mjpclab.dev/ghfs/src/middleware"
	"mjpclab.dev/ghfs/src/serverLog"
)

const (
	gzipStaticContent   = "body { color: red; }"
	gzipStaticGzContent = "gzipped-css"
)

func TestGzipStatic(t *testing.T) {
	tests := []struct {
		name         string
		gz           string // "", "file", "dir" or "unreadable"
		acceptGzip   bool
		wantEncoding string
		wantLog      bool
	}{
		{name: "gz served", gz: "file", acceptGzip: true, wantEncoding: "gzip"},
		{name: "gzip not accepted", gz: "file"},
		{name: "gz missing", acceptGzip: true},
		{name: "gz is directory", gz: "dir", acceptGzip: true},
		{name: "gz unreadable", gz: "unreadable", acceptGzip: true, wantLog: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.gz == "unreadable" && os.Geteuid() == 0 {
				t.Skip("root can read files regardless of permission")
			}

			dir := t.TempDir()
			path := filepath.Join(dir, "style.css")
			if err := os.WriteFile(path, []byte(gzipStaticContent), 0o644); err != nil {
				t.Fatal(err)
			}
			gzPath := path + ".gz"
			switch tt.gz {
			case "file", "unreadable":
				if err := os.WriteFile(gzPath, []byte(gzipStaticGzContent), 0o644); err != nil {
					t.Fatal(err)
				}
				if tt.gz == "unreadable" {
					if err := os.Chmod(gzPath, 0); err != nil {
						t.Fatal(err)
					}
				}
			case "dir":
				if err := os.Mkdir(gzPath, 0o755); err != nil {
					t.Fatal(err)
				}
			}

			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			info, err := file.Stat()
			if err != nil {
				t.Fatal(err)
			}

			var errLog bytes.Buffer
			logMan := serverLog.NewWriterMan()
			context := &middleware.Context{
				AliasFsPath: path,
				AllowAccess: true,
				File:        &file,
				FileInfo:    &info,
				Logger:      logMan.NewLogger(nil, nil, &errLog),
			}
			t.Cleanup(func() { (*context.File).Close() })

			mid, err := getGzipStaticMiddleware()
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/style.css", nil)
			if tt.acceptGzip {
				r.Header.Set("Accept-Encoding", "gzip")
			}
			result := mid(w, r, context)
			logMan.Close()

			if result != middleware.GoNext {
				t.Errorf("result = %v, want GoNext", result)
			}
			if got := w.Header().Get("Content-Encoding"); got != tt.wantEncoding {
				t.Errorf("Content-Encoding = %q, want %q", got, tt.wantEncoding)
			}

			wantPath, wantContent := path, gzipStaticContent
			if tt.wantEncoding == "gzip" {
				wantPath, wantContent = gzPath, gzipStaticGzContent
				if got := w.Header().Get("Content-Length"); got != strconv.Itoa(len(wantContent)) {
					t.Errorf("Content-Length = %s, want %d", got, len(wantContent))
				}
				if got := (*context.FileInfo).Name(); got != "style.css" {
					t.Errorf("FileInfo name = %q, want style.css", got)
				}
			}
			if context.AliasFsPath != wantPath {
				t.Errorf("AliasFsPath = %q, want %q", context.AliasFsPath, wantPath)
			}
			body := make([]byte, 64)
			n, _ := (*context.File).ReadAt(body, 0)
			if got := string(body[:n]); got != wantContent {
				t.Errorf("file content = %q, want %q", got, wantContent)
			}

			if gotLog := errLog.Len() > 0; gotLog != tt.wantLog {
				t.Errorf("error logged = %v, want %v (log: %q)", gotLog, tt.wantLog, errLog.String())
			}
		})
	}
}
