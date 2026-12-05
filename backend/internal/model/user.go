package model

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// 常量定义
// ---------------------------------------------------------------------------

const (
	// 用户角色
	RoleAdmin  = "admin"  // 管理员：可管理所有文章、用户与评论
	RoleAuthor = "author" // 作者：可发布与管理自己的文章
	RoleReader = "reader" // 读者：只能浏览与评论

	// 用户状态
	StatusActive   = 1 // 正常
	StatusDisabled = 0 // 已禁用
)

const (
	// 密码哈希参数（仅依赖 Go 标准库实现 PBKDF2-HMAC-SHA256）
	PasswordHashScheme     = "pbkdf2-sha256"
	PasswordHashIterations = 10000
	PasswordSaltBytes      = 16
	PasswordKeyBytes       = 32

	// 字段长度限制
	UsernameMinLen = 3
	UsernameMaxLen = 32
	NicknameMaxLen = 32
	EmailMaxLen    = 128
	BioMaxLen      = 2000
	AvatarMaxLen   = 255

	// 密码最小长度
	PasswordMinLen = 6
)

var (
	ErrEmptyPassword    = errors.New("密码不能为空")
	ErrPasswordTooShort = fmt.Errorf("密码长度至少 %d 位", PasswordMinLen)
	ErrInvalidPassword  = errors.New("用户名或密码错误")
	ErrUserNotFound     = errors.New("用户不存在")
	ErrUserDisabled     = errors.New("账号已被禁用")
	ErrInvalidUsername  = errors.New("用户名需为 3-32 位，仅支持中英文、数字、下划线或短横线")
	ErrInvalidEmail     = errors.New("邮箱格式不正确")
	ErrUnsupportedHash  = errors.New("不支持的密码哈希格式")
	ErrInvalidRole      = errors.New("非法的用户角色")
)

