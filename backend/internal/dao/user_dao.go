package dao

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	// TableNameUsers 用户表名。
	TableNameUsers = "users"

	// DefaultDSN 默认 SQLite 数据源文件。
	DefaultDSN = "blog.db"

	defaultPage     = 1
	defaultPageSize = 20
	maxPageSize     = 100
)

var (
	// ErrUserNotFound 用户不存在。
	ErrUserNotFound = errors.New("dao: user not found")
	// ErrUserAlreadyExists 用户名或邮箱已存在。
	ErrUserAlreadyExists = errors.New("dao: user already exists")
	// ErrInvalidUser 用户参数非法。
	ErrInvalidUser = errors.New("dao: invalid user")
	// ErrNoDB 数据库尚未初始化。
	ErrNoDB = errors.New("dao: database not initialized")
)

// UserRole 用户角色。
type UserRole string

const (
	RoleAdmin  UserRole = "admin"
	RoleAuthor UserRole = "author"
	RoleReader UserRole = "reader"
)

// 用户状态。
const (
	StatusDisabled = 0
	StatusActive   = 1
)

// User 用户模型。
type User struct {
	ID           uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	Username     string     `gorm:"column:username;type:varchar(64);uniqueIndex;not null" json:"username"`
	Email        string     `gorm:"column:email;type:varchar(128);uniqueIndex;not null" json:"email"`
	PasswordHash string     `gorm:"column:password_hash;type:varchar(128);not null" json:"-"`
	Nickname     string     `gorm:"column:nickname;type:varchar(64)" json:"nickname"`
	Avatar       string     `gorm:"column:avatar;type:varchar(255)" json:"avatar"`
	Bio          string     `gorm:"column:bio;type:varchar(512)" json:"bio"`
	Role         UserRole   `gorm:"column:role;type:varchar(16);not null;default:reader" json:"role"`
	Status       int        `gorm:"column:status;not null;default:1" json:"status"`
	LoginCount   int        `gorm:"column:login_count;not null;default:0" json:"login_count"`
	LastLoginAt  *time.Time `gorm:"column:last_login_at" json:"last_login_at"`
	CreatedAt    time.Time  `gorm:"column:created_at" json:"created_at"`
	UpdatedAt    time.Time  `gorm:"column:updated_at" json:"updated_at"`
}

// TableName 指定表名。
func (User) TableName() string {
	return TableNameUsers
}

// UserFilter 用户列表查询条件。
type UserFilter struct {
	Keyword  string // 模糊匹配 username / email / nickname
	Role     string // 角色过滤，空表示不过滤
	Status   *int   // 状态过滤，nil 表示不过滤
	Page     int    // 页码，从 1 开始
	PageSize int    // 每页数量
}

var (
	dbOnce sync.Once
	db     *gorm.DB
	dbInit error
)

// InitDB 初始化全局数据库连接（仅生效一次），并自动迁移用户表。
func InitDB(dsn string) (*gorm.DB, error) {
	dbOnce.Do(func() {
		if strings.TrimSpace(dsn) == "" {
			dsn = DefaultDSN
		}

		db, dbInit = gorm.Open(sqlite.Open(dsn), &gorm.Config{
			Logger:                   logger.Default.LogMode(logger.Warn),
			DisableForeignKeyConstra: false,
		})
		if dbInit != nil {
			return
		}

		sqlDB, err := db.DB()
		if err != nil {
			dbInit = fmt.Errorf("dao: get sql.DB failed: %w", err)
			return
		}
		// SQLite 单文件写入，限制并发连接避免 database is locked。
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
		sqlDB.SetConnMaxLifetime(time.Hour)

		if err = db.AutoMigrate(&User{}); err != nil {
			dbInit = fmt.Errorf("dao: auto migrate failed: %w", err)
		}
	})
	return db, dbInit
}

// DB 返回已初始化的全局连接，未初始化时返回 nil。
func DB() *gorm.DB {
	return db
}

// CloseDB 关闭全局数据库连接。
func CloseDB() error {
	if db == nil {
		return ErrNoDB
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("dao: get sql.DB failed: %w", err)
	}
	if err = sqlDB.Close(); err != nil {
		return fmt.Errorf("dao: close database failed: %w", err)
	}
	return nil
}

// UserDAO 用户数据访问对象。
type UserDAO struct {
	db *gorm.DB
}

// NewUserDAO 创建用户 DAO，database 为 nil 时回退到全局连接。
func NewUserDAO(database *gorm.DB) *UserDAO {
	if database == nil {
		database = db
	}
	return &UserDAO{db: database}
}

func (d *UserDAO) ensureDB() error {
	if d == nil || d.db == nil {
		return ErrNoDB
	}
	return nil
}

