package router

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"backend/internal/handler"
)

// ---------------------------------------------------------------------------
// 路由注册中心
//
// 设计要点：
//  1. 不依赖第三方路由库，使用自研轻量匹配器，支持 "/api/posts/{id}" 形式的路径参数；
//  2. 默认所有接口都需要登录，只有显式标注 Public() 的路由才允许匿名访问；
//  3. 鉴权通过后会把用户 ID 写入 request context，业务层用 router.UserID(r) 读取；
//  4. 路径参数用 router.Param(r, "id") 读取。
// ---------------------------------------------------------------------------

const (
	// APIPrefix 是所有后端接口的统一前缀，前端 axios 的 baseURL 应对齐它。
	APIPrefix = "/api"

	// defaultJWTSecret 仅在环境变量 JWT_SECRET 未设置时兜底使用，生产环境必须注入随机密钥。
	defaultJWTSecret = "kilnix-ai-blog-v2-dev-secret"

	bearerPrefix      = "Bearer "
	authorizationHead = "Authorization"
	tokenCookieName   = "token"
	tokenQueryName    = "token"
)

// ---------------------------------------------------------------------------
// 请求上下文：路径参数 / 当前登录用户
// ---------------------------------------------------------------------------

type contextKey string

const (
	ctxParamsKey contextKey = "router.params"
	ctxUserIDKey contextKey = "router.user_id"
)

func withParams(ctx context.Context, params map[string]string) context.Context {
	return context.WithValue(ctx, ctxParamsKey, params)
}

// Param 读取路径参数，例如路由 "/api/posts/{id}" 中的 id。
func Param(r *http.Request, name string) string {
	params, ok := r.Context().Value(ctxParamsKey).(map[string]string)
	if !ok {
		return ""
	}
	return params[name]
}

// UserID 读取由鉴权中间件写入的当前登录用户 ID，未登录时返回 0。
func UserID(r *http.Request) int64 {
	uid, _ := r.Context().Value(ctxUserIDKey).(int64)
	return uid
}

// ---------------------------------------------------------------------------
// 中间件与路由选项
// ---------------------------------------------------------------------------

// Middleware 是标准中间件签名，方便与第三方中间件互操作。
type Middleware func(http.Handler) http.Handler

// RouteOption 用于注册路由时附加额外行为。
type RouteOption func(*route)

// Public 把路由标记为公开接口（无需登录即可访问）。
func Public() RouteOption {
	return func(rt *route) {
		rt.public = true
	}
}

