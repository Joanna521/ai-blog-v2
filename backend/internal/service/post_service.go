package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ===========================================================================
// 常量
// ===========================================================================

const (
	DefaultPageSize  = 10
	MaxPageSize      = 100
	MaxTitleLength   = 200
	MaxSlugLength    = 200
	MaxSummaryLength = 200
	SummaryRunes     = 160
	MaxTagLength     = 30
	MaxTagsPerPost   = 10
)

// ===========================================================================
// 错误定义
// ===========================================================================

var (
	ErrNilRepository = errors.New("post repository is nil")
	ErrPostNotFound  = errors.New("post not found")
	ErrPostDeleted   = errors.New("post already deleted")
	ErrInvalidTitle  = errors.New("invalid post title")
	ErrInvalidSlug   = errors.New("invalid post slug")
	ErrSlugExists    = errors.New("post slug already exists")
	ErrInvalidStatus = errors.New("invalid post status")
	ErrInvalidTag    = errors.New("invalid post tag")
	ErrTooManyTags   = errors.New("too many tags for one post")
)

// ===========================================================================
// 领域模型
// ===========================================================================

// PostStatus 文章发布状态。
type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
	PostStatusArchived  PostStatus = "archived"
)

func (s PostStatus) String() string { return string(s) }

func (s PostStatus) Valid() bool {
	switch s {
	case PostStatusDraft, PostStatusPublished, PostStatusArchived:
		return true
	default:
		return false
	}
}

// ParsePostStatus 解析状态字符串，空值默认为草稿。
func ParsePostStatus(raw string) (PostStatus, error) {
	s := PostStatus(strings.ToLower(strings.TrimSpace(raw)))
	if s == "" {
		return PostStatusDraft, nil
	}
	if !s.Valid() {
		return "", fmt.Errorf("%w: %q", ErrInvalidStatus, raw)
	}
	return s, nil
}

// Post 文章实体，Content 保存原始 Markdown，ContentHTML 为渲染结果。
type Post struct {
	ID          uint64     `json:"id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	Content     string     `json:"content"`
	ContentHTML string     `json:"content_html"`
	Tags        []string   `json:"tags"`
	Status      PostStatus `json:"status"`
	Author      string     `json:"author"`
	ViewCount   int64      `json:"view_count"`
	IsTop       bool       `json:"is_top"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// TagCount 标签聚合结果。
type TagCount struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}

// ===========================================================================
// 入参 / 出参 DTO
// ===========================================================================

// CreatePostInput 创建文章入参。
type CreatePostInput struct {
	Title   string     `json:"title"`
	Slug    string     `json:"slug"`
	Summary string     `json:"summary"`
	Content string     `json:"content"`
	Tags    []string   `json:"tags"`
	Status  PostStatus `json:"status"`
	Author  string     `json:"author"`
	IsTop   bool       `json:"is_top"`
}

// UpdatePostInput 更新文章入参，指针字段为 nil 表示不修改。
type UpdatePostInput struct {
	Title   *string     `json:"title,omitempty"`
	Slug    *string     `json:"slug,omitempty"`
	Summary *string     `json:"summary,omitempty"`
	Content *string     `json:"content,omitempty"`
	Tags    *[]string   `json:"tags,omitempty"`
	Status  *PostStatus `json:"status,omitempty"`
	Author  *string     `json:"author,omitempty"`
	IsTop   *bool       `json:"is_top,omitempty"`
}

// PostQuery 列表查询条件。
type PostQuery struct {
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
	Keyword  string     `json:"keyword"`
	Tag      string     `json:"tag"`
	Status   PostStatus `json:"status"`
	SortBy   string     `json:"sort_by"`
	Desc     bool       `json:"desc"`
}

func (q PostQuery) normalize() PostQuery {
	out := q
	if out.Page < 1 {
		out.Page = 1
	}
	if out.PageSize < 1 {
		out.PageSize = DefaultPageSize
	}
	if out.PageSize > MaxPageSize {
		out.PageSize = MaxPageSize
	}
	out.Keyword = strings.TrimSpace(out.Keyword)
	out.Tag = strings.ToLower(strings.TrimSpace(out.Tag))
	out.SortBy = strings.ToLower(strings.TrimSpace(out.SortBy))
	switch out.SortBy {
	case "", "created_at", "updated_at", "view_count", "title":
	default:
		out.SortBy = "updated_at"
	}
	return out
}

