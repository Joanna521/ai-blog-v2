package dao

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ---------------------------------------------------------------------------
// 错误与常量
// ---------------------------------------------------------------------------

var (
	// ErrRecordNotFound 记录不存在
	ErrRecordNotFound = gorm.ErrRecordNotFound
	// ErrInvalidParam 入参非法
	ErrInvalidParam = errors.New("dao: invalid parameter")
	// ErrNotInitialized DAO 尚未初始化
	ErrNotInitialized = errors.New("dao: post dao is not initialized")
)

const (
	PostStatusDraft     = "draft"
	PostStatusPublished = "published"
	PostStatusArchived  = "archived"

	// DefaultPageSize 默认分页大小
	DefaultPageSize = 10
	// MaxPageSize 最大分页大小
	MaxPageSize = 100
)

// ---------------------------------------------------------------------------
// 模型定义（文章 / 标签 / 评论）
// ---------------------------------------------------------------------------

// Post 文章
type Post struct {
	ID          uint           `gorm:"primaryKey" json:"id"`
	Title       string         `gorm:"type:varchar(200);not null;index" json:"title"`
	Slug        string         `gorm:"type:varchar(220);index" json:"slug"`
	Summary     string         `gorm:"type:varchar(500)" json:"summary"`
	Content     string         `gorm:"type:text;not null" json:"content"`
	Cover       string         `gorm:"type:varchar(500)" json:"cover"`
	AuthorID    uint           `gorm:"index" json:"author_id"`
	Status      string         `gorm:"type:varchar(20);default:published;index" json:"status"`
	ViewCount   int64          `gorm:"default:0" json:"view_count"`
	PublishedAt *time.Time     `json:"published_at"`
	Tags        []Tag          `gorm:"many2many:post_tags" json:"tags"`
	Comments    []Comment      `gorm:"foreignKey:PostID" json:"comments,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名
func (Post) TableName() string { return "posts" }

// Tag 标签
type Tag struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"type:varchar(50);not null;uniqueIndex" json:"name"`
	Slug        string    `gorm:"type:varchar(80);index" json:"slug"`
	Description string    `gorm:"type:varchar(255)" json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// TableName 指定表名
func (Tag) TableName() string { return "tags" }

// Comment 评论
type Comment struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	PostID     uint      `gorm:"index;not null" json:"post_id"`
	AuthorID   uint      `gorm:"index" json:"author_id"`
	AuthorName string    `gorm:"type:varchar(50)" json:"author_name"`
	Content    string    `gorm:"type:text;not null" json:"content"`
	ParentID   uint      `gorm:"index;default:0" json:"parent_id"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// TableName 指定表名
func (Comment) TableName() string { return "comments" }

// ---------------------------------------------------------------------------
// 查询参数 / 通用返回结构
// ---------------------------------------------------------------------------

// PostQuery 文章列表查询条件
type PostQuery struct {
	Page       int    `json:"page"`
	PageSize   int    `json:"page_size"`
	Keyword    string `json:"keyword"`
	TagID      uint   `json:"tag_id"`
	AuthorID   uint   `json:"author_id"`
	Status     string `json:"status"`
	OrderBy    string `json:"order_by"`
	Desc       bool   `json:"desc"`
	IncludeAll bool   `json:"include_all"`
}

// PageResult 通用分页结果
type PageResult struct {
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
	Pages    int         `json:"pages"`
	Items    interface{} `json:"items"`
}

// TagStat 标签及其文章数量
type TagStat struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	PostCount   int64  `json:"post_count"`
}

// ---------------------------------------------------------------------------
// PostDAO
// ---------------------------------------------------------------------------

// PostDAO 文章 / 标签 / 评论数据访问对象
type PostDAO struct {
	db *gorm.DB
}

// NewPostDAO 创建 DAO
func NewPostDAO(db *gorm.DB) *PostDAO {
	return &PostDAO{db: db}
}

// DB 暴露底层 gorm 句柄，便于事务复用
func (d *PostDAO) DB() *gorm.DB {
	if d == nil {
		return nil
	}
	return d.db
}

