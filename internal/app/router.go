package app

import (
	"context"
	"net/http"
	"strings"
)

type route struct {
	segments []string
	handler  http.HandlerFunc
}

type Router struct {
	routes map[string][]route
}

func NewRouter() *Router {
	return &Router{
		routes: make(map[string][]route),
	}
}

func (r *Router) GET(path string, handler http.HandlerFunc) {
	r.addRoute("GET", path, handler)
}

func (r *Router) POST(path string, handler http.HandlerFunc) {
	r.addRoute("POST", path, handler)
}

func (r *Router) addRoute(method, path string, handler http.HandlerFunc) {
	r.routes[method] = append(r.routes[method], route{
		segments: splitPath(path),
		handler:  handler,
	})
}

func splitPath(path string) []string {
	p := strings.Trim(path, "/")
	if p == "" {
		return []string{}
	}
	return strings.Split(p, "/")
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	segments := splitPath(req.URL.Path)

	for _, rt := range r.routes[req.Method] {
		if len(rt.segments) != len(segments) {
			continue
		}
		params := make(map[string]string, len(segments))
		match := true
		for i, seg := range rt.segments {
			if strings.HasPrefix(seg, ":") {
				params[seg[1:]] = segments[i]
				continue
			}
			if seg != segments[i] {
				match = false
				break
			}
		}
		if match {
			req = req.WithContext(context.WithValue(req.Context(), paramsKey, params))
			rt.handler(w, req)
			return
		}
	}

	http.NotFound(w, req)
}

type ctxKey struct{}

var paramsKey ctxKey

// pathParam returns a path parameter captured by the router.
func pathParam(r *http.Request, name string) string {
	if params, ok := r.Context().Value(paramsKey).(map[string]string); ok {
		return params[name]
	}
	return ""
}