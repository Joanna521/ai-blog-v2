package util

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// 密码哈希工具：仅依赖 Go 标准库实现 PBKDF2-HMAC-SHA256，
// 避免引入第三方依赖导致 go.mod / vendor 不一致的问题。
//
// 存储格式（明文拼接，便于后续算法平滑升级）：
//   pbkdf2-sha256$迭代次数$saltHex$hashHex
const (
	// algorithmID 算法标识，写入哈希串首段
	algorithmID = "pbkdf2-sha256"

	// defaultIterations 默认迭代次数，兼顾安全与登录耗时（约 50~100ms）
	defaultIterations = 60000

	// maxIterations 迭代次数上限，防止异常数据导致 CPU 被打满
	maxIterations = 500000

	// saltBytes 随机盐长度（字节）
	saltBytes = 16

	// keyBytes 派生密钥长度（字节）
	keyBytes = 32

	// MinPasswordLength 最小密码长度
	MinPasswordLength = 6

	// MaxPasswordLength 最大密码长度，防止超长输入造成资源浪费
	MaxPasswordLength = 72

	// hashParts 哈希串字段数量：算法$迭代次数$salt$hash
	hashParts = 4
)

var (
	// ErrEmptyPassword 密码为空
	ErrEmptyPassword = errors.New("password cannot be empty")
	// ErrPasswordTooShort 密码过短
	ErrPasswordTooShort = errors.New("password is too short")
	// ErrPasswordTooLong 密码过长
	ErrPasswordTooLong = errors.New("password is too long")
	// ErrWeakPassword 密码强度不足
	ErrWeakPassword = errors.New("password is too weak")
	// ErrEmptyHash 待校验的哈希值为空
	ErrEmptyHash = errors.New("password hash cannot be empty")
	// ErrInvalidHash 哈希串格式非法
	ErrInvalidHash = errors.New("invalid password hash format")
	// ErrUnsupportedAlgorithm 不支持的哈希算法
	ErrUnsupportedAlgorithm = errors.New("unsupported password hash algorithm")
	// ErrInvalidIterations 迭代次数非法
	ErrInvalidIterations = errors.New("invalid password hash iterations")
	// ErrRandomRead 随机数读取失败
	ErrRandomRead = errors.New("read random bytes failed")
)

// HashPassword 使用默认参数对明文密码加盐哈希。
// 每次调用都会生成新的随机盐，因此同一密码多次哈希结果不同。
func HashPassword(password string) (string, error) {
	return HashPasswordWithIterations(password, defaultIterations)
}

// HashPasswordWithIterations 使用指定迭代次数哈希密码，便于灰度提升安全强度。
func HashPasswordWithIterations(password string, iterations int) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	if iterations <= 0 {
		iterations = defaultIterations
	}
	if iterations > maxIterations {
		iterations = maxIterations
	}

	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("%w: %v", ErrRandomRead, err)
	}

	key := pbkdf2SHA256([]byte(password), salt, iterations, keyBytes)
	if len(key) == 0 {
		return "", errors.New("derive password key failed")
	}

	return fmt.Sprintf("%s$%d$%s$%s",
		algorithmID,
		iterations,
		hex.EncodeToString(salt),
		hex.EncodeToString(key),
	), nil
}

