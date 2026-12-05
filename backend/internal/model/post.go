package model

import (
	"strings"
	"time"
)

// PostStatus 文章状态枚举
type PostStatus string

const (
	// PostStatusDraft 草稿，仅作者可见
	PostStatusDraft PostStatus = "draft"
	// PostStatusPublished 已发布，公开可见
	PostStatusPublished PostStatus = "published"
	// PostStatusArchived 已归档，不在列表展示
	PostStatusArchived PostStatus = "archived"
)

// Post 文章实体。字段带 GORM tag，可直接用于 AutoMigrate；
// 未引入 gorm.DeletedAt，软删除通过 DeletedAt 时间指针自行处理，避免额外依赖。
type Post struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Title        string     `gorm:"type:varchar(200);not null;index" json:"title"`
	Slug         string     `gorm:"type:varchar(220);uniqueIndex" json:"slug"`
	Summary      string     `gorm:"type:varchar(500)" json:"summary"`
	Content      string     `gorm:"type:text;not null" json:"content"`
	ContentHTML  string     `gorm:"type:text" json:"content_html"`
	Cover        string     `gorm:"type:varchar(500)" json:"cover"`
	AuthorID     uint       `gorm:"index;not null;default:0" json:"author_id"`
	AuthorName   string     `gorm:"-" json:"author_name,omitempty"`
	Status       PostStatus `gorm:"type:varchar(20);not null;default:draft;index" json:"status"`
	ViewCount    int64      `gorm:"not null;default:0" json:"view_count"`
	CommentCount int        `gorm:"not null;default:0" json:"comment_count"`
	PublishedAt  *time.Time `json:"published_at"`
	DeletedAt    *time.Time `gorm:"index" json:"-"`
	CreatedAt    time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// TableName 指定表名
type TableNameOnly interface {
	TableName() string
}

func (Post) TableName() string {
	return "posts"
}

// IsPublished 判断文章是否已发布
type PublishChecker interface {
	IsPublished() bool
}

func (p *Post) IsPublished() bool {
	return p != nil && p.Status == PostStatusPublished
}

// BeforeCreate GORM 前置钩子：补齐默认值与发布时间
type PreCreator interface {
	BeforeCreate() error
}

func (p *Post) BeforeCreate() error {
	now := time.Now()
	if p.Status == "" {
		p.Status = PostStatusDraft
	}
	if p.Slug == "" {
		p.Slug = BuildSlug(p.Title, p.ID)
	}
	if p.Status == PostStatusPublished && p.PublishedAt == nil {
		p.PublishedAt = &now
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	return nil
}

// BeforeUpdate GORM 前置钩子：刷新更新时间，发布时补齐发布时间
type PreUpdater interface {
	BeforeUpdate() error
}

func (p *Post) BeforeUpdate() error {
	if p.Status == PostStatusPublished && p.PublishedAt == nil {
		now := time.Now()
		p.PublishedAt = &now
	}
	p.UpdatedAt = time.Now()
	return nil
}

// PostTag 文章与标签的多对多关联表
type PostTag struct {
	PostID    uint      `gorm:"primaryKey;index" json:"post_id"`
	TagID     uint      `gorm:"primaryKey;index" json:"tag_id"`
	CreatedAt time.Time `json:"created_at"`
}

// TableName 指定表名
func (PostTag) TableName() string {
	return "post_tags"
}

// PostQuery 文章列表查询条件
type PostQuery struct {
	Page       int        `json:"page"`
	PageSize   int        `json:"page_size"`
	Keyword    string     `json:"keyword"`
	TagID      uint       `json:"tag_id"`
	CategoryID uint       `json:"category_id"`
	AuthorID   uint       `json:"author_id"`
	Status     PostStatus `json:"status"`
	OrderBy    string     `json:"order_by"`
	Desc       bool       `json:"desc"`
}

const (
	defaultPageSize = 10
	maxPageSize     = 100
)

// Normalize 修正分页与排序参数，避免非法值
type QueryNormalizer interface {
	Normalize()
}

func (q *PostQuery) Normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = defaultPageSize
	}
	if q.PageSize > maxPageSize {
		q.PageSize = maxPageSize
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
	switch strings.ToLower(q.OrderBy) {
	case "view", "views", "view_count":
		q.OrderBy = "view_count"
	case "comment", "comments", "comment_count":
		q.OrderBy = "comment_count"
	case "id":
		q.OrderBy = "id"
	case "published", "published_at":
		q.OrderBy = "published_at"
	default:
		q.OrderBy = "created_at"
	}
}

// Offset 计算 SQL offset
func (q *PostQuery) Offset() int {
	return (q.Page - 1) * q.PageSize
}

// Limit 返回 SQL limit
func (q *PostQuery) Limit() int {
	return q.PageSize
}

// OrderClause 返回排序子句，例如 "created_at DESC"
func (q *PostQuery) OrderClause() string {
	if q.Desc {
		return q.OrderBy + " DESC"
	}
	return q.OrderBy + " ASC"
}

// BuildSlug 由标题生成 URL slug，中文等非 ASCII 字符回退为 post-<id>
func BuildSlug(title string, id uint) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == ' ' || r == '-' || r == '_' || r == '/':
			if !lastDash && b.Len() > 0 {
				b.WriteRune('-')
				lastDash = false
			}
		default:
			// 非 ASCII 字符直接跳过
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		if id > 0 {
			return "post-" + uintToString(id)
		}
		return "post"
	}
	if len(slug) > 200 {
		slug = slug[:200]
	}
	return slug
}

func uintToString(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
