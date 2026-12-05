// Package router 负责组装整个服务的 HTTP 路由表。
//
// 设计要点：
//  1. /api/v1/* 下的请求交给 internal/handler，统一返回 JSON；
//  2. 其余请求交给前端构建产物，未命中静态文件时回退到 index.html（SPA fallback）；
//  3. 路由集中声明，便于后续按模块拆分与扩展。
//
// 依赖 Go 1.22+ ServeMux 的方法匹配与路径通配能力（形如 "GET /api/v1/articles/{id}"）。
package router

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"backend/internal/handler"
)

const (
	// APIPrefix 是所有业务接口的统一前缀。
	APIPrefix = "/api/v1"

	// staticDirEnvKey / defaultStaticDir 与 cmd/main.go 中的约定保持一致。
	staticDirEnvKey  = "STATIC_DIR"
	defaultStaticDir = "../frontend/dist"
	indexFileName    = "index.html"
)

// 健康检查
const (
	HealthPath = APIPrefix + "/health"
)

// 文章
const (
	ArticleListPath    = APIPrefix + "/articles"
	ArticleDetailPath  = APIPrefix + "/articles/{id}"
	ArticlePublishPath = APIPrefix + "/articles/{id}/publish"
	ArticleSearchPath  = APIPrefix + "/articles/search"
)

// 分类
const (
	CategoryListPath   = APIPrefix + "/categories"
	CategoryDetailPath = APIPrefix + "/categories/{id}"
)

// 标签
const (
	TagListPath   = APIPrefix + "/tags"
	TagDetailPath = APIPrefix + "/tags/{id}"
)

// 评论
const (
	CommentListPath   = APIPrefix + "/articles/{id}/comments"
	CommentDetailPath = APIPrefix + "/comments/{id}"
)

// 认证
const (
	LoginPath    = APIPrefix + "/auth/login"
	RegisterPath = APIPrefix + "/auth/register"
	LogoutPath   = APIPrefix + "/auth/logout"
	ProfilePath  = APIPrefix + "/auth/profile"
)

// 用户
const (
	UserListPath   = APIPrefix + "/users"
	UserDetailPath = APIPrefix + "/users/{id}"
)

// 上传
const (
	UploadPath = APIPrefix + "/upload"
)

// Router 封装 *http.ServeMux 与前端静态资源目录。
type Router struct {
	mux       *http.ServeMux
	staticDir string
}

// New 创建并装配路由表。
func New() *Router {
	r := &Router{
		mux:       http.NewServeMux(),
		staticDir: resolveStaticDir(),
	}

	r.registerHealth()
	r.registerArticle()
	r.registerCategory()
	r.registerTag()
	r.registerComment()
	r.registerAuth()
	r.registerUser()
	r.registerUpload()
	r.registerAPIFallback()
	r.registerStatic()

	log.Printf("[router] routes assembled, static dir = %s", r.staticDir)
	return r
}

// NewHandler 返回可直接交给 http.Server 的 handler。
func NewHandler() http.Handler {
	return New()
}

// ServeHTTP 实现 http.Handler 接口。
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mux.ServeHTTP(w, req)
}

// Mux 暴露内部 ServeMux，便于单元测试或追加额外中间件。
func (r *Router) Mux() *http.ServeMux {
	return r.mux
}

// StaticDir 返回当前使用的静态资源目录（绝对路径）。
func (r *Router) StaticDir() string {
	return r.staticDir
}

// handle 注册一条带方法约束的路由；handler 为 nil 时跳过并打印告警，
// 避免因为某个模块尚未实现而导致整个服务启动失败。
func (r *Router) handle(method, pattern string, h http.HandlerFunc) {
	if h == nil {
		log.Printf("[router] skip unimplemented handler: %s %s", method, pattern)
		return
	}
	r.mux.HandleFunc(method+" "+pattern, h)
}

func (r *Router) registerHealth() {
	r.handle(http.MethodGet, HealthPath, handler.HealthCheck)
}

func (r *Router) registerArticle() {
	r.handle(http.MethodGet, ArticleListPath, handler.ArticleList)
	r.handle(http.MethodPost, ArticleListPath, handler.ArticleCreate)
	r.handle(http.MethodGet, ArticleSearchPath, handler.ArticleSearch)
	r.handle(http.MethodGet, ArticleDetailPath, handler.ArticleDetail)
	r.handle(http.MethodPut, ArticleDetailPath, handler.ArticleUpdate)
	r.handle(http.MethodDelete, ArticleDetailPath, handler.ArticleDelete)
	r.handle(http.MethodPost, ArticlePublishPath, handler.ArticlePublish)
}