// VerifyPassword 校验明文密码与存储的哈希是否匹配。
// 使用 hmac 常量时间比较，避免时序攻击。
// 当哈希串非法时返回 (false, error)，调用方可据此判断“需要重置密码”。
func VerifyPassword(hashedPassword, password string) (bool, error) {
	if strings.TrimSpace(hashedPassword) == "" {
		return false, ErrEmptyHash
	}
	if password == "" {
		return false, ErrEmptyPassword
	}

	fields := strings.Split(hashedPassword, "$")
	if len(fields) != hashParts {
		return false, ErrInvalidHash
	}
	if fields[0] != algorithmID {
		return false, ErrUnsupportedAlgorithm
	}

	iterations, err := strconv.Atoi(fields[1])
	if err != nil || iterations <= 0 || iterations > maxIterations {
		return false, ErrInvalidIterations
	}

	salt, err := hex.DecodeString(fields[2])
	if err != nil || len(salt) == 0 {
		return false, ErrInvalidHash
	}

	want, err := hex.DecodeString(fields[3])
	if err != nil || len(want) == 0 {
		return false, ErrInvalidHash
	}

	got := pbkdf2SHA256([]byte(password), salt, iterations, len(want))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// NeedRehash 判断旧哈希是否需要用当前默认参数重新哈希。
// 典型用法：登录成功后，若返回 true 则用 HashPassword 重新生成并落库。
func NeedRehash(hashedPassword string) bool {
	fields := strings.Split(strings.TrimSpace(hashedPassword), "$")
	if len(fields) != hashParts {
		return true
	}
	if fields[0] != algorithmID {
		return true
	}
	iterations, err := strconv.Atoi(fields[1])
	if err != nil {
		return true
	}
	return iterations < defaultIterations
}

// ValidatePassword 校验密码的基础合法性（长度限制）。
func ValidatePassword(password string) error {
	if password == "" {
		return ErrEmptyPassword
	}
	if len(password) < MinPasswordLength {
		return fmt.Errorf("%w: minimum length is %d", ErrPasswordTooShort, MinPasswordLength)
	}
	if len(password) > MaxPasswordLength {
		return fmt.Errorf("%w: maximum length is %d", ErrPasswordTooLong, MaxPasswordLength)
	}
	return nil
}

// CheckPasswordStrength 校验密码强度：
// 至少包含字母与数字，且不能是纯数字、纯字母或常见弱密码。
func CheckPasswordStrength(password string) error {
	if err := ValidatePassword(password); err != nil {
		return err
	}

	var (
		hasLetter bool
		hasDigit  bool
	)
	for _, r := range password {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}

	if !hasLetter || !hasDigit {
		return fmt.Errorf("%w: password must contain both letters and digits", ErrWeakPassword)
	}

	lower := strings.ToLower(strings.TrimSpace(password))
	for _, weak := range weakPasswordList {
		if lower == weak {
			return fmt.Errorf("%w: password is too common", ErrWeakPassword)
		}
	}
	return nil
}

// weakPasswordList 常见弱密码黑名单（小写）。
var weakPasswordList = []string{
	"123456", "12345678", "123456789", "654321",
	"password", "password1", "passw0rd", "p@ssword",
	"admin", "admin123", "admin888", "root", "root123",
	"qwerty", "qwerty123", "abc123", "abc123456",
	"iloveyou", "woaini1314", "5201314", "a123456",
}

// pbkdf2SHA256 标准 PBKDF2 实现（RFC 2898），使用 HMAC-SHA256 作为伪随机函数。
func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	if iterations <= 0 || keyLen <= 0 {
		return nil
	}

	prf := hmac.New(sha256.New, password)
	hLen := prf.Size()
	blocks := (keyLen + hLen - 1) / hLen

	out := make([]byte, 0, blocks*hLen)
	blockIndex := make([]byte, 4)
	tmp := make([]byte, hLen)

	for block := 1; block <= blocks; block++ {
		// U1 = PRF(password, salt || INT(block))
		prf.Reset()
		prf.Write(salt)
		blockIndex[0] = byte(uint32(block) >> 24)
		blockIndex[1] = byte(uint32(block) >> 16)
		blockIndex[2] = byte(uint32(block) >> 8)
		blockIndex[3] = byte(uint32(block))
		prf.Write(blockIndex)
		u := prf.Sum(nil)

		// T = U1 ^ U2 ^ ... ^ Uc
		t := make([]byte, hLen)
		copy(t, u)
		for i := 1; i < iterations; i++ {
			prf.Reset()
			tmp = prf.Sum(tmp[:0])
			for j := range t {
				t[j] ^= tmp[j]
			}
		}

		out = append(out, t...)
	}

	return out[:keyLen]
}
