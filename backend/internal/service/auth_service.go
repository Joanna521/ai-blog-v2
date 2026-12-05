package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

// =============================================================================
// 常量
// =============================================================================

const (
	// TokenIssuer 写入 JWT 的 iss 字段，校验时严格比对。
	TokenIssuer = "ai-blog-v2"
	// DefaultTokenTTL 登录令牌默认有效期（72 小时）。
	DefaultTokenTTL = 72 * time.Hour

	// 口令散列参数（PBKDF2-HMAC-SHA256，无第三方依赖）
	passwordAlgorithm  = "pbkdf2-sha256"
	passwordIterations = 32777
	passwordSaltSize   = 16
	passwordKeySize    = 32

	// 输入校验规则
	minUsernameLength = 3
	maxUsernameLength = 32
	minPasswordLength = 8
	maxPasswordLength = 72
	maxEmailLength    = 120
	maxNicknameLength = 32
	maxBioLength      = 500
)

// =============================================================================
// 错误定义
// =============================================================================

var (
	ErrInvalidInput      = errors.New("service/auth: 输入参数不合法")
	ErrPasswordTooWeak   = errors.New("service/auth: 密码强度不足")
	ErrUserNotFound      = errors.New("service/auth: 用户不存在")
	ErrInvalidCredential = errors.New("service/auth: 用户名或密码错误")
	ErrUserAlreadyExists = errors.New("service/auth: 用户名或邮箱已被占用")
	ErrUserDisabled      = errors.New("service/auth: 账号已被禁用")
	ErrOldPasswordWrong  = errors.New("service/auth: 原密码不正确")
	ErrTokenInvalid      = errors.New("service/auth: 登录令牌无效")
	ErrTokenExpired      = errors.New("service/auth: 登录令牌已过期")
	ErrUserRepositoryNil = errors.New("service/auth: 用户仓储未初始化")
)

// =============================================================================
// 领域模型
// =============================================================================

const (
	RoleAdmin  = "admin"
	RoleAuthor = "author"

	StatusDisabled = 0
	StatusActive   = 1
)