func (r *Router) registerCategory() {
	r.handle(http.MethodGet, CategoryListPath, handler.CategoryList)
	r.handle(http.MethodPost, CategoryListPath, handler.CategoryCreate)
	r.handle(http.MethodGet, CategoryDetailPath, handler.CategoryDetail)
	r.handle(http.MethodPut, CategoryDetailPath, handler.CategoryUpdate)
	r.handle(http.MethodDelete, CategoryDetailPath, handler.CategoryDelete)
}

func (r *Router) registerTag() {
	r.handle(http.MethodGet, TagListPath, handler.TagList)
	r.handle(http.MethodPost, TagListPath, handler.TagCreate)
	r.handle(http.MethodGet, TagDetailPath, handler.TagDetail)
	r.handle(http.MethodDelete, TagDetailPath, handler.TagDelete)
}

func (r *Router) registerComment() {
	r.handle(http.MethodGet, CommentListPath, handler.CommentList)
	r.handle(http.MethodPost, CommentListPath, handler.CommentCreate)
	r.handle(http.MethodDelete, CommentDetailPath, handler.CommentDelete)
}

func (r *Router) registerAuth() {
	r.handle(http.MethodPost, LoginPath, handler.Login)
	r.handle(http.MethodPost, RegisterPath, handler.Register)
	r.handle(http.MethodPost, LogoutPath, handler.Logout)
	r.handle(http.MethodGet, ProfilePath, handler.CurrentUser)
}

func (r *Router) registerUser() {
	r.handle(http.MethodGet, UserListPath, handler.UserList)
	r.handle(http.MethodGet, UserDetailPath, handler.UserDetail)
	r.handle(http.MethodPut, UserDetailPath, handler.UserUpdate)
}

func (r *Router) registerUpload() {
	r.handle(http.MethodPost, UploadPath, handler.UploadImage)
}

// registerAPIFallback 让未命中的 /api/v1/* 返回 JSON 404，
// 而不是落到前端 SPA 页面（否则前端会拿到一段 HTML，排查困难）。
func (r *Router) registerAPIFallback() {
	r.mux.HandleFunc(APIPrefix+"/", apiNotFound)
}

func apiNotFound(w http.ResponseWriter, req *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]any{
		"code":    http.StatusNotFound,
		"message": "接口不存在: " + req.URL.Path,
		"data":    nil,
	})
}

// registerStatic 注册前端静态资源与 SPA fallback。
func (r *Router) registerStatic() {
	r.mux.HandleFunc("/", r.serveStatic)
}

func (r *Router) serveStatic(w http.ResponseWriter, req *http.Request) {
	if r.staticDir == "" {
		http.NotFound(w, req)
		return
	}

	root := filepath.Clean(r.staticDir)
	upath := req.URL.Path
	if upath == "" || upath == "/" {
		upath = "/" + indexFileName
	}

	target := filepath.Join(root, filepath.Clean(upath))

	// 防目录穿越
	if target != root && !strings.HasPrefix(target, root+string(os.PathSeparator)) {
		http.NotFound(w, req)
		return
	}

	if st, err := os.Stat(target); err == nil && !st.IsDir() {
		serveStaticFile(w, req, target, st)
		return
	}

	// SPA fallback：前端路由（如 /posts/1）由 index.html 接管
	index := filepath.Join(root, indexFileName)
	if st, err := os.Stat(index); err == nil && !st.IsDir() {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, req, index)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("frontend dist not found, please build frontend first"))
}

func serveStaticFile(w http.ResponseWriter, req *http.Request, path string, st os.FileInfo) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".html":
		w.Header().Set("Cache-Control", "no-cache")
	case ".js", ".css", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".woff", ".woff2", ".ttf":
		w.Header().Set("Cache-Control", "public, max-age=604800")
	}
	http.ServeFile(w, req, path)
}

// writeJSON 输出统一的 JSON 响应体。
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("[router] write json response failed: %v", err)
	}
}

// WriteJSON 导出给需要在 router 层直接写响应的场景复用。
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	writeJSON(w, status, payload)
}

// resolveStaticDir 读取 STATIC_DIR 环境变量，缺省使用 ../frontend/dist，
// 并尽量转换为绝对路径，避免工作目录变化导致静态资源 404。
func resolveStaticDir() string {
	dir := strings.TrimSpace(os.Getenv(staticDirEnvKey))
	if dir == "" {
		dir = defaultStaticDir
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}
