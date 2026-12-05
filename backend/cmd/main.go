package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"backend/internal/handler"
)

// staticDir 是前端构建产物的目录，若不存在则跳过静态资源托管。
const staticDir = "../frontend/dist"

func main() {
	mux := http.NewServeMux()

	// ---- API 路由 ----
	mux.HandleFunc("/api/hello", handler.HelloHandler)

	// 后续模块将在此注册路由，例如：
	// mux.HandleFunc("/api/auth/login", handler.LoginHandler)
	// mux.HandleFunc("/api/articles", handler.ArticleListHandler)
	// mux.HandleFunc("/api/tags", handler.TagListHandler)
	// mux.HandleFunc("/api/articles/{id}/comments", handler.CommentHandler)

	// ---- 前端静态资源 ----
	if info, err := os.Stat(staticDir); err == nil && info.IsDir() {
		fileServer := http.FileServer(http.Dir(staticDir))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			// SPA 回退：非文件请求一律返回 index.html，交给 vue-router 处理
			fullPath := staticDir + r.URL.Path
			if _, err := os.Stat(fullPath); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/") {
				http.NotFound(w, r)
				return
			}
			http.ServeFile(w, r, staticDir+"/index.html")
		})
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprintln(w, "ai-blog-v2 backend running. Frontend dist not found.")
		})
	}

	addr := ":8080"
	log.Printf("[ai-blog-v2] server listening on %s", addr)
	if err := http.ListenAndServe(addr, withMiddleware(mux)); err != nil {
		log.Fatalf("server exited: %v", err)
	}
}

// withMiddleware 为所有请求统一附加 CORS 与访问日志。
func withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		log.Printf("%s %s from %s", r.Method, r.URL.Path, r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}
