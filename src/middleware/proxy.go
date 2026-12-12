package middleware

import (
	"mjpclab.dev/ehfs/src/util"
	"mjpclab.dev/ghfs/src/middleware"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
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

func getProxyMiddleware(arg [2]string, preOutputMids []middleware.Middleware) (middleware.Middleware, error) {
	var err error
	var reMatch *regexp.Regexp
	var replacement string

	reMatch, err = regexp.Compile(arg[0])
	if err != nil {
		return nil, err
	}
	replacement = arg[1]

	proxy := &httputil.ReverseProxy{
		Rewrite: func(proxyReq *httputil.ProxyRequest) {},
	}

	return func(w http.ResponseWriter, r *http.Request, context *middleware.Context) (result middleware.ProcessResult) {
		requestURI := r.URL.RequestURI() // request uri without prefix path
		if !reMatch.MatchString(requestURI) {
			return middleware.GoNext
		}

		result = middleware.Outputted
		for i := range preOutputMids {
			preOutputMids[i](w, r, context)
		}

		targetUrl, err := util.ReplaceUrl(reMatch, requestURI, replacement)
		if err != nil {
			util.LogError(context.Logger, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		targetUrl = r.URL.ResolveReference(targetUrl)
		if len(targetUrl.Host) == 0 {
			targetUrl.Host = r.Host
		}
		if util.IsUrlSameAsReq(targetUrl, r) {
			util.LogErrorString(context.Logger, "proxy to self URL")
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
		proxy.ServeHTTP(w, outReq)
		go util.LogAccess(context.Logger, "proxy request to "+outReq.URL.String())
		return
	}, nil
}
