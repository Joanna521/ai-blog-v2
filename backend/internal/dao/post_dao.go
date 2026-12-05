package dao

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"\n	"time"
	"unicode"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// 分页默认值 / 上限
	defaultPostPageSize = 10
	maxPostPageSize     = 100
	// slug 去重时最多尝试的后缀次数
	slugSuffixLimit = 50
	// slug 最大长度（列宽 220，留一点余量）
	maxSlugLength = 200

	// 文章状态
	PostStatusDraft     = "draft"
	PostStatusPublished = "published"

	// 列表排序方式
	PostSortLatest = "latest"
	PostSortOldest = "oldest"
	PostSortViews  = "views"
)

// ---------------------------------------------------------------------------
// 错误定义
// ---------------------------------------------------------------------------

var (
	ErrDBNotInitialized   = errors.New("dao: database is not initialized")
	ErrPostNotFound       = errors.New("dao: post not found")
	ErrSlugExists         = errors.New("dao: slug already exists")
	ErrInvalidPost        = errors.New("dao: invalid post")
	ErrEmptyTitle         = errors.New("dao: post title is required")
	ErrEmptyContent       = errors.New("dao: post content is required")
	ErrEmptyTagName       = errors.New("dao: tag name is required")
	ErrEmptyCommentBody   = errors.New("dao: comment content is required")
	ErrCommentNotFound    = errors.New("dao: comment not found")
)

// ---------------------------------------------------------------------------
// 模型
// ---------------------------------------------------------------------------

// Post 文章
type Post struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	Title        string         `gorm:"size:200;not null;index" json:"title"`
	Slug         string         `gorm:"size:220;not null;uniqueIndex" json:"slug"`
	Summary      string         `gorm:"size:500" json:"summary"`
	Content      string         `gorm:"type:text;not null" json:"content"`
	Cover        string         `gorm:"size:500" json:"cover"`
	AuthorID     uint           `gorm:"index;not null;default:0" json:"authorId"`
	Status       string         `gorm:"size:20;not null;default:draft;index" json:"status"`
	ViewCount    int64          `gorm:"not null;default:0" json:"viewCount"`
	CommentCount int64          `gorm:"not null;default:0" json:"commentCount"`
	PublishedAt  *time.Time     `json:"publishedAt"`
	CreatedAt    time.Time      `json:"createdAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`

	Tags []Tag `gorm:"many2many:post_tags;joinForeignKey:PostID;joinReferences:TagID" json:"tags"`
}

// TableName 指定表名
func (Post) TableName() string { return "posts" }

// Validate 基础字段校验，同时规范化状态字段
func (p *Post) Validate() error {
	if p == nil {
		return ErrInvalidPost
	}
	if strings.TrimSpace(p.Title) == "" {
		return ErrEmptyTitle
	}
	if strings.TrimSpace(p.Content) == "" {
		return ErrEmptyContent
	}
	if p.Status != PostStatusPublished {
		p.Status = PostStatusDraft
	}
	return nil
}

// IsPublished 是否已发布
func (p *Post) IsPublished() bool {
	return p != nil && p.Status == PostStatusPublished
}

// Tag 标签
type Tag struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:50;not null;uniqueIndex" json:"name"`
	Slug      string    `gorm:"size:60;not null;uniqueIndex" json:"slug"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TableName 指定表名
func (Tag) TableName() string { return "tags" }

// PostTag 文章与标签的关联表
type PostTag struct {
	PostID    uint      `gorm:"primaryKey;column:post_id" json:"postId"`
	TagID     uint      `gorm:"primaryKey;column:tag_id" json:"tagId"`
	CreatedAt time.Time `json:"createdAt"`
}

// TableName 指定表名
func (PostTag) TableName() string { return "post_tags" }

// Comment 文章评论
type Comment struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PostID    uint      `gorm:"index;not null" json:"postId"`
	AuthorID  uint      `gorm:"index;default:0" json:"authorId"`
	Nickname  string    `gorm:"size:50" json:"nickname"`
	Email     string    `gorm:"size:120" json:"email"`
	Content   string    `gorm:"type:text;not null" json:"content"`
	ParentID  uint      `gorm:"index;default:0" json:"parentId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TableName 指定表名
func (Comment) TableName() string { return "comments" }

