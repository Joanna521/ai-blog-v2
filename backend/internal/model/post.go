package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// 字段长度与业务常量，避免写入超长文本导致数据库异常
const (
	MaxTitleLength  = 200
	MaxSlugLength   = 220
	MaxSummaryLen   = 500
	MaxTagLength    = 30
	MaxTagsPerPost  = 10
	TagDelimiter    = ","
	ReadSpeedPerMin = 300

	defaultPageSize = 10
	maxPageSize     = 100
)

var (
	// ErrTitleRequired 标题为空
	ErrTitleRequired = errors.New("文章标题不能为空")
	// ErrContentRequired Markdown 正文为空
	ErrContentRequired = errors.New("文章 Markdown 正文不能为空")
	// ErrTitleTooLong 标题超长
	ErrTitleTooLong = errors.New("文章标题长度超过限制")
	// ErrPostNil 文章对象为空
	ErrPostNil = errors.New("文章对象不能为空")
)

// PostStatus 文章发布状态
type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
	PostStatusArchived  PostStatus = "archived"
)

// Valid 校验状态值是否合法
func (s PostStatus) Valid() bool {
	switch s {
	case PostStatusDraft, PostStatusPublished, PostStatusArchived:
		return true
	default:
		return false
	}
}

// Post 博客文章实体，Content 字段保存原始 Markdown 文本
type Post struct {
	ID           uint64     `json:"id" gorm:"primaryKey;autoIncrement"`
	Title        string     `json:"title" gorm:"type:varchar(200);not null;index"`
	Slug         string     `json:"slug" gorm:"type:varchar(220);uniqueIndex"`
	Summary      string     `json:"summary" gorm:"type:varchar(500);not null;default:''"`
	Content      string     `json:"content" gorm:"type:text;not null"`
	ContentHTML  string     `json:"content_html" gorm:"type:text"`
	CoverImage   string     `json:"cover_image" gorm:"type:varchar(500)"`
	AuthorID     uint64     `json:"author_id" gorm:"index;not null;default:0"`
	AuthorName   string     `json:"author_name" gorm:"type:varchar(100)"`
	Tags         string     `json:"tags" gorm:"type:varchar(500);not null;default:''"`
	Status       PostStatus `json:"status" gorm:"type:varchar(20);not null;default:draft;index"`
	ViewCount    int64      `json:"view_count" gorm:"not null;default:0"`
	LikeCount    int64      `json:"like_count" gorm:"not null;default:0"`
	CommentCount int64      `json:"comment_count" gorm:"not null;default:0"`
	PublishedAt  *time.Time `json:"published_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	DeletedAt    *time.Time `json:"-" gorm:"index"`
}

// TableName 指定 GORM 表名
func (Post) TableName() string {
	return "posts"
}

// IsPublished 判断文章是否已发布
func (p *Post) IsPublished() bool {
	return p != nil && p.Status == PostStatusPublished
}

// TagList 将逗号分隔的标签字符串解析为切片
func (p *Post) TagList() []string {
	if p == nil {
		return []string{}
	}
	return SplitTags(p.Tags)
}

// SetTags 用切片回写标签字段
func (p *Post) SetTags(tags []string) {
	if p == nil {
		return
	}
	p.Tags = strings.Join(SanitizeTags(tags), TagDelimiter)
}

// WordCount 统计 Markdown 正文的有效字符数
func (p *Post) WordCount() int {
	if p == nil {
		return 0
	}
	return CountMarkdownWords(p.Content)
}

// ReadMinutes 估算阅读时长（分钟），最少 1 分钟
func (p *Post) ReadMinutes() int {
	if p == nil {
		return 1
	}
	words := p.WordCount()
	if words <= 0 {
		return 1
	}
	minutes := words / ReadSpeedPerMin
	if words%ReadSpeedPerMin != 0 {
		minutes++
	}
	if minutes < 1 {
		minutes = 1
	}
	return minutes
}

// Normalize 写入数据库前的统一清洗
func (p *Post) Normalize() {
	if p == nil {
		return
	}
	p.Title = strings.TrimSpace(p.Title)
	p.AuthorName = strings.TrimSpace(p.AuthorName)
	p.CoverImage = strings.TrimSpace(p.CoverImage)
	p.Content = strings.TrimSpace(p.Content)
	p.Summary = strings.TrimSpace(p.Summary)

	if len([]rune(p.Title)) > MaxTitleLength {
		p.Title = string([]rune(p.Title)[:MaxTitleLength])
	}
	if len([]rune(p.Summary)) > MaxSummaryLen {
		p.Summary = string([]rune(p.Summary)[:MaxSummaryLen])
	}
	p.Tags = strings.Join(SanitizeTags(p.TagList()), TagDelimiter)

	if strings.TrimSpace(p.Slug) == "" {
		p.Slug = Slugify(p.Title)
	}
	if len([]rune(p.Slug)) > MaxSlugLength {
		p.Slug = string([]rune(p.Slug)[:MaxSlugLength])
	}
	if !p.Status.Valid() {
		p.Status = PostStatusDraft
	}
	if p.Status == PostStatusPublished && p.PublishedAt == nil {
		now := time.Now()
		p.PublishedAt = &now
	}
}

// Publish 将文章置为已发布状态
func (p *Post) Publish(at time.Time) {
	if p == nil {
		return
	}
	p.Status = PostStatusPublished
	if at.IsZero() {
		at = time.Now()
	}
	p.PublishedAt = &at
}

// SplitTags 解析标签字符串，支持中英文分隔符，自动去空去重
func SplitTags(raw string) []string {
	replacer := strings.NewReplacer("，", TagDelimiter, "、", TagDelimiter, ";", TagDelimiter, "；", TagDelimiter, "\n", TagDelimiter)
	normalized := replacer.Replace(raw)
	parts := strings.Split(normalized, TagDelimiter)

	tags := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		tag := strings.TrimSpace(part)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		tags = append(tags, tag)
	}
	return tags
}

// SanitizeTags 清洗标签集合：去空、去重、限长、限量
func SanitizeTags(tags []string) []string {
	result := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if len([]rune(tag)) > MaxTagLength {
			tag = string([]rune(tag)[:MaxTagLength])
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
		if len(result) >= MaxTagsPerPost {
			break
		}
	}
	return result
}

// Slugify 由标题生成 URL 友好的 slug，支持中文与字母数字
func Slugify(title string) string {
	source := strings.ToLower(strings.TrimSpace(title))

	var builder strings.Builder
	lastDash := false
	for _, r := range source {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			builder.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && builder.Len() > 0 {
				builder.WriteRune('-')
				lastDash = true
			}
		}
	}

	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		slug = fmt.Sprintf("post-%d", time.Now().UnixNano())
	}
	if len([]rune(slug)) > MaxSlugLength {
		slug = string([]rune(slug)[:MaxSlugLength])
	}
	return slug
}

// CountMarkdownWords 统计 Markdown 文本的有效字符数（忽略空白与常见标记符号）
func CountMarkdownWords(markdown string) int {
	if strings.TrimSpace(markdown) == "" {
		return 0
	}
	total := 0
	for _, field := range strings.FieldsFunc(markdown, func(r rune) bool {
		return unicode.IsSpace(r) || isMarkdownSymbol(r)
	}) {
		total += utf8.RuneCountInString(field)
	}
	return total
}

// ExtractSummary 从 Markdown 中提取纯文本摘要
func ExtractSummary(markdown string, limit int) string {
	if limit <= 0 {
		limit = MaxSummaryLen
	}
	plain := StripMarkdown(markdown)
	plain = strings.Join(strings.Fields(plain), " ")
	runes := []rune(plain)
	if len(runes) <= limit {
		return plain
	}
	return string(runes[:limit]) + "..."
}

// StripMarkdown 去掉常见 Markdown 标记，仅保留可读文本
func StripMarkdown(markdown string) string {
	if markdown == "" {
		return ""
	}
	lines := strings.Split(markdown, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		trimmed = strings.TrimLeft(trimmed, "#> ")
		trimmed = strings.TrimPrefix(trimmed, "- ")
		trimmed = strings.TrimPrefix(trimmed, "* ")
		trimmed = strings.TrimPrefix(trimmed, "+ ")
		trimmed = strings.ReplaceAll(trimmed, "```", "")
		kept = append(kept, trimmed)
	}
	return strings.Join(kept, "\n")
}

