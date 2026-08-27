package main

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"zexpense/internal/env"
	"zexpense/internal/token"
	"zexpense/internal/web"
)

type route struct {
	prefix string
	proxy  *httputil.ReverseProxy
}

func main() {
	routes := []route{
		newRoute("/api/auth/", env.Get("AUTH_URL", "http://localhost:8081")),
		newRoute("/api/transactions", env.Get("LEDGER_URL", "http://localhost:8082")),
		newRoute("/api/categories", env.Get("CATEGORY_URL", "http://localhost:8083")),
		newRoute("/api/imports", env.Get("IMPORT_URL", "http://localhost:8084")),
		newRoute("/api/reports", env.Get("REPORT_URL", "http://localhost:8085")),
	}
	secret := env.Get("JWT_SECRET", "dev-only-change-this-secret-32chars")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { web.JSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/auth/") {
			raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			userID, err := token.Verify(secret, raw)
			if err != nil {
				web.Error(w, 401, "valid bearer token required")
				return
			}
			r.Header.Set("X-User-ID", userID)
		}
		for _, route := range routes {
			if strings.HasPrefix(r.URL.Path, route.prefix) {
				r.URL.Path = strings.TrimPrefix(r.URL.Path, "/api")
				route.proxy.ServeHTTP(w, r)
				return
			}
		}
		web.Error(w, 404, "route not found")
	})
	log.Println("gateway listening on :8080")
	log.Fatal(web.Serve(":8080", mux))
}

func newRoute(prefix, target string) route {
	u, err := url.Parse(target)
	if err != nil {
		log.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Printf("upstream: %v", err)
		web.Error(w, 502, "service unavailable")
	}
	return route{prefix: prefix, proxy: proxy}
}
