package dao

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	// defaultDBFileName 是未配置 DB_FILE 环境变量时使用的默认数据库文件路径。
	defaultDBFileName = "data/blog.db"
	// dbFileEnvKey 指定 SQLite 数据库文件位置的环境变量名。
	dbFileEnvKey = "DB_FILE"
	// debugEnvKey 打开后会把 GORM 日志级别提升到 Info。
	debugEnvKey = "DEBUG"
	// sqliteDriverName 是 GORM 使用的驱动名称。
	sqliteDriverName = "sqlite"

	dataDirPerm  os.FileMode = 0o755
	connMaxLife  time.Duration = time.Hour
	busyTimeoutMs int = 5000
)

var (
	dbOnce sync.Once
	db     *gorm.DB
	dbErr  error
)

// ---------------------------------------------------------------------------
// 实体定义（dao 层统一维护表结构，其它 dao 文件直接复用这些类型）
// ---------------------------------------------------------------------------

// User 博客用户（作者 / 评论者）。
type User struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Username  string         `gorm:"size:64;uniqueIndex;not null" json:"username"`
	Email     string         `gorm:"size:128;uniqueIndex" json:"email"`
	Password  string         `gorm:"size:128;not null" json:"-"`
	Nickname  string         `gorm:"size:64" json:"nickname"`
	Avatar    string         `gorm:"size:255" json:"avatar"`
	Bio       string         `gorm:"type:text" json:"bio"`
	Role      string         `gorm:"size:16;default:user;index" json:"role"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	Articles []Article `gorm:"foreignKey:AuthorID" json:"articles,omitempty"`
}

// TableName 指定用户表名。
func (User) TableName() string { return "users" }

// Category 文章分类。
type Category struct {
	ID          uint           `gorm:"primaryKey" json:"id"`
	Name        string         `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Slug        string         `gorm:"size:64;uniqueIndex;not null" json:"slug"`
	Description string         `gorm:"size:255" json:"description"`
	SortOrder   int            `gorm:"default:0;index" json:"sort_order"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`

	Articles []Article `gorm:"foreignKey:CategoryID" json:"articles,omitempty"`
}

// TableName 指定分类表名。
func (Category) TableName() string { return "categories" }

// Tag 文章标签。
type Tag struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Name      string         `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Slug      string         `gorm:"size:64;uniqueIndex;not null" json:"slug"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	Articles []Article `gorm:"many2many:article_tags" json:"articles,omitempty"`
}

// TableName 指定标签表名。
func (Tag) TableName() string { return "tags" }

// Article 博客文章（Markdown 正文 + 渲染后的 HTML）。
type Article struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	Title        string         `gorm:"size:200;not null;index" json:"title"`
	Slug         string         `gorm:"size:200;uniqueIndex;not null" json:"slug"`
	Summary      string         `gorm:"size:500" json:"summary"`
	Content      string         `gorm:"type:text;not null" json:"content"`
	HTMLContent  string         `gorm:"type:text" json:"html_content"`
	CoverImage   string         `gorm:"size:255" json:"cover_image"`
	AuthorID     uint           `gorm:"index;not null" json:"author_id"`
	Author       User           `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	CategoryID   *uint          `gorm:"index" json:"category_id"`
	Category     *Category      `gorm:"foreignKey:CategoryID" json:"category,omitempty"`
	Tags         []Tag          `gorm:"many2many:article_tags;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"tags,omitempty"`
	Status       string         `gorm:"size:16;default:draft;index" json:"status"`
	ViewCount    int64          `gorm:"default:0" json:"view_count"`
	CommentCount int64          `gorm:"default:0" json:"comment_count"`
	PublishedAt  *time.Time     `json:"published_at"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定文章表名。
func (Article) TableName() string { return "articles" }

// ArticleTag 文章与标签的多对多关联表。
type ArticleTag struct {
	ArticleID uint      `gorm:"primaryKey" json:"article_id"`
	TagID     uint      `gorm:"primaryKey" json:"tag_id"`
	CreatedAt time.Time `json:"created_at"`

	Article Article `gorm:"foreignKey:ArticleID" json:"-"`
	Tag     Tag     `gorm:"foreignKey:TagID" json:"-"`
}

// TableName 指定关联表名。
func (ArticleTag) TableName() string { return "article_tags" }

// Comment 文章评论，支持通过 ParentID 实现楼中楼回复。
type Comment struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	ArticleID uint           `gorm:"index;not null" json:"article_id"`
	Article   Article        `gorm:"foreignKey:ArticleID" json:"article,omitempty"`
	UserID    uint           `gorm:"index;not null" json:"user_id"`
	User      User           `gorm:"foreignKey:UserID" json:"user,omitempty"`
	ParentID  *uint          `gorm:"index" json:"parent_id"`
	Content   string         `gorm:"type:text;not null" json:"content"`
	Status    string         `gorm:"size:16;default:visible;index" json:"status"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定评论表名。