// TagWithCount 标签及其关联文章数
type TagWithCount struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	PostCount int64  `json:"postCount"`
}

// PostQuery 文章列表查询条件
type PostQuery struct {
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	Keyword  string `json:"keyword"`
	Tag      string `json:"tag"`
	Status   string `json:"status"`
	AuthorID uint   `json:"authorId"`
	Sort     string `json:"sort"`
}

// ---------------------------------------------------------------------------
// DAO
// ---------------------------------------------------------------------------

// PostDAO 文章 / 标签 / 评论的数据访问对象
type PostDAO struct {
	db *gorm.DB
}

var (
	postDB *gorm.DB
	// DefaultPostDAO 进程内默认实例，由 InitPostDAO 注入句柄
	DefaultPostDAO = &PostDAO{}
)

// InitPostDAO 注入 GORM 句柄，应用启动时调用一次即可
func InitPostDAO(db *gorm.DB) {
	postDB = db
	DefaultPostDAO.db = db
}

// NewPostDAO 创建独立实例（便于单元测试注入内存库）
func NewPostDAO(db *gorm.DB) *PostDAO {
	return &PostDAO{db: db}
}

// Posts 返回默认 DAO 实例
func Posts() *PostDAO { return DefaultPostDAO }

// session 取当前可用的 GORM 句柄
func (d *PostDAO) session() (*gorm.DB, error) {
	if d != nil && d.db != nil {
		return d.db, nil
	}
	if postDB != nil {
		return postDB, nil
	}
	return nil, ErrDBNotInitialized
}

// AutoMigrate 迁移文章、标签、关联表与评论表
func (d *PostDAO) AutoMigrate() error {
	db, err := d.session()
	if err != nil {
		return err
	}
	return db.AutoMigrate(&Post{}, &Tag{}, &PostTag{}, &Comment{})
}

// ---------------------------------------------------------------------------
// 文章 CRUD
// ---------------------------------------------------------------------------

// Create 新建文章，并在同一事务内绑定标签
func (d *PostDAO) Create(post *Post) error {
	if err := post.Validate(); err != nil {
		return err
	}
	db, err := d.session()
	if err != nil {
		return err
	}

	now := time.Now()
	post.Title = strings.TrimSpace(post.Title)
	post.Slug = strings.TrimSpace(post.Slug)
	if post.Slug == "" {
		post.Slug = Slugify(post.Title)
	}
	slug, err := d.uniqueSlug(db, post.Slug, 0)
	if err != nil {
		return err
	}
	post.Slug = slug
	if post.Status != PostStatusPublished {
		post.Status = PostStatusDraft
	}
	if post.Status == PostStatusPublished && post.PublishedAt == nil {
		post.PublishedAt = &now
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(post).Error; err != nil {
			return err
		}
		if len(post.Tags) == 0 {
			return nil
		}
		tags, err := d.resolveTags(tx, post.Tags)
		if err != nil {
			return err
		}
		return tx.Model(post).Association("Tags").Replace(tags)
	})
}

// Update 更新文章（零值字段保持原值），post.Tags 为 nil 时不动标签
func (d *PostDAO) Update(post *Post) error {
	if post == nil || post.ID == 0 {
		return ErrInvalidPost
	}
	db, err := d.session()
	if err != nil {
		return err
	}

	var existing Post
	if err := db.First(&existing, post.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrPostNotFound
		}
		return err
	}

	title := existing.Title
	if strings.TrimSpace(post.Title) != "" {
		title = strings.TrimSpace(post.Title)
	}
	content := existing.Content
	if strings.TrimSpace(post.Content) != "" {
		content = strings.TrimSpace(post.Content)
	}

	base := existing.Slug
	if trimmed := strings.TrimSpace(post.Slug); trimmed != "" && trimmed != existing.Slug {
		base = trimmed
	} else if title != existing.Title {
		base = Slugify(title)
	}
	slug, err := d.uniqueSlug(db, base, existing.ID)
	if err != nil {
		return err
	}

	status := existing.Status
	if post.Status == PostStatusDraft || post.Status == PostStatusPublished {
		status = post.Status
	}

	publishedAt := existing.PublishedAt
	if post.PublishedAt != nil {
		publishedAt = post.PublishedAt
	}
	if status == PostStatusPublished && publishedAt == nil {
		now := time.Now()
		publishedAt = &now
	}

	summary := existing.Summary
	if post.Summary != "" {
		summary = post.Summary
	}
	cover := existing.Cover
	if post.Cover != "" {
		cover = post.Cover
	}

	updates := map[string]interface{}{
		"title":        title,
		"slug":         slug,
		"summary":      summary,
		"content":      content,
		"cover":        cover,
		"status":       status,
		"published_at": publishedAt,
		"updated_at":   time.Now(),
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Post{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			return err
		}
		if post.Tags == nil {
			return nil
		}
		if len(post.Tags) == 0 {
			return tx.Model(&Post{}).Where("id = ?", existing.ID).Association("Tags").Clear()
		}
		tags, err := d.resolveTags(tx, post.Tags)
		if err != nil {
			return err
		}
		return tx.Model(&Post{}).Where("id = ?", existing.ID).Association("Tags").Replace(tags)
	})
}