// AutoMigrate 自动建表
func (d *PostDAO) AutoMigrate() error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	return d.db.AutoMigrate(&Post{}, &Tag{}, &Comment{})
}

// ------------------------------------------------------------------ 文章 CRUD

// Create 新建文章
func (d *PostDAO) Create(post *Post) error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	if post == nil {
		return ErrInvalidParam
	}
	if strings.TrimSpace(post.Title) == "" {
		return errors.New("dao: post title is required")
	}
	if strings.TrimSpace(post.Content) == "" {
		return errors.New("dao: post content is required")
	}
	if post.Status == "" {
		post.Status = PostStatusPublished
	}
	if post.Slug == "" {
		post.Slug = slugify(post.Title)
	}
	if post.PublishedAt == nil && post.Status == PostStatusPublished {
		now := time.Now()
		post.PublishedAt = &now
	}
	slug, err := d.uniqueSlug(post.Slug, 0)
	if err != nil {
		return err
	}
	post.Slug = slug
	return d.db.Create(post).Error
}

// Update 更新文章（仅更新非空字段）
func (d *PostDAO) Update(post *Post) error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	if post == nil || post.ID == 0 {
		return ErrInvalidParam
	}
	if strings.TrimSpace(post.Title) == "" {
		return errors.New("dao: post title is required")
	}
	if strings.TrimSpace(post.Content) == "" {
		return errors.New("dao: post content is required")
	}

	var exists Post
	if err := d.db.Select("id", "slug", "status", "published_at").First(&exists, post.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRecordNotFound
		}
		return err
	}

	updates := map[string]interface{}{
		"title":   strings.TrimSpace(post.Title),
		"summary": post.Summary,
		"content": post.Content,
		"cover":   post.Cover,
	}
	if post.Status != "" {
		updates["status"] = post.Status
	}
	if post.AuthorID > 0 {
		updates["author_id"] = post.AuthorID
	}
	if strings.TrimSpace(post.Slug) != "" {
		slug, err := d.uniqueSlug(post.Slug, post.ID)
		if err != nil {
			return err
		}
		updates["slug"] = slug
	}
	if post.PublishedAt != nil {
		updates["published_at"] = *post.PublishedAt
	} else if (post.Status == PostStatusPublished || exists.Status == PostStatusPublished) && exists.PublishedAt == nil {
		now := time.Now()
		updates["published_at"] = now
	}

	return d.db.Model(&Post{}).Where("id = ?", post.ID).Updates(updates).Error
}

// Delete 删除文章（软删除，同时清理关联标签与评论）
func (d *PostDAO) Delete(id uint) error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	if id == 0 {
		return ErrInvalidParam
	}
	return d.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM post_tags WHERE post_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM comments WHERE post_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&Post{}, id).Error; err != nil {
			return err
		}
		return nil
	})
}

// GetByID 按 ID 查询文章，可传入 Preload 关联，如 "Tags" / "Comments"
func (d *PostDAO) GetByID(id uint, preloads ...string) (*Post, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	if id == 0 {
		return nil, ErrInvalidParam
	}
	tx := d.db.Model(&Post{})
	for _, p := range preloads {
		tx = tx.Preload(p)
	}
	var post Post
	if err := tx.First(&post, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrRecordNotFound
		}
		return nil, err
	}
	return &post, nil
}

// GetBySlug 按 slug 查询文章
func (d *PostDAO) GetBySlug(slug string, preloads ...string) (*Post, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, ErrInvalidParam
	}
	tx := d.db.Model(&Post{}).Where("slug = ?", slug)
	for _, p := range preloads {
		tx = tx.Preload(p)
	}
	var post Post
	if err := tx.First(&post).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrRecordNotFound
		}
		return nil, err
	}
	return &post, nil
}