var (
	usernamePattern = regexp.MustCompile(`^[\p{L}\p{N}_-]{3,32}$`)
	emailPattern    = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$`)
)

// ---------------------------------------------------------------------------
// 用户模型
// ---------------------------------------------------------------------------

// User 博客用户实体，对应数据库表 users。
type User struct {
	ID          uint           `gorm:"primaryKey;autoIncrement" json:"id"`
	Username    string         `gorm:"column:username;type:varchar(32);uniqueIndex;not null" json:"username"`
	Email       string         `gorm:"column:email;type:varchar(128);uniqueIndex;not null" json:"email"`
	Password    string         `gorm:"column:password;type:varchar(255);not null" json:"-"`
	Nickname    string         `gorm:"column:nickname;type:varchar(32)" json:"nickname"`
	Avatar      string         `gorm:"column:avatar;type:varchar(255)" json:"avatar"`
	Bio         string         `gorm:"column:bio;type:text" json:"bio"`
	Role        string         `gorm:"column:role;type:varchar(16);not null;default:reader" json:"role"`
	Status      int            `gorm:"column:status;type:int;not null;default:1" json:"status"`
	LastLoginAt *time.Time     `gorm:"column:last_login_at" json:"last_login_at"`
	CreatedAt   time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定 GORM 表名。
func (User) TableName() string {
	return "users"
}

// BeforeSave 在持久化前完成字段规整、校验与密码哈希。
func (u *User) BeforeSave(tx *gorm.DB) error {
	u.normalize()

	if err := u.Validate(); err != nil {
		return err
	}

	// 仅在密码为明文时进行哈希，避免二次哈希导致无法登录
	if u.Password != "" && !IsHashedPassword(u.Password) {
		hashed, err := HashPassword(u.Password)
		if err != nil {
			return err
		}
		u.Password = hashed
	}

	if u.Nickname == "" {
		u.Nickname = u.Username
	}
	if u.Role == "" {
		u.Role = RoleReader
	}
	if u.ID == 0 && u.Status == 0 {
		u.Status = StatusActive
	}
	return nil
}

// normalize 去除首尾空白并做长度截断保护。
func (u *User) normalize() {
	u.Username = strings.TrimSpace(u.Username)
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	u.Nickname = strings.TrimSpace(u.Nickname)
	u.Avatar = strings.TrimSpace(u.Avatar)
	u.Bio = strings.TrimSpace(u.Bio)
	u.Role = strings.TrimSpace(u.Role)

	if len(u.Nickname) > NicknameMaxLen {
		rune := []rune(u.Nickname)
		if len(rune) > NicknameMaxLen {
			u.Nickname = string(rune[:NicknameMaxLen])
		}
	}
	if len(u.Avatar) > AvatarMaxLen {
		rune := []rune(u.Avatar)
		if len(rune) > AvatarMaxLen {
			u.Avatar = string(rune[:AvatarMaxLen])
		}
	}
	if len(u.Bio) > BioMaxLen {
		rune := []rune(u.Bio)
		if len(rune) > BioMaxLen {
			u.Bio = string(rune[:BioMaxLen])
		}
	}
}

// Validate 校验用户核心字段的合法性（不校验密码是否已哈希）。
func (u *User) Validate() error {
	if !usernamePattern.MatchString(u.Username) {
		return ErrInvalidUsername
	}
	if len(u.Username) > UsernameMaxLen {
		return ErrInvalidUsername
	}
	if len(u.Email) == 0 || len(u.Email) > EmailMaxLen || !emailPattern.MatchString(u.Email) {
		return ErrInvalidEmail
	}
	switch u.Role {
	case "", RoleAdmin, RoleAuthor, RoleReader:
	default:
		return ErrInvalidRole
	}
	if u.Status != StatusActive && u.Status != StatusDisabled {
		u.Status = StatusActive
	}
	return nil
}

// SetPassword 设置明文密码（会在保存时自动哈希）。
func (u *User) SetPassword(plain string) error {
	if strings.TrimSpace(plain) == "" {
		return ErrEmptyPassword
	}
	if len([]rune(plain)) < PasswordMinLen {
		return ErrPasswordTooShort
	}
	u.Password = plain
	return nil
}

// CheckPassword 校验明文密码是否与存储的哈希匹配。
func (u *User) CheckPassword(plain string) bool {
	ok, err := VerifyPassword(u.Password, plain)
	if err != nil {
		return false
	}
	return ok
}

// IsAdmin 是否为管理员。
func (u *User) IsAdmin() bool {
	return u.Role == RoleAdmin
}

// CanPublish 是否具备发布文章的权限。
func (u *User) CanPublish() bool {
	return u.Role == RoleAdmin || u.Role == RoleAuthor
}

// IsEnabled 账号是否可用。
func (u *User) IsEnabled() bool {
	return u.Status == StatusActive
}

// TouchLastLogin 记录最近登录时间。
func (u *User) TouchLastLogin() {
	now := time.Now()
	u.LastLoginAt = &now
}

// Public 返回可安全下发给前端的用户信息（不含密码哈希）。
func (u *User) Public() UserPublic {
	return UserPublic{
		ID:        u.ID,
		Username:  u.Username,
		Nickname:  u.Nickname,
		Avatar:    u.Avatar,
		Bio:       u.Bio,
		Role:      u.Role,
		CreatedAt: u.CreatedAt,
	}
}

// ---------------------------------------------------------------------------
// 对外传输对象
// ---------------------------------------------------------------------------

// UserPublic 用户公开信息。
type UserPublic struct {
	ID        uint      `json:"id"`
	Username  string    `json:"username"`
	Nickname  string    `json:"nickname"`
	Avatar    string    `json:"avatar"`
	Bio       string    `json:"bio"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// RegisterRequest 注册请求体。
type RegisterRequest struct {
	Username string `json:"username" binding:"required"`
	Email    string `json:"email" binding:"required"`
	Password string `json:"password" binding:"required"`
	Nickname string `json:"nickname"`
}

// ToUser 将注册请求转换为待落库的用户实体。
func (r *RegisterRequest) ToUser() *User {
	return &User{
		Username: r.Username,
		Email:    r.Email,
		Password: r.Password,
		Nickname: r.Nickname,
		Role:     RoleAuthor,
		Status:   StatusActive,
	}
}

// LoginRequest 登录请求体，支持用户名或邮箱登录。
type LoginRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password" binding:"required"`
}

// Account 返回登录标识（用户名优先，其次邮箱）。
func (r *LoginRequest) Account() string {
	if v := strings.TrimSpace(r.Username); v != "" {
		return v
	}
	return strings.ToLower(strings.TrimSpace(r.Email))
}

