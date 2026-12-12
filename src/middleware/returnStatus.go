package middleware

import (
	"fmt"
	"mjpclab.dev/ghfs/src/middleware"
	"net/http"
	"regexp"
	"strconv"
)

// 1xx are informational and Go sends 200 after them, so only final codes are allowed.
const (
	minReturnStatus = 200
	maxReturnStatus = 599
)

func getReturnStatusMiddleware(arg [2]string, outputMids []middleware.Middleware) (middleware.Middleware, error) {
	var err error
	var reMatch *regexp.Regexp
	var code int

	reMatch, err = regexp.Compile(arg[0])
	if err != nil {
		return nil, err
	}
	code, err = strconv.Atoi(arg[1])
	if err != nil {
		return nil, err
	}
	if code < minReturnStatus || code > maxReturnStatus {
		return nil, fmt.Errorf("status code %d out of range %d-%d: %w", code, minReturnStatus, maxReturnStatus, errInvalidParamValue)
	}

	return func(w http.ResponseWriter, r *http.Request, context *middleware.Context) (result middleware.ProcessResult) {
		requestURI := r.URL.RequestURI() // request uri without prefix path
		if !reMatch.MatchString(requestURI) {
			return middleware.GoNext
		}

		result = middleware.Outputted
		*context.Status = code
		for i := range outputMids {
			midResult := outputMids[i](w, r, context)
			if midResult == middleware.Outputted {
				return
			} else if midResult == middleware.SkipRests {
				break
			}
		}

		w.WriteHeader(code)
		return
	}, nil
}