// List 分页查询文章列表
func (d *PostDAO) List(q PostQuery) (*PageResult, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	page, pageSize := normalizePage(q.Page, q.PageSize)
	status := strings.TrimSpace(q.Status)
	if status == "" && !q.IncludeAll {
		status = PostStatusPublished
	}

	build := func() *gorm.DB {
		tx := d.db.Model(&Post{})
		if status != "" {
			tx = tx.Where("posts.status = ?", status)
		}
		if q.AuthorID > 0 {
			tx = tx.Where("posts.author_id = ?", q.AuthorID)
		}
		if kw := strings.TrimSpace(q.Keyword); kw != "" {
			like := "%" + kw + "%"
			tx = tx.Where("posts.title LIKE ? OR posts.summary LIKE ?", like, like)
		}
		if q.TagID > 0 {
			tx = tx.Joins("JOIN post_tags pt ON pt.post_id = posts.id").Where("pt.tag_id = ?", q.TagID)
		}
		return tx
	}

	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, err
	}

	var items []Post
	if err := build().
		Order(normalizeOrder(q.OrderBy, q.Desc)).
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Preload("Tags").
		Find(&items).Error; err != nil {
		return nil, err
	}

	return &PageResult{
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Pages:    calcPages(total, pageSize),
		Items:    items,
	}, nil
}

// LatestPosts 最新文章（首页侧边栏用）
func (d *PostDAO) LatestPosts(limit int) ([]Post, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	var items []Post
	err := d.db.Model(&Post{}).
		Where("status = ?", PostStatusPublished).
		Order("published_at DESC, id DESC").
		Limit(limit).
		Preload("Tags").
		Find(&items).Error
	return items, err
}

// CountPosts 统计文章数量，status 为空表示全部
func (d *PostDAO) CountPosts(status string) (int64, error) {
	if d == nil || d.db == nil {
		return 0, ErrNotInitialized
	}
	var total int64
	tx := d.db.Model(&Post{})
	if s := strings.TrimSpace(status); s != "" {
		tx = tx.Where("status = ?", s)
	}
	err := tx.Count(&total).Error
	return total, err
}

// IncrementView 浏览量 +1
func (d *PostDAO) IncrementView(id uint) error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	if id == 0 {
		return ErrInvalidParam
	}
	return d.db.Model(&Post{}).Where("id = ?", id).
		UpdateColumn("view_count", gorm.Expr("view_count + 1")).Error
}

// UpdateStatus 修改发布状态
func (d *PostDAO) UpdateStatus(id uint, status string) error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	if id == 0 {
		return ErrInvalidParam
	}
	switch status {
	case PostStatusDraft, PostStatusPublished, PostStatusArchived:
	default:
		return fmt.Errorf("dao: unsupported post status %q", status)
	}

	updates := map[string]interface{}{"status": status}
	if status == PostStatusPublished {
		var post Post
		if err := d.db.Select("id", "published_at").First(&post, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrRecordNotFound
			}
			return err
		}
		if post.PublishedAt == nil {
			now := time.Now()
			updates["published_at"] = now
		}
	}
	return d.db.Model(&Post{}).Where("id = ?", id).Updates(updates).Error
}

// ------------------------------------------------------------------ 标签

// ListTags 全部标签
func (d *PostDAO) ListTags() ([]Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	var tags []Tag
	err := d.db.Model(&Tag{}).Order("name ASC").Find(&tags).Error
	return tags, err
}

// ListTagsWithCount 标签及其已发布文章数
func (d *PostDAO) ListTagsWithCount() ([]TagStat, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	var out []TagStat
	err := d.db.Table("tags").
		Select("tags.id, tags.name, tags.slug, tags.description, COUNT(post_tags.post_id) AS post_count").
		Joins("LEFT JOIN post_tags ON post_tags.tag_id = tags.id").
		Joins("LEFT JOIN posts ON posts.id = post_tags.post_id AND posts.status = ?", PostStatusPublished).
		Group("tags.id").
		Order("post_count DESC, tags.name ASC").
		Scan(&out).Error
	return out, err
}