// UpdateUserRequest 更新个人资料请求体，指针字段表示“未提交则不修改”。
type UpdateUserRequest struct {
	Nickname *string `json:"nickname"`
	Avatar   *string `json:"avatar"`
	Bio      *string `json:"bio"`
	Password string  `json:"password"`
}

// Apply 将请求中的字段应用到用户实体。
func (r *UpdateUserRequest) Apply(u *User) {
	if r == nil || u == nil {
		return
	}
	if r.Nickname != nil {
		u.Nickname = *r.Nickname
	}
	if r.Avatar != nil {
		u.Avatar = *r.Avatar
	}
	if r.Bio != nil {
		u.Bio = *r.Bio
	}
}

// ---------------------------------------------------------------------------
// 密码哈希工具（PBKDF2-HMAC-SHA256，纯标准库实现）
// ---------------------------------------------------------------------------

// HashPassword 生成形如 pbkdf2-sha256$iterations$salt$key 的密码哈希串。
func HashPassword(plain string) (string, error) {
	if strings.TrimSpace(plain) == "" {
		return "", ErrEmptyPassword
	}
	if len([]rune(plain)) < PasswordMinLen {
		return "", ErrPasswordTooShort
	}

	salt := make([]byte, PasswordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("生成密码盐失败: %w", err)
	}

	key := pbkdf2(sha256.New, plain, salt, PasswordHashIterations, PasswordKeyBytes)
	return fmt.Sprintf("%s$%d$%s$%s",
		PasswordHashScheme,
		PasswordHashIterations,
		base64.RawURLEncoding.EncodeToString(salt),
		hex.EncodeToString(key),
	), nil
}

// IsHashedPassword 判断字符串是否已经是本系统生成的哈希格式。
func IsHashedPassword(value string) bool {
	parts := strings.Split(strings.TrimSpace(value), "$")
	return len(parts) == 4 && parts[0] == PasswordHashScheme
}

// VerifyPassword 校验明文密码与哈希串是否匹配（常量时间比较）。
func VerifyPassword(hashed, plain string) (bool, error) {
	if strings.TrimSpace(hashed) == "" {
		return false, ErrUnsupportedHash
	}
	if strings.TrimSpace(plain) == "" {
		return false, nil
	}

	parts := strings.Split(strings.TrimSpace(hashed), "$")
	if len(parts) != 4 || parts[0] != PasswordHashScheme {
		return false, ErrUnsupportedHash
	}

	iterations, err := strconv.Atoi(parts[2])
	if err != nil || iterations < 1 {
		return false, ErrUnsupportedHash
	}

	salt, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(salt) == 0 {
		return false, ErrUnsupportedHash
	}

	expected, err := hex.DecodeString(parts[3])
	if err != nil || len(expected) == 0 {
		return false, ErrUnsupportedHash
	}

	actual := pbkdf2(sha256.New, plain, salt, iterations, len(expected))
	if subtle.ConstantTimeCompare(actual, expected) != 1 {
		return false, nil
	}
	return true, nil
}

// pbkdf2 标准 PBKDF2 派生函数实现，避免引入第三方加密依赖。
func pbkdf2(h func() hash.Hash, password string, salt []byte, iterations, keyLength int) []byte {
	if iterations < 1 {
		iterations = 1
	}
	if keyLength <= 0 {
		return nil
	}

	prf := hmac.New(h, []byte(password))
	key := make([]byte, 0, keyLength)
	var counter [4]byte

	for block := uint32(1); len(key) < keyLength; block++ {
		counter[0] = byte(block >> 24)
		counter[1] = byte(block >> 16)
		counter[2] = byte(block >> 8)
		counter[3] = byte(block)

		prf.Reset()
		prf.Write(salt)
		prf.Write(counter[:])

		u := prfDigest(prf)
		t := make([]byte, len(u))
		copy(t, u)

		for i := 1; i < iterations; i++ {
			prf.Reset()
			prf.Write(u)
			u = prfDigest(prf)
			for j := range t {
				t[j] ^= u[j]
			}
		}

		key = append(key, t...)
	}

	return key[:keyLength]
}

// prfDigest 仅取出 HMAC 的摘要部分（丢弃 Sum 携带的累积状态前缀）。
func prfDigest(prf hash.Hash) []byte {
	sum := prf.Sum(nil)
	size := prf.Size()
	out := make([]byte, size)
	copy(out, sum[len(sum)-size:])
	return out
}
