package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type Handler func(http.ResponseWriter, *http.Request, map[string]string)
type route struct {
	method, pattern string
	seg             []string
	h               Handler
}
type Router struct {
	routes []route
	mw     []func(http.Handler) http.Handler
}

func NewRouter() *Router                                 { return &Router{} }
func (r *Router) Use(mw func(http.Handler) http.Handler) { r.mw = append(r.mw, mw) }

// Add 仿 cube: r.add("GET","/api/v1/runs/{id}",h)；也接受 :id。
func (r *Router) Add(method, pattern string, h Handler) {
	r.routes = append(r.routes, route{method, pattern, split(pattern), h})
}
func (r *Router) Handle(method, pattern string, h func(http.ResponseWriter, *http.Request)) {
	r.Add(method, pattern, func(w http.ResponseWriter, req *http.Request, _ map[string]string) { h(w, req) })
}
func split(p string) []string { return strings.FieldsFunc(p, func(c rune) bool { return c == '/' }) }
func (rt route) match(path string) (map[string]string, bool) {
	seg := split(path)
	if len(seg) != len(rt.seg) {
		return nil, false
	}
	out := map[string]string{}
	for i, s := range rt.seg {
		if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
			out[s[1:len(s)-1]] = seg[i]
		} else if strings.HasPrefix(s, ":") {
			out[s[1:]] = seg[i]
		} else if s != seg[i] {
			return nil, false
		}
	}
	return out, true
}
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	h := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// OPTIONS 预检：与 TS route 的 OPTIONS 204 对齐（ingest/publish 用 *）
		if req.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "content-type, authorization, x-beacon-ingest-token, x-beacon-ingest-kinds, x-beacon-health-token")
			w.WriteHeader(204)
			return
		}
		for _, rt := range r.routes {
			if rt.method != req.Method {
				continue
			}
			if params, ok := rt.match(req.URL.Path); ok {
				ctx := context.WithValue(req.Context(), "params", params)
				rt.h(w, req.WithContext(ctx), params)
				return
			}
		}
		JSON(w, 404, map[string]any{"ok": false, "error": "Not Found"})
	}))
	for i := len(r.mw) - 1; i >= 0; i-- {
		h = r.mw[i](h)
	}
	h.ServeHTTP(w, req)
}
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func CORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "content-type, x-beacon-ingest-token, x-beacon-ingest-kinds")
}
