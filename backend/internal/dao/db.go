package dao

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// DB 是全局 GORM 句柄，供 dao / service 层共享。
var DB *gorm.DB

// ============================ 数据模型 ============================

// User 用户表：登录、鉴权、作者信息。
type User struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Username  string         `gorm:"uniqueIndex;size:50;not null" json:"username"`
	Email     string         `gorm:"uniqueIndex;size:120;not null" json:"email"`
	Password  string         `gorm:"size:255;not null" json:"-"`
	Nickname  string         `gorm:"size:50" json:"nickname"`
	Avatar    string         `gorm:"size:255" json:"avatar"`
	Bio       string         `gorm:"size:255" json:"bio"`
	Role      string         `gorm:"size:20;default:user;index" json:"role"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名。
func (User) TableName() string { return "users" }

// Category 分类表。
type Category struct {
	ID          uint           `gorm:"primaryKey" json:"id"`
	Name        string         `gorm:"uniqueIndex;size:50;not null" json:"name"`
	Slug        string         `gorm:"uniqueIndex;size:80;not null" json:"slug"`
	Description string         `gorm:"size:255" json:"description"`
	Sort        int            `gorm:"default:0;index" json:"sort"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名。
func (Category) TableName() string { return "categories" }

// Tag 标签表。
type Tag struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Name      string         `gorm:"uniqueIndex;size:30;not null" json:"name"`
	Slug      string         `gorm:"uniqueIndex;size:50;not null" json:"slug"`
	Color     string         `gorm:"size:20;default:#409eff" json:"color"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名。
func (Tag) TableName() string { return "tags" }

// Post 文章表：保存 Markdown 原文与渲染后的 HTML。
type Post struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	Title        string         `gorm:"size:200;not null;index" json:"title"`
	Slug         string         `gorm:"uniqueIndex;size:220" json:"slug"`
	Summary      string         `gorm:"size:500" json:"summary"`
	Content      string         `gorm:"type:text;not null" json:"content"`
	HTMLContent  string         `gorm:"type:text" json:"html_content"`
	Cover        string         `gorm:"size:255" json:"cover"`
	AuthorID     uint           `gorm:"index" json:"author_id"`
	Author       User           `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	CategoryID   *uint          `gorm:"index" json:"category_id"`
	Category     *Category      `gorm:"foreignKey:CategoryID" json:"category,omitempty"`
	Tags         []Tag          `gorm:"many2many:post_tags;joinForeignKey:PostID;joinReferences:TagID" json:"tags,omitempty"`
	Status       string         `gorm:"size:20;default:draft;index" json:"status"`
	ViewCount    int            `gorm:"default:0" json:"view_count"`
	CommentCount int            `gorm:"default:0" json:"comment_count"`
	Top          bool           `gorm:"default:false;index" json:"top"`
	PublishedAt  *time.Time     `json:"published_at"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名。
func (Post) TableName() string { return "posts" }

// Comment 评论表，ParentID 支持一级回复。
type Comment struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	PostID    uint           `gorm:"index;not null" json:"post_id"`
	Post      Post           `gorm:"foreignKey:PostID" json:"post,omitempty"`
	AuthorID  *uint          `gorm:"index" json:"author_id"`
	Author    *User          `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	Nickname  string         `gorm:"size:50" json:"nickname"`
	Email     string         `gorm:"size:120" json:"email"`
	Content   string         `gorm:"type:text;not null" json:"content"`
	ParentID  *uint          `gorm:"index" json:"parent_id"`
	Replies   []Comment      `gorm:"foreignKey:ParentID" json:"replies,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名。
func (Comment) TableName() string { return "comments" }

// ============================ 初始化 ============================

// InitDB 初始化数据库连接、执行迁移，并返回全局句柄。
// 可通过环境变量 DB_DSN 指定数据库文件路径，默认 data/blog.db。
func InitDB() (*gorm.DB, error) {
	dsn := os.Getenv("DB_DSN")
	if dsn == "" {
		dsn = "data/blog.db"
	}

	if dir := filepath.Dir(dsn); dir != "" && dir != "." && dir != "/" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("dao: 创建数据目录失败: %w", err)
		}
	}

	logLevel := gormlogger.Warn
	if os.Getenv("APP_ENV") == "dev" || os.Getenv("APP_ENV") == "debug" {
		logLevel = gormlogger.Info
	}

	db, err := gorm.Open(sqlite.Open(dsn+"?_foreign_keys=on&_busy_timeout=5000"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(logLevel),
		NowFunc: func() time.Time {
			return time.Now().Local()
		},
	})
	if err != nil {
		return nil, fmt.Errorf("dao: 连接数据库失败: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("dao: 获取底层连接失败: %w", err)
	}
	// SQLite 单写模型，限制连接数避免 database is locked
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if err := AutoMigrate(db); err != nil {
		return nil, err
	}

	DB = db
	log.Printf("dao: 数据库已就绪 (%s)", dsn)
	return db, nil
}

// AutoMigrate 执行表结构迁移。
func AutoMigrate(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("dao: 数据库未初始化")
	}
	if err := db.AutoMigrate(&User{}, &Category{}, &Tag{}, &Post{}, &Comment{}); err != nil {
		return fmt.Errorf("dao: 自动迁移失败: %w", err)
	}
	return nil
}

// GetDB 返回全局句柄，未初始化时直接 panic，避免空指针扩散。
func GetDB() *gorm.DB {
	if DB == nil {
		panic("dao: DB 未初始化，请先调用 dao.InitDB()")
	}
	return DB
}

// Tx 在同一个事务中执行 fn，fn 返回 error 时自动回滚。
func Tx(fn func(tx *gorm.DB) error) error {
	return GetDB().Transaction(fn)
}

// CloseDB 关闭底层连接池，进程退出前调用。
func CloseDB() error {
	if DB == nil {
		return nil
	}
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// SeedDefaultAdmin 确保存在一个管理员账号。
// hashedPassword 必须由 service 层完成哈希（如 bcrypt）后传入，dao 层不做密码策略。
func SeedDefaultAdmin(username, hashedPassword string) error {
	var count int64
	if err := GetDB().Model(&User{}).Where("role = ?", "admin").Count(&count).Error; err != nil {
		return fmt.Errorf("dao: 检查管理员失败: %w", err)
	}
	if count > 0 {
		return nil
	}
	admin := User{
		Username: username,
		Email:    username + "@localhost",
		Password: hashedPassword,
		Nickname: "管理员",
		Role:     "admin",
	}
	if err := GetDB().Create(&admin).Error; err != nil {
		return fmt.Errorf("dao: 创建管理员失败: %w", err)
	}
	log.Printf("dao: 已初始化默认管理员账号 %s", username)
	return nil
}

// SeedDefaultCategories 初始化默认分类（不存在时创建）。
func SeedDefaultCategories() error {
	defaults := []Category{
		{Name: "技术", Slug: "tech", Description: "技术类文章", Sort: 1},
		{Name: "生活", Slug: "life", Description: "生活随笔", Sort: 2},
	}
	db := GetDB()
	for _, c := range defaults {
		var count int64
		if err := db.Model(&Category{}).Where("slug = ?", c.Slug).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if err := db.Create(&c).Error; err != nil {
			return fmt.Errorf("dao: 创建默认分类 %s 失败: %w", c.Slug, err)
		}
	}
	return nil
}
