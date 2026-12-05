package model

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

// PostStatus 文章发布状态。
type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
	PostStatusArchived  PostStatus = "archived"
)

const (
	// DefaultPostPageSize 文章列表默认分页大小。
	DefaultPostPageSize = 10
	// MaxPostPageSize 文章列表允许的最大分页大小。
	MaxPostPageSize = 100

	// maxPostSlugRunes slug 允许的最大字符数。
	maxPostSlugRunes = 180
	// defaultSummaryLen 自动摘要默认长度（字符数）。
	defaultSummaryLen = 160
)

var (
	// ErrPostTitleRequired 标题为空。
	ErrPostTitleRequired = errors.New("文章标题不能为空")
	// ErrPostContentRequired 正文为空。
	ErrPostContentRequired = errors.New("文章正文不能为空")
)

// Post 文章实体（Markdown 博客核心模型）。
//
// 说明：Author、Tags、Comments 关联的 User / Tag / Comment 结构体
// 定义在同一个 model 包下的 user.go / tag.go / comment.go 中。
type Post struct {
	ID           uint           `gorm:"primaryKey;autoIncrement" json:"id"`
	Title        string         `gorm:"type:varchar(200);not null;index" json:"title"`
	Slug         string         `gorm:"type:varchar(200);uniqueIndex" json:"slug"`
	Summary      string         `gorm:"type:varchar(500)" json:"summary"`
	Content      string         `gorm:"type:text;not null" json:"content"`
	ContentHTML  string         `gorm:"type:text" json:"content_html"`
	CoverImage   string         `gorm:"type:varchar(500)" json:"cover_image"`
	AuthorID     uint           `gorm:"column:author_id;index;not null;default:0" json:"author_id"`
	Status       PostStatus     `gorm:"type:varchar(20);not null;index" json:"status"`
	AllowComment bool           `gorm:"not null;default:true" json:"allow_comment"`
	IsTop        bool           `gorm:"not null;default:false" json:"is_top"`
	ViewCount    int64          `gorm:"not null;default:0" json:"view_count"`
	CommentCount int64          `gorm:"not null;default:0" json:"comment_count"`
	PublishedAt  *time.Time     `json:"published_at"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`

	Author   *User     `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	Tags     []Tag     `gorm:"many2many:post_tags;joinForeignKey:PostID;joinReferences:TagID" json:"tags,omitempty"`
	Comments []Comment `gorm:"foreignKey:PostID" json:"comments,omitempty"`
}

// TableName 指定表名。
func (Post) TableName() string {
	return "posts"
}

// BeforeSave 保存前补全 slug / 摘要 / 状态等字段。
func (p *Post) BeforeSave(_ *gorm.DB) error {
	p.Title = strings.TrimSpace(p.Title)
	p.Summary = strings.TrimSpace(p.Summary)

	if p.Status == "" {
		p.Status = PostStatusDraft
	}

	if p.Slug == "" {
		p.EnsureSlug()
	}

	if p.Summary == "" && p.Content != "" {
		p.Summary = Summarize(p.Content, defaultSummaryLen)
	}

	if p.Status == PostStatusPublished && p.PublishedAt == nil {
		now := time.Now()
		p.PublishedAt = &now
	}

	return nil
}

// Validate 校验文章必填字段与状态合法性。
func (p *Post) Validate() error {
	if p.Title == "" {
		return ErrPostTitleRequired
	}
	if n := len([]rune(p.Title)); n > 200 {
		return fmt.Errorf("文章标题长度不能超过 200 个字符，当前 %d", n)
	}
	if strings.TrimSpace(p.Content) == "" {
		return ErrPostContentRequired
	}
	switch p.Status {
	case "", PostStatusDraft, PostStatusPublished, PostStatusArchived:
	default:
		return fmt.Errorf("不支持的文章状态: %s", p.Status)
	}
	return nil
}

// IsPublished 判断文章是否已发布。
func (p *Post) IsPublished() bool {
	return p.Status == PostStatusPublished
}

// Publish 将文章标记为已发布（幂等）。
func (p *Post) Publish() {
	p.Status = PostStatusPublished
	if p.PublishedAt == nil {
		now := time.Now()
		p.PublishedAt = &now
	}
}

// Unpublish 将文章回退为草稿。
func (p *Post) Unpublish() {
	p.Status = PostStatusDraft
	p.PublishedAt = nil
}

// EnsureSlug 生成 slug 并写回字段，返回生成结果。
func (p *Post) EnsureSlug() string {
	slug := GenerateSlug(p.Title)
	if slug == "" {
		slug = GenerateSlug(time.Now().Format("20060102-150405"))
	}
	p.Slug = slug
	return slug
}

// IncrementViewCount 浏览量 +1。
func (p *Post) IncrementViewCount(db *gorm.DB) error {
	if db == nil || p.ID == 0 {
		return nil
	}
	return db.Model(&Post{}).
		Where("id = ?", p.ID).
		UpdateColumn("view_count", gorm.Expr("view_count + 1")).Error
}

// SyncCommentCount 重新统计并回写评论数。
func (p *Post) SyncCommentCount(db *gorm.DB) error {
	if db == nil || p.ID == 0 {
		return nil
	}
	var count int64
	if err := db.Model(&Comment{}).Where("post_id = ?", p.ID).Count(&count).Error; err != nil {
		return err
	}
	p.CommentCount = count
	return db.Model(&Post{}).Where("id = ?", p.ID).UpdateColumn("comment_count", count).Error
}

// PostTag 文章-标签关联表。
type PostTag struct {
	PostID    uint      `gorm:"column:post_id;primaryKey" json:"post_id"`
	TagID     uint      `gorm:"column:tag_id;primaryKey" json:"tag_id"`
	CreatedAt time.Time `json:"created_at"`
}

// TableName 指定关联表名。
func (PostTag) TableName() string {
	return "post_tags"
}

// PostQuery 文章列表查询条件。
type PostQuery struct {
	Page       int        `json:"page"`
	PageSize   int        `json:"page_size"`
	Keyword    string     `json:"keyword"`
	TagID      uint       `json:"tag_id"`
	AuthorID   uint       `json:"author_id"`
	Status     PostStatus `json:"status"`
	OrderBy    string     `json:"order_by"`
	Desc       bool       `json:"desc"`
	WithTags   bool       `json:"with_tags"`
	WithAuthor bool       `json:"with_author"`
}

// postOrderWhitelist 允许排序的字段，避免 SQL 注入。
var postOrderWhitelist = map[string]string{
	"id":            "id",
	"title":         "title",
	"created_at":    "created_at",
	"updated_at":    "updated_at",
	"published_at":  "published_at",
	"view_count":    "view_count",
	"comment_count": "comment_count",
}

// Normalize 修正非法的分页与排序参数。
func (q *PostQuery) Normalize() {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = DefaultPostPageSize
	}
	if q.PageSize > MaxPostPageSize {
		q.PageSize = MaxPostPageSize
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
	if column, ok := postOrderWhitelist[q.OrderBy]; ok {
		q.OrderBy = column
	} else {
		q.OrderBy = "created_at"
	}
}

// Offset 返回分页偏移量。
func (q PostQuery) Offset() int {
	if q.Page <= 0 {
		return 0
	}
	return (q.Page - 1) * q.PageSize
}

// Direction 返回排序方向 SQL 片段。
func (q PostQuery) Direction() string {
	if q.Desc {
		return "DESC"
	}
	return "ASC"
}

// Apply 将查询条件应用到 gorm.DB。
func (q PostQuery) Apply(db *gorm.DB) *gorm.DB {
	query := q
	query.Normalize()

	if query.Keyword != "" {
		like := "%" + query.Keyword + "%"
		db = db.Where("title LIKE ? OR summary LIKE ? OR content LIKE ?", like, like, like)
	}
	if query.TagID > 0 {
		db = db.Where("id IN (SELECT post_id FROM post_tags WHERE tag_id = ?)", query.TagID)
	}
	if query.AuthorID > 0 {
		db = db.Where("author_id = ?", query.AuthorID)
	}
	if query.Status != "" {
		db = db.Where("status = ?", query.Status)
	}
	if query.WithTags {
		db = db.Preload("Tags")
	}
	if query.WithAuthor {
		db = db.Preload("Author")
	}

	return db.
		Order(query.OrderBy + " " + query.Direction()).
		Order("id DESC").
		Offset(query.Offset()).
		Limit(query.PageSize)
}

// PublishedOnly 只查询已发布的文章。
func PublishedOnly(db *gorm.DB) *gorm.DB {
	return db.Where("status = ?", PostStatusPublished)
}

var (
	postCodeBlockRe  = regexp.MustCompile("(?s)`{3,}.*?`{3,}")
	postInlineCodeRe = regexp.MustCompile("`[^`\n]*`")
	postImageRe      = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	postLinkRe       = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	postRefLinkRe    = regexp.MustCompile(`\[[^\]]*\]\[[^\]]*\]`)
	postHTMLRe       = regexp.MustCompile(`<[^>]*>`)
	postHRRe         = regexp.MustCompile(`(?m)^\s*([-*_])\s*(?:\1\s*){2,}$`)
	postHeadingRe    = regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s*`)
	postQuoteRe      = regexp.MustCompile(`(?m)^\s{0,3}>\s?`)
	postListRe       = regexp.MustCompile(`(?m)^\s*(?:[-*+]\s+|\d+\.\s+)`)
	postEmphasisRe   = regexp.MustCompile(`[*_~]{1,3}`)
	postSpaceRe      = regexp.MustCompile(`\s+`)
	slugSepRe        = regexp.MustCompile(`[\s_/\\|.,;:!?]+`)
	slugDashRe       = regexp.MustCompile(`-{2,}`)
)

// StripMarkdown 去除 Markdown 语法，返回纯文本。
func StripMarkdown(markdown string) string {
	text := postCodeBlockRe.ReplaceAllString(markdown, " ")
	text = postInlineCodeRe.ReplaceAllString(text, " ")
	text = postImageRe.ReplaceAllString(text, " ")
	text = postLinkRe.ReplaceAllString(text, "$1")
	text = postRefLinkRe.ReplaceAllString(text, " ")
	text = postHTMLRe.ReplaceAllString(text, " ")
	text = postHRRe.ReplaceAllString(text, " ")
	text = postHeadingRe.ReplaceAllString(text, "")
	text = postQuoteRe.ReplaceAllString(text, "")
	text = postListRe.ReplaceAllString(text, "")
	text = postEmphasisRe.ReplaceAllString(text, "")
	text = postSpaceRe.ReplaceAllString(text, " ")
	return strings.TrimSpace(text)
}

// Summarize 从 Markdown 正文中提取指定长度的纯文本摘要。
func Summarize(markdown string, maxRunes int) string {
	text := StripMarkdown(markdown)
	if maxRunes <= 0 {
		maxRunes = defaultSummaryLen
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	if maxRunes <= 1 {
		return string(runes[:maxRunes])
	}
	return strings.TrimRight(string(runes[:maxRunes-1]), " …...") + "..."
}

// GenerateSlug 将标题转换为 URL 友好的 slug，支持中文标题。
func GenerateSlug(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return ""
	}
	separated := slugSepRe.ReplaceAllString(strings.ToLower(trimmed), "-")

	var builder strings.Builder
	for _, r := range separated {
		switch {
		case r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r):
			builder.WriteRune(r)
		default:
			builder.WriteRune('-')
		}
	}

	slug := slugDashRe.ReplaceAllString(builder.String(), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return ""
	}

	runes := []rune(slug)
	if len(runes) > maxPostSlugRunes {
		slug = strings.Trim(string(runes[:maxPostSlugRunes]), "-")
	}
	return slug
}

// MigratePosts 自动迁移文章相关表结构。
func MigratePosts(db *gorm.DB) error {
	if db == nil {
		return errors.New("gorm.DB 不能为空")
	}
	return db.AutoMigrate(&Post{}, &PostTag{})
}