// isMarkdownSymbol 判断是否为常见的 Markdown 语法符号
func isMarkdownSymbol(r rune) bool {
	switch r {
	case '#', '*', '_', '-', '+', '`', '~', '>', '|', '[', ']', '(', ')', '!', '&', '=':
		return true
	default:
		return false
	}
}

// CreatePostRequest 创建文章请求
 type CreatePostRequest struct {
	Title      string     `json:"title"`
	Slug       string     `json:"slug"`
	Summary    string     `json:"summary"`
	Content    string     `json:"content"`
	CoverImage string     `json:"cover_image"`
	Tags       []string   `json:"tags"`
	Status     PostStatus `json:"status"`
	AuthorID   uint64     `json:"author_id"`
	AuthorName string     `json:"author_name"`
}

// Validate 基础参数校验
func (r *CreatePostRequest) Validate() error {
	if r == nil {
		return ErrPostNil
	}
	if strings.TrimSpace(r.Title) == "" {
		return ErrTitleRequired
	}
	if len([]rune(strings.TrimSpace(r.Title))) > MaxTitleLength {
		return ErrTitleTooLong
	}
	if strings.TrimSpace(r.Content) == "" {
		return ErrContentRequired
	}
	if r.Status != "" && !r.Status.Valid() {
		return fmt.Errorf("invalid post status: %s", r.Status)
	}
	return nil
}

