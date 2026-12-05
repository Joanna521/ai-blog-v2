package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// 常量定义
// ---------------------------------------------------------------------------

const (
	// HeaderAuthorization HTTP 认证头名称
	HeaderAuthorization = "Authorization"
	// BearerPrefix Bearer Token 前缀
	BearerPrefix = "Bearer "
	// QueryTokenKey 允许通过 URL query 传递令牌（用于 SSE / 图片等场景）
	QueryTokenKey = "token"
	// CookieTokenKey 允许通过 Cookie 传递令牌
	CookieTokenKey = "token"
	// DefaultTokenTTL 默认令牌有效期（72 小时）
	DefaultTokenTTL = 72 * time.Hour
)

// 角色常量
const (
	RoleAdmin  = "admin"
	RoleAuthor = "author"
	RoleReader = "reader"
)

// ---------------------------------------------------------------------------
// 错误定义
// ---------------------------------------------------------------------------

var (
	// ErrTokenMissing 未携带令牌
	ErrTokenMissing = errors.New("未提供认证令牌，请先登录")
	// ErrTokenMalformed 令牌结构非法
	ErrTokenMalformed = errors.New("认证令牌格式错误")
	// ErrTokenInvalid 签名校验失败
	ErrTokenInvalid = errors.New("认证令牌签名无效")
	// ErrTokenExpired 令牌过期
	ErrTokenExpired = errors.New("认证令牌已过期，请重新登录")
	// ErrInsufficientRole 角色权限不足
	ErrInsufficientRole = errors.New("当前账号权限不足")
)

// ---------------------------------------------------------------------------
// Claims：JWT 载荷
// ---------------------------------------------------------------------------

