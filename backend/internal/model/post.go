package model

import (
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

// 文章状态
const (
	PostStatusDraft     = "draft"
	PostStatusPublished = "published"
	PostStatusArchived  = "archived"
)

// 文章来源（人工撰写 / AI 生成）
const (
	PostSourceHuman = "human"
	PostSourceAI    = "ai"
)

// 标签分隔符
const tagSeparator = ","

// Post 博客文章。
// Content 字段以 Markdown 原文存储，前端负责渲染；
// ContentHTML 为渲染后的 HTML，仅在接口返回时填充，不落库。
type Post struct {
	ID          uint           `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Title       string         `gorm:"column:title;type:varchar(200);not null;index" json:"title"`
	Slug        string         `gorm:"column:slug;type:varchar(220);uniqueIndex" json:"slug"`
	Summary     string         `gorm:"column:summary;type:varchar(500);not null;default:''" json:"summary"`
	Content     string         `gorm:"column:content;type:text;not null" json:"content"`
	Cover       string         `gorm:"column:cover;type:varchar(500);not null;default:''" json:"cover"`
	Tags        string         `gorm:"column:tags;type:varchar(500);not null;default:''" json:"tags"`
	Category    string         `gorm:"column:category;type:varchar(100);not null;default:'';index" json:"category"`
	Author      string         `gorm:"column:author;type:varchar(100);not null;default:'admin'" json:"author"`
	Status      string         `gorm:"column:status;type:varchar(20);not null;default:'draft';index" json:"status"`
	Source      string         `gorm:"column:source;type:varchar(20);not null;default:'human';index" json:"source"`
	Prompt      string         `gorm:"column:prompt;type:text" json:"prompt"`
	ViewCount   int64          `gorm:"column:view_count;not null;default:0" json:"view_count"`
	WordCount   int            `gorm:"column:word_count;not null;default:0" json:"word_count"`
	PublishedAt *time.Time     `gorm:"column:published_at;index" json:"published_at"`
	CreatedAt   time.Time      `gorm:"column:created_at;autoCreateTime;index" json:"created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at;autoUpdateTime;index" json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`

	// ContentHTML 是 Content 经 Markdown 渲染后的结果，非持久化字段。
	ContentHTML string `gorm:"-" json:"content_html,omitempty"`
}

// TableName 指定表名。
func (Post) TableName() string {
	return "posts"
}

// BeforeCreate 入库前的默认值填充。
func (p *Post) BeforeCreate(_ *gorm.DB) error {
	p.normalize()
	return nil
}

// BeforeUpdate 更新前的默认值填充。
func (p *Post) BeforeUpdate(_ *gorm.DB) error {
	p.normalize()
	return nil
}

// normalize 统一处理标题、slug、状态、来源、字数与发布时间。
func (p *Post) normalize() {
	p.Title = strings.TrimSpace(p.Title)
	p.Summary = strings.TrimSpace(p.Summary)
	p.Cover = strings.TrimSpace(p.Cover)
	p.Category = strings.TrimSpace(p.Category)
	p.Author = strings.TrimSpace(p.Author)

	if p.Author == "" {
		p.Author = "admin"
	}

	if p.Status == "" {
		p.Status = PostStatusDraft
	}
	if !isValidStatus(p.Status) {
		p.Status = PostStatusDraft
	}

	if p.Source == "" {
		p.Source = PostSourceHuman
	}
	if p.Source != PostSourceAI {
		p.Source = PostSourceHuman
	}

	p.Slug = strings.TrimSpace(p.Slug)
	if p.Slug == "" {
		p.Slug = Slugify(p.Title)
	}
	if p.Slug == "" {
		p.Slug = "post-" + time.Now().Format("20060102150405")
	}

	p.WordCount = CountWords(p.Content)

	if p.Status == PostStatusPublished && p.PublishedAt == nil {
		now := time.Now()
		p.PublishedAt = &now
	}
	if p.Status != PostStatusPublished {
		p.PublishedAt = nil
	}
}

func isValidStatus(status string) bool {
	switch status {
	case PostStatusDraft, PostStatusPublished, PostStatusArchived:
		return true
	default:
		return false
	}
}

// IsPublished 判断文章是否已发布。
func (p *Post) IsPublished() bool {
	return p.Status == PostStatusPublished
}

// IsAIGenerated 判断文章是否由 AI 生成。
func (p *Post) IsAIGenerated() bool {
	return p.Source == PostSourceAI
}

// TagList 返回标签切片。
func (p *Post) TagList() []string {
	return SplitTags(p.Tags)
}

// SetTags 用切片覆盖标签字段。
func (p *Post) SetTags(tags []string) {
	p.Tags = JoinTags(tags)
}

// SplitTags 将逗号分隔的标签字符串切分为切片。
func SplitTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}

	parts := strings.Split(raw, tagSeparator)
	result := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))

	for _, part := range parts {
		tag := strings.TrimSpace(part)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, tag)
	}

	return result
}

// JoinTags 将标签切片拼接为逗号分隔字符串。
func JoinTags(tags []string) string {
	cleaned := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))

	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, tag)
	}

	return strings.Join(cleaned, tagSeparator)
}

// Slugify 将标题转换为 URL 友好的 slug。
// 中文等非 ASCII 字符会被丢弃，若结果为空则回退为时间戳。
func Slugify(title string) string {
	title = strings.TrimSpace(strings.ToLower(title))
	if title == "" {
		return ""
	}

	var builder strings.Builder
	lastDash := false

	for _, r := range title {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		case r == ' ' || r == '-' || r == '_' || r == '/' || r == '.':
			if !lastDash && builder.Len() > 0 {
				builder.WriteRune('-')
				lastDash = true
			}
		default:
			// 忽略其它字符（含中日韩文字）
		}
	}

	slug := strings.Trim(builder.String(), "-")
	if len(slug) > 200 {
		slug = slug[:200]
	}
	if slug == "" {
		slug = "post-" + time.Now().Format("20060102150405")
	}

	return slug
}

// CountWords 统计 Markdown 正文的字数（忽略空白字符）。
func CountWords(markdown string) int {
	count := 0
	for _, r := range markdown {
		if unicode.IsSpace(r) {
			continue
		}
		count++
	}
	return count
}

// PlainSummary 从 Markdown 正文中截取纯文本摘要。
func PlainSummary(markdown string, limit int) string {
	if limit <= 0 {
		limit = 160
	}

	var builder strings.Builder
	inCodeBlock := false

	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inCodeBlock = !inCodeBlock
			continue
		}
		if inCodeBlock {
			continue
		}
		if trimmed == "" {
			continue
		}

		text := trimmed
		text = strings.TrimLeft(text, "#>-*+ ")
		if idx := strings.Index(text, "]("); idx > 0 && strings.HasPrefix(text, "[") {
			end := strings.Index(text[idx:], ")")
			if end > 0 {
				text = text[1:idx] + " " + text[idx+end+1:]
			}
		}
		text = strings.ReplaceAll(text, "`", "")
		builder.WriteString(text)
		builder.WriteString(" ")

		if builder.RuneCountInString(strings.TrimSpace(builder.String())) >= limit {
			break
		}
	}

	summary := strings.TrimSpace(builder.String())
	runes := []rune(summary)
	if len(runes) > limit {
		return string(runes[:limit]) + "..."
	}
	return summary
}