// ToPost 将请求转换为文章实体，摘要为空时自动从 Markdown 提取
func (r *CreatePostRequest) ToPost() *Post {
	if r == nil {
		return nil
	}
	status := r.Status
	if status == "" {
		status = PostStatusDraft
	}

	post := &Post{
		Title:      strings.TrimSpace(r.Title),
		Slug:       strings.TrimSpace(r.Slug),
		Summary:    strings.TrimSpace(r.Summary),
		Content:    r.Content,
		CoverImage: strings.TrimSpace(r.CoverImage),
		AuthorID:   r.AuthorID,
		AuthorName: strings.TrimSpace(r.AuthorName),
		Status:     status,
	}
	post.SetTags(r.Tags)
	if post.Summary == "" {
		post.Summary = ExtractSummary(post.Content, MaxSummaryLen)
	}
	post.Normalize()
	return post
}

// UpdatePostRequest 更新文章请求，指针字段用于区分“未传”与“传空”
type UpdatePostRequest struct {
	Title      *string     `json:"title,omitempty"`
	Slug       *string     `json:"slug,omitempty"`
	Summary    *string     `json:"summary,omitempty"`
	Content    *string     `json:"content,omitempty"`
	CoverImage *string     `json:"cover_image,omitempty"`
	Tags       *[]string   `json:"tags,omitempty"`
	Status     *PostStatus `json:"status,omitempty"`
}

// Apply 将请求中的字段应用到已有文章
func (r *UpdatePostRequest) Apply(post *Post) error {
	if post == nil {
		return ErrPostNil
	}
	if r == nil {
		return nil
	}

	if r.Title != nil {
		title := strings.TrimSpace(*r.Title)
		if title == "" {
			return ErrTitleRequired
		}
		if len([]rune(title)) > MaxTitleLength {
			return ErrTitleTooLong
		}
		post.Title = title
	}
	if r.Slug != nil {
		post.Slug = strings.TrimSpace(*r.Slug)
	}
	if r.Summary != nil {
		post.Summary = strings.TrimSpace(*r.Summary)
	}
	if r.Content != nil {
		if strings.TrimSpace(*r.Content) == "" {
			return ErrContentRequired
		}
		post.Content = *r.Content
	}
	if r.CoverImage != nil {
		post.CoverImage = strings.TrimSpace(*r.CoverImage)
	}
	if r.Tags != nil {
		post.SetTags(*r.Tags)
	}
	if r.Status != nil {
		if !r.Status.Valid() {
			return fmt.Errorf("invalid post status: %s", *r.Status)
		}
		post.Status = *r.Status
		if post.Status == PostStatusPublished && post.PublishedAt == nil {
			now := time.Now()
			post.PublishedAt = &now
		}
	}

	post.Normalize()
	return nil
}

