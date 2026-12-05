package middleware

import (
	"net/http"
	"os"
	"strings"
	"sync"
)

const (
	// allowOriginEnvKey 与 cmd/main.go 保持一致，用于从环境变量读取允许的跨域来源。
	allowOriginEnvKey = "ALLOW_ORIGIN"
	// allowAllOrigins 表示允许任意来源。
	allowAllOrigins = "*"
	// defaultMaxAge 预检结果缓存时间（秒）。
	defaultMaxAge = "86400"
)

var (
	// defaultAllowedMethods 允许的非简单请求方法。
	defaultAllowedMethods = []string{
		http.MethodGet,
		http.MethodHead,
		http.MethodPost,
		http.MethodPut,
		http.MethodPatch,
		http.MethodDelete,
		http.MethodOptions,
	}

	// defaultAllowedHeaders 允许前端自定义携带的请求头。
	defaultAllowedHeaders = []string{
		"Accept",
		"Authorization",
		"Content-Type",
		"DNT",
		"If-Modified-Since",
		"If-None-Match",
		"Origin",
		"X-CSRF-Token",
		"X-Requested-With",
	}

	// defaultExposedHeaders 允许前端 JS 读取的响应头。
	defaultExposedHeaders = []string{
		"Content-Disposition",
		"Content-Length",
		"Content-Type",
		"X-Request-Id",
		"X-Total-Count",
	}
)

// CORS 描述一套跨域访问策略。
type CORS struct {
	allowAll         bool
	allowedOrigins   map[string]struct{}
	allowedMethods   []string
	allowedHeaders   []string
	exposedHeaders   []string
	allowCredentials bool
	maxAge           string
}

var (
	defaultCORSOnce sync.Once
	defaultCORS     *CORS
)

// Default 返回基于环境变量初始化的默认 CORS 配置（进程内单例）。
func Default() *CORS {
	defaultCORSOnce.Do(func() {
		defaultCORS = NewCORS(os.Getenv(allowOriginEnvKey))
	})
	return defaultCORS
}

// NewCORS 依据 allowOrigin 配置（逗号分隔，支持 "*"）构造 CORS 配置。
func NewCORS(allowOrigin string) *CORS {
	origins, allowAll := parseAllowList(allowOrigin)
	return &CORS{
		allowAll:         allowAll,
		allowedOrigins:   origins,
		allowedMethods:   append([]string(nil), defaultAllowedMethods...),
		allowedHeaders:   append([]string(nil), defaultAllowedHeaders...),
		exposedHeaders:   append([]string(nil), defaultExposedHeaders...),
		allowCredentials: true,
		maxAge:           defaultMaxAge,
	}
}

// parseAllowList 解析允许来源列表，返回来源集合与是否允许全部来源。
func parseAllowList(raw string) (map[string]struct{}, bool) {
	origins := make(map[string]struct{})
	allowAll := false
	for _, item := range strings.Split(raw, ",") {
		origin := strings.ToLower(strings.TrimSpace(item))
		if origin == "" {
			continue
		}
		if origin == allowAllOrigins {
			allowAll = true
			origins = make(map[string]struct{})
			break
		}
		origins[origin] = struct{}{}
	}
	return origins, allowAll
}

// WithAllowOrigin 覆盖允许来源配置，返回自身以便链式调用。
func (c *CORS) WithAllowOrigin(raw string) *CORS {
	if c == nil {
		return nil
	}
	c.allowedOrigins, c.allowAll = parseAllowList(raw)
	return c
}

// WithCredentials 控制是否允许携带 Cookie / Authorization 凭证。
func (c *CORS) WithCredentials(enabled bool) *CORS {
	if c == nil {
		return nil
	}
	c.allowCredentials = enabled
	return c
}

// WithMethods 覆盖允许的方法列表。
func (c *CORS) WithMethods(methods ...string) *CORS {
	if c == nil {
		return nil
	}
	if len(methods) > 0 {
		c.allowedMethods = append([]string(nil), methods...)
	}
	return c
}

// WithHeaders 覆盖允许的请求头列表。
func (c *CORS) WithHeaders(headers ...string) *CORS {
	if c == nil {
		return nil
	}
	if len(headers) > 0 {
		c.allowedHeaders = append([]string(nil), headers...)
	}
	return c
}

// WithExposedHeaders 覆盖允许暴露给前端的响应头列表。
func (c *CORS) WithExposedHeaders(headers ...string) *CORS {
	if c == nil {
		return nil
	}
	if len(headers) > 0 {
		c.exposedHeaders = append([]string(nil), headers...)
	}
	return c
}

// WithMaxAge 覆盖预检缓存时间（秒），传空字符串表示不下发该头部。
func (c *CORS) WithMaxAge(seconds string) *CORS {
	if c == nil {
		return nil
	}
	c.maxAge = strings.TrimSpace(seconds)
	return c
}

// Handler 将 CORS 策略包装为标准 http.Handler。
func (c *CORS) Handler(next http.Handler) http.Handler {
	if c == nil {
		c = Default()
	}
	if next == nil {
		next = http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.apply(w, r) && r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Middleware 将 CORS 策略包装为 http.HandlerFunc，便于与其它中间件串联。
func (c *CORS) Middleware(next http.HandlerFunc) http.HandlerFunc {
	if next == nil {
		next = func(http.ResponseWriter, *http.Request) {}
	}
	wrapped, ok := c.Handler(next).(http.HandlerFunc)
	if !ok {
		return func(w http.ResponseWriter, r *http.Request) {
			c.Handler(next).ServeHTTP(w, r)
		}
	}
	return wrapped
}

// apply 写入跨域响应头，返回该来源是否被允许。
func (c *CORS) apply(w http.ResponseWriter, r *http.Request) bool {
	if w == nil || r == nil {
		return false
	}

	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// 非浏览器请求（无 Origin）不需要跨域头。
		return false
	}

	if !c.allowAll {
		if _, ok := c.allowedOrigins[strings.ToLower(origin)]; !ok {
			return false
		}
	}

	// 携带凭证时不能使用 "*"，统一回显具体来源，保证浏览器接受。
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")

	if c.allowCredentials {
		w.Header().Set("Access-Control-Allow-Credentials", "true")
	}

	if len(c.exposedHeaders) > 0 {
		w.Header().Set("Access-Control-Expose-Headers", strings.Join(c.exposedHeaders, ", "))
	}

	if r.Method == http.MethodOptions {
		if len(c.allowedMethods) > 0 {
			w.Header().Set("Access-Control-Allow-Methods", strings.Join(c.allowedMethods, ", "))
		}
		if len(c.allowedHeaders) > 0 {
			w.Header().Set("Access-Control-Allow-Headers", strings.Join(c.allowedHeaders, ", "))
		}
		if c.maxAge != "" {
			w.Header().Set("Access-Control-Max-Age", c.maxAge)
		}
	}

	return true
}

// CORSHandler 使用默认配置包装 http.Handler，可直接用于路由链。
func CORSHandler(next http.Handler) http.Handler {
	return Default().Handler(next)
}

// CORSMiddleware 使用默认配置包装 http.HandlerFunc。
func CORSMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return Default().Middleware(next)
}
