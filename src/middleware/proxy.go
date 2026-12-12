package middleware

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"

	"mjpclab.dev/ehfs/src/util"
	"mjpclab.dev/ghfs/src/middleware"
)

func inferScheme(r *http.Request) string {
	if len(r.URL.Scheme) > 0 {
		return r.URL.Scheme
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

func isSameOrigin(u *url.URL, r *http.Request) bool {
	return strings.EqualFold(u.Scheme, inferScheme(r)) && strings.EqualFold(u.Host, r.Host)
}

// rewriteOriginReferer maps Origin and Referer of the proxy itself to the target,
// so cross-site values are kept and still rejected by upstream checks.
func rewriteOriginReferer(header http.Header, r *http.Request, target *url.URL) {
	if origin, err := url.Parse(header.Get("Origin")); err == nil && isSameOrigin(origin, r) {
		header.Set("Origin", target.Scheme+"://"+target.Host)
	}
	if referer, err := url.Parse(header.Get("Referer")); err == nil && isSameOrigin(referer, r) {
		referer.Scheme = target.Scheme
		referer.Host = target.Host
		header.Set("Referer", referer.String())
	}
}

// headerOnlyWriter adapts a response header map to http.ResponseWriter,
// so header middlewares can modify upstream response headers.
type headerOnlyWriter http.Header

func (h headerOnlyWriter) Header() http.Header       { return http.Header(h) }
func (headerOnlyWriter) Write(b []byte) (int, error) { return len(b), nil }
func (headerOnlyWriter) WriteHeader(int)             {}

func runMiddlewares(headerMids []middleware.Middleware, w http.ResponseWriter, r *http.Request, context *middleware.Context) {
	for i := range headerMids {
		headerMids[i](w, r, context)
	}
}

func getProxyMiddleware(arg [2]string, preOutputMids []middleware.Middleware) (middleware.Middleware, error) {
	var err error
	var reMatch *regexp.Regexp
	var replacement string

	reMatch, err = regexp.Compile(arg[0])
	if err != nil {
		return nil, err
	}
	replacement = arg[1]

	return func(w http.ResponseWriter, r *http.Request, context *middleware.Context) (result middleware.ProcessResult) {
		requestURI := r.URL.RequestURI() // request uri without prefix path
		if !reMatch.MatchString(requestURI) {
			return middleware.GoNext
		}

		result = middleware.Outputted

		targetUrl, err := util.ReplaceUrl(reMatch, requestURI, replacement)
		if err != nil {
			util.LogError(context.Logger, err)
			runMiddlewares(preOutputMids, w, r, context)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		targetUrl = r.URL.ResolveReference(targetUrl)
		if len(targetUrl.Host) == 0 {
			targetUrl.Host = r.Host
		}
		if util.IsUrlSameAsReq(targetUrl, r) {
			util.LogErrorString(context.Logger, "proxy to self URL")
			runMiddlewares(preOutputMids, w, r, context)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		if len(targetUrl.Scheme) == 0 {
			targetUrl.Scheme = inferScheme(r)
		}

		// Clone keeps body length and context, so bodies are forwarded
		// and upstream requests are canceled with the client.
		outReq := r.Clone(r.Context())
		outReq.URL = targetUrl
		outReq.Host = targetUrl.Host
		outReq.RequestURI = ""
		outReq.Header.Set("Host", targetUrl.Host)
		rewriteOriginReferer(outReq.Header, r, targetUrl)

		// Apply header middlewares to the upstream response rather than to w
		// beforehand: ReverseProxy adds upstream headers on top of w's and
		// clears w's headers after a 1xx response.
		proxy := &httputil.ReverseProxy{
			Rewrite: func(*httputil.ProxyRequest) {},
			ModifyResponse: func(res *http.Response) error {
				runMiddlewares(preOutputMids, headerOnlyWriter(res.Header), r, context)
				return nil
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				util.LogError(context.Logger, err)
				runMiddlewares(preOutputMids, w, r, context)
				w.WriteHeader(http.StatusBadGateway)
			},
		}
		proxy.ServeHTTP(w, outReq)
		go util.LogAccess(context.Logger, "proxy request to "+outReq.URL.String())
		return
	}, nil
}
