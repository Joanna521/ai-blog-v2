package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// HeaderAuthorization 标准认证头，形如 "Bearer <token>"。
	HeaderAuthorization = "Authorization"
	// HeaderToken 自定义认证头，便于前端直接携带裸 token。
	HeaderToken = "X-Token"
	// CookieTokenName 浏览器端保存登录态的 Cookie 名。
	CookieTokenName = "token"
	// BearerPrefix OAuth2 风格的 token 前缀。
	BearerPrefix = "Bearer "

	// tokenSecretEnvKey 签名密钥环境变量。
	tokenSecretEnvKey = "JWT_SECRET"
	// tokenTTLEnvKey token 有效期（秒）环境变量。
	tokenTTLEnvKey = "JWT_TTL"
	// defaultTokenSecret 未配置环境变量时使用的兜底密钥。
	defaultTokenSecret = "ai-blog-v2-default-secret-change-me"
	// defaultTokenTTL 默认有效期 7 天。
	defaultTokenTTL = 7 * 24 * time.Hour

	// RoleAdmin 管理员，可管理所有文章与评论。
	RoleAdmin = "admin"
	// RoleAuthor 作者，可发布与管理自己的文章。
	RoleAuthor = "author"
	// RoleUser 普通用户，可评论、收藏。
	RoleUser = "user"
)

var (
	// ErrTokenMissing 请求未携带任何登录凭证。
	ErrTokenMissing = errors.New("未登录，请先登录")
	// ErrTokenInvalid token 缺失字段或签名不匹配。
	ErrTokenInvalid = errors.New("登录凭证无效")
	// ErrTokenExpired token 已超过有效期。
	ErrTokenExpired = errors.New("登录已过期，请重新登录")
	// ErrRoleDenied 已登录但角色不满足要求。
	ErrRoleDenied = errors.New("权限不足")
)

