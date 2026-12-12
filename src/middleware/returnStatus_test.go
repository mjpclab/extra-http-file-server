package middleware

import (
	"mjpclab.dev/ghfs/src/middleware"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestReturnStatus(t *testing.T) {
	status := 0
	mid, err := getReturnStatusMiddleware([2]string{`/doc`, "404"}, nil)
	if err != nil {
		t.FailNow()
	}

	var w *httptest.ResponseRecorder
	var r *http.Request
	var result middleware.ProcessResult

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/abc", nil)
	result = mid(w, r, &middleware.Context{Status: &status})
	if result != middleware.GoNext {
		t.Error(result)
	}
	if w.Code != 200 {
		t.Error(w.Code)
	}

	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/doc", nil)
	result = mid(w, r, &middleware.Context{Status: &status})
	if result != middleware.Outputted {
		t.Error(result)
	}
	if w.Code != 404 {
		t.Error(w.Code)
	}
}

func TestReturnStatus_StatusCodeValidation(t *testing.T) {
	tests := []struct {
		code    string
		wantErr bool
	}{
		{"200", false},
		{"204", false},
		{"404", false},
		{"599", false},
		{"abc", true},
		{"", true},
		{"-1", true},
		{"0", true},
		{"99", true},
		{"100", true},
		{"101", true},
		{"199", true},
		{"600", true},
		{"999", true},
		{"1000", true},
	}

	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			mid, err := getReturnStatusMiddleware([2]string{`/doc`, tt.code}, nil)
			if tt.wantErr {
				if err == nil {
					t.Errorf("code %q: want error, got nil", tt.code)
				}
				if mid != nil {
					t.Errorf("code %q: want nil middleware on error", tt.code)
				}
				return
			}
			if err != nil {
				t.Fatalf("code %q: unexpected error: %v", tt.code, err)
			}
			status := 0
			w := httptest.NewRecorder()
			mid(w, httptest.NewRequest(http.MethodGet, "/doc", nil), &middleware.Context{Status: &status})
			if got := strconv.Itoa(w.Code); got != tt.code {
				t.Errorf("status = %s, want %s", got, tt.code)
			}
		})
	}
}