// Recoverer 捕获 panic，避免单个请求异常导致整个进程退出。
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, rec)
				writeJSONError(w, http.StatusInternalServerError, "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------------------
// 路由匹配器
// ---------------------------------------------------------------------------

type segment struct {
	literal string
	name    string // 非空表示这是一个 {param} 占位符
}

type route struct {
	method   string
	segments []segment
	handler  http.Handler
	public   bool
}

// Router 实现 http.Handler，负责路由匹配、鉴权与中间件编排。
type Router struct {
	routes           []*route
	middlewares      []Middleware
	notFound         http.HandlerFunc
	methodNotAllowed http.HandlerFunc
}

// New 创建一个空路由器。
func New() *Router {
	return &Router{
		notFound: func(w http.ResponseWriter, r *http.Request) {
			writeJSONError(w, http.StatusNotFound, "接口不存在: "+r.URL.Path)
		},
		methodNotAllowed: func(w http.ResponseWriter, r *http.Request) {
			writeJSONError(w, http.StatusMethodNotAllowed, "请求方法不被允许: "+r.Method)
		},
	}
}

// Use 追加全局中间件，按注册顺序由外到内执行。
func (mx *Router) Use(mw ...Middleware) *Router {
	mx.middlewares = append(mx.middlewares, mw...)
	return mx
}

// Add 注册一条路由，pattern 支持 {name} 形式的路径参数。
func (mx *Router) Add(method, pattern string, h http.HandlerFunc, opts ...RouteOption) *Router {
	if h == nil {
		panic("router: handler 不能为 nil (" + method + " " + pattern + ")")
	}
	rt := &route{
		method:   strings.ToUpper(method),
		segments: compilePattern(pattern),
		handler:  h,
	}
	for _, opt := range opts {
		opt(rt)
	}
	mx.routes = append(mx.routes, rt)
	return mx
}

// GET 注册 GET 路由。
func (mx *Router) GET(pattern string, h http.HandlerFunc, opts ...RouteOption) *Router {
	return mx.Add(http.MethodGet, pattern, h, opts...)
}

// POST 注册 POST 路由。
func (mx *Router) POST(pattern string, h http.HandlerFunc, opts ...RouteOption) *Router {
	return mx.Add(http.MethodPost, pattern, h, opts...)
}

// PUT 注册 PUT 路由。
func (mx *Router) PUT(pattern string, h http.HandlerFunc, opts ...RouteOption) *Router {
	return mx.Add(http.MethodPut, pattern, h, opts...)
}

// PATCH 注册 PATCH 路由。
func (mx *Router) PATCH(pattern string, h http.HandlerFunc, opts ...RouteOption) *Router {
	return mx.Add(http.MethodPatch, pattern, h, opts...)
}

// DELETE 注册 DELETE 路由。
func (mx *Router) DELETE(pattern string, h http.HandlerFunc, opts ...RouteOption) *Router {
	return mx.Add(http.MethodDelete, pattern, h, opts...)
}

// ServeHTTP 实现 http.Handler。
func (mx *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := splitPath(r.URL.Path)
	method := strings.ToUpper(r.Method)

	var pathMatched bool
	for _, rt := range mx.routes {
		params, ok := rt.match(path)
		if !ok {
			continue
		}
		pathMatched = true

		// HEAD 请求复用 GET 路由。
		if rt.method != method && !(method == http.MethodHead && rt.method == http.MethodGet) {
			continue
		}

		ctx := withParams(r.Context(), params)
		mx.chain(rt).ServeHTTP(w, r.WithContext(ctx))
		return
	}

	if pathMatched {
		mx.methodNotAllowed(w, r)
		return
	}
	mx.notFound(w, r)
}

// chain 组装单条路由的最终处理链：全局中间件 -> 鉴权 -> handler。
func (mx *Router) chain(rt *route) http.Handler {
	var h http.Handler = rt.handler
	if !rt.public {
		h = requireAuth(h)
	}
	for i := len(mx.middlewares) - 1; i >= 0; i-- {
		h = mx.middlewares[i](h)
	}
	return h
}

func (rt *route) match(path []string) (map[string]string, bool) {
	if len(path) != len(rt.segments) {
		return nil, false
	}
	params := make(map[string]string, len(rt.segments))
	for i, seg := range rt.segments {
		got := path[i]
		if seg.name != "" {
			if got == "" {
				return nil, false
			}
			params[seg.name] = got
			continue
		}
		if seg.literal != got {
			return nil, false
		}
	}
	return params, true
}

func compilePattern(pattern string) []segment {
	raw := splitPath(pattern)
	segs := make([]segment, 0, len(raw))
	for _, s := range raw {
		if len(s) > 2 && strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
			segs = append(segs, segment{name: s[1 : len(s)-1]})
			continue
		}
		segs = append(segs, segment{literal: s})
	}
	return segs
}

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// ---------------------------------------------------------------------------
// 鉴权（HS256 JWT，零依赖实现）
// ---------------------------------------------------------------------------

func requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := extractToken(r)
		if token == "" {
			writeJSONError(w, http.StatusUnauthorized, "未登录或访问令牌缺失")
			return
		}
		uid, err := verifyToken(token)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "登录状态无效: "+err.Error())
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserIDKey, uid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func extractToken(r *http.Request) string {
	if h := r.Header.Get(authorizationHead); h != "" {
		if strings.HasPrefix(h, bearerPrefix) {
			return strings.TrimSpace(h[len(bearerPrefix):])
		}
		return strings.TrimSpace(h)
	}
	if q := r.URL.Query().Get(tokenQueryName); q != "" {
		return strings.TrimSpace(q)
	}
	if c, err := r.Cookie(tokenCookieName); err == nil && c.Value != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func jwtSecret() []byte {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		return []byte(s)
	}
	return []byte(defaultJWTSecret)
}

// verifyToken 校验 HS256 签名的 JWT 并返回其中的用户 ID。
func verifyToken(raw string) (int64, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return 0, errors.New("令牌格式错误")
	}

	signing := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, jwtSecret())
	mac.Write([]byte(signing))

	sig, err := base64URLDecode(parts[2])
	if err != nil {
		return 0, errors.New("令牌签名编码错误")
	}
	if !hmac.Equal(mac.Sum(nil), sig) {
		return 0, errors.New("令牌签名校验失败")
	}

	payload, err := base64URLDecode(parts[1])
	if err != nil {
		return 0, errors.New("令牌载荷编码错误")
	}

	var claims struct {
		UserID int64 `json:"user_id"`
		ID     int64 `json:"id"`
		Sub    int64 `json:"sub"`
		Exp    int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return 0, errors.New("令牌载荷解析失败")
	}

	uid := claims.UserID
	if uid == 0 {
		uid = claims.ID
	}
	if uid == 0 {
		uid = claims.Sub
	}
	if uid == 0 {
		return 0, errors.New("令牌缺少用户标识")
	}
	if claims.Exp > 0 && time.Now().Unix() > claims.Exp {
		return 0, errors.New("令牌已过期，请重新登录")
	}
	return uid, nil
}