// PostPage 分页结果。
type PostPage struct {
	List       []Post `json:"list"`
	Total      int64  `json:"total"`
	Page       int    `json:"page"`
	PageSize   int    `json:"page_size"`
	TotalPages int    `json:"total_pages"`
}

// ===========================================================================
// 仓储接口（由 dao 层实现）
// ===========================================================================

type PostRepository interface {
	Create(ctx context.Context, post *Post) error
	Update(ctx context.Context, post *Post) error
	Delete(ctx context.Context, id uint64) error
	GetByID(ctx context.Context, id uint64) (*Post, error)
	GetBySlug(ctx context.Context, slug string) (*Post, error)
	List(ctx context.Context, q PostQuery) ([]Post, int64, error)
	SlugExists(ctx context.Context, slug string, excludeID uint64) (bool, error)
	IncrementView(ctx context.Context, id uint64) error
	ListTags(ctx context.Context) ([]TagCount, error)
}

// ===========================================================================
// 服务层
// ===========================================================================

// PostService 文章业务逻辑。
type PostService struct {
	repo PostRepository
}

// NewPostService 构造文章服务。
func NewPostService(repo PostRepository) *PostService {
	return &PostService{repo: repo}
}

// ListPosts 分页查询文章。
func (s *PostService) ListPosts(ctx context.Context, q PostQuery) (*PostPage, error) {
	if s.repo == nil {
		return nil, ErrNilRepository
	}
	nq := q.normalize()
	list, total, err := s.repo.List(ctx, nq)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []Post{}
	}
	for i := range list {
		if list[i].ContentHTML == "" {
			list[i].ContentHTML = RenderMarkdown(list[i].Content)
		}
	}
	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(nq.PageSize) - 1) / int64(nq.PageSize))
	}
	return &PostPage{
		List:       list,
		Total:      total,
		Page:       nq.Page,
		PageSize:   nq.PageSize,
		TotalPages: totalPages,
	}, nil
}

// GetPost 按 ID 获取文章。
func (s *PostService) GetPost(ctx context.Context, id uint64) (*Post, error) {
	if s.repo == nil {
		return nil, ErrNilRepository
	}
	if id == 0 {
		return nil, ErrPostNotFound
	}
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, ErrPostNotFound
	}
	if post.ContentHTML == "" {
		post.ContentHTML = RenderMarkdown(post.Content)
	}
	return post, nil
}

// GetPostBySlug 按 slug 获取文章。
func (s *PostService) GetPostBySlug(ctx context.Context, slug string) (*Post, error) {
	if s.repo == nil {
		return nil, ErrNilRepository
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, ErrPostNotFound
	}
	post, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, ErrPostNotFound
	}
	if post.ContentHTML == "" {
		post.ContentHTML = RenderMarkdown(post.Content)
	}
	return post, nil
}

// CreatePost 创建文章，自动渲染 Markdown、生成 slug 与摘要。
func (s *PostService) CreatePost(ctx context.Context, in CreatePostInput) (*Post, error) {
	if s.repo == nil {
		return nil, ErrNilRepository
	}

	title := strings.TrimSpace(in.Title)
	if title == "" || utf8.RuneCountInString(title) > MaxTitleLength {
		return nil, ErrInvalidTitle
	}

	status := in.Status
	if status == "" {
		status = PostStatusDraft
	}
	if !status.Valid() {
		return nil, fmt.Errorf("%w: %q", ErrInvalidStatus, string(status))
	}

	tags, err := normalizeTags(in.Tags)
	if err != nil {
		return nil, err
	}

	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = Slugify(title)
		if slug == "" {
			slug = "post-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		}
		slug, err = s.makeUniqueSlug(ctx, slug, 0)
		if err != nil {
			return nil, err
		}
	} else {
		slug = Slugify(slug)
		if slug == "" {
			return nil, ErrInvalidSlug
		}
		exists, err := s.repo.SlugExists(ctx, slug, 0)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, fmt.Errorf("%w: %s", ErrSlugExists, slug)
		}
	}

	now := time.Now().UTC()
	post := &Post{
		Title:   title,
		Slug:    slug,
		Summary: strings.TrimSpace(in.Summary),
		Content: in.Content,
		Tags:    tags,
		Status:  status,
		Author:  strings.TrimSpace(in.Author),
		IsTop:   in.IsTop,
	}

	if post.Summary == "" {
		post.Summary = Summarize(post.Content, SummaryRunes)
	}
	if utf8.RuneCountInString(post.Summary) > MaxSummaryLength {
		post.Summary = Summarize(post.Summary, MaxSummaryLength)
	}
	post.ContentHTML = RenderMarkdown(post.Content)
	if status == PostStatusPublished {
		post.PublishedAt = &now
	}
	post.CreatedAt = now
	post.UpdatedAt = now

	if err := s.repo.Create(ctx, post); err != nil {
		return nil, err
	}
	return post, nil
}