// Claims 登录态载荷，序列化后参与签名。
type Claims struct {
	UserID    uint   `json:"uid"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// IsExpired 判断当前时间是否已经越过过期时间。
func (c *Claims) IsExpired() bool {
	if c == nil {
		return true
	}
	return time.Now().Unix() >= c.ExpiresAt
}

// AuthContext 注入到请求 context 中的登录信息。
type AuthContext struct {
	UserID   uint
	Username string
	Role     string
	Claims   *Claims
}

type contextKey struct{}

var authContextKey = contextKey{}

var (
	secretOnce   sync.Once
	cachedSecret []byte
	cachedTTL    time.Duration
)

// loadTokenConfig 只读取一次环境变量并缓存结果。
func loadTokenConfig() {
	secretOnce.Do(func() {
		secret := strings.TrimSpace(os.Getenv(tokenSecretEnvKey))
		if secret == "" {
			secret = defaultTokenSecret
		}
		cachedSecret = []byte(secret)

		ttl := defaultTokenTTL
		if raw := strings.TrimSpace(os.Getenv(tokenTTLEnvKey)); raw != "" {
			if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
				ttl = time.Duration(seconds) * time.Second
			}
		}
		cachedTTL = ttl
	})
}

func tokenSecret() []byte {
	loadTokenConfig()
	if len(cachedSecret) == 0 {
		return []byte(defaultTokenSecret)
	}
	return cachedSecret
}

func tokenTTL() time.Duration {
	loadTokenConfig()
	if cachedTTL <= 0 {
		return defaultTokenTTL
	}
	return cachedTTL
}

// normalizeRole 归一化角色名，非法值统一降级为普通用户。
func normalizeRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case RoleAdmin:
		return RoleAdmin
	case RoleAuthor:
		return RoleAuthor
	default:
		return RoleUser
	}
}

func hasRole(role string, roles []string) bool {
	target := normalizeRole(role)
	for _, item := range roles {
		if normalizeRole(item) == target {
			return true
		}
	}
	return false
}

// sign 使用 HMAC-SHA256 对数据签名。
func sign(data []byte) []byte {
	mac := hmac.New(sha256.New, tokenSecret())
	mac.Write(data)
	return mac.Sum(nil)
}

// IssueToken 为指定用户签发登录 token。
func IssueToken(userID uint, username, role string) (string, error) {
	if userID == 0 {
		return "", errors.New("签发 token 失败：user id 不能为空")
	}

	now := time.Now()
	claims := &Claims{
		UserID:    userID,
		Username:  strings.TrimSpace(username),
		Role:      normalizeRole(role),
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(tokenTTL()).Unix(),
	}

	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("签发 token 失败：%w", err)
	}

	body := base64.RawURLEncoding.EncodeToString(payload)
	signature := base64.RawURLEncoding.EncodeToString(sign([]byte(body)))
	return body + "." + signature, nil
}

// ParseToken 校验 token 并还原 Claims，token 允许携带 Bearer 前缀。
func ParseToken(raw string) (*Claims, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrTokenMissing
	}
	if len(raw) > len(BearerPrefix) && strings.EqualFold(raw[:len(BearerPrefix)], BearerPrefix) {
		raw = strings.TrimSpace(raw[len(BearerPrefix):])
	}
	if raw == "" {
		return nil, ErrTokenMissing
	}

	parts := strings.Split(raw, ".")
	if len(parts) != 2 {
		return nil, ErrTokenInvalid
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrTokenInvalid
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrTokenInvalid
	}
	if !hmac.Equal(signature, sign([]byte(parts[0]))) {
		return nil, ErrTokenInvalid
	}

	claims := &Claims{}
	if err := json.Unmarshal(payload, claims); err != nil {
		return nil, ErrTokenInvalid
	}
	if claims.UserID == 0 {
		return nil, ErrTokenInvalid
	}
	if claims.IsExpired() {
		return nil, ErrTokenExpired
	}
	claims.Role = normalizeRole(claims.Role)
	return claims, nil
}

// extractToken 依次从 Authorization、X-Token、Cookie 中提取 token。
func extractToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	if v := strings.TrimSpace(r.Header.Get(HeaderAuthorization)); v != "" {
		if len(v) > len(BearerPrefix) && strings.EqualFold(v[:len(BearerPrefix)], BearerPrefix) {
			v = strings.TrimSpace(v[len(BearerPrefix):])
		}
		if v != "" {
			return v
		}
	}
	if v := strings.TrimSpace(r.Header.Get(HeaderToken)); v != "" {
		return v
	}
	if c, err := r.Cookie(CookieTokenName); err == nil {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

// Auth 强制登录中间件：校验失败直接返回 401/403。
func Auth(next http.HandlerFunc) http.HandlerFunc {
	return AuthWithRoles(next)
}

// AuthWithRoles 强制登录并校验角色，roles 为空时只校验登录态。
func AuthWithRoles(next http.HandlerFunc, roles ...string) http.HandlerFunc {
	handler := next
	if handler == nil {
		handler = http.NotFound
	}

	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := ParseToken(extractToken(r))
		if err != nil {
			status := http.StatusUnauthorized
			if errors.Is(err, ErrRoleDenied) {
				status = http.StatusForbidden
			}
			writeJSONError(w, status, err.Error())
			return
		}
		if len(roles) > 0 && !hasRole(claims.Role, roles) {
			writeJSONError(w, http.StatusForbidden, ErrRoleDenied.Error())
			return
		}

		ctx := context.WithValue(r.Context(), authContextKey, &AuthContext{
			UserID:   claims.UserID,
			Username: claims.Username,
			Role:     claims.Role,
			Claims:   claims,
		})
		handler(w, r.WithContext(ctx))
	}
}

// OptionalAuth 可选登录中间件：解析成功注入登录态，失败也放行（游客模式）。
func OptionalAuth(next http.HandlerFunc) http.HandlerFunc {
	handler := next
	if handler == nil {
		handler = http.NotFound
	}

	return func(w http.ResponseWriter, r *http.Request) {
		if claims, err := ParseToken(extractToken(r)); err == nil {
			ctx := context.WithValue(r.Context(), authContextKey, &AuthContext{
				UserID:   claims.UserID,
				Username: claims.Username,
				Role:     claims.Role,
				Claims:   claims,
			})
			handler(w, r.WithContext(ctx))
			return
		}
		handler(w, r)
	}
}

// RequireRole 角色校验中间件构造器，例如 middleware.RequireRole("admin", "author")。
func RequireRole(roles ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return AuthWithRoles(next, roles...)
	}
}

// WithAuth 适配 http.Handler 形式的强制登录包装器。
func WithAuth(h http.Handler) http.Handler {
	if h == nil {
		h = http.NotFoundHandler()
	}
	inner := Auth(h.ServeHTTP)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner(w, r)
	})
}

// FromContext 从 context 中取出登录信息。
func FromContext(ctx context.Context) (*AuthContext, bool) {
	if ctx == nil {
		return nil, false
	}
	auth, ok := ctx.Value(authContextKey).(*AuthContext)
	if !ok || auth == nil {
		return nil, false
	}
	return auth, true
}

// UserIDFromContext 取当前登录用户 ID，未登录返回 0。
func UserIDFromContext(ctx context.Context) uint {
	if auth, ok := FromContext(ctx); ok {
		return auth.UserID
	}
	return 0
}

// UsernameFromContext 取当前登录用户名，未登录返回空串。
func UsernameFromContext(ctx context.Context) string {
	if auth, ok := FromContext(ctx); ok {
		return auth.Username
	}
	return ""
}

// RoleFromContext 取当前登录用户角色，未登录返回空串。
func RoleFromContext(ctx context.Context) string {
	if auth, ok := FromContext(ctx); ok {
		return auth.Role
	}
	return ""
}

// IsAdmin 判断当前请求是否为管理员。
func IsAdmin(ctx context.Context) bool {
	return RoleFromContext(ctx) == RoleAdmin
}

// CurrentUserID 便捷方法：直接从 *http.Request 取当前用户 ID。
func CurrentUserID(r *http.Request) uint {
	if r == nil {
		return 0
	}
	return UserIDFromContext(r.Context())
}

// SetTokenCookie 将 token 写入 HttpOnly Cookie。
func SetTokenCookie(w http.ResponseWriter, r *http.Request, token string) {
	if w == nil {
		return
	}
	secure := false
	if r != nil {
		secure = r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieTokenName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(tokenTTL().Seconds()),
	})
}

// ClearTokenCookie 退出登录时清除 Cookie。
func ClearTokenCookie(w http.ResponseWriter, r *http.Request) {
	if w == nil {
		return
	}
	secure := false
	if r != nil {
		secure = r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieTokenName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// writeJSONError 统一输出 {"code":...,"message":...,"data":null} 结构。
func writeJSONError(w http.ResponseWriter, status int, message string) {
	if w == nil {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)

	body, err := json.Marshal(map[string]interface{}{
		"code":    status,
		"message": message,
		"data":    nil,
	})
	if err != nil {
		return
	}
	_, _ = w.Write(body)
}
