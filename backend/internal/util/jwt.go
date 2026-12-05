package util

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// secretEnvKey 是 JWT 签名密钥的环境变量名。
	secretEnvKey = "JWT_SECRET"
	// ttlEnvKey 是 JWT 有效期的环境变量名，取值使用 Go duration 格式，例如 72h。
	ttlEnvKey = "JWT_TTL"

	// defaultSecret 仅用于本地开发，生产环境必须通过环境变量覆盖。
	defaultSecret = "ai-blog-v2-default-secret-please-change-in-production"
	// defaultIssuer 是签发者标识，用于区分不同服务的 token。
	defaultIssuer = "ai-blog-v2"

	// defaultTokenTTL 是默认 token 有效期。
	defaultTokenTTL = 72 * time.Hour

	// headerAuthorization / headerToken 是解析 token 时使用的请求头。
	headerAuthorization = "Authorization"
	headerToken         = "X-Token"
	// bearerScheme 是 Authorization 头的 scheme 前缀。
	bearerScheme = "Bearer "

	// algorithmHS256 是目前唯一支持的签名算法。
	algorithmHS256 = "HS256"
	// tokenType 是 JWT header 中的 typ 字段。
	tokenType = "JWT"
)

var (
	// ErrTokenMissing 表示请求中没有携带 token。
	ErrTokenMissing = errors.New("util: token is empty")
	// ErrTokenMalformed 表示 token 结构不合法。
	ErrTokenMalformed = errors.New("util: token is malformed")
	// ErrTokenSignature 表示 token 签名校验失败。
	ErrTokenSignature = errors.New("util: token signature is invalid")
	// ErrTokenExpired 表示 token 已过期。
	ErrTokenExpired = errors.New("util: token has expired")
	// ErrTokenIssuer 表示 token 签发者不匹配。
	ErrTokenIssuer = errors.New("util: token issuer is invalid")
	// ErrUnsupportedAlgorithm 表示 token 使用了不支持的签名算法。
	ErrUnsupportedAlgorithm = errors.New("util: unsupported signing algorithm")
	// ErrInvalidUserID 表示签发 token 时用户 ID 非法。
	ErrInvalidUserID = errors.New("util: user id must be greater than 0")
)

// Claims 是写入 JWT payload 的业务字段。
type Claims struct {
	UserID    uint64 `json:"uid"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	Issuer    string `json:"iss,omitempty"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// jwtHeader 是 JWT 的固定头部结构。
type jwtHeader struct {
	Algorithm string `json:"alg"`
	Type      string `json:"typ"`
}

// Secret 返回当前使用的签名密钥。
func Secret() []byte {
	secret := strings.TrimSpace(os.Getenv(secretEnvKey))
	if secret == "" {
		secret = defaultSecret
	}
	return []byte(secret)
}

// TokenTTL 返回 token 有效期，优先读取环境变量 JWT_TTL。
func TokenTTL() time.Duration {
	raw := strings.TrimSpace(os.Getenv(ttlEnvKey))
	if raw == "" {
		return defaultTokenTTL
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return defaultTokenTTL
	}
	return d
}

// TokenExpireSeconds 返回 token 有效期秒数，方便接口直接返回给前端。
func TokenExpireSeconds() int64 {
	return int64(TokenTTL().Seconds())
}

// GenerateToken 使用默认有效期签发 token。
func GenerateToken(userID uint64, username, role string) (string, error) {
	return GenerateTokenWithTTL(userID, username, role, TokenTTL())
}

// GenerateTokenWithTTL 使用指定有效期签发 token。
func GenerateTokenWithTTL(userID uint64, username, role string, ttl time.Duration) (string, error) {
	if userID == 0 {
		return "", ErrInvalidUserID
	}
	if ttl <= 0 {
		ttl = defaultTokenTTL
	}

	now := time.Now()
	claims := Claims{
		UserID:    userID,
		Username:  strings.TrimSpace(username),
		Role:      strings.TrimSpace(role),
		Issuer:    defaultIssuer,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(ttl).Unix(),
	}

	headerSegment, err := encodeSegment(jwtHeader{Algorithm: algorithmHS256, Type: tokenType})
	if err != nil {
		return "", err
	}
	payloadSegment, err := encodeSegment(claims)
	if err != nil {
		return "", err
	}

	signingInput := headerSegment + "." + payloadSegment
	signature, err := sign([]byte(signingInput), Secret())
	if err != nil {
		return "", err
	}

	return signingInput + "." + signature, nil
}

// ParseToken 校验并解析 token，返回其中的业务字段。
func ParseToken(tokenString string) (*Claims, error) {
	tokenString = strings.TrimSpace(tokenString)
	if tokenString == "" {
		return nil, ErrTokenMissing
	}

	parts := strings.Split(tokenString, ".")
	if len(parts) != 3 {
		return nil, ErrTokenMalformed
	}

	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrTokenMalformed
	}
	var header jwtHeader
	if err := json.Unmarshal(headerRaw, &header); err != nil {
		return nil, ErrTokenMalformed
	}
	if !strings.EqualFold(strings.TrimSpace(header.Algorithm), algorithmHS256) {
		return nil, ErrUnsupportedAlgorithm
	}

	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrTokenMalformed
	}

	expected, err := sign([]byte(parts[0]+"."+parts[1]), Secret())
	if err != nil {
		return nil, err
	}
	if !hmac.Equal([]byte(expected), []byte(strings.TrimSpace(parts[2]))) {
		return nil, ErrTokenSignature
	}

	var claims Claims
	if err := json.Unmarshal(payloadRaw, &claims); err != nil {
		return nil, ErrTokenMalformed
	}
	if claims.UserID == 0 {
		return nil, ErrTokenMalformed
	}
	if claims.Issuer != "" && claims.Issuer != defaultIssuer {
		return nil, ErrTokenIssuer
	}
	if claims.ExpiresAt <= 0 || time.Now().Unix() > claims.ExpiresAt {
		return nil, ErrTokenExpired
	}

	return &claims, nil
}

// ValidateToken 只判断 token 是否有效，不关心具体字段。
func ValidateToken(tokenString string) bool {
	_, err := ParseToken(tokenString)
	return err == nil
}

// ExtractToken 从请求头中提取 token，支持 Authorization: Bearer xxx 与 X-Token 两种方式。
func ExtractToken(r *http.Request) (string, error) {
	if r == nil {
		return "", ErrTokenMissing
	}

	if auth := strings.TrimSpace(r.Header.Get(headerAuthorization)); auth != "" {
		if strings.HasPrefix(auth, bearerScheme) {
			token := strings.TrimSpace(auth[len(bearerScheme):])
			if token == "" {
				return "", ErrTokenMissing
			}
			return token, nil
		}
		return auth, nil
	}

	if token := strings.TrimSpace(r.Header.Get(headerToken)); token != "" {
		return token, nil
	}

	return "", ErrTokenMissing
}

// ClaimsFromRequest 从请求中提取并校验 token。
func ClaimsFromRequest(r *http.Request) (*Claims, error) {
	token, err := ExtractToken(r)
	if err != nil {
		return nil, err
	}
	return ParseToken(token)
}

// encodeSegment 将结构体序列化为 base64url（无填充）字符串。
func encodeSegment(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("util: marshal token segment: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// sign 使用 HMAC-SHA256 对内容签名并返回 base64url 字符串。
func sign(payload, secret []byte) (string, error) {
	mac := hmac.New(sha256.New, secret)
	if _, err := mac.Write(payload); err != nil {
		return "", fmt.Errorf("util: sign token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