// PostListQuery 文章列表查询参数
type PostListQuery struct {
	Keyword  string     `json:"keyword"`
	Tag      string     `json:"tag"`
	Status   PostStatus `json:"status"`
	AuthorID uint64     `json:"author_id"`
	Page     int        `json:"page"`
	Size     int        `json:"size"`
}

// NormalizeQuery 规整分页与状态参数
func (q *PostListQuery) NormalizeQuery() {
	if q == nil {
		return
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.Size < 1 {
		q.Size = defaultPageSize
	}
	if q.Size > maxPageSize {
		q.Size = maxPageSize
	}
	if q.Status != "" && !q.Status.Valid() {
		q.Status = ""
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
	q.Tag = strings.TrimSpace(q.Tag)
}

// Offset 计算数据库偏移量
func (q *PostListQuery) Offset() int {
	if q == nil {
		return 0
	}
	q.NormalizeQuery()
	return (q.Page - 1) * q.Size
}

// Limit 计算数据库读取条数
func (q *PostListQuery) Limit() int {
	if q == nil {
		return defaultPageSize
	}
	q.NormalizeQuery()
	return q.Size
}

// PostListResponse 文章列表分页响应
type PostListResponse struct {
	Items []*Post `json:"items"`
	Total int64   `json:"total"`
	Page  int     `json:"page"`
	Size  int     `json:"size"`
	Pages int64   `json:"pages"`
}

// NewPostListResponse 构造分页响应
func NewPostListResponse(items []*Post, total int64, q *PostListQuery) *PostListResponse {
	if q == nil {
		q = &PostListQuery{}
	}
	q.NormalizeQuery()

	pages := int64(0)
	if q.Size > 0 {
		pages = (total + int64(q.Size) - 1) / int64(q.Size)
	}
	if items == nil {
		items = []*Post{}
	}
	return &PostListResponse{
		Items: items,
		Total: total,
		Page:  q.Page,
		Size:  q.Size,
		Pages: pages,
	}
}

// PostBrief 列表页使用的精简字段
type PostBrief struct {
	ID          uint64     `json:"id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	CoverImage  string     `json:"cover_image"`
	AuthorName  string     `json:"author_name"`
	Tags        []string   `json:"tags"`
	Status      PostStatus `json:"status"`
	ViewCount   int64      `json:"view_count"`
	LikeCount   int64      `json:"like_count"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// NewPostBrief 由文章实体生成精简视图
func NewPostBrief(p *Post) *PostBrief {
	if p == nil {
		return nil
	}
	return &PostBrief{
		ID:          p.ID,
		Title:       p.Title,
		Slug:        p.Slug,
		Summary:     p.Summary,
		CoverImage:  p.CoverImage,
		AuthorName:  p.AuthorName,
		Tags:        p.TagList(),
		Status:      p.Status,
		ViewCount:   p.ViewCount,
		LikeCount:   p.LikeCount,
		PublishedAt: p.PublishedAt,
		CreatedAt:   p.CreatedAt,
	}
}

// NewPostBriefList 批量生成精简视图
func NewPostBriefList(posts []*Post) []*PostBrief {
	list := make([]*PostBrief, 0, len(posts))
	for _, p := range posts {
		if brief := NewPostBrief(p); brief != nil {
			list = append(list, brief)
		}
	}
	return list
}