// User 是认证服务需要的用户视图。
// dao 层的 User 实体只要字段名/类型一致即可被 handler 直接传入。
type User struct {
	ID           uint64    `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	Nickname     string    `json:"nickname"`
	Avatar       string    `json:"avatar"`
	Bio          string    `json:"bio"`
	Role         string    `json:"role"`
	Status       int       `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// SessionUser 是对外暴露的安全用户信息（不含任何口令材料）。
type SessionUser struct {
	ID        uint64 `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	Nickname  string `json:"nickname"`
	Avatar    string `json:"avatar"`
	Bio       string `json:"bio"`
	Role      string `json:"role"`
	CreatedAt string `json:"created_at"`
}

// RegisterInput 注册请求。
type RegisterInput struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Nickname string `json:"nickname"`
}

// LoginInput 登录请求，Identifier 可以是用户名或邮箱。
type LoginInput struct {
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

// Session 登录成功后返回给前端的会话信息。
type Session struct {
	Token     string      `json:"token"`
	TokenType string      `json:"token_type"`
	ExpiresAt time.Time   `json:"expires_at"`
	User      *SessionUser `json:"user"`
}

// Claims JWT 载荷。
type Claims struct {
	UserID    uint64 `json:"user_id"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	Issuer    string `json:"iss"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// =============================================================================
// 仓储接口（由 internal/dao 实现）
// =============================================================================

// UserRepository 认证服务依赖的用户数据访问接口。
// 约定：查询不到记录时返回 (nil, nil)，不要返回 error。
type UserRepository interface {
	Create(ctx context.Context, user *User) error
	FindByID(ctx context.Context, id uint64) (*User, error)
	FindByUsername(ctx context.Context, username string) (*User, error)
	FindByEmail(ctx context.Context, email string) (*User, error)
	Update(ctx context.Context, user *User) error
	UpdatePassword(ctx context.Context, id uint64, passwordHash string) error
}

// =============================================================================
// 口令散列
// =============================================================================

// HashPassword 使用 PBKDF2-HMAC-SHA256 生成口令散列。
// 输出格式：pbkdf2-sha256$<iterations>$<saltBase64>$<hashBase64>
func HashPassword(password string) (string, error) {
	if len(password) < minPasswordLength {
		return "", ErrPasswordTooWeak
	}

	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("service/auth: 生成随机盐失败: %w", err)
	}

	key := pbkdf2SHA256([]byte(password), salt, passwordIterations, passwordKeySize)

	return fmt.Sprintf("%s$%d$%s$%s",
		passwordAlgorithm,
		passwordIterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword 校验明文口令与散列是否匹配（常数时间比较）。
func VerifyPassword(storedHash, password string) bool {
	if storedHash == "" || password == "" {
		return false
	}

	parts := strings.Split(storedHash, "$")
	if len(parts) != 4 || parts[0] != passwordAlgorithm {
		return false
	}

	iterations := passwordIterations
	if _, err := fmt.Sscanf(parts[1], "%d", &iterations); err != nil {
		return false
	}
	if iterations <= 0 || iterations > 1000000 {
		return false
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}

	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) == 0 {
		return false
	}

	actual := pbkdf2SHA256([]byte(password), salt, iterations, len(expected))
	return subtle.ConstantTimeCompare(expected, actual) == 1
}

// pbkdf2SHA256 纯标准库实现的 PBKDF2（HMAC-SHA256）。
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	key := make([]byte, 0, keyLen)
	var block [4]byte
	counter := uint32(1)

	for len(key) < keyLen {
		prf.Reset()
		_, _ = prf.Write(salt)
		block[0] = byte(counter >> 24)
		block[1] = byte(counter >> 16)
		block[2] = byte(counter >> 8)
		block[3] = byte(counter)
		_, _ = prf.Write(block[:])

		u := prf.Sum(nil)
		out := make([]byte, len(u))
		copy(out, u)

		for i := 1; i < iter; i++ {
			prf.Reset()
			_, _ = prf.Write(u)
			next := prf.Sum(nil)
			for j := range out {
				out[j] ^= next[j]
			}
			u = next
		}

		key = append(key, out...)
		counter++
	}

	return key[:keyLen]
}

// =============================================================================
// JWT（HS256）签发与解析
// =============================================================================

// TokenService 负责 JWT 的签发与校验，不依赖任何第三方库。
type TokenService struct {
	secret []byte
	issuer string
	ttl    time.Duration
	now    func() time.Time
}

// NewTokenService 创建令牌服务。secret 为空时回退到默认有效期与占位密钥。
func NewTokenService(secret string, ttl time.Duration) *TokenService {
	if strings.TrimSpace(secret) == "" {
		secret = "ai-blog-v2-dev-secret-change-me"
	}
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	return &TokenService{
		secret: []byte(secret),
		issuer: TokenIssuer,
		ttl:    ttl,
		now:    time.Now,
	}
}

// TTL 返回令牌有效期。
func (s *TokenService) TTL() time.Duration {
	if s == nil {
		return DefaultTokenTTL
	}
	return s.ttl
}

// Issue 签发令牌，返回令牌字符串与过期时间。
func (s *TokenService) Issue(claims *Claims) (string, time.Time, error) {
	if s == nil || len(s.secret) == 0 {
		return "", time.Time{}, ErrTokenInvalid
	}
	if claims == nil {
		return "", time.Time{}, ErrInvalidInput
	}

	now := s.nowUTC()
	expiresAt := now.Add(s.ttl)

	claims.Issuer = s.issuer
	claims.IssuedAt = now.Unix()
	claims.ExpiresAt = expiresAt.Unix()

	header := map[string]string{"alg": "HS256", "typ": "JWT"}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("service/auth: 序列化 JWT header 失败: %w", err)
	}
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("service/auth: 序列化 JWT payload 失败: %w", err)
	}

	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerJSON) + "." + enc.EncodeToString(payloadJSON)
	signature := s.sign([]byte(signingInput))

	return signingInput + "." + enc.EncodeToString(signature), expiresAt, nil
}

// Parse 校验令牌签名与有效期，返回载荷。
func (s *TokenService) Parse(token string) (*Claims, error) {
	if s == nil || len(s.secret) == 0 {
		return nil, ErrTokenInvalid
	}

	token = strings.TrimSpace(token)
	token = strings.TrimPrefix(token, "Bearer ")
	if token == "" {
		return nil, ErrTokenInvalid
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrTokenInvalid
	}

	enc := base64.RawURLEncoding
	headerJSON, err := enc.DecodeString(parts[0])
	if err != nil {
		return nil, ErrTokenInvalid
	}
	payloadJSON, err := enc.DecodeString(parts[1])
	if err != nil {
		return nil, ErrTokenInvalid
	}

	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, ErrTokenInvalid
	}
	if !strings.EqualFold(header.Alg, "HS256") {
		return nil, ErrTokenInvalid
	}

	signature, err := enc.DecodeString(parts[2])
	if err != nil {
		return nil, ErrTokenInvalid
	}

	expected := s.sign([]byte(parts[0] + "." + parts[1]))
	if subtle.ConstantTimeCompare(expected, signature) != 1 {
		return nil, ErrTokenInvalid
	}

	var claims Claims
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, ErrTokenInvalid
	}

	if claims.Issuer != "" && claims.Issuer != s.issuer {
		return nil, ErrTokenInvalid
	}
	if claims.UserID == 0 {
		return nil, ErrTokenInvalid
	}
	if claims.ExpiresAt <= s.nowUTC().Unix() {
		return nil, ErrTokenExpired
	}

	return &claims, nil
}

func (s *TokenService) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, s.secret)
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}

func (s *TokenService) nowUTC() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

// =============================================================================
// AuthService
// =============================================================================

// AuthService 认证与用户资料业务逻辑。
type AuthService struct {
	users  UserRepository
	tokens *TokenService
	now    func() time.Time
}

// NewAuthService 使用默认有效期创建认证服务。
func NewAuthService(users UserRepository, secret string) *AuthService {
	return NewAuthServiceWithToken(users, NewTokenService(secret, DefaultTokenTTL))
}

// NewAuthServiceWithToken 允许注入自定义 TokenService（便于测试与调整 TTL）。
func NewAuthServiceWithToken(users UserRepository, tokens *TokenService) *AuthService {
	if tokens == nil {
		tokens = NewTokenService("", DefaultTokenTTL)
	}
	return &AuthService{users: users, tokens: tokens, now: time.Now}
}

// Register 注册新用户并直接返回登录会话。
func (s *AuthService) Register(ctx context.Context, in RegisterInput) (*Session, error) {
	if s == nil || s.users == nil {
		return nil, ErrUserRepositoryNil
	}

	username, err := normalizeUsername(in.Username)
	if err != nil {
		return nil, err
	}
	email, err := normalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	password, err := normalizePassword(in.Password)
	if err != nil {
		return nil, err
	}
	nickname := normalizeNickname(in.Nickname)
	if nickname == "" {
		nickname = username
	}

	existing, err := s.users.FindByUsername(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("service/auth: 查询用户名失败: %w", err)
	}
	if existing != nil {
		return nil, ErrUserAlreadyExists
	}

	existingEmail, err := s.users.FindByEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("service/auth: 查询邮箱失败: %w", err)
	}
	if existingEmail != nil {
		return nil, ErrUserAlreadyExists
	}

	passwordHash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}

	now := s.nowUTC()
	user := &User{
		Username:     username,
		Email:        email,
		PasswordHash: passwordHash,
		Nickname:     nickname,
		Role:         RoleAuthor,
		Status:       StatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := s.users.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("service/auth: 创建用户失败: %w", err)
	}

	return s.buildSession(user)
}

// Login 使用用户名或邮箱 + 密码登录。
func (s *AuthService) Login(ctx context.Context, in LoginInput) (*Session, error) {
	if s == nil || s.users == nil {
		return nil, ErrUserRepositoryNil
	}

	identifier := strings.TrimSpace(in.Identifier)
	if identifier == "" || in.Password == "" {
		return nil, fmt.Errorf("%w: 用户名与密码不能为空", ErrInvalidInput)
	}

	var (
		user *User
		err  error
	)
	if strings.Contains(identifier, "@") {
		normalizedEmail, emailErr := normalizeEmail(identifier)
		if emailErr != nil {
			return nil, ErrInvalidCredential
		}
		user, err = s.users.FindByEmail(ctx, normalizedEmail)
	} else {
		user, err = s.users.FindByUsername(ctx, strings.ToLower(identifier))
	}
	if err != nil {
		return nil, fmt.Errorf("service/auth: 查询用户失败: %w", err)
	}
	if user == nil {
		return nil, ErrInvalidCredential
	}
	if !VerifyPassword(user.PasswordHash, in.Password) {
		return nil, ErrInvalidCredential
	}
	if user.Status == StatusDisabled {
		return nil, ErrUserDisabled
	}

	return s.buildSession(user)
}

// GetProfile 返回用户的安全信息。
func (s *AuthService) GetProfile(ctx context.Context, userID uint64) (*SessionUser, error) {
	if s == nil || s.users == nil {
		return nil, ErrUserRepositoryNil
	}
	if userID == 0 {
		return nil, fmt.Errorf("%w: userID 无效", ErrInvalidInput)
	}

	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("service/auth: 查询用户失败: %w", err)
	}
	if user == nil {
		return nil, ErrUserNotFound
	}
	return toSessionUser(user), nil
}

// UpdateProfile 更新昵称、头像与简介。
func (s *AuthService) UpdateProfile(ctx context.Context, userID uint64, nickname, avatar, bio string) (*SessionUser, error) {
	if s == nil || s.users == nil {
		return nil, ErrUserRepositoryNil
	}
	if userID == 0 {
		return nil, fmt.Errorf("%w: userID 无效", ErrInvalidInput)
	}

	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("service/auth: 查询用户失败: %w", err)
	}
	if user == nil {
		return nil, ErrUserNotFound
	}

	trimmedNickname := strings.TrimSpace(nickname)
	if len([]rune(trimmedNickname)) > maxNicknameLength {
		return nil, fmt.Errorf("%w: 昵称最长 %d 个字符", ErrInvalidInput, maxNicknameLength)
	}
	trimmedAvatar := strings.TrimSpace(avatar)
	if len(trimmedAvatar) > 512 {
		return nil, fmt.Errorf("%w: 头像地址过长", ErrInvalidInput)
	}
	trimmedBio := strings.TrimSpace(bio)
	if len([]rune(trimmedBio)) > maxBioLength {
		return nil, fmt.Errorf("%w: 简介最长 %d 个字符", ErrInvalidInput, maxBioLength)
	}

	if trimmedNickname != "" {
		user.Nickname = trimmedNickname
	}
	user.Avatar = trimmedAvatar
	user.Bio = trimmedBio
	user.UpdatedAt = s.nowUTC()

	if err := s.users.Update(ctx, user); err != nil {
		return nil, fmt.Errorf("service/auth: 更新用户资料失败: %w", err)
	}
	return toSessionUser(user), nil
}

// ChangePassword 修改密码，需要校验原密码。
func (s *AuthService) ChangePassword(ctx context.Context, userID uint64, oldPassword, newPassword string) error {
	if s == nil || s.users == nil {
		return ErrUserRepositoryNil
	}
	if userID == 0 {
		return fmt.Errorf("%w: userID 无效", ErrInvalidInput)
	}
	if oldPassword == "" || newPassword == "" {
		return fmt.Errorf("%w: 原密码与新密码不能为空", ErrInvalidInput)
	}

	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("service/auth: 查询用户失败: %w", err)
	}
	if user == nil {
		return ErrUserNotFound
	}
	if !VerifyPassword(user.PasswordHash, oldPassword) {
		return ErrOldPasswordWrong
	}

	normalized, err := normalizePassword(newPassword)
	if err != nil {
		return err
	}
	if VerifyPassword(user.PasswordHash, normalized) {
		return fmt.Errorf("%w: 新密码不能与原密码相同", ErrInvalidInput)
	}

	hash, err := HashPassword(normalized)
	if err != nil {
		return err
	}
	if err := s.users.UpdatePassword(ctx, userID, hash); err != nil {
		return fmt.Errorf("service/auth: 更新密码失败: %w", err)
	}
	return nil
}

// Authenticate 校验令牌并加载对应的用户，供 handler 中间件使用。
func (s *AuthService) Authenticate(ctx context.Context, token string) (*Claims, *User, error) {
	if s == nil || s.users == nil {
		return nil, nil, ErrUserRepositoryNil
	}

	claims, err := s.tokens.Parse(token)
	if err != nil {
		return nil, nil, err
	}

	user, err := s.users.FindByID(ctx, claims.UserID)
	if err != nil {
		return nil, nil, fmt.Errorf("service/auth: 查询令牌对应用户失败: %w", err)
	}
	if user == nil {
		return nil, nil, ErrUserNotFound
	}
	if user.Status == StatusDisabled {
		return nil, nil, ErrUserDisabled
	}
	return claims, user, nil
}

// ParseToken 仅校验令牌，不访问数据库。
func (s *AuthService) ParseToken(token string) (*Claims, error) {
	if s == nil {
		return nil, ErrTokenInvalid
	}
	return s.tokens.Parse(token)
}

// TokenTTL 返回当前令牌有效期。
func (s *AuthService) TokenTTL() time.Duration {
	if s == nil {
		return DefaultTokenTTL
	}
	return s.tokens.TTL()
}

// buildSession 签发令牌并组装会话。
func (s *AuthService) buildSession(user *User) (*Session, error) {
	if user == nil {
		return nil, ErrUserNotFound
	}

	claims := &Claims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
	}

	token, expiresAt, err := s.tokens.Issue(claims)
	if err != nil {
		return nil, err
	}

	return &Session{
		Token:     token,
		TokenType: "Bearer",
		ExpiresAt: expiresAt,
		User:      toSessionUser(user),
	}, nil
}

func (s *AuthService) nowUTC() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

// =============================================================================
// 工具函数
// =============================================================================

func toSessionUser(user *User) *SessionUser {
	if user == nil {
		return nil
	}
	nickname := user.Nickname
	if nickname == "" {
		nickname = user.Username
	}
	role := user.Role
	if role == "" {
		role = RoleAuthor
	}
	return &SessionUser{
		ID:        user.ID,
		Username:  user.Username,
		Email:     user.Email,
		Nickname:  nickname,
		Avatar:    user.Avatar,
		Bio:       user.Bio,
		Role:      role,
		CreatedAt: user.CreatedAt.Format(time.RFC3339),
	}
}

func normalizeUsername(raw string) (string, error) {
	username := strings.ToLower(strings.TrimSpace(raw))
	if len([]rune(username)) < minUsernameLength || len([]rune(username)) > maxUsernameLength {
		return "", fmt.Errorf("%w: 用户名长度需在 %d-%d 之间", ErrInvalidInput, minUsernameLength, maxUsernameLength)
	}
	if !usernamePattern.MatchString(username) {
		return "", fmt.Errorf("%w: 用户名只能包含字母、数字、下划线和短横线", ErrInvalidInput)
	}
	return username, nil
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", fmt.Errorf("%w: 邮箱不能为空", ErrInvalidInput)
	}
	if len(email) > maxEmailLength {
		return "", fmt.Errorf("%w: 邮箱过长", ErrInvalidInput)
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address == "" {
		return "", fmt.Errorf("%w: 邮箱格式不正确", ErrInvalidInput)
	}
	return addr.Address, nil
}

func normalizePassword(raw string) (string, error) {
	password := raw
	length := len([]rune(password))
	if length < minPasswordLength || length > maxPasswordLength {
		return "", fmt.Errorf("%w: 密码长度需在 %d-%d 之间", ErrInvalidInput, minPasswordLength, maxPasswordLength)
	}
	hasLetter, hasDigit := false, false
	for _, r := range password {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			hasLetter = true
		case r >= '0' && r <= '9':
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return "", fmt.Errorf("%w: 密码需同时包含字母和数字", ErrPasswordTooWeak)
	}
	return password, nil
}

func normalizeNickname(raw string) string {
	nickname := strings.TrimSpace(raw)
	runes := []rune(nickname)
	if len(runes) > maxNicknameLength {
		nickname = string(runes[:maxNicknameLength])
	}
	return nickname
}