// UpdatePost 更新文章，内容变更时重新渲染 HTML。
func (s *PostService) UpdatePost(ctx context.Context, id uint64, in UpdatePostInput) (*Post, error) {
	if s.repo == nil {
		return nil, ErrNilRepository
	}
	if id == 0 {
		return nil, ErrPostNotFound
	}

	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, ErrPostNotFound
	}

	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" || utf8.RuneCountInString(title) > MaxTitleLength {
			return nil, ErrInvalidTitle
		}
		current.Title = title
	}

	if in.Content != nil {
		current.Content = *in.Content
		current.ContentHTML = RenderMarkdown(current.Content)
	}

	if in.Summary != nil {
		current.Summary = strings.TrimSpace(*in.Summary)
	}
	if in.Summary == nil && in.Content != nil {
		current.Summary = Summarize(current.Content, SummaryRunes)
	}

	if in.Tags != nil {
		tags, terr := normalizeTags(*in.Tags)
		if terr != nil {
			return nil, terr
		}
		current.Tags = tags
	}

	if in.Status != nil {
		status := *in.Status
		if !status.Valid() {
			return nil, fmt.Errorf("%w: %q", ErrInvalidStatus, string(status))
		}
		if current.Status != status {
			current.Status = status
			switch status {
			case PostStatusPublished:
				now := time.Now().UTC()
				if current.PublishedAt == nil {
					current.PublishedAt = &now
				}
			case PostStatusDraft, PostStatusArchived:
				current.PublishedAt = nil
			}
		}
	}

	if in.Author != nil {
		current.Author = strings.TrimSpace(*in.Author)
	}
	if in.IsTop != nil {
		current.IsTop = *in.IsTop
	}

	if in.Slug != nil {
		newSlug := Slugify(strings.TrimSpace(*in.Slug))
		if newSlug == "" {
			return nil, ErrInvalidSlug
		}
		exists, serr := s.repo.SlugExists(ctx, newSlug, current.ID)
		if serr != nil {
			return nil, serr
		}
		if exists {
			return nil, fmt.Errorf("%w: %s", ErrSlugExists, newSlug)
		}
		current.Slug = newSlug
	}

	if utf8.RuneCountInString(current.Summary) > MaxSummaryLength {
		current.Summary = Summarize(current.Summary, MaxSummaryLength)
	}
	current.UpdatedAt = time.Now().UTC()

	if err := s.repo.Update(ctx, current); err != nil {
		return nil, err
	}
	return current, nil
}

// DeletePost 删除文章。
func (s *PostService) DeletePost(ctx context.Context, id uint64) error {
	if s.repo == nil {
		return ErrNilRepository
	}
	if id == 0 {
		return ErrPostNotFound
	}
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if current == nil {
		return ErrPostNotFound
	}
	return s.repo.Delete(ctx, id)
}

// PublishPost 发布文章。
func (s *PostService) PublishPost(ctx context.Context, id uint64) (*Post, error) {
	published := PostStatusPublished
	return s.UpdatePost(ctx, id, UpdatePostInput{Status: &published})
}

// ArchivePost 归档文章。
func (s *PostService) ArchivePost(ctx context.Context, id uint64) (*Post, error) {
	archived := PostStatusArchived
	return s.UpdatePost(ctx, id, UpdatePostInput{Status: &archived})
}

// IncrementView 增加阅读量。
func (s *PostService) IncrementView(ctx context.Context, id uint64) error {
	if s.repo == nil {
		return ErrNilRepository
	}
	return s.repo.IncrementView(ctx, id)
}

// ListTags 统计已发布文章的标签。
func (s *PostService) ListTags(ctx context.Context) ([]TagCount, error) {
	if s.repo == nil {
		return nil, ErrNilRepository
	}
	return s.repo.ListTags(ctx)
}

