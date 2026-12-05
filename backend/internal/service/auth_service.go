package service

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// 认证相关的业务错误，handler 层可以直接使用 errors.Is 判断。
var (
	ErrUserExists         = errors.New("用户名已被占用")
	ErrUserNotFound       = errors.New("用户不存在")
	ErrInvalidCredentials = errors.New("用户名或密码错误")
	ErrInvalidToken       = errors.New("登录令牌无效或已过期")
	ErrInvalidUsername    = errors.New("用户名长度必须为 3-32 个字符，且只能包含字母、数字、下划线或中划线")
	ErrInvalidPassword    = errors.New("密码长度必须为 6-64 个字符")
	ErrInvalidEmail       = errors.New("邮箱格式不正确")
)

const (
	// defaultJWTSecret 仅用于开发环境，生产环境应通过配置注入。
	defaultJWTSecret = "ai-blog-v2-default-secret-please-change"
	defaultTokenTTL  = 24 * time.Hour
	defaultIterations = 4096
	saltBytes         = 16
)

// User 是内部使用的用户实体。当前使用内存存储，
// 后续接入 dao 层（SQLite/GORM）时只需替换 AuthService 内部的存储实现。
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// PublicUser 是对外暴露的用户信息，不包含任何敏感字段。
type PublicUser struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// LoginResult 登录成功后返回给 handler 的数据。
type LoginResult struct {
	Token     string     `json:"token"`
	ExpiresAt time.Time  `json:"expires_at"`
	User      PublicUser `json:"user"`
}