// Create 新建用户，用户名或邮箱重复时返回 ErrUserAlreadyExists。
func (d *UserDAO) Create(user *User) error {
	if err := d.ensureDB(); err != nil {
		return err
	}
	if user == nil {
		return ErrInvalidUser
	}

	user.Username = strings.TrimSpace(user.Username)
	user.Email = strings.TrimSpace(user.Email)
	user.Nickname = strings.TrimSpace(user.Nickname)

	if user.Username == "" || user.Email == "" {
		return fmt.Errorf("%w: username and email are required", ErrInvalidUser)
	}
	if strings.TrimSpace(user.PasswordHash) == "" {
		return fmt.Errorf("%w: password hash is required", ErrInvalidUser)
	}
	if user.Nickname == "" {
		user.Nickname = user.Username
	}
	if user.Role == "" {
		user.Role = RoleReader
	}
	if user.Status == 0 {
		user.Status = StatusActive
	}

	now := time.Now()
	user.CreatedAt = now
	user.UpdatedAt = now

	if err := d.db.Create(user).Error; err != nil {
		if isDuplicateKey(err) {
			return fmt.Errorf("%w: %s", ErrUserAlreadyExists, user.Username)
		}
		return fmt.Errorf("dao: create user failed: %w", err)
	}
	return nil
}

// GetByID 按主键查询用户。
func (d *UserDAO) GetByID(id uint) (*User, error) {
	if err := d.ensureDB(); err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, fmt.Errorf("%w: id is required", ErrInvalidUser)
	}

	var user User
	if err := d.db.First(&user, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: id=%d", ErrUserNotFound, id)
		}
		return nil, fmt.Errorf("dao: get user by id failed: %w", err)
	}
	return &user, nil
}

// GetByUsername 按用户名查询用户。
func (d *UserDAO) GetByUsername(username string) (*User, error) {
	if err := d.ensureDB(); err != nil {
		return nil, err
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, fmt.Errorf("%w: username is required", ErrInvalidUser)
	}

	var user User
	if err := d.db.First(&user, "username = ?", username).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: username=%s", ErrUserNotFound, username)
		}
		return nil, fmt.Errorf("dao: get user by username failed: %w", err)
	}
	return &user, nil
}

// GetByEmail 按邮箱查询用户。
func (d *UserDAO) GetByEmail(email string) (*User, error) {
	if err := d.ensureDB(); err != nil {
		return nil, err
	}
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, fmt.Errorf("%w: email is required", ErrInvalidUser)
	}

	var user User
	if err := d.db.First(&user, "email = ?", email).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: email=%s", ErrUserNotFound, email)
		}
		return nil, fmt.Errorf("dao: get user by email failed: %w", err)
	}
	return &user, nil
}

// GetByAccount 按用户名或邮箱查询（用于登录场景）。
func (d *UserDAO) GetByAccount(account string) (*User, error) {
	if err := d.ensureDB(); err != nil {
		return nil, err
	}
	account = strings.TrimSpace(account)
	if account == "" {
		return nil, fmt.Errorf("%w: account is required", ErrInvalidUser)
	}

	var user User
	if err := d.db.First(&user, "username = ? OR email = ?", account, account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: account=%s", ErrUserNotFound, account)
		}
		return nil, fmt.Errorf("dao: get user by account failed: %w", err)
	}
	return &user, nil
}

// ExistsByUsername 判断用户名是否已存在。
func (d *UserDAO) ExistsByUsername(username string) (bool, error) {
	if err := d.ensureDB(); err != nil {
		return false, err
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return false, fmt.Errorf("%w: username is required", ErrInvalidUser)
	}

	var count int64
	if err := d.db.Model(&User{}).Where("username = ?", username).Count(&count).Error; err != nil {
		return false, fmt.Errorf("dao: count user by username failed: %w", err)
	}
	return count > 0, nil
}

// ExistsByEmail 判断邮箱是否已存在。
func (d *UserDAO) ExistsByEmail(email string) (bool, error) {
	if err := d.ensureDB(); err != nil {
		return false, err
	}
	email = strings.TrimSpace(email)
	if email == "" {
		return false, fmt.Errorf("%w: email is required", ErrInvalidUser)
	}

	var count int64
	if err := d.db.Model(&User{}).Where("email = ?", email).Count(&count).Error; err != nil {
		return false, fmt.Errorf("dao: count user by email failed: %w", err)
	}
	return count > 0, nil
}

// Update 更新用户可编辑字段。
func (d *UserDAO) Update(user *User) error {
	if err := d.ensureDB(); err != nil {
		return err
	}
	if user == nil || user.ID == 0 {
		return fmt.Errorf("%w: user id is required", ErrInvalidUser)
	}

	username := strings.TrimSpace(user.Username)
	email := strings.TrimSpace(user.Email)
	if username == "" || email == "" {
		return fmt.Errorf("%w: username and email are required", ErrInvalidUser)
	}

	now := time.Now()
	updates := map[string]interface{}{
		"username":  username,
		"email":     email,
		"nickname":  strings.TrimSpace(user.Nickname),
		"avatar":    strings.TrimSpace(user.Avatar),
		"bio":       strings.TrimSpace(user.Bio),
		"role":      user.Role,
		"status":    user.Status,
		"updated_at": now,
	}

	result := d.db.Model(&User{}).Where("id = ?", user.ID).Updates(updates)
	if result.Error != nil {
		if isDuplicateKey(result.Error) {
			return fmt.Errorf("%w: %s", ErrUserAlreadyExists, username)
		}
		return fmt.Errorf("dao: update user failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: id=%d", ErrUserNotFound, user.ID)
	}

	user.Username = username
	user.Email = email
	user.UpdatedAt = now
	return nil
}