// makeUniqueSlug 为自动生成的 slug 追加数字后缀直到唯一。
func (s *PostService) makeUniqueSlug(ctx context.Context, base string, excludeID uint64) (string, error) {
	if base == "" {
		base = "post"
	}
	candidate := base
	for i := 2; i <= 1000; i++ {
		exists, err := s.repo.SlugExists(ctx, candidate, excludeID)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
		candidate = base + "-" + strconv.Itoa(i)
	}
	return "", fmt.Errorf("%w: %s", ErrSlugExists, base)
}

// ===========================================================================
// 工具函数
// ===========================================================================

func normalizeTags(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		tag := strings.TrimSpace(item)
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > MaxTagLength {
			return nil, fmt.Errorf("%w: %q", ErrInvalidTag, tag)
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, tag)
		if len(out) > MaxTagsPerPost {
			return nil, ErrTooManyTags
		}
	}
	return out, nil
}

func compareTime(a, b time.Time) int {
	switch {
	case a.Before(b):
		return -1
	case a.After(b):
		return 1
	default:
		return 0
	}
}

func compareInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func comparePosts(a, b Post, field string) int {
	switch field {
	case "created_at":
		return compareTime(a.CreatedAt, b.CreatedAt)
	case "view_count":
		return compareInt64(a.ViewCount, b.ViewCount)
	case "title":
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	default:
		return compareTime(a.UpdatedAt, b.UpdatedAt)
	}
}

func sortPosts(list []Post, q PostQuery) {
	desc := q.Desc
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.IsTop != b.IsTop {
			return a.IsTop
		}
		cmp := comparePosts(a, b, q.SortBy)
		if desc {
			cmp = -cmp
		}
		if cmp != 0 {
			return cmp < 0
		}
		return a.ID > b.ID
	})
}

// ===========================================================================
// Markdown 渲染（无第三方依赖，输出已做 HTML 转义）
// ===========================================================================

var (
	reHeadingPrefix   = regexp.MustCompile("^#{1,6}\\s+")
	reHeading         = regexp.MustCompile("^(#{1,6})\\s+(.*?)\\s*#*$")
	reUL              = regexp.MustCompile("^[-*+]\\s+(.*)$")
	reOL              = regexp.MustCompile("^\\d+[.)]\\s+(.*)$")
	reTableSep        = regexp.MustCompile("^\\|?\\s*:?-+:?\\s*(\\|\\s*:?-+:?\\s*)*\\|?$")
	reImage           = regexp.MustCompile("!\\[([^\\]]*)\\]\\(([^)\\s]+)\\)")
	reLink            = regexp.MustCompile("\\[([^\\]]+)\\]\\(([^)\\s]+)\\)")
	reBold            = regexp.MustCompile("\\*\\*([^*]+)\\*\\*")
	reItalic          = regexp.MustCompile("\\*([^*\\n]+)\\*")
	reItalicUndersore = regexp.MustCompile("_([^_\\n]+)_")
	reStrike          = regexp.MustCompile("~~([^~]+)~~")
)