// Claims 是写入令牌的业务载荷
type Claims struct {
	UserID    uint   `json:"user_id"`
	Username  string `json:"username"`
	Nickname  string `json:"nickname,omitempty"`
	Role      string `json:"role"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// contextKey 私有类型，避免与其它包的 context key 冲突
type contextKey string

const claimsContextKey contextKey = "ai-blog-v2:claims"

// ---------------------------------------------------------------------------
// 签名密钥
// ---------------------------------------------------------------------------

var secret = []byte(loadSecret())

func loadSecret() []byte {
	if s := strings.TrimSpace(os.Getenv("JWT_SECRET")); s != "" {
		return []byte(s)
	}
	return []byte("ai-blog-v2-dev-secret-change-me")
}

// SetSecret 覆盖签名密钥，建议在 main 启动前调用（也便于单元测试注入固定密钥）
func SetSecret(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	secret = []byte(s)
}

// ---------------------------------------------------------------------------
// 令牌生成 / 解析（HS256，仅依赖标准库）
// ---------------------------------------------------------------------------

// GenerateToken 使用默认有效期签发令牌
func GenerateToken(userID uint, username, role string) (string, error) {
	return GenerateTokenWithTTL(userID, username, role, DefaultTokenTTL)
}

// GenerateTokenWithTTL 指定有效期签发令牌
func GenerateTokenWithTTL(userID uint, username, role string, ttl time.Duration) (string, error) {
	if userID == 0 {
		return "", errors.New("userID 不能为空")
	}
	if strings.TrimSpace(role) == "" {
		role = RoleReader
	}
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}

	now := time.Now().Unix()
	claims := Claims{
		UserID:    userID,
		Username:  username,
		Role:      role,
		IssuedAt:  now,
		ExpiresAt: now + int64(ttl.Seconds()),
	}

	header := base64URL([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	signing := header + "." + base64URL(payload)
	signature := base64URL(hmacSHA256([]byte(signing)))
	return signing + "." + signature, nil
}

// ParseToken 解析并校验令牌，返回业务载荷
func ParseToken(tokenString string) (*Claims, error) {
	raw := strings.TrimSpace(tokenString)
	raw = strings.TrimPrefix(raw, BearerPrefix)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrTokenMissing
	}

	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, ErrTokenMalformed
	}

	signing := parts[0] + "." + parts[1]
	expected := base64URL(hmacSHA256([]byte(signing)))
	if !hmac.Equal([]byte(parts[2]), []byte(expected)) {
		return nil, ErrTokenInvalid
	}

	payload, err := base64URLDecode(parts[1])
	if err != nil {
		return nil, ErrTokenMalformed
	}

	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, ErrTokenMalformed
	}
	if claims.UserID == 0 {
		return nil, ErrTokenMalformed
	}
	if claims.ExpiresAt <= time.Now().Unix() {
		return nil, ErrTokenExpired
	}
	return &claims, nil
}

func base64URL(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func base64URLDecode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}

func hmacSHA256(data []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write(data)
	return h.Sum(nil)
}

// ---------------------------------------------------------------------------
// 中间件
// ---------------------------------------------------------------------------

// Auth 强制登录中间件：校验失败直接返回 401 JSON
type Middleware func(http.HandlerFunc) http.HandlerFunc

// Auth 强制登录校验
func Auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			next(w, r)
			return
		}

		token := extractToken(r)
		if token == "" {
			writeJSONError(w, http.StatusUnauthorized, ErrTokenMissing.Error())
			return
		}

		claims, err := ParseToken(token)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, err.Error())
			return
		}

		next(w, withClaims(r, claims))
	}
}

// OptionalAuth 可选登录：有令牌则解析注入上下文，无令牌或令牌失效也放行
func OptionalAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := extractToken(r)
		if token == "" {
			next(w, r)
			return
		}
		if claims, err := ParseToken(token); err == nil {
			next(w, withClaims(r, claims))
			return
		}
		next(w, r)
	}
}

// RequireRole 在登录基础上追加角色校验；admin 角色始终放行
func RequireRole(roles []string, next http.HandlerFunc) http.HandlerFunc {
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		allowed[strings.TrimSpace(role)] = struct{}{}
	}

	return Auth(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFromRequest(r)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, ErrTokenMissing.Error())
			return
		}
		if _, hit := allowed[claims.Role]; hit {
			next(w, r)
			return
		}
		if _, isSuper := allowed[RoleAdmin]; isSuper {
			next(w, r)
			return
		}
		writeJSONError(w, http.StatusForbidden, ErrInsufficientRole.Error())
	})
}

// AdminOnly 仅管理员可访问
func AdminOnly(next http.HandlerFunc) http.HandlerFunc {
	return RequireRole([]string{RoleAdmin}, next)
}

// AuthorOnly 作者或管理员可访问（例如编辑 / 删除文章、发表评论）
func AuthorOnly(next http.HandlerFunc) http.HandlerFunc {
	return RequireRole([]string{RoleAdmin, RoleAuthor}, next)
}

// ---------------------------------------------------------------------------
// 上下文读写辅助
// ---------------------------------------------------------------------------

func withClaims(r *http.Request, claims *Claims) *http.Request {
	ctx := context.WithValue(r.Context(), claimsContextKey, claims)
	return r.WithContext(ctx)
}

// ClaimsFromRequest 从请求上下文取出登录用户信息
func ClaimsFromRequest(r *http.Request) (*Claims, bool) {
	if r == nil {
		return nil, false
	}
	claims, ok := r.Context().Value(claimsContextKey).(*Claims)
	if !ok || claims == nil {
		return nil, false
	}
	return claims, true
}

// MustClaims 取出登录用户信息，未登录时返回零值（调用前应先经过 Auth 中间件）
func MustClaims(r *http.Request) *Claims {
	claims, ok := ClaimsFromRequest(r)
	if !ok {
		return &Claims{}
	}
	return claims
}

// CurrentUserID 当前登录用户 ID，未登录返回 0
func CurrentUserID(r *http.Request) uint {
	claims, ok := ClaimsFromRequest(r)
	if !ok {
		return 0
	}
	return claims.UserID
}

// CurrentUsername 当前登录用户名，未登录返回空串
func CurrentUsername(r *http.Request) string {
	claims, ok := ClaimsFromRequest(r)
	if !ok {
		return ""
	}
	return claims.Username
}

// CurrentRole 当前登录用户角色，未登录返回空串
func CurrentRole(r *http.Request) string {
	claims, ok := ClaimsFromRequest(r)
	if !ok {
		return ""
	}
	return claims.Role
}

// ---------------------------------------------------------------------------
// 内部工具
// ---------------------------------------------------------------------------

// extractToken 依次从 Authorization 头、query、cookie 中提取令牌
func extractToken(r *http.Request) string {
	if r == nil {
		return ""
	}

	if auth := strings.TrimSpace(r.Header.Get(HeaderAuthorization)); auth != "" {
		return strings.TrimSpace(strings.TrimPrefix(auth, BearerPrefix))
	}
	if q := strings.TrimSpace(r.URL.Query().Get(QueryTokenKey)); q != "" {
		return q
	}
	if c, err := r.Cookie(CookieTokenKey); err == nil {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

// writeJSONError 统一的 JSON 错误响应
func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	body := map[string]interface{}{
		"code":    status,
		"message": message,
		"data":    nil,
	}
	_ = json.NewEncoder(w).Encode(body)
}