// GetTagBySlug 按 slug 查询标签
func (d *PostDAO) GetTagBySlug(slug string) (*Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	if strings.TrimSpace(slug) == "" {
		return nil, ErrInvalidParam
	}
	var tag Tag
	if err := d.db.Where("slug = ?", strings.TrimSpace(slug)).First(&tag).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrRecordNotFound
		}
		return nil, err
	}
	return &tag, nil
}

// GetOrCreateTag 按名称获取或创建标签
func (d *PostDAO) GetOrCreateTag(name string) (Tag, error) {
	if d == nil || d.db == nil {
		return Tag{}, ErrNotInitialized
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Tag{}, ErrInvalidParam
	}
	var tag Tag
	err := d.db.Where("name = ?", name).First(&tag).Error
	if err == nil {
		return tag, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Tag{}, err
	}
	tag = Tag{Name: name, Slug: uniqueNameSlug(d.db, "tags", slugify(name), name)}
	if err := d.db.Create(&tag).Error; err != nil {
		return Tag{}, err
	}
	return tag, nil
}

// SetTags 覆盖式设置文章标签，返回最终标签列表
func (d *PostDAO) SetTags(postID uint, names []string) ([]Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	if postID == 0 {
		return nil, ErrInvalidParam
	}

	var post Post
	if err := d.db.Select("id").First(&post, postID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrRecordNotFound
		}
		return nil, err
	}

	var tags []Tag
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		tag, err := d.GetOrCreateTag(name)
		if err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}

	if err := d.db.Model(&post).Association("Tags").Replace(tags); err != nil {
		return nil, err
	}
	return tags, nil
}

// ------------------------------------------------------------------ 评论

// ListComments 分页查询某篇文章的评论
func (d *PostDAO) ListComments(postID uint, page, pageSize int) (*PageResult, error) {
	if d == nil || d.db == nil {
		return nil, ErrNotInitialized
	}
	if postID == 0 {
		return nil, ErrInvalidParam
	}
	page, pageSize = normalizePage(page, pageSize)

	var total int64
	if err := d.db.Model(&Comment{}).Where("post_id = ?", postID).Count(&total).Error; err != nil {
		return nil, err
	}

	var items []Comment
	if err := d.db.Model(&Comment{}).
		Where("post_id = ?", postID).
		Order("created_at DESC, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error; err != nil {
		return nil, err
	}

	return &PageResult{
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Pages:    calcPages(total, pageSize),
		Items:    items,
	}, nil
}

// CreateComment 新增评论
func (d *PostDAO) CreateComment(c *Comment) error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	if c == nil || c.PostID == 0 {
		return ErrInvalidParam
	}
	if strings.TrimSpace(c.Content) == "" {
		return errors.New("dao: comment content is required")
	}

	var post Post
	if err := d.db.Select("id").First(&post, c.PostID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRecordNotFound
		}
		return err
	}
	if strings.TrimSpace(c.AuthorName) == "" {
		c.AuthorName = fmt.Sprintf("user-%d", c.AuthorID)
	}
	return d.db.Create(c).Error
}