func base64URLDecode(s string) ([]byte, error) {
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

// ---------------------------------------------------------------------------
// 响应辅助
// ---------------------------------------------------------------------------

func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	body, err := json.Marshal(map[string]interface{}{
		"code":    status,
		"message": message,
	})
	if err != nil {
		return
	}
	_, _ = w.Write(body)
}

// healthHandler 提供自检接口，不依赖任何业务包。
func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	body, _ := json.Marshal(map[string]interface{}{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
	})
	_, _ = w.Write(body)
}

// ---------------------------------------------------------------------------
// 路由表
// ---------------------------------------------------------------------------

// NewRouter 组装 ai-blog-v2 的全部 HTTP 路由。
// main.go 只需 http.ListenAndServe(":8080", router.NewRouter())，
// 跨域与访问日志中间件可在 main 中再包一层。
func NewRouter() http.Handler {
	mx := New()
	mx.Use(Recoverer)

	registerSystemRoutes(mx)
	registerAuthRoutes(mx)
	registerPostRoutes(mx)
	registerTagRoutes(mx)
	registerCategoryRoutes(mx)
	registerCommentRoutes(mx)
	registerUserRoutes(mx)
	registerUploadRoutes(mx)

	return mx
}

// registerSystemRoutes 注册健康检查与脚手架自检接口（公开）。
func registerSystemRoutes(mx *Router) {
	mx.GET("/api/health", healthHandler, Public())
	mx.GET("/api/hello", handler.HelloHandler, Public())
}

// registerAuthRoutes 注册认证相关接口。
func registerAuthRoutes(mx *Router) {
	mx.POST("/api/auth/register", handler.RegisterHandler, Public())
	mx.POST("/api/auth/login", handler.LoginHandler, Public())
	mx.GET("/api/auth/me", handler.CurrentUserHandler)
	mx.POST("/api/auth/logout", handler.LogoutHandler)
}

// registerPostRoutes 注册文章（Markdown 正文）相关接口。
func registerPostRoutes(mx *Router) {
	// 公开读取
	mx.GET("/api/posts", handler.PostListHandler, Public())
	mx.GET("/api/posts/{id}", handler.PostDetailHandler, Public())

	// 需要登录的写操作
	mx.POST("/api/posts", handler.PostCreateHandler)
	mx.PUT("/api/posts/{id}", handler.PostUpdateHandler)
	mx.PATCH("/api/posts/{id}", handler.PostUpdateHandler)
	mx.DELETE("/api/posts/{id}", handler.PostDeleteHandler)
	mx.POST("/api/posts/{id}/publish", handler.PostPublishHandler)
}

// registerTagRoutes 注册标签相关接口。
func registerTagRoutes(mx *Router) {
	mx.GET("/api/tags", handler.TagListHandler, Public())
	mx.POST("/api/tags", handler.TagCreateHandler)
	mx.DELETE("/api/tags/{id}", handler.TagDeleteHandler)
}

// registerCategoryRoutes 注册分类相关接口。
func registerCategoryRoutes(mx *Router) {
	mx.GET("/api/categories", handler.CategoryListHandler, Public())
	mx.POST("/api/categories", handler.CategoryCreateHandler)
	mx.DELETE("/api/categories/{id}", handler.CategoryDeleteHandler)
}

// registerCommentRoutes 注册评论相关接口。
func registerCommentRoutes(mx *Router) {
	mx.GET("/api/comments", handler.CommentListHandler, Public())
	mx.GET("/api/posts/{id}/comments", handler.CommentListHandler, Public())

	mx.POST("/api/comments", handler.CommentCreateHandler)
	mx.PUT("/api/comments/{id}", handler.CommentUpdateHandler)
	mx.DELETE("/api/comments/{id}", handler.CommentDeleteHandler)
}

// registerUserRoutes 注册用户个人中心接口。
func registerUserRoutes(mx *Router) {
	mx.GET("/api/users/me/posts", handler.MyPostsHandler)
	mx.PUT("/api/users/me", handler.UpdateProfileHandler)
}

// registerUploadRoutes 注册 Markdown 配图上传接口。
func registerUploadRoutes(mx *Router) {
	mx.POST("/api/uploads/images", handler.UploadImageHandler)
}