// RenderMarkdown 将 Markdown 文本渲染为安全的 HTML 片段。
func RenderMarkdown(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	src = strings.ReplaceAll(src, "\t", "    ")

	lines := strings.Split(src, "\n")
	var out strings.Builder
	para := make([]string, 0, 8)

	flushPara := func() {
		if len(para) == 0 {
			return
		}
		out.WriteString("<p>" + renderInline(strings.Join(para, " ")) + "</p>\n")
		para = para[:0]
	}

	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			flushPara()
			i++
			continue
		}

		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			flushPara()
			fence := trimmed[:3]
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, fence))
			var buf []string
			i++
			for i < len(lines) && strings.TrimSpace(lines[i]) != fence {
				buf = append(buf, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			attr := ""
			if lang != "" {
				attr = " class=\"language-" + html.EscapeString(lang) + "\""
			}
			out.WriteString("<pre><code" + attr + ">" + html.EscapeString(strings.Join(buf, "\n")) + "</code></pre>\n")
			continue
		}

		if isHorizontalRule(trimmed) {
			flushPara()
			out.WriteString("<hr />\n")
			i++
			continue
		}

		if m := reHeading.FindStringSubmatch(trimmed); m != nil {
			flushPara()
			level := len(m[1])
			text := strings.TrimSpace(m[2])
			anchor := Slugify(text)
			if anchor == "" {
				anchor = "section"
			}
			out.WriteString(fmt.Sprintf("<h%d id=\"%s\">%s</h%d>\n", level, html.EscapeString(anchor), renderInline(text), level))
			i++
			continue
		}

		if strings.HasPrefix(trimmed, ">") {
			flushPara()
			var buf []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				q := strings.TrimSpace(lines[i])
				q = strings.TrimPrefix(q, ">")
				buf = append(buf, strings.TrimSpace(q))
				i++
			}
			out.WriteString("<blockquote>" + RenderMarkdown(strings.Join(buf, "\n")) + "</blockquote>\n")
			continue
		}

		if i+1 < len(lines) && strings.Contains(trimmed, "|") && reTableSep.MatchString(strings.TrimSpace(lines[i+1])) {
			flushPara()
			tableHTML, next := renderTable(lines, i)
			out.WriteString(tableHTML)
			i = next
			continue
		}

		if reUL.MatchString(trimmed) {
			flushPara()
			out.WriteString("<ul>\n")
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				m := reUL.FindStringSubmatch(t)
				if m == nil {
					break
				}
				out.WriteString("<li>" + renderInline(strings.TrimSpace(m[1])) + "</li>\n")
				i++
			}
			out.WriteString("</ul>\n")
			continue
		}

		if reOL.MatchString(trimmed) {
			flushPara()
			out.WriteString("<ol>\n")
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				m := reOL.FindStringSubmatch(t)
				if m == nil {
					break
				}
				out.WriteString("<li>" + renderInline(strings.TrimSpace(m[1])) + "</li>\n")
				i++
			}
			out.WriteString("</ol>\n")
			continue
		}

		para = append(para, trimmed)
		i++
	}
	flushPara()

	return strings.TrimSpace(out.String())
}

