package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// ---------------------------------------------------------------------------
// 领域模型
// ---------------------------------------------------------------------------

// PostStatus 文章发布状态。
type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
)

// 列表排序方式。
const (
	SortLatest = "latest"
	SortOldest = "oldest"
	SortViews  = "views"
)

// 业务常量。
const (
	defaultPageSize  = 10
	maxPageSize      = 50
	defaultTrending  = 10
	maxTitleLength   = 200
	maxContentLength = 200000
	maxCommentLength = 2000
	excerptLength    = 160
	wordsPerMinute   = 300
)

// Tag 标签。
type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Count int64  `json:"count,omitempty"`
}

// Post 文章实体。
type Post struct {
	ID             int64      `json:"id"`
	Title          string     `json:"title"`
	Slug           string     `json:"slug"`
	Summary        string     `json:"summary"`
	Content        string     `json:"content"`
	ContentHTML    string     `json:"content_html,omitempty"`
	Excerpt        string     `json:"excerpt,omitempty"`
	AuthorID       int64      `json:"author_id"`
	AuthorName     string     `json:"author_name,omitempty"`
	Category       string     `json:"category,omitempty"`
	Tags           []Tag      `json:"tags,omitempty"`
	Status         PostStatus `json:"status"`
	ViewCount      int64      `json:"view_count"`
	CommentCount   int64      `json:"comment_count"`
	ReadingMinutes int        `json:"reading_minutes"`
	PublishedAt    *time.Time `json:"published_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Comment 评论实体（支持一级回复嵌套）。
type Comment struct {
	ID         int64     `json:"id"`
	PostID     int64     `json:"post_id"`
	AuthorID   int64     `json:"author_id"`
	AuthorName string    `json:"author_name"`
	Content    string    `json:"content"`
	ParentID   int64     `json:"parent_id"`
	CreatedAt  time.Time `json:"created_at"`
	Children   []Comment `json:"children,omitempty"`
}

// PostQuery 文章列表查询条件。
type PostQuery struct {
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
	Keyword  string     `json:"keyword"`
	Tag      string     `json:"tag"`
	Category string     `json:"category"`
	AuthorID int64      `json:"author_id"`
	Status   PostStatus `json:"status"`
	Sort     string     `json:"sort"`
}

// Normalize 修正非法分页与排序参数。
func (q *PostQuery) Normalize() {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = defaultPageSize
	}
	if q.PageSize > maxPageSize {
		q.PageSize = maxPageSize
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
	q.Tag = strings.TrimSpace(q.Tag)
	q.Category = strings.TrimSpace(q.Category)
	if q.Status != PostStatusDraft && q.Status != PostStatusPublished {
		q.Status = PostStatusPublished
	}
	switch q.Sort {
	case SortLatest, SortOldest, SortViews:
	default:
		q.Sort = SortLatest
	}
}

// Offset 返回 SQL offset。
func (q PostQuery) Offset() int {
	return (q.Page - 1) * q.PageSize
}

// PostInput 创建 / 更新文章入参。
type PostInput struct {
	ID         int64      `json:"id"`
	Title      string     `json:"title"`
	Slug       string     `json:"slug"`
	Summary    string     `json:"summary"`
	Content    string     `json:"content"`
	Category   string     `json:"category"`
	Tags       []string   `json:"tags"`
	Status     PostStatus `json:"status"`
	AuthorID   int64      `json:"author_id"`
	AuthorName string     `json:"author_name"`
}

// CommentInput 发表评论入参。
type CommentInput struct {
	PostID     int64  `json:"post_id"`
	AuthorID   int64  `json:"author_id"`
	AuthorName string `json:"author_name"`
	Content    string `json:"content"`
	ParentID   int64  `json:"parent_id"`
}

// PageResult 通用分页结果。
type PageResult struct {
	List     interface{} `json:"list"`
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
	Pages    int         `json:"pages"`
}

// PostStore 持久化抽象，由 dao 层实现（GORM / SQLite）。
type PostStore interface {
	CreatePost(ctx context.Context, post *Post) error
	UpdatePost(ctx context.Context, post *Post) error
	DeletePost(ctx context.Context, id int64) error
	FindPostByID(ctx context.Context, id int64) (*Post, error)
	FindPostBySlug(ctx context.Context, slug string) (*Post, error)
	QueryPosts(ctx context.Context, q PostQuery) ([]Post, int64, error)
	IncreaseViewCount(ctx context.Context, id int64) error
	AttachTags(ctx context.Context, postID int64, tags []Tag) error
	ListTags(ctx context.Context) ([]Tag, error)
	ListCategories(ctx context.Context) ([]string, error)
	CreateComment(ctx context.Context, c *Comment) error
	FindCommentByID(ctx context.Context, id int64) (*Comment, error)
	DeleteComment(ctx context.Context, id int64) error
	ListComments(ctx context.Context, postID int64) ([]Comment, error)
}

// ---------------------------------------------------------------------------
// 错误定义
// ---------------------------------------------------------------------------

var (
	ErrPostNotFound    = errors.New("post not found")
	ErrCommentNotFound = errors.New("comment not found")
	ErrInvalidInput    = errors.New("invalid input")
	ErrForbidden       = errors.New("forbidden")
)

// IsNotFound 判断是否为“不存在”类错误。
func IsNotFound(err error) bool {
	return errors.Is(err, ErrPostNotFound) || errors.Is(err, ErrCommentNotFound)
}

// IsInvalidInput 判断是否为参数错误。
func IsInvalidInput(err error) bool {
	return errors.Is(err, ErrInvalidInput)
}

// IsForbidden 判断是否为权限错误。
func IsForbidden(err error) bool {
	return errors.Is(err, ErrForbidden)
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// PostService 文章 / 标签 / 评论业务逻辑。
type PostService struct {
	store PostStore
}

// NewPostService 创建文章服务。
func NewPostService(store PostStore) *PostService {
	return &PostService{store: store}
}

// ListPosts 分页查询文章列表。
func (s *PostService) ListPosts(ctx context.Context, q PostQuery) (*PageResult, error) {
	q.Normalize()

	posts, total, err := s.store.QueryPosts(ctx, q)
	if err != nil {
		return nil, err
	}
	for i := range posts {
		s.decorate(&posts[i])
	}
	return newPageResult(posts, total, q.Page, q.PageSize), nil
}

// TrendingPosts 热门文章（按浏览量倒序）。
func (s *PostService) TrendingPosts(ctx context.Context, limit int) ([]Post, error) {
	if limit <= 0 || limit > maxPageSize {
		limit = defaultTrending
	}
	q := PostQuery{Page: 1, PageSize: limit, Status: PostStatusPublished, Sort: SortViews}
	posts, _, err := s.store.QueryPosts(ctx, q)
	if err != nil {
		return nil, err
	}
	for i := range posts {
		s.decorate(&posts[i])
	}
	return posts, nil
}

// GetPostByID 按主键获取文章详情。
func (s *PostService) GetPostByID(ctx context.Context, id int64) (*Post, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}
	post, err := s.store.FindPostByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, ErrPostNotFound
	}
	s.decorate(post)
	return post, nil
}

// GetPostBySlug 按 slug 获取文章详情，withView 为 true 时累加浏览量。
func (s *PostService) GetPostBySlug(ctx context.Context, slug string, withView bool) (*Post, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, fmt.Errorf("%w: slug is required", ErrInvalidInput)
	}
	post, err := s.store.FindPostBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, ErrPostNotFound
	}
	if withView {
		if err := s.store.IncreaseViewCount(ctx, post.ID); err == nil {
			post.ViewCount++
		}
	}
	s.decorate(post)
	return post, nil
}

// CreatePost 创建文章（Markdown 自动渲染为 HTML）。
func (s *PostService) CreatePost(ctx context.Context, in PostInput) (*Post, error) {
	title, content, err := validatePostInput(in)
	if err != nil {
		return nil, err
	}
	if in.AuthorID <= 0 {
		return nil, fmt.Errorf("%w: author is required", ErrInvalidInput)
	}

	now := time.Now().UTC()
	status := normalizeStatus(in.Status)

	post := &Post{
		Title:        title,
		Summary:      strings.TrimSpace(in.Summary),
		Content:      content,
		AuthorID:     in.AuthorID,
		AuthorName:   strings.TrimSpace(in.AuthorName),
		Category:     strings.TrimSpace(in.Category),
		Status:       status,
		ViewCount:    0,
		CommentCount: 0,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if status == PostStatusPublished {
		post.PublishedAt = &now
	}

	slug := buildSlug(in.Slug)
	if slug == "" {
		slug = buildSlug(title)
	}
	uniqueSlug, err := s.resolveSlug(ctx, slug, 0)
	if err != nil {
		return nil, err
	}
	post.Slug = uniqueSlug

	if err := s.store.CreatePost(ctx, post); err != nil {
		return nil, err
	}

	tags := normalizeTags(in.Tags)
	if len(tags) > 0 {
		if err := s.store.AttachTags(ctx, post.ID, tags); err != nil {
			return nil, err
		}
	}
	post.Tags = tags

	s.decorate(post)
	return post, nil
}

// UpdatePost 更新文章，非作者不可修改。
func (s *PostService) UpdatePost(ctx context.Context, in PostInput) (*Post, error) {
	if in.ID <= 0 {
		return nil, fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}
	title, content, err := validatePostInput(in)
	if err != nil {
		return nil, err
	}

	existing, err := s.store.FindPostByID(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrPostNotFound
	}
	if in.AuthorID > 0 && in.AuthorID != existing.AuthorID {
		return nil, ErrForbidden
	}

	existing.Title = title
	existing.Content = content
	existing.Summary = strings.TrimSpace(in.Summary)
	existing.Category = strings.TrimSpace(in.Category)
	if strings.TrimSpace(in.AuthorName) != "" {
		existing.AuthorName = strings.TrimSpace(in.AuthorName)
	}

	if raw := strings.TrimSpace(in.Slug); raw != "" {
		newSlug := buildSlug(raw)
		if newSlug == "" {
			newSlug = buildSlug(title)
		}
		if newSlug != existing.Slug {
			uniqueSlug, err := s.resolveSlug(ctx, newSlug, existing.ID)
			if err != nil {
				return nil, err
			}
			existing.Slug = uniqueSlug
		}
	}

	nextStatus := normalizeStatus(in.Status)
	if nextStatus != existing.Status {
		existing.Status = nextStatus
		if nextStatus == PostStatusPublished && existing.PublishedAt == nil {
			now := time.Now().UTC()
			existing.PublishedAt = &now
		}
	}
	existing.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdatePost(ctx, existing); err != nil {
		return nil, err
	}

	if in.Tags != nil {
		tags := normalizeTags(in.Tags)
		if err := s.store.AttachTags(ctx, existing.ID, tags); err != nil {
			return nil, err
		}
		existing.Tags = tags
	}

	s.decorate(existing)
	return existing, nil
}

// DeletePost 删除文章，非作者且非管理员不可删除。
func (s *PostService) DeletePost(ctx context.Context, id int64, operatorID int64, isAdmin bool) error {
	if id <= 0 {
		return fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}
	post, err := s.store.FindPostByID(ctx, id)
	if err != nil {
		return err
	}
	if post == nil {
		return ErrPostNotFound
	}
	if !isAdmin && operatorID > 0 && operatorID != post.AuthorID {
		return ErrForbidden
	}
	return s.store.DeletePost(ctx, id)
}

// PublishPost 发布文章。
func (s *PostService) PublishPost(ctx context.Context, id int64, operatorID int64) (*Post, error) {
	return s.changeStatus(ctx, id, operatorID, PostStatusPublished)
}

// UnpublishPost 撤回为草稿。
func (s *PostService) UnpublishPost(ctx context.Context, id int64, operatorID int64) (*Post, error) {
	return s.changeStatus(ctx, id, operatorID, PostStatusDraft)
}

func (s *PostService) changeStatus(ctx context.Context, id int64, operatorID int64, status PostStatus) (*Post, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}
	post, err := s.store.FindPostByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, ErrPostNotFound
	}
	if operatorID > 0 && operatorID != post.AuthorID {
		return nil, ErrForbidden
	}

	post.Status = status
	if status == PostStatusPublished && post.PublishedAt == nil {
		now := time.Now().UTC()
		post.PublishedAt = &now
	}
	post.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdatePost(ctx, post); err != nil {
		return nil, err
	}
	s.decorate(post)
	return post, nil
}

// ListTags 标签云（按文章数倒序）。
func (s *PostService) ListTags(ctx context.Context) ([]Tag, error) {
	tags, err := s.store.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []Tag{}
	}
	sort.SliceStable(tags, func(i, j int) bool {
		if tags[i].Count != tags[j].Count {
			return tags[i].Count > tags[j].Count
		}
		return tags[i].Name < tags[j].Name
	})
	return tags, nil
}

// ListCategories 分类列表。
func (s *PostService) ListCategories(ctx context.Context) ([]string, error) {
	categories, err := s.store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	if categories == nil {
		categories = []string{}
	}
	sort.Strings(categories)
	return categories, nil
}

// AddComment 发表评论。
func (s *PostService) AddComment(ctx context.Context, in CommentInput) (*Comment, error) {
	content := strings.TrimSpace(in.Content)
	if in.PostID <= 0 {
		return nil, fmt.Errorf("%w: post_id is required", ErrInvalidInput)
	}
	if in.AuthorID <= 0 {
		return nil, fmt.Errorf("%w: author is required", ErrInvalidInput)
	}
	if content == "" {
		return nil, fmt.Errorf("%w: comment content is required", ErrInvalidInput)
	}
	if len([]rune(content)) > maxCommentLength {
		return nil, fmt.Errorf("%w: comment too long (max %d)", ErrInvalidInput, maxCommentLength)
	}

	post, err := s.store.FindPostByID(ctx, in.PostID)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, ErrPostNotFound
	}
	if post.Status != PostStatusPublished {
		return nil, fmt.Errorf("%w: cannot comment on unpublished post", ErrInvalidInput)
	}

	if in.ParentID > 0 {
		parent, err := s.store.FindCommentByID(ctx, in.ParentID)
		if err != nil {
			return nil, err
		}
		if parent == nil || parent.PostID != in.PostID {
			return nil, ErrCommentNotFound
		}
	}

	comment := &Comment{
		PostID:     in.PostID,
		AuthorID:   in.AuthorID,
		AuthorName: strings.TrimSpace(in.AuthorName),
		Content:    content,
		ParentID:   in.ParentID,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.store.CreateComment(ctx, comment); err != nil {
		return nil, err
	}
	return comment, nil
}

// ListComments 文章评论（树形结构，按时间正序）。
func (s *PostService) ListComments(ctx context.Context, postID int64) ([]Comment, error) {
	if postID <= 0 {
		return nil, fmt.Errorf("%w: post_id is required", ErrInvalidInput)
	}
	comments, err := s.store.ListComments(ctx, postID)
	if err != nil {
		return nil, err
	}
	if comments == nil {
		return []Comment{}, nil
	}
	return buildCommentTree(comments), nil
}

// DeleteComment 删除评论，作者或管理员可删。
func (s *PostService) DeleteComment(ctx context.Context, id int64, operatorID int64, isAdmin bool) error {
	if id <= 0 {
		return fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}
	comment, err := s.store.FindCommentByID(ctx, id)
	if err != nil {
		return err
	}
	if comment == nil {
		return ErrCommentNotFound
	}
	if !isAdmin && operatorID > 0 && operatorID != comment.AuthorID {
		return ErrForbidden
	}
	return s.store.DeleteComment(ctx, id)
}

// ---------------------------------------------------------------------------
// 内部辅助
// ---------------------------------------------------------------------------

// decorate 补全渲染字段（HTML / 摘要 / 阅读时长）。
func (s *PostService) decorate(p *Post) {
	if p == nil {
		return
	}
	p.ContentHTML = renderMarkdown(p.Content)
	p.Excerpt = buildExcerpt(p.Summary, p.Content, excerptLength)
	p.ReadingMinutes = readingMinutes(p.Content)
}

// resolveSlug 保证 slug 唯一。
func (s *PostService) resolveSlug(ctx context.Context, base string, excludeID int64) (string, error) {
	if base == "" {
		base = "post"
	}
	candidate := base
	for i := 2; i <= 100; i++ {
		existing, err := s.store.FindPostBySlug(ctx, candidate)
		if err != nil {
			if errors.Is(err, ErrPostNotFound) {
				return candidate, nil
			}
			return "", err
		}
		if existing == nil || existing.ID == excludeID {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return fmt.Sprintf("%s-%d", base, time.Now().Unix()), nil
}

func validatePostInput(in PostInput) (string, string, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return "", "", fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	if len([]rune(title)) > maxTitleLength {
		return "", "", fmt.Errorf("%w: title too long (max %d)", ErrInvalidInput, maxTitleLength)
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return "", "", fmt.Errorf("%w: content is required", ErrInvalidInput)
	}
	if len([]rune(content)) > maxContentLength {
		return "", "", fmt.Errorf("%w: content too long (max %d)", ErrInvalidInput, maxContentLength)
	}
	return title, content, nil
}

func normalizeStatus(status PostStatus) PostStatus {
	if status == PostStatusDraft || status == PostStatusPublished {
		return status
	}
	return PostStatusDraft
}

func normalizeTags(names []string) []Tag {
	seen := make(map[string]struct{}, len(names))
	tags := make([]Tag, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		tags = append(tags, Tag{Name: name, Slug: buildSlug(name)})
	}
	if len(tags) == 0 {
		return nil
	}
	return tags
}

func newPageResult(list interface{}, total int64, page, pageSize int) *PageResult {
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	pages := 0
	if total > 0 {
		pages = int((total + int64(pageSize) - 1) / int64(pageSize))
	}
	return &PageResult{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Pages:    pages,
	}
}

func buildCommentTree(list []Comment) []Comment {
	index := make(map[int64]int, len(list))
	for i := range list {
		index[list[i].ID] = i
	}
	roots := make([]Comment, 0, len(list))
	for i := range list {
		c := list[i]
		if c.ParentID > 0 {
			if parentIdx, ok := index[c.ParentID]; ok && parentIdx != i {
				parent := list[parentIdx]
				parent.Children = append(parent.Children, c)
				list[parentIdx] = parent
				continue
			}
		}
		roots = append(roots, c)
	}
	sort.SliceStable(roots, func(i, j int) bool { return roots[i].CreatedAt.Before(roots[j].CreatedAt) })
	return roots
}

// buildSlug 生成 URL 友好的 slug。
func buildSlug(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	var b strings.Builder
	pendingDash := false
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			pendingDash = false
			continue
		}
		if !pendingDash {
			b.WriteRune('-')
			pendingDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return ""
	}
	return slug
}

func buildExcerpt(summary, content string, limit int) string {
	text := strings.TrimSpace(summary)
	if text == "" {
		text = plainText(content)
	}
	if limit <= 0 {
		limit = excerptLength
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
}

func readingMinutes(content string) int {
	plain := plainText(content)
	cjk, words := 0, 0
	inWord := false
	for _, r := range []rune(plain) {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			cjk++
			inWord = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				words++
				inWord = true
			}
			continue
		}
		inWord = false
	}
	total := cjk + words
	if total <= 0 {
		return 1
	}
	minutes := total / wordsPerMinute
	if total%wordsPerMinute != 0 {
		minutes++
	}
	if minutes < 1 {
		minutes = 1
	}
	return minutes
}

func plainText(md string) string {
	s := strings.ReplaceAll(md, "\r\n", "\n")
	s = fenceRe.ReplaceAllString(s, " ")
	s = inlineCodeRe.ReplaceAllString(s, "$1")
	s = imageRe.ReplaceAllString(s, "$1")
	s = linkRe.ReplaceAllString(s, "$1")
	s = boldRe.ReplaceAllString(s, "$1")
	s = italicRe.ReplaceAllString(s, "$1")
	s = strikeRe.ReplaceAllString(s, "$1")
	s = headingRe.ReplaceAllString(s, "$2")
	s = ulItemRe.ReplaceAllString(s, "$1")
	s = olItemRe.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, ">", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Join(strings.Fields(s), " ")
}

// ---------------------------------------------------------------------------
// 轻量 Markdown 渲染
// ---------------------------------------------------------------------------

var (
	fenceRe      = regexp.MustCompile("(?s)`{3}([a-zA-Z0-9_+.-]*)[ \t]*\n(.*?)`{3}")
	inlineCodeRe = regexp.MustCompile("`([^`\n]+)`")
	headingRe    = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	hrRe         = regexp.MustCompile(`^(?:-{3,}|\*{3,}|_{3,})$`)
	ulItemRe     = regexp.MustCompile(`^[-*+]\s+(.*)$`)
	olItemRe     = regexp.MustCompile(`^\d+\.\s+(.*)$`)
	imageRe      = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	linkRe       = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	boldRe       = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	italicRe     = regexp.MustCompile(`\*([^*\n]+)\*`)
	strikeRe     = regexp.MustCompile(`~~([^~]+)~~`)
)

var htmlEscaper = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	"\"", "&quot;",
	"'", "&#39;",
)

func escapeHTML(s string) string {
	return htmlEscaper.Replace(s)
}

// renderMarkdown 将 Markdown 文本渲染为安全的 HTML 片段。
func renderMarkdown(src string) string {
	if strings.TrimSpace(src) == "" {
		return ""
	}

	src = strings.ReplaceAll(src, "\r\n", "\n")

	var blocks []string
	src = fenceRe.ReplaceAllStringFunc(src, func(matched string) string {
		groups := fenceRe.FindStringSubmatch(matched)
		lang, body := "", matched
		if len(groups) == 3 {
			lang = groups[1]
			body = groups[2]
		}
		blocks = append(blocks, renderCodeBlock(lang, body))
		return fmt.Sprintf("@@CODEBLOCK%d@@", len(blocks)-1)
	})

	lines := strings.Split(src, "\n")
	out := make([]string, 0, len(lines))
	listType := ""
	closeList := func() {
		if listType != "" {
			out = append(out, "</"+listType+">")
			listType = ""
		}
	}

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			closeList()
			continue
		}
		if strings.HasPrefix(line, "@@CODEBLOCK") {
			closeList()
			out = append(out, line)
			continue
		}
		if groups := headingRe.FindStringSubmatch(line); len(groups) == 3 {
			closeList()
			level := len(groups[1])
			if level > 6 {
				level = 6
			}
			out = append(out, fmt.Sprintf("<h%d>%s</h%d>", level, inlineFormat(groups[2]), level))
			continue
		}
		if hrRe.MatchString(line) {
			closeList()
			out = append(out, "<hr />")
			continue
		}
		if strings.HasPrefix(line, ">") {
			closeList()
			text := inlineFormat(strings.TrimSpace(strings.TrimPrefix(line, ">")))
			out = append(out, "<blockquote><p>"+text+"</p></blockquote>")
			continue
		}
		if groups := ulItemRe.FindStringSubmatch(line); len(groups) == 2 {
			if listType != "ul" {
				closeList()
				out = append(out, "<ul>")
				listType = "ul"
			}
			out = append(out, "<li>"+inlineFormat(strings.TrimSpace(groups[1]))+"</li>")
			continue
		}
		if groups := olItemRe.FindStringSubmatch(line); len(groups) == 2 {
			if listType != "ol" {
				closeList()
				out = append(out, "<ol>")
				listType = "ol"
			}
			out = append(out, "<li>"+inlineFormat(strings.TrimSpace(groups[1]))+"</li>")
			continue
		}
		closeList()
		out = append(out, "<p>"+inlineFormat(line)+"</p>")
	}
	closeList()

	html := strings.Join(out, "\n")
	for i, block := range blocks {
		html = strings.ReplaceAll(html, fmt.Sprintf("@@CODEBLOCK%d@@", i), block)
	}
	return html
}

func renderCodeBlock(lang, body string) string {
	attrs := ""
	if lang != "" {
		attrs = fmt.Sprintf(" class=\"language-%s\"", escapeHTML(lang))
	}
	return "<pre><code" + attrs + ">" + escapeHTML(strings.TrimRight(body, "\n")) + "</code></pre>"
}

func inlineFormat(text string) string {
	s := escapeHTML(text)
	s = inlineCodeRe.ReplaceAllStringFunc(s, func(matched string) string {
		inner := strings.TrimSuffix(strings.TrimPrefix(matched, "`"), "`")
		return "<code>" + inner + "</code>"
	})
	s = imageRe.ReplaceAllString(s, "<img src=\"$2\" alt=\"$1\" />")
	s = linkRe.ReplaceAllString(s, "<a href=\"$2\" target=\"_blank\" rel=\"noopener\">$1</a>")
	s = boldRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = italicRe.ReplaceAllString(s, "<em>$1</em>")
	s = strikeRe.ReplaceAllString(s, "<del>$1</del>")
	return s
}
