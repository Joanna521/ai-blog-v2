package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const (
	defaultAddr       = ":8080"
	addrEnvKey        = "ADDR"
	staticDirEnvKey   = "STATIC_DIR"
	defaultStaticDir  = "../frontend/dist"
	indexFileName     = "index.html"
	allowOriginEnvKey = "ALLOW_ORIGIN"

	readHeaderTimeout = 10 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 10 * time.Second

	serviceName    = "ai-blog-v2"
	serviceVersion = "2.0.0"
)

var startTime = time.Now()

func main() {
	addr := strings.TrimSpace(os.Getenv(addrEnvKey))
	if addr == "" {
		addr = defaultAddr
	}

	rootHandler := chain(newRouter(), corsMiddleware, loggingMiddleware, recoveryMiddleware)

	server := &http.Server{
		Addr:              addr,
		Handler:           rootHandler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	go func() {
		log.Printf("[%s] http server listening on %s", serviceName, addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[%s] server exited with error: %v", serviceName, err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	log.Printf("[%s] received signal %s, starting graceful shutdown", serviceName, sig.String())

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("[%s] graceful shutdown failed: %v", serviceName, err)
		if cerr := server.Close(); cerr != nil {
			log.Printf("[%s] force close failed: %v", serviceName, cerr)
		}
	}
	log.Printf("[%s] server stopped", serviceName)
}

// newRouter 组装全部 HTTP 路由。
// 后续 internal/handler、internal/service、internal/dao 生成后，
// 只需在「业务路由」区域追加注册即可，其它代码无需改动。
func newRouter() http.Handler {
	mux := http.NewServeMux()

	// 基础路由
	mux.HandleFunc("/api/health", healthHandler)
	mux.HandleFunc("/api/info", infoHandler)

	// 业务路由（占位，待 handler 层生成后替换为真实处理函数）
	// mux.HandleFunc("/api/posts", handler.ListPosts)
	// mux.HandleFunc("/api/posts/", handler.GetPostByID)
	// mux.HandleFunc("/api/categories", handler.ListCategories)
	// mux.HandleFunc("/api/auth/login", handler.Login)

	// 其余请求交给前端 SPA
	mux.Handle("/", spaHandler())

	return mux
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
	})
}

func infoHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":      serviceName,
		"version":   serviceVersion,
		"goVersion": runtime.Version(),
		"startedAt": startTime.Format(time.RFC3339),
		"uptime":    time.Since(startTime).String(),
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		log.Printf("[%s] encode response failed: %v", serviceName, err)
	}
}

func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		if mws[i] == nil {
			continue
		}
		h = mws[i](h)
	}
	return h
}

func corsMiddleware(next http.Handler) http.Handler {
	origin := strings.TrimSpace(os.Getenv(allowOriginEnvKey))
	if origin == "" {
		origin = "*"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	size   int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
		s.ResponseWriter.WriteHeader(code)
	}
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.size += n
	return n, err
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		log.Printf("[%s] %s %s -> %d %dB %s", serviceName, r.Method, r.URL.RequestURI(), rec.status, rec.size, time.Since(start))
	})
}

func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				buf := make([]byte, 4096)
				n := runtime.Stack(buf, false)
				log.Printf("[%s] panic recovered: %v\n%s", serviceName, rec, string(buf[:n]))
				writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "internal server error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func staticDir() string {
	dir := strings.TrimSpace(os.Getenv(staticDirEnvKey))
	if dir == "" {
		dir = defaultStaticDir
	}
	if dir == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		log.Printf("[%s] static dir %s not available, serving placeholder page", serviceName, abs)
		return ""
	}
	return abs
}

const placeholderHTML = "<!DOCTYPE html><html lang='zh-CN'><head><meta charset='utf-8' />" +
	"<meta name='viewport' content='width=device-width, initial-scale=1' />" +
	"<title>" + serviceName + "</title></head>" +
	"<body style='font-family: system-ui, sans-serif; padding: 40px; line-height: 1.7;'>" +
	"<h1>" + serviceName + " backend is running</h1>" +
	"<p>未找到前端静态资源目录，请先构建 frontend 或设置 STATIC_DIR 环境变量。</p>" +
	"<p>健康检查：<a href='/api/health'>/api/health</a></p>" +
	"</body></html>"

func spaHandler() http.Handler {
	dir := staticDir()
	if dir == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]string{"message": "not found"})
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(placeholderHTML))
		})
	}

	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upath := filepath.Clean(r.URL.Path)
		if strings.Contains(upath, "..") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "invalid path"})
			return
		}
		if strings.HasPrefix(upath, "/api/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "not found"})
			return
		}

		target := filepath.Join(dir, filepath.FromSlash(upath))
		if st, err := os.Stat(target); err == nil && !st.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}

		index := filepath.Join(dir, indexFileName)
		if _, err := os.Stat(index); err == nil {
			http.ServeFile(w, r, index)
			return
		}
		fs.ServeHTTP(w, r)
	})
}