func (Comment) TableName() string { return "comments" }

// allModels 返回需要自动迁移的全部模型，新增实体时在此登记。
func allModels() []any {
	return []any{
		&User{},
		&Category{},
		&Tag{},
		&Article{},
		&ArticleTag{},
		&Comment{},
	}
}

// ---------------------------------------------------------------------------
// 数据库初始化
// ---------------------------------------------------------------------------

// InitDB 初始化数据库连接并执行自动迁移，重复调用只会初始化一次。
func InitDB() (*gorm.DB, error) {
	dbOnce.Do(func() {
		path := resolveDBPath()
		db, dbErr = openDB(path)
		if dbErr != nil {
			log.Printf("[ai-blog-v2] init database failed: %v", dbErr)
			return
		}
		log.Printf("[ai-blog-v2] database ready at %s", path)
	})
	return db, dbErr
}

// DB 返回全局 *gorm.DB 单例；初始化失败时直接终止进程，避免后续空指针。
func DB() *gorm.DB {
	conn, err := InitDB()
	if err != nil {
		log.Fatalf("[ai-blog-v2] database unavailable: %v", err)
	}
	return conn
}

// CloseDB 关闭底层连接池，供优雅退出时调用。
func CloseDB() error {
	if db == nil {
		return nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// resolveDBPath 读取 DB_FILE 环境变量并转换为绝对路径。
func resolveDBPath() string {
	p := strings.TrimSpace(os.Getenv(dbFileEnvKey))
	if p == "" {
		p = defaultDBFileName
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// openDB 打开 SQLite 连接、配置连接池并执行迁移。
func openDB(path string) (*gorm.DB, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, dataDirPerm); err != nil {
			return nil, fmt.Errorf("create data dir %s: %w", dir, err)
		}
	}

	dsn := fmt.Sprintf("%s?_foreign_keys=on&_busy_timeout=%d&_journal_mode=WAL&_txlock=immediate",
		path, busyTimeoutMs)

	gormCfg := &gorm.Config{
		Logger:                                gormlogger.Default.LogMode(currentLogLevel()),
		NowFunc:                               func() time.Time { return time.Now().Local() },
		DisableForeignKeyConstraintWhenMigrating: false,
		TranslateError:                        true,
	}

	conn, err := gorm.Open(sqlite.Open(dsn), gormCfg)
	if err != nil {
		return nil, fmt.Errorf("open sqlite (%s): %w", sqliteDriverName, err)
	}

	sqlDB, err := conn.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying sql.DB: %w", err)
	}
	// SQLite 单文件写入，限制并发连接避免 database is locked。
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(connMaxLife)

	if err := conn.AutoMigrate(allModels()...); err != nil {
		return nil, fmt.Errorf("auto migrate: %w", err)
	}

	return conn, nil
}

// currentLogLevel 根据 DEBUG 环境变量决定 GORM 日志级别。
func currentLogLevel() gormlogger.LogLevel {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(debugEnvKey)), "true") {
		return gormlogger.Info
	}
	return gormlogger.Warn
}

// WithTransaction 在一个事务中执行 fn，出错自动回滚。
func WithTransaction(fn func(tx *gorm.DB) error) error {
	return DB().Transaction(fn)
}