func renderTable(lines []string, start int) (string, int) {
	header := splitTableRow(lines[start])
	var body [][]string
	i := start + 2
	for i < len(lines) {
		t := strings.TrimSpace(lines[i])
		if t == "" || !strings.Contains(t, "|") {
			break
		}
		body = append(body, splitTableRow(t))
		i++
	}

	var b strings.Builder
	b.WriteString("<table>\n<thead>\n<tr>\n")
	for _, cell := range header {
		b.WriteString("<th>" + renderInline(cell) + "</th>")
	}
	b.WriteString("\n</tr>\n</thead>\n<tbody>\n")
	for _, row := range body {
		b.WriteString("<tr>")
		for ci := range header {
			cell := ""
			if ci < len(row) {
				cell = row[ci]
			}
			b.WriteString("<td>" + renderInline(cell) + "</td>")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</tbody>\n</table>\n")
	return b.String(), i
}

func splitTableRow(line string) []string {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	parts := strings.Split(t, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

func renderInline(s string) string {
	parts := strings.Split(s, "`")
	var b strings.Builder
	for idx, part := range parts {
		if idx%2 == 1 {
			b.WriteString("<code>" + html.EscapeString(part) + "</code>")
			continue
		}
		b.WriteString(renderInlineText(part))
	}
	return b.String()
}

func renderInlineText(s string) string {
	text := html.EscapeString(s)
	text = reImage.ReplaceAllStringFunc(text, func(match string) string {
		m := reImage.FindStringSubmatch(match)
		if m == nil {
			return match
		}
		alt := m[1]
		url := safeURL(m[2])
		return "<img src=\"" + html.EscapeString(url) + "\" alt=\"" + html.EscapeString(alt) + "\" loading=\"lazy\" />"
	})
	text = reLink.ReplaceAllStringFunc(text, func(match string) string {
		m := reLink.FindStringSubmatch(match)
		if m == nil {
			return match
		}
		label := m[1]
		url := safeURL(m[2])
		return "<a href=\"" + html.EscapeString(url) + "\" target=\"_blank\" rel=\"noopener noreferrer\">" + label + "</a>"
	})
	text = reBold.ReplaceAllString(text, "<strong>$1</strong>")
	text = reItalic.ReplaceAllString(text, "<em>$1</em>")
	text = reItalicUndersore.ReplaceAllString(text, "<em>$1</em>")
	text = reStrike.ReplaceAllString(text, "<del>$1</del>")
	return text
}

func safeURL(raw string) string {
	u := strings.TrimSpace(raw)
	u = strings.TrimPrefix(u, "<")
	u = strings.TrimSuffix(u, ">")
	lower := strings.ToLower(strings.Join(strings.Fields(u), ""))
	for _, bad := range []string{"javascript:", "vbscript:", "data:"} {
		if strings.HasPrefix(lower, bad) {
			return "#"
		}
	}
	return u
}

func isHorizontalRule(s string) bool {
	if len(s) < 3 {
		return false
	}
	var first rune
	found := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		if !found {
			first = r
			found = true
			continue
		}
		if r != first {
			return false
		}
	}
	if !found {
		return false
	}
	return first == '-' || first == '*' || first == '_'
}

// Slugify 生成 URL 友好的 slug。
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if utf8.RuneCountInString(slug) > MaxSlugLength {
		runes := []rune(slug)
		slug = strings.Trim(string(runes[:MaxSlugLength]), "-")
	}
	return slug
}

// StripMarkdown 去除 Markdown 标记，返回纯文本。
func StripMarkdown(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	var b strings.Builder
	inFence := false
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || line == "" {
			continue
		}
		if isHorizontalRule(line) {
			continue
		}
		line = reHeadingPrefix.ReplaceAllString(line, "")
		line = strings.TrimPrefix(line, ">")
		line = reUL.ReplaceAllString(line, "$1")
		line = reOL.ReplaceAllString(line, "$1")
		line = reImage.ReplaceAllString(line, "$1")
		line = reLink.ReplaceAllString(line, "$1")
		line = strings.ReplaceAll(line, "**", "")
		line = strings.ReplaceAll(line, "__", "")
		line = strings.ReplaceAll(line, "~~", "")
		line = strings.ReplaceAll(line, "`", "")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}

// Summarize 从 Markdown 内容中截取纯文本摘要。
func Summarize(content string, limit int) string {
	plain := StripMarkdown(content)
	if limit <= 0 {
		limit = SummaryRunes
	}
	runes := []rune(plain)
	if len(runes) <= limit {
		return plain
	}
	s := string(runes[:limit])
	if idx := strings.LastIndexAny(s, "。！？!?；;，,"); idx >= limit-40 && idx > 0 {
		s = s[:idx+1]
	}
	return strings.TrimSpace(s) + "…"
}

// ===========================================================================
// 内存仓储实现（供测试与无数据库场景使用）
// ===========================================================================

// MemoryPostRepository 基于内存的文章仓储。
type MemoryPostRepository struct {
	mu     sync.RWMutex
	posts  map[uint64]*Post
	nextID uint64
}

// NewMemoryPostRepository 创建内存仓储。
func NewMemoryPostRepository() *MemoryPostRepository {
	return &MemoryPostRepository{posts: make(map[uint64]*Post)}
}

func clonePost(p *Post) *Post {
	if p == nil {
		return nil
	}
	copyPost := *p
	copyPost.Tags = make([]string, len(p.Tags))
	copy(copyPost.Tags, p.Tags)
	if p.PublishedAt != nil {
		t := *p.PublishedAt
		copyPost.PublishedAt = &t
	}
	return &copyPost
}

func (r *MemoryPostRepository) Create(ctx context.Context, post *Post) error {
	if r == nil || post == nil {
		return ErrNilRepository
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.posts == nil {
		r.posts = make(map[uint64]*Post)
	}
	r.nextID++
	item := clonePost(post)
	item.ID = r.nextID
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	item.UpdatedAt = item.CreatedAt
	r.posts[item.ID] = item
	post.ID = item.ID
	post.CreatedAt = item.CreatedAt
	post.UpdatedAt = item.UpdatedAt
	return nil
}

func (r *MemoryPostRepository) Update(ctx context.Context, post *Post) error {
	if r == nil || post == nil {
		return ErrNilRepository
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	cur, ok := r.posts[post.ID]
	if !ok {
		return ErrPostNotFound
	}
	cur.Title = post.Title
	cur.Slug = post.Slug
	cur.Summary = post.Summary
	cur.Content = post.Content
	cur.ContentHTML = post.ContentHTML
	cur.Tags = make([]string, len(post.Tags))
	copy(cur.Tags, post.Tags)
	cur.Status = post.Status
	cur.Author = post.Author
	cur.ViewCount = post.ViewCount
	cur.IsTop = post.IsTop
	cur.PublishedAt = post.PublishedAt
	cur.UpdatedAt = post.UpdatedAt
	return nil
}

func (r *MemoryPostRepository) Delete(ctx context.Context, id uint64) error {
	if r == nil {
		return ErrNilRepository
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.posts[id]; !ok {
		return ErrPostNotFound
	}
	delete(r.posts, id)
	return nil
}

func (r *MemoryPostRepository) GetByID(ctx context.Context, id uint64) (*Post, error) {
	if r == nil {
		return nil, ErrNilRepository
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	cur, ok := r.posts[id]
	if !ok {
		return nil, nil
	}
	return clonePost(cur), nil
}

func (r *MemoryPostRepository) GetBySlug(ctx context.Context, slug string) (*Post, error) {
	if r == nil {
		return nil, ErrNilRepository
	}
	slug = strings.ToLower(strings.TrimSpace(slug))
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, p := range r.posts {
		if strings.ToLower(p.Slug) == slug {
			return clonePost(p), nil
		}
	}
	return nil, nil
}

func (r *MemoryPostRepository) List(ctx context.Context, q PostQuery) ([]Post, int64, error) {
	if r == nil {
		return nil, 0, ErrNilRepository
	}
	nq := q.normalize()

	r.mu.RLock()
	defer r.mu.RUnlock()

	keyword := strings.ToLower(nq.Keyword)
	matched := make([]Post, 0, len(r.posts))
	for _, p := range r.posts {
		if nq.Status != "" && p.Status != nq.Status {
			continue
		}
		if nq.Tag != "" && !hasTag(p.Tags, nq.Tag) {
			continue
		}
		if keyword != "" && !matchKeyword(p, keyword) {
			continue
		}
		matched = append(matched, *clonePost(p))
	}

	total := int64(len(matched))
	sortPosts(matched, nq)

	start := (nq.Page - 1) * nq.PageSize
	if start > len(matched) {
		start = len(matched)
	}
	end := start + nq.PageSize
	if end > len(matched) {
		end = len(matched)
	}
	return matched[start:end], total, nil
}

func (r *MemoryPostRepository) SlugExists(ctx context.Context, slug string, excludeID uint64) (bool, error) {
	if r == nil {
		return false, ErrNilRepository
	}
	target := strings.ToLower(strings.TrimSpace(slug))
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, p := range r.posts {
		if p.ID == excludeID {
			continue
		}
		if strings.ToLower(p.Slug) == target {
			return true, nil
		}
	}
	return false, nil
}

func (r *MemoryPostRepository) IncrementView(ctx context.Context, id uint64) error {
	if r == nil {
		return ErrNilRepository
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	cur, ok := r.posts[id]
	if !ok {
		return ErrPostNotFound
	}
	cur.ViewCount++
	return nil
}

func (r *MemoryPostRepository) ListTags(ctx context.Context) ([]TagCount, error) {
	if r == nil {
		return nil, ErrNilRepository
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	counts := make(map[string]int64)
	for _, p := range r.posts {
		if p.Status != PostStatusPublished {
			continue
		}
		for _, t := range p.Tags {
			counts[strings.ToLower(strings.TrimSpace(t))]++
		}
	}

	out := make([]TagCount, 0, len(counts))
	for tag, c := range counts {
		if tag == "" {
			continue
		}
		out = append(out, TagCount{Tag: tag, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag < out[j].Tag
	})
	return out, nil
}

func hasTag(tags []string, target string) bool {
	for _, t := range tags {
		if strings.ToLower(strings.TrimSpace(t)) == target {
			return true
		}
	}
	return false
}

func matchKeyword(p *Post, keyword string) bool {
	if strings.Contains(strings.ToLower(p.Title), keyword) {
		return true
	}
	if strings.Contains(strings.ToLower(p.Summary), keyword) {
		return true
	}
	if strings.Contains(strings.ToLower(p.Content), keyword) {
		return true
	}
	for _, t := range p.Tags {
		if strings.Contains(strings.ToLower(t), keyword) {
			return true
		}
	}
	return false
}

// 编译期断言：内存仓储必须实现 PostRepository 接口。
var _ PostRepository = (*MemoryPostRepository)(nil)