// DeleteComment 删除评论
func (d *PostDAO) DeleteComment(id uint) error {
	if d == nil || d.db == nil {
		return ErrNotInitialized
	}
	if id == 0 {
		return ErrInvalidParam
	}
	res := d.db.Where("id = ?", id).Delete(&Comment{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrRecordNotFound
	}
	return nil
}

// CountComments 统计评论数
func (d *PostDAO) CountComments(postID uint) (int64, error) {
	if d == nil || d.db == nil {
		return 0, ErrNotInitialized
	}
	if postID == 0 {
		return 0, ErrInvalidParam
	}
	var total int64
	err := d.db.Model(&Comment{}).Where("post_id = ?", postID).Count(&total).Error
	return total, err
}

// ---------------------------------------------------------------------------
// 全局单例
// ---------------------------------------------------------------------------

var (
	postDAOMu     sync.Mutex
	postDAOInst   *PostDAO
	postDAOInited bool
)

// InitPostDAO 使用外部注入的 *gorm.DB 初始化（推荐在 main.go 中调用）
func InitPostDAO(db *gorm.DB) *PostDAO {
	postDAOMu.Lock()
	defer postDAOMu.Unlock()
	postDAOInst = NewPostDAO(db)
	postDAOInited = true
	return postDAOInst
}

// GetPostDAO 获取全局 DAO；若未初始化则按环境变量 BLOG_DB_PATH 自动打开 SQLite 并建表
func GetPostDAO() (*PostDAO, error) {
	postDAOMu.Lock()
	defer postDAOMu.Unlock()

	if postDAOInited && postDAOInst != nil {
		return postDAOInst, nil
	}

	dbPath := os.Getenv("BLOG_DB_PATH")
	if dbPath == "" {
		dbPath = "blog.db"
	}

	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger:                   logger.Default.LogMode(logger.Warn),
		DisableAutomaticPing:     false,
	})
	if err != nil {
		return nil, fmt.Errorf("dao: open sqlite failed: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("dao: get sql db failed: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if err := db.AutoMigrate(&Post{}, &Tag{}, &Comment{}); err != nil {
		return nil, fmt.Errorf("dao: automigrate failed: %w", err)
	}

	postDAOInst = NewPostDAO(db)
	postDAOInited = true
	return postDAOInst, nil
}

// ---------------------------------------------------------------------------
// 内部工具函数
// ---------------------------------------------------------------------------

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}
	return page, pageSize
}

func calcPages(total int64, pageSize int) int {
	if pageSize <= 0 {
		return 0
	}
	p := int((total + int64(pageSize) - 1) / int64(pageSize))
	if p < 1 && total > 0 {
		p = 1
	}
	return p
}

func normalizeOrder(orderBy string, desc bool) string {
	allowed := map[string]string{
		"id":           "posts.id",
		"created_at":   "posts.created_at",
		"updated_at":   "posts.updated_at",
		"published_at": "posts.published_at",
		"view_count":   "posts.view_count",
		"title":        "posts.title",
	}
	col, ok := allowed[strings.TrimSpace(orderBy)]
	if !ok {
		col = "posts.created_at"
	}
	dir := "DESC"
	if !desc {
		dir = "ASC"
	}
	return fmt.Sprintf("%s %s, posts.id DESC", col, dir)
}

func (d *PostDAO) uniqueSlug(base string, ignoreID uint) (string, error) {
	if d == nil || d.db == nil {
		return "", ErrNotInitialized
	}
	slug := strings.TrimSpace(base)
	if slug == "" {
		slug = fmt.Sprintf("post-%d", time.Now().UnixNano()%1000000)
	}
	candidate := slug
	for i := 2; i < 1000; i++ {
		tx := d.db.Model(&Post{}).Where("slug = ?", candidate)
		if ignoreID > 0 {
			tx = tx.Where("id <> ?", ignoreID)
		}
		var cnt int64
		if err := tx.Count(&cnt).Error; err != nil {
			return "", err
		}
		if cnt == 0 {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", slug, i)
	}
	return fmt.Sprintf("%s-%d", slug, time.Now().UnixNano()%1000000), nil
}

func uniqueNameSlug(db *gorm.DB, table, base, name string) string {
	if db == nil {
		return base
	}
	candidate := base
	if candidate == "" {
		candidate = fmt.Sprintf("tag-%d", time.Now().UnixNano()%1000000)
	}
	for i := 2; i < 1000; i++ {
		var cnt int64
		if err := db.Table(table).Where("slug = ?", candidate).Count(&cnt).Error; err != nil {
			break
		}
		if cnt == 0 {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return fmt.Sprintf("tag-%d", time.Now().UnixNano()%1000000)
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == ' ' || r == '\t':
			if !prevDash && b.Len() > 0 {
				b.WriteRune('-')
				prevDash = true
			}
		default:
			// 非 ASCII 字符（如中文）忽略，交由唯一后缀兜底
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = fmt.Sprintf("item-%d", time.Now().UnixNano()%1000000)
	}
	return out
}