// Delete 删除文章（软删除），同时清理关联与评论
func (d *PostDAO) Delete(id uint) error {
	db, err := d.session()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var post Post
		if err := tx.First(&post, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrPostNotFound
			}
			return err
		}
		if err := tx.Exec("DELETE FROM post_tags WHERE post_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Where("post_id = ?", id).Delete(&Comment{}).Error; err != nil {
			return err
		}
		return tx.Delete(&Post{}, id).Error
	})
}

// GetByID 按主键查询（预加载标签）
func (d *PostDAO) GetByID(id uint) (*Post, error) {
	db, err := d.session()
	if err != nil {
		return nil, err
	}
	var post Post
	if err := db.Preload("Tags").First(&post, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrPostNotFound
		}
		return nil, err
	}
	return &post, nil
}

// GetBySlug 按 slug 查询（预加载标签）
func (d *PostDAO) GetBySlug(slug string) (*Post, error) {
	db, err := d.session()
	if err != nil {
		return nil, err
	}
	var post Post
	if err := db.Preload("Tags").Where("slug = ?", strings.TrimSpace(slug)).First(&post).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrPostNotFound
		}
		return nil, err
	}
	return &post, nil
}

// List 条件分页查询文章列表
func (d *PostDAO) List(q PostQuery) ([]Post, int64, error) {
	db, err := d.session()
	if err != nil {
		return nil, 0, err
	}
	page, pageSize := normalizePagination(q.Page, q.PageSize)

	tx := db.Model(&Post{})
	if q.Status == PostStatusDraft || q.Status == PostStatusPublished {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.AuthorID > 0 {
		tx = tx.Where("author_id = ?", q.AuthorID)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + escapeLike(kw) + "%"
		tx = tx.Where("title LIKE ? ESCAPE '\\' OR summary LIKE ? ESCAPE '\\' OR content LIKE ? ESCAPE '\\'", like, like, like)
	}
	if tag := strings.TrimSpace(q.Tag); tag != "" {
		tx = tx.Where("id IN (SELECT post_id FROM post_tags WHERE tag_id IN (SELECT id FROM tags WHERE slug = ? OR name = ?))", tag, tag)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case PostSortViews:
		tx = tx.Order("view_count DESC, id DESC")
	case PostSortOldest:
		tx = tx.Order("COALESCE(published_at, created_at) ASC, id ASC")
	default:
		tx = tx.Order("COALESCE(published_at, created_at) DESC, id DESC")
	}

	list := make([]Post, 0, pageSize)
	if err := tx.Preload("Tags").Offset((page - 1) * pageSize).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// Latest 取最新若干篇已发布文章（可排除指定文章，用于“相关文章”）
func (d *PostDAO) Latest(limit int, excludeID uint) ([]Post, error) {
	db, err := d.session()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultPostPageSize
	}
	if limit > maxPostPageSize {
		limit = maxPostPageSize
	}
	tx := db.Preload("Tags").Where("status = ?", PostStatusPublished)
	if excludeID > 0 {
		tx = tx.Where("id <> ?", excludeID)
	}
	list := make([]Post, 0, limit)
	if err := tx.Order("COALESCE(published_at, created_at) DESC, id DESC").Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// IncrementViews 阅读量 +1
func (d *PostDAO) IncrementViews(id uint) error {
	db, err := d.session()
	if err != nil {
		return err
	}
	res := db.Model(&Post{}).Where("id = ?", id).UpdateColumn("view_count", gorm.Expr("view_count + 1"))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrPostNotFound
	}
	return nil
}

// CountByStatus 统计某状态的文章数，status 为空表示全部
func (d *PostDAO) CountByStatus(status string) (int64, error) {
	db, err := d.session()
	if err != nil {
		return 0, err
	}
	tx := db.Model(&Post{})
	if status == PostStatusDraft || status == PostStatusPublished {
		tx = tx.Where("status = ?", status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// SlugExists 判断 slug 是否已被占用
func (d *PostDAO) SlugExists(slug string, excludeID uint) (bool, error) {
	db, err := d.session()
	if err != nil {
		return false, err
	}
	var count int64
	tx := db.Model(&Post{}).Where("slug = ?", strings.TrimSpace(slug))
	if excludeID > 0 {
		tx = tx.Where("id <> ?", excludeID)
	}
	if err := tx.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// ---------------------------------------------------------------------------
// 标签
// ---------------------------------------------------------------------------

// ListTags 全部标签
func (d *PostDAO) ListTags() ([]Tag, error) {
	db, err := d.session()
	if err != nil {
		return nil, err
	}
	tags := make([]Tag, 0)
	if err := db.Order("name ASC").Find(&tags).Error; err != nil {
		return nil, err
	}
	return tags, nil
}

// ListTagsWithCount 带文章数量的标签列表（按数量倒序）
func (d *PostDAO) ListTagsWithCount() ([]TagWithCount, error) {
	db, err := d.session()
	if err != nil {
		return nil, err
	}
	rows := make([]TagWithCount, 0)
	err = db.Table("tags").
		Select("tags.id AS id, tags.name AS name, tags.slug AS slug, COUNT(posts.id) AS post_count").
		Joins("LEFT JOIN post_tags ON post_tags.tag_id = tags.id").
		Joins("LEFT JOIN posts ON posts.id = post_tags.post_id AND posts.deleted_at IS NULL").
		Group("tags.id, tags.name, tags.slug").
		Order("post_count DESC, tags.name ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// ReplacePostTags 用标签名集合整体替换某篇文章的标签
func (d *PostDAO) ReplacePostTags(postID uint, names []string) error {
	db, err := d.session()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var post Post
		if err := tx.First(&post, postID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrPostNotFound
			}
			return err
		}
		if len(names) == 0 {
			return tx.Model(&Post{}).Where("id = ?", postID).Association("Tags").Clear()
		}
		input := make([]Tag, 0, len(names))
		for _, n := range names {
			input = append(input, Tag{Name: n})
		}
		tags, err := d.resolveTags(tx, input)
		if err != nil {
			return err
		}
		return tx.Model(&Post{}).Where("id = ?", postID).Association("Tags").Replace(tags)
	})
}

// resolveTags 按名称去重并落库，返回最终标签集合
func (d *PostDAO) resolveTags(tx *gorm.DB, input []Tag) ([]Tag, error) {
	result := make([]Tag, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, item := range input {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		tag, err := d.findOrCreateTag(tx, name)
		if err != nil {
			return nil, err
		}
		result = append(result, tag)
	}
	return result, nil
}

// findOrCreateTag 按名称查找标签，不存在则创建（slug 自动去重）
func (d *PostDAO) findOrCreateTag(tx *gorm.DB, name string) (Tag, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Tag{}, ErrEmptyTagName
	}
	var tag Tag
	err := tx.Where("name = ?", name).First(&tag).Error
	if err == nil {
		return tag, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Tag{}, err
	}

	base := Slugify(name)
	slug := base
	for i := 0; i < slugSuffixLimit; i++ {
		if i > 0 {
			slug = fmt.Sprintf("%s-%d", base, i+1)
		}
		var count int64
		if err := tx.Model(&Tag{}).Where("slug = ?", slug).Count(&count).Error; err != nil {
			return Tag{}, err
		}
		if count == 0 {
			break
		}
		if i == slugSuffixLimit-1 {
			return Tag{}, ErrSlugExists
		}
	}

	tag = Tag{Name: name, Slug: slug}
	if err := tx.Create(&tag).Error; err != nil {
		return Tag{}, err
	}
	return tag, nil
}

// ---------------------------------------------------------------------------
// 评论
// ---------------------------------------------------------------------------

// ListComments 分页查询某篇文章的评论
func (d *PostDAO) ListComments(postID uint, page, pageSize int) ([]Comment, int64, error) {
	db, err := d.session()
	if err != nil {
		return nil, 0, err
	}
	page, pageSize = normalizePagination(page, pageSize)

	var total int64
	if err := db.Model(&Comment{}).Where("post_id = ?", postID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	list := make([]Comment, 0, pageSize)
	if err := db.Where("post_id = ?", postID).
		Order("created_at ASC, id ASC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// CreateComment 新增评论并同步文章评论数
func (d *PostDAO) CreateComment(comment *Comment) error {
	if comment == nil {
		return ErrInvalidPost
	}
	if strings.TrimSpace(comment.Content) == "" {
		return ErrEmptyCommentBody
	}
	if comment.PostID == 0 {
		return ErrInvalidPost
	}
	db, err := d.session()
	if err != nil {
		return err
	}
	comment.Content = strings.TrimSpace(comment.Content)
	comment.Nickname = strings.TrimSpace(comment.Nickname)

	return db.Transaction(func(tx *gorm.DB) error {
		var post Post
		if err := tx.First(&post, comment.PostID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrPostNotFound
			}
			return err
		}
		if err := tx.Create(comment).Error; err != nil {
			return err
		}
		return tx.Model(&Post{}).Where("id = ?", comment.PostID).
			UpdateColumn("comment_count", gorm.Expr("comment_count + 1")).Error
	})
}

// DeleteComment 删除评论并回退文章评论数
func (d *PostDAO) DeleteComment(id uint) error {
	db, err := d.session()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var comment Comment
		if err := tx.First(&comment, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrCommentNotFound
			}
			return err
		}
		if err := tx.Where("id = ?", id).Delete(&Comment{}).Error; err != nil {
			return err
		}
		return tx.Model(&Post{}).Where("id = ?", comment.PostID).
			UpdateColumn("comment_count", gorm.Expr("CASE WHEN comment_count - 1 < 0 THEN 0 ELSE comment_count - 1 END")).Error
	})
}

// CountComments 统计某篇文章的评论数
func (d *PostDAO) CountComments(postID uint) (int64, error) {
	db, err := d.session()
	if err != nil {
		return 0, err
	}
	var total int64
	if err := db.Model(&Comment{}).Where("post_id = ?", postID).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// ---------------------------------------------------------------------------
// 工具函数
// ---------------------------------------------------------------------------

var slugSeparator = regexp.MustCompile(`-{2,}`)

// Slugify 将任意标题转换为 URL 友好的 slug（仅保留 ASCII 字母数字）
func Slugify(input string) string {
	src := strings.ToLower(strings.TrimSpace(input))
	var b strings.Builder
	b.Grow(len(src))
	for _, r := range src {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune('-')
		} else {
			b.WriteRune('-')
		}
	}
	slug := slugSeparator.ReplaceAllString(b.String(), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "post-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	if len(slug) > maxSlugLength {
		slug = strings.Trim(slug[:maxSlugLength], "-")
	}
	return slug
}

// uniqueSlug 保证 slug 唯一，冲突时追加 -2 / -3 ... 后缀
func (d *PostDAO) uniqueSlug(db *gorm.DB, base string, excludeID uint) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		base = Slugify("post")
	}
	slug := base
	for i := 0; i < slugSuffixLimit; i++ {
		if i > 0 {
			slug = fmt.Sprintf("%s-%d", base, i+1)
		}
		var count int64
		q := db.Model(&Post{}).Where("slug = ?", slug)
		if excludeID > 0 {
			q = q.Where("id <> ?", excludeID)
		}
		if err := q.Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return slug, nil
		}
	}
	return "", ErrSlugExists
}

// normalizePagination 规整分页参数
func normalizePagination(page, pageSize int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultPostPageSize
	}
	if pageSize > maxPostPageSize {
		pageSize = maxPostPageSize
	}
	return page, pageSize
}

// escapeLike 转义 LIKE 通配符，避免用户输入影响匹配
func escapeLike(input string) string {
	replacer := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return replacer.Replace(input)
}