// UpdatePassword 更新用户密码哈希。
func (d *UserDAO) UpdatePassword(id uint, passwordHash string) error {
	if err := d.ensureDB(); err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("%w: user id is required", ErrInvalidUser)
	}
	if strings.TrimSpace(passwordHash) == "" {
		return fmt.Errorf("%w: password hash is required", ErrInvalidUser)
	}

	result := d.db.Model(&User{}).Where("id = ?", id).Updates(map[string]interface{}{
		"password_hash": passwordHash,
		"updated_at":    time.Now(),
	})
	if result.Error != nil {
		return fmt.Errorf("dao: update password failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: id=%d", ErrUserNotFound, id)
	}
	return nil
}

// UpdateProfile 更新用户资料（昵称 / 头像 / 简介）。
func (d *UserDAO) UpdateProfile(id uint, nickname, avatar, bio string) error {
	if err := d.ensureDB(); err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("%w: user id is required", ErrInvalidUser)
	}

	result := d.db.Model(&User{}).Where("id = ?", id).Updates(map[string]interface{}{
		"nickname":   strings.TrimSpace(nickname),
		"avatar":     strings.TrimSpace(avatar),
		"bio":        strings.TrimSpace(bio),
		"updated_at": time.Now(),
	})
	if result.Error != nil {
		return fmt.Errorf("dao: update profile failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: id=%d", ErrUserNotFound, id)
	}
	return nil
}

// TouchLogin 记录一次登录（累加次数并刷新最后登录时间）。
func (d *UserDAO) TouchLogin(id uint) error {
	if err := d.ensureDB(); err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("%w: user id is required", ErrInvalidUser)
	}

	now := time.Now()
	result := d.db.Model(&User{}).Where("id = ?", id).Updates(map[string]interface{}{
		"login_count":  gorm.Expr("login_count + 1"),
		"last_login_at": now,
	})
	if result.Error != nil {
		return fmt.Errorf("dao: touch login failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: id=%d", ErrUserNotFound, id)
	}
	return nil
}

// Delete 删除用户。
func (d *UserDAO) Delete(id uint) error {
	if err := d.ensureDB(); err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("%w: user id is required", ErrInvalidUser)
	}

	result := d.db.Where("id = ?", id).Delete(&User{})
	if result.Error != nil {
		return fmt.Errorf("dao: delete user failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: id=%d", ErrUserNotFound, id)
	}
	return nil
}

// List 分页查询用户列表，返回当前页数据与总数。
func (d *UserDAO) List(filter UserFilter) ([]User, int64, error) {
	if err := d.ensureDB(); err != nil {
		return nil, 0, err
	}

	query := d.applyFilter(d.db.Model(&User{}), filter)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("dao: count users failed: %w", err)
	}
	if total == 0 {
		return []User{}, 0, nil
	}

	page, size := normalizePagination(filter.Page, filter.PageSize)
	offset := (page - 1) * size

	users := make([]User, 0, size)
	if err := query.Order("id DESC").Offset(offset).Limit(size).Find(&users).Error; err != nil {
		return nil, 0, fmt.Errorf("dao: list users failed: %w", err)
	}
	return users, total, nil
}

// Count 统计满足条件的用户数量。
func (d *UserDAO) Count(filter UserFilter) (int64, error) {
	if err := d.ensureDB(); err != nil {
		return 0, err
	}

	var total int64
	if err := d.applyFilter(d.db.Model(&User{}), filter).Count(&total).Error; err != nil {
		return 0, fmt.Errorf("dao: count users failed: %w", err)
	}
	return total, nil
}

func (d *UserDAO) applyFilter(query *gorm.DB, filter UserFilter) *gorm.DB {
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		like := "%" + escapeLike(keyword) + "%"
		query = query.Where(
			"(username LIKE ? ESCAPE '\\' OR email LIKE ? ESCAPE '\\' OR nickname LIKE ? ESCAPE '\\')",
			like, like, like,
		)
	}
	if role := strings.TrimSpace(string(filter.Role)); role != "" {
		query = query.Where("role = ?", role)
	}
	if filter.Status != nil {
		query = query.Where("status = ?", *filter.Status)
	}
	return query
}

func normalizePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = defaultPage
	}
	if pageSize < 1 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	return page, pageSize
}

func escapeLike(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(s)
}

func isDuplicateKey(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") || strings.Contains(msg, "duplicate entry")
}
