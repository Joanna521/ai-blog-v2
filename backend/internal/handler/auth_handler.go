package handler

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 认证模块 (Auth Handler)
//
// 建议路由注册：
//   POST /api/auth/register -> RegisterHandler
//   POST /api/auth/login    -> LoginHandler
//   POST /api/auth/logout   -> LogoutHandler
//   GET  /api/auth/me       -> AuthMiddleware(CurrentUserHandler)
//   POST /api/auth/password -> AuthMiddleware(ChangePasswordHandler)
//
// 说明：本文件当前使用进程内存存储 + HMAC 自签 Token，
// 全部基于 Go 标准库实现，无需引入第三方依赖即可编译运行。
// 后续接入 GORM/SQLite 时，只需替换 authUsers 相关读写函数即可。
// ============================================================

// ---------------------- 数据模型 ----------------------

// AuthUser 后台用户模型
type AuthUser struct {
	ID        uint64    `json:"id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	Nickname  string    `json:"nickname"`
	Role      string    `json:"role"`
	Password  string    `json:"-"`
	Salt      string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

// LoginRequest 登录请求体
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// RegisterRequest 注册请求体
type RegisterRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Email    string `json:"email"`
	Nickname string `json:"nickname"`
}

// ChangePasswordRequest 修改密码请求体
type ChangePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// TokenClaims Token 载荷
type TokenClaims struct {
	UserID   uint64 `json:"uid"`
	Username string `json:"username"`
	Role     string `json:"role"`
	ExpireAt int64  `json:"exp"`
}

// LoginData 登录成功返回数据
type LoginData struct {
	Token    string    `json:"token"`
	ExpireAt time.Time `json:"expire_at"`
	User     *AuthUser `json:"user"`
}

// authResp 统一响应结构
type authResp struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	Data interface{} `json:"data,omitempty"`
}

// ---------------------- 内存存储 ----------------------

const (
	// authTokenTTL Token 有效期
	authTokenTTL = 24 * time.Hour
	// authCtxKey 上下文 key
	authCtxKey contextKey = "auth_user"
)

type contextKey string

var (
	authMu        sync.RWMutex
	authUsers     = map[string]*AuthUser{} // key: username
	authBlacklist = map[string]int64{}     // key: token, value: 过期时间戳
	authSeq       uint64
)

func init() {
	// 预置默认管理员，方便系统首次启动即可登录
	if _, err := createUser("admin", "admin123", "admin@example.com", "站长", "admin"); err != nil {
		return
	}
}

func createUser(username, password, email, nickname, role string) (*AuthUser, error) {
	authMu.Lock()
	defer authMu.Unlock()

	if _, ok := authUsers[username]; ok {
		return nil, errors.New("用户名已存在")
	}
	if role == "" {
		role = "author"
	}
	if nickname == "" {
		nickname = username
	}

	authSeq++
	salt := newSalt()
	user := &AuthUser{
		ID:        authSeq,
		Username:  username,
		Email:     email,
		Nickname:  nickname,
		Role:      role,
		Password:  hashPassword(password, salt),
		Salt:      salt,
		CreatedAt: time.Now(),
	}
	authUsers[username] = user
	return user, nil
}

func findUser(username string) *AuthUser {
	authMu.RLock()
	defer authMu.RUnlock()
	u, ok := authUsers[username]
	if !ok {
		return nil
	}
	cp := *u
	return &cp
}

func findUserByID(id uint64) *AuthUser {
	authMu.RLock()
	defer authMu.RUnlock()
	for _, u := range authUsers {
		if u.ID == id {
			cp := *u
			return &cp
		}
	}
	return nil
}

// ---------------------- 密码与 Token ----------------------

func newSalt() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))
	}
	return hex.EncodeToString(b)
}

// hashPassword 使用多轮 SHA-256 做简单密钥拉伸（纯标准库实现）
func hashPassword(password, salt string) string {
	sum := sha256.Sum256([]byte(salt + ":" + password))
	for i := 0; i < 10000; i++ {
		sum = sha256.Sum256(sum[:])
	}
	return hex.EncodeToString(sum[:])
}

func verifyPassword(password, salt, hashed string) bool {
	got := hashPassword(password, salt)
	return subtle.ConstantTimeCompare([]byte(got), []byte(hashed)) == 1
}

func jwtSecret() []byte {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		return []byte(s)
	}
	return []byte("ai-blog-v2-default-secret-change-me")
}

func signToken(claims *TokenClaims) (string, error) {
	if claims == nil {
		return "", errors.New("claims 不能为空")
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payload)

	mac := hmac.New(sha256.New, jwtSecret())
	mac.Write([]byte(payloadB64))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payloadB64 + "." + sig, nil
}

func parseToken(token string) (*TokenClaims, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("未提供登录凭证")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, errors.New("登录凭证格式不正确")
	}

	mac := hmac.New(sha256.New, jwtSecret())
	mac.Write([]byte(parts[0]))
	expect := mac.Sum(nil)

	got, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("登录凭证签名无效")
	}
	if !hmac.Equal(expect, got) {
		return nil, errors.New("登录凭证签名无效")
	}

	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("登录凭证内容无效")
	}

	var claims TokenClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, errors.New("登录凭证内容无效")
	}
	if time.Now().Unix() > claims.ExpireAt {
		return nil, errors.New("登录已过期，请重新登录")
	}
	return &claims, nil
}

func issueToken(user *AuthUser) (string, time.Time, error) {
	expire := time.Now().Add(authTokenTTL)
	token, err := signToken(&TokenClaims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		ExpireAt: expire.Unix(),
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expire, nil
}

func blacklistToken(token string) {
	authMu.Lock()
	defer authMu.Unlock()
	now := time.Now().Unix()
	for k, exp := range authBlacklist {
		if exp < now {
			delete(authBlacklist, k)
		}
	}
	authBlacklist[token] = now + int64(authTokenTTL.Seconds())
}

func isTokenBlacklisted(token string) bool {
	authMu.RLock()
	defer authMu.RUnlock()
	_, ok := authBlacklist[token]
	return ok
}

// ---------------------- 工具函数 ----------------------

func authWriteJSON(w http.ResponseWriter, status int, resp authResp) {
	authSetCORS(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func authSetCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
}

func authReadJSON(r *http.Request, v interface{}) error {
	if r.Body == nil {
		return errors.New("请求体不能为空")
	}
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// bearerToken 从 Authorization 头或 Cookie 中提取 token
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if h != "" {
		if strings.HasPrefix(strings.ToLower(h), "bearer ") {
			return strings.TrimSpace(h[len("bearer "):])
		}
		return strings.TrimSpace(h)
	}
	if c, err := r.Cookie("token"); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

// ---------------------- 中间件 ----------------------

// AuthMiddleware 校验登录态，成功后把用户放入 context
func AuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			authSetCORS(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		token := bearerToken(r)
		if isTokenBlacklisted(token) {
			authWriteJSON(w, http.StatusUnauthorized, authResp{Code: 401, Msg: "登录已失效，请重新登录"})
			return
		}

		claims, err := parseToken(token)
		if err != nil {
			authWriteJSON(w, http.StatusUnauthorized, authResp{Code: 401, Msg: err.Error()})
			return
		}

		user := findUserByID(claims.UserID)
		if user == nil || user.Username != claims.Username {
			authWriteJSON(w, http.StatusUnauthorized, authResp{Code: 401, Msg: "用户不存在或已被禁用"})
			return
		}

		ctx := context.WithValue(r.Context(), authCtxKey, user)
		next(w, r.WithContext(ctx))
	}
}

// CurrentUserFromContext 供其它 handler 获取当前登录用户
func CurrentUserFromContext(r *http.Request) *AuthUser {
	u, _ := r.Context().Value(authCtxKey).(*AuthUser)
	return u
}

// ---------------------- Handler ----------------------

// RegisterHandler 用户注册 POST /api/auth/register
func RegisterHandler(w http.ResponseWriter, r *http.Request) {
	authSetCORS(w)
	if r.Method != http.MethodPost {
		authWriteJSON(w, http.StatusMethodNotAllowed, authResp{Code: 405, Msg: "仅支持 POST 请求"})
		return
	}

	var req RegisterRequest
	if err := authReadJSON(r, &req); err != nil {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "请求参数格式错误: " + err.Error()})
		return
	}

	username := strings.TrimSpace(req.Username)
	password := strings.TrimSpace(req.Password)
	if len(username) < 3 || len(username) > 32 {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "用户名长度需在 3-32 位之间"})
		return
	}
	if len(password) < 6 {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "密码长度不能少于 6 位"})
		return
	}

	user, err := createUser(username, password, strings.TrimSpace(req.Email), req.Nickname, "author")
	if err != nil {
		authWriteJSON(w, http.StatusConflict, authResp{Code: 409, Msg: err.Error()})
		return
	}

	token, expire, err := issueToken(user)
	if err != nil {
		authWriteJSON(w, http.StatusInternalServerError, authResp{Code: 500, Msg: "签发登录凭证失败"})
		return
	}

	authWriteJSON(w, http.StatusOK, authResp{
		Code: 0,
		Msg:  "注册成功",
		Data: LoginData{Token: token, ExpireAt: expire, User: user},
	})
}

// LoginHandler 用户登录 POST /api/auth/login
func LoginHandler(w http.ResponseWriter, r *http.Request) {
	authSetCORS(w)
	if r.Method != http.MethodPost {
		authWriteJSON(w, http.StatusMethodNotAllowed, authResp{Code: 405, Msg: "仅支持 POST 请求"})
		return
	}

	var req LoginRequest
	if err := authReadJSON(r, &req); err != nil {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "请求参数格式错误: " + err.Error()})
		return
	}

	username := strings.TrimSpace(req.Username)
	if username == "" || req.Password == "" {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "用户名和密码不能为空"})
		return
	}

	user := findUser(username)
	if user == nil || !verifyPassword(req.Password, user.Salt, user.Password) {
		authWriteJSON(w, http.StatusUnauthorized, authResp{Code: 401, Msg: "用户名或密码错误"})
		return
	}

	token, expire, err := issueToken(user)
	if err != nil {
		authWriteJSON(w, http.StatusInternalServerError, authResp{Code: 500, Msg: "签发登录凭证失败"})
		return
	}

	authWriteJSON(w, http.StatusOK, authResp{
		Code: 0,
		Msg:  "登录成功",
		Data: LoginData{Token: token, ExpireAt: expire, User: user},
	})
}

// LogoutHandler 退出登录 POST /api/auth/logout
func LogoutHandler(w http.ResponseWriter, r *http.Request) {
	authSetCORS(w)
	if r.Method != http.MethodPost {
		authWriteJSON(w, http.StatusMethodNotAllowed, authResp{Code: 405, Msg: "仅支持 POST 请求"})
		return
	}

	token := bearerToken(r)
	if token != "" {
		blacklistToken(token)
	}

	// 同时清除浏览器 Cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})

	authWriteJSON(w, http.StatusOK, authResp{Code: 0, Msg: "已退出登录"})
}

// CurrentUserHandler 获取当前登录用户 GET /api/auth/me
func CurrentUserHandler(w http.ResponseWriter, r *http.Request) {
	authSetCORS(w)
	if r.Method != http.MethodGet {
		authWriteJSON(w, http.StatusMethodNotAllowed, authResp{Code: 405, Msg: "仅支持 GET 请求"})
		return
	}

	user := CurrentUserFromContext(r)
	if user == nil {
		authWriteJSON(w, http.StatusUnauthorized, authResp{Code: 401, Msg: "未登录"})
		return
	}

	authWriteJSON(w, http.StatusOK, authResp{Code: 0, Msg: "ok", Data: user})
}

// ChangePasswordHandler 修改密码 POST /api/auth/password
func ChangePasswordHandler(w http.ResponseWriter, r *http.Request) {
	authSetCORS(w)
	if r.Method != http.MethodPost {
		authWriteJSON(w, http.StatusMethodNotAllowed, authResp{Code: 405, Msg: "仅支持 POST 请求"})
		return
	}

	user := CurrentUserFromContext(r)
	if user == nil {
		authWriteJSON(w, http.StatusUnauthorized, authResp{Code: 401, Msg: "未登录"})
		return
	}

	var req ChangePasswordRequest
	if err := authReadJSON(r, &req); err != nil {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "请求参数格式错误: " + err.Error()})
		return
	}
	if len(req.NewPassword) < 6 {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "新密码长度不能少于 6 位"})
		return
	}

	full := findUser(user.Username)
	if full == nil || !verifyPassword(req.OldPassword, full.Salt, full.Password) {
		authWriteJSON(w, http.StatusBadRequest, authResp{Code: 400, Msg: "原密码不正确"})
		return
	}

	authMu.Lock()
	full.Salt = newSalt()
	full.Password = hashPassword(req.NewPassword, full.Salt)
	authMu.Unlock()

	// 修改密码后使当前 token 失效，强制重新登录
	blacklistToken(bearerToken(r))

	authWriteJSON(w, http.StatusOK, authResp{Code: 0, Msg: "密码修改成功，请重新登录"})
}