// TokenClaims 是令牌中携带的载荷。
type TokenClaims struct {
	Subject   string `json:"sub"`
	Username  string `json:"username"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// AuthService 负责注册、登录、令牌签发与校验。
type AuthService struct {
	mu         sync.RWMutex
	users      map[string]*User
	revoked    map[string]struct{}
	nextID     int64
	secret     []byte
	tokenTTL   time.Duration
	iterations int
}

var (
	defaultAuthOnce sync.Once
	defaultAuth     *AuthService
)

// DefaultAuthService 返回进程内单例的认证服务，供 handler 直接使用。
func DefaultAuthService() *AuthService {
	defaultAuthOnce.Do(func() {
		defaultAuth = NewAuthService(defaultJWTSecret, defaultTokenTTL)
	})
	return defaultAuth
}

// NewAuthService 创建认证服务实例。secret 为空时使用默认密钥，ttl <= 0 时使用 24 小时。
func NewAuthService(secret string, ttl time.Duration) *AuthService {
	if secret == "" {
		secret = defaultJWTSecret
	}
	if ttl <= 0 {
		ttl = defaultTokenTTL
	}
	return &AuthService{
		users:      make(map[string]*User),
		revoked:    make(map[string]struct{}),
		nextID:     1,
		secret:     []byte(secret),
		tokenTTL:   ttl,
		iterations: defaultIterations,
	}
}

// TokenTTL 返回当前令牌有效期。
func (s *AuthService) TokenTTL() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tokenTTL
}

// Register 注册新用户，用户名与邮箱在系统内唯一。
func (s *AuthService) Register(username, email, password string) (*PublicUser, error) {
	username = strings.TrimSpace(username)
	email = strings.TrimSpace(email)

	if err := validateUsername(username); err != nil {
		return nil, err
	}
	if err := validateEmail(email); err != nil {
		return nil, err
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.users[username]; ok {
		return nil, ErrUserExists
	}
	for _, u := range s.users {
		if strings.EqualFold(u.Email, email) {
			return nil, ErrUserExists
		}
	}

	hash, err := hashPassword(password, s.iterations)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	user := &User{
		ID:           s.nextID,
		Username:     username,
		Email:        email,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.nextID++
	s.users[username] = user

	pub := toPublicUser(user)
	return &pub, nil
}

// Login 校验用户名与密码，成功后签发令牌。
func (s *AuthService) Login(username, password string) (*LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, ErrInvalidCredentials
	}

	s.mu.RLock()
	user, ok := s.users[username]
	iterations := s.iterations
	s.mu.RUnlock()
	if !ok {
		return nil, ErrInvalidCredentials
	}

	if !verifyPassword(user.PasswordHash, password, iterations) {
		return nil, ErrInvalidCredentials
	}

	token, expiresAt, err := s.generateToken(user)
	if err != nil {
		return nil, err
	}

	pub := toPublicUser(user)
	return &LoginResult{Token: token, ExpiresAt: expiresAt, User: pub}, nil
}

// Logout 将令牌加入黑名单，使其立即失效。
func (s *AuthService) Logout(token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrInvalidToken
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked[token] = struct{}{}
	return nil
}

// ParseToken 校验令牌签名与有效期，返回其中的载荷。
func (s *AuthService) ParseToken(token string) (*TokenClaims, error) {
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.revoked[token]; ok {
		return nil, ErrInvalidToken
	}

	signing := parts[0] + "." + parts[1]
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalidToken
	}
	expected, err := s.sign(signing)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare(signature, expected) != 1 {
		return nil, ErrInvalidToken
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}

	var claims TokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, ErrInvalidToken
	}
	if claims.ExpiresAt <= time.Now().Unix() {
		return nil, ErrInvalidToken
	}
	return &claims, nil
}

// Authenticate 从令牌解析出当前登录用户，供 handler 鉴权中间件使用。
func (s *AuthService) Authenticate(token string) (*PublicUser, error) {
	claims, err := s.ParseToken(token)
	if err != nil {
		return nil, err
	}
	return s.GetByUsername(claims.Username)
}

// GetByUsername 按用户名查询公开用户信息。
func (s *AuthService) GetByUsername(username string) (*PublicUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, ok := s.users[strings.TrimSpace(username)]
	if !ok {
		return nil, ErrUserNotFound
	}
	pub := toPublicUser(user)
	return &pub, nil
}

// ChangePassword 修改密码，需要校验原密码。
func (s *AuthService) ChangePassword(username, oldPassword, newPassword string) error {
	username = strings.TrimSpace(username)
	if err := validatePassword(newPassword); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	user, ok := s.users[username]
	if !ok {
		return ErrUserNotFound
	}
	if !verifyPassword(user.PasswordHash, oldPassword, s.iterations) {
		return ErrInvalidCredentials
	}

	hash, err := hashPassword(newPassword, s.iterations)
	if err != nil {
		return err
	}
	user.PasswordHash = hash
	user.UpdatedAt = time.Now()
	return nil
}

// generateToken 签发一个 HS256 风格的令牌（仅依赖标准库实现）。
func (s *AuthService) generateToken(user *User) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(s.tokenTTL)

	payload, err := json.Marshal(TokenClaims{
		Subject:   strconv.FormatInt(user.ID, 10),
		Username:  user.Username,
		IssuedAt:  now.Unix(),
		ExpiresAt: expiresAt.Unix(),
	})
	if err != nil {
		return "", time.Time{}, err
	}

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body := base64.RawURLEncoding.EncodeToString(payload)
	signature, err := s.sign(header + "." + body)
	if err != nil {
		return "", time.Time{}, err
	}

	token := header + "." + body + "." + base64.RawURLEncoding.EncodeToString(signature)
	return token, expiresAt, nil
}

// sign 计算 HMAC-SHA256 签名原始字节。
func (s *AuthService) sign(content string) ([]byte, error) {
	mac := hmac.New(sha256.New, s.secret)
	if _, err := mac.Write([]byte(content)); err != nil {
		return nil, err
	}
	return mac.Sum(nil), nil
}

// hashPassword 生成 "迭代次数$盐值$哈希" 格式的密码摘要。
func hashPassword(password string, iterations int) (string, error) {
	if iterations <= 0 {
		iterations = defaultIterations
	}
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	sum := deriveKey([]byte(password), salt, iterations)
	return fmt.Sprintf("%d$%s$%s", iterations, hex.EncodeToString(salt), hex.EncodeToString(sum)), nil
}

// verifyPassword 校验明文密码与存储的摘要是否匹配。
func verifyPassword(stored, password string, iterations int) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 {
		return false
	}

	iters, err := strconv.Atoi(parts[0])
	if err != nil || iters <= 0 {
		return false
	}
	salt, err := hex.DecodeString(parts[1])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}

	got := deriveKey([]byte(password), salt, iters)
	if len(want) != len(got) {
		return false
	}
	return subtle.ConstantTimeCompare(want, got) == 1
}

// deriveKey 使用多轮 SHA-256 迭代派生密钥，避免引入第三方依赖。
func deriveKey(password, salt []byte, iterations int) []byte {
	seed := make([]byte, 0, len(salt)+len(password))
	seed = append(seed, salt...)
	seed = append(seed, password...)

	first := sha256.Sum256(seed)
	out := make([]byte, len(first))
	copy(out, first[:])

	for i := 1; i < iterations; i++ {
		h := sha256.New()
		h.Write(out)
		h.Write(password)
		out = h.Sum(nil)
	}
	return out
}

func validateUsername(username string) error {
	n := utf8.RuneCountInString(username)
	if n < 3 || n > 32 {
		return ErrInvalidUsername
	}
	for _, r := range username {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-' {
			return ErrInvalidUsername
		}
	}
	return nil
}

func validatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n < 6 || n > 64 {
		return ErrInvalidPassword
	}
	return nil
}

func validateEmail(email string) error {
	if !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		return ErrInvalidEmail
	}
	if strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@") {
		return ErrInvalidEmail
	}
	if strings.Contains(email, " ") {
		return ErrInvalidEmail
	}
	return nil
}

func toPublicUser(u *User) PublicUser {
	return PublicUser{
		ID:        u.ID,
		Username:  u.Username,
		Email:     u.Email,
		CreatedAt: u.CreatedAt,
	}
}