// PostQuery 文章列表查询条件。
type PostQuery struct {
	Page     int    `form:"page" json:"page"`
	PageSize int    `form:"page_size" json:"page_size"`
	Keyword  string `form:"keyword" json:"keyword"`
	Tag      string `form:"tag" json:"tag"`
	Category string `form:"category" json:"category"`
	Status   string `form:"status" json:"status"`
	Source   string `form:"source" json:"source"`
	OrderBy  string `form:"order_by" json:"order_by"`
}

// Normalize 修正分页与排序参数，避免非法值。
func (q *PostQuery) Normalize() {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 10
	}
	if q.PageSize > 100 {
		q.PageSize = 100
	}

	switch q.OrderBy {
	case "created_at", "updated_at", "view_count", "published_at", "title":
	default:
		q.OrderBy = "published_at"
	}

	q.Keyword = strings.TrimSpace(q.Keyword)
	q.Tag = strings.TrimSpace(q.Tag)
	q.Category = strings.TrimSpace(q.Category)
	q.Status = strings.TrimSpace(q.Status)
	q.Source = strings.TrimSpace(q.Source)
}

// Offset 返回分页偏移量。
func (q *PostQuery) Offset() int {
	return (q.Page - 1) * q.PageSize
}

// Limit 返回单页数量。
func (q *PostQuery) Limit() int {
	return q.PageSize
}

// PostBrief 文章列表项，避免返回完整 Markdown 正文。
type PostBrief struct {
	ID          uint       `json:"id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	Cover       string     `json:"cover"`
	Tags        []string   `json:"tags"`
	Category    string     `json:"category"`
	Author      string     `json:"author"`
	Status      string     `json:"status"`
	Source      string     `json:"source"`
	WordCount   int        `json:"word_count"`
	ViewCount   int64      `json:"view_count"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// NewPostBrief 由 Post 构造列表项。
func NewPostBrief(p *Post) PostBrief {
	return PostBrief{
		ID:          p.ID,
		Title:       p.Title,
		Slug:        p.Slug,
		Summary:     p.Summary,
		Cover:       p.Cover,
		Tags:        p.TagList(),
		Category:    p.Category,
		Author:      p.Author,
		Status:      p.Status,
		Source:      p.Source,
		WordCount:   p.WordCount,
		ViewCount:   p.ViewCount,
		PublishedAt: p.PublishedAt,
		CreatedAt:   p.CreatedAt,
		UpdatedAt:   p.UpdatedAt,
	}
}
