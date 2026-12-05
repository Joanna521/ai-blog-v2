// Package service 提供文章（Post）领域的业务逻辑。
//
// 本文件是自包含的：数据模型、仓储接口、内存仓储实现与业务服务全部在此定义。
// 后续接入 SQLite/GORM 时，只要实现 PostRepository 接口即可无缝替换，
// handler / service 上层代码无需改动。
package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// 业务常量。
const (
	// 分页
	DefaultPageSize = 10
	MaxPageSize     = 100

	// 字段长度限制
	MaxTitleLength   = 120
	MaxSlugLength    = 160
	MaxSummaryLength = 200
	MaxTagLength     = 32
	MaxTagsPerPost   = 10
	ExcerptLength    = 160

	// 阅读时长估算：每分钟阅读字数（中文按字计）
	WordsPerMinute = 300
)

// 列表排序方式。
const (
	SortLatest = "latest"
	SortOldest = "oldest"
	SortViews  = "views"
)

// mdBlockPrefix 是渲染过程中围栏代码块的占位符前缀。
const mdBlockPrefix = "\x00BLOCK"

// 业务错误。
var (
	ErrInvalidInput          = errors.New("invalid post input")
	ErrPostNotFound          = errors.New("post not found")
	ErrSlugTaken             = errors.New("post slug already in use")
	ErrRepositoryUnavailable = errors.New("post repository is not available")
)

// PostStatus 文章状态。
type PostStatus string

const (
	StatusDraft     PostStatus = "draft"
	StatusPublished PostStatus = "published"
	StatusArchived  PostStatus = "archived"
)

// Post 文章实体。
type Post struct {
	ID             uint64     `json:"id"`
	Title          string     `json:"title"`
	Slug           string     `json:"slug"`
	Summary        string     `json:"summary"`
	Content        string     `json:"content"`
	ContentHTML    string     `json:"content_html"`
	Excerpt        string     `json:"excerpt"`
	Tags           []string   `json:"tags"`
	Status         PostStatus `json:"status"`
	CoverImage     string     `json:"cover_image"`
	Author         string     `json:"author"`
	Views          int64      `json:"views"`
	WordCount      int        `json:"word_count"`
	ReadingMinutes int        `json:"reading_minutes"`
	PublishedAt    *time.Time `json:"published_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// clone 深拷贝，避免内存仓储与调用方共享可变引用。
func (p *Post) clone() *Post {
	if p == nil {
		return nil
	}
	c := *p
	if p.Tags != nil {
		c.Tags = append([]string(nil), p.Tags...)
	}
	return &c
}

// PostInput 创建 / 更新文章的入参。
type PostInput struct {
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	Content     string     `json:"content"`
	Tags        []string   `json:"tags"`
	Status      string     `json:"status"`
	CoverImage  string     `json:"cover_image"`
	Author      string     `json:"author"`
	PublishedAt *time.Time `json:"published_at"`
}

// PostQuery 列表查询条件。
type PostQuery struct {
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
	Keyword  string     `json:"keyword"`
	Status   PostStatus `json:"status"`
	Tag      string     `json:"tag"`
	Author   string     `json:"author"`
	Sort     string     `json:"sort"`
}

// Normalize 规整分页与过滤参数。
func (q *PostQuery) Normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = DefaultPageSize
	}
	if q.PageSize > MaxPageSize {
		q.PageSize = MaxPageSize
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
	q.Tag = strings.TrimSpace(q.Tag)
	q.Author = strings.TrimSpace(q.Author)
	if q.Status != "" {
		q.Status = normalizeStatus(string(q.Status))
	}
	switch q.Sort {
	case SortOldest, SortViews:
	default:
		q.Sort = SortLatest
	}
}

// PostPage 分页结果。
type PostPage struct {
	Items      []Post `json:"items"`
	Total      int    `json:"total"`
	Page       int    `json:"page"`
	PageSize   int    `json:"page_size"`
	TotalPages int    `json:"total_pages"`
}

// TagCount 标签聚合结果。
type TagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// PostRepository 文章仓储接口。
// 约定：FindByID / FindBySlug 未命中时返回 (nil, nil)，不返回错误。
type PostRepository interface {
	Create(ctx context.Context, post *Post) error
	Update(ctx context.Context, post *Post) error
	Delete(ctx context.Context, id uint64) error
	FindByID(ctx context.Context, id uint64) (*Post, error)
	FindBySlug(ctx context.Context, slug string) (*Post, error)
	List(ctx context.Context, q PostQuery) ([]Post, int, error)
	IncrementViews(ctx context.Context, id uint64) error
	ListTags(ctx context.Context) ([]TagCount, error)
}

// PostService 文章业务服务。
type PostService struct {
	repo PostRepository
	now  func() time.Time
}

// NewPostService 构造文章服务。
func NewPostService(repo PostRepository) *PostService {
	return &PostService{repo: repo, now: time.Now}
}

// SetClock 注入时钟，便于单元测试。
func (s *PostService) SetClock(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	s.now = fn
}

func (s *PostService) clock() time.Time {
	if s == nil || s.now == nil {
		return time.Now
	}
	return s.now()
}

func (s *PostService) ensureRepo() error {
	if s == nil || s.repo == nil {
		return ErrRepositoryUnavailable
	}
	return nil
}

// CreatePost 新建文章，自动渲染 Markdown、生成 slug、统计字数与阅读时长。
func (s *PostService) CreatePost(ctx context.Context, in PostInput) (*Post, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if err := validatePostInput(in); err != nil {
		return nil, err
	}

	now := s.clock()
	post := &Post{
		Title:      strings.TrimSpace(in.Title),
		Summary:    strings.TrimSpace(in.Summary),
		Content:    strings.TrimSpace(in.Content),
		Tags:       normalizeTags(in.Tags),
		Status:     normalizeStatus(in.Status),
		CoverImage: strings.TrimSpace(in.CoverImage),
		Author:     strings.TrimSpace(in.Author),
		Views:      0,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	decorate(post)

	slug, err := s.resolveSlug(ctx, in.Slug, post.Title, 0)
	if err != nil {
		return nil, err
	}
	post.Slug = slug

	if post.Status == StatusPublished {
		if in.PublishedAt != nil {
			post.PublishedAt = in.PublishedAt
		} else {
			published := now
			post.PublishedAt = &published
		}
	}

	if err := s.repo.Create(ctx, post); err != nil {
		return nil, err
	}
	return post, nil
}

// UpdatePost 更新文章（全量字段），Slug 唯一性排除自身。
func (s *PostService) UpdatePost(ctx context.Context, id uint64, in PostInput) (*Post, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, fmt.Errorf("%w: id 不能为空", ErrInvalidInput)
	}
	if err := validatePostInput(in); err != nil {
		return nil, err
	}

	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("%w: %d", ErrPostNotFound, id)
	}

	existing.Title = strings.TrimSpace(in.Title)
	existing.Summary = strings.TrimSpace(in.Summary)
	existing.Content = strings.TrimSpace(in.Content)
	existing.Tags = normalizeTags(in.Tags)
	existing.Status = normalizeStatus(in.Status)
	existing.CoverImage = strings.TrimSpace(in.CoverImage)
	if strings.TrimSpace(in.Author) != "" {
		existing.Author = strings.TrimSpace(in.Author)
	}

	if existing.Summary == "" {
		existing.Summary = ExtractExcerpt(existing.Content, MaxSummaryLength)
	}

	slug, err := s.resolveSlug(ctx, in.Slug, existing.Title, existing.ID)
	if err != nil {
		return nil, err
	}
	existing.Slug = slug

	if existing.Status == StatusPublished {
		if existing.PublishedAt == nil {
			if in.PublishedAt != nil {
				existing.PublishedAt = in.PublishedAt
			} else {
				now := s.clock()
				existing.PublishedAt = &now
			}
		}
	}

	existing.UpdatedAt = s.clock()
	decorate(existing)

	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	return existing, nil
}

// UpdatePostStatus 仅切换文章状态（草稿 / 发布 / 归档）。
func (s *PostService) UpdatePostStatus(ctx context.Context, id uint64, status string) (*Post, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, fmt.Errorf("%w: id 不能为空", ErrInvalidInput)
	}
	st := normalizeStatus(status)
	if st != StatusDraft && st != StatusPublished && st != StatusArchived {
		return nil, fmt.Errorf("%w: 非法状态 %q", ErrInvalidInput, status)
	}

	post, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, fmt.Errorf("%w: %d", ErrPostNotFound, id)
	}

	post.Status = st
	if st == StatusPublished && post.PublishedAt == nil {
		now := s.clock()
		post.PublishedAt = &now
	}
	post.UpdatedAt = s.clock()

	if err := s.repo.Update(ctx, post); err != nil {
		return nil, err
	}
	return post, nil
}

// DeletePost 删除文章。
func (s *PostService) DeletePost(ctx context.Context, id uint64) error {
	if err := s.ensureRepo(); err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("%w: id 不能为空", ErrInvalidInput)
	}
	return s.repo.Delete(ctx, id)
}

// GetPost 按 ID 获取文章详情。
func (s *PostService) GetPost(ctx context.Context, id uint64) (*Post, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, fmt.Errorf("%w: id 不能为空", ErrInvalidInput)
	}
	post, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, fmt.Errorf("%w: %d", ErrPostNotFound, id)
	}
	return post, nil
}

// GetPostBySlug 按 slug 获取文章详情。
func (s *PostService) GetPostBySlug(ctx context.Context, slug string) (*Post, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, fmt.Errorf("%w: slug 不能为空", ErrInvalidInput)
	}
	post, err := s.repo.FindBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, fmt.Errorf("%w: %s", ErrPostNotFound, slug)
	}
	return post, nil
}

// ViewPost 读取详情并累加浏览量。
func (s *PostService) ViewPost(ctx context.Context, id uint64) (*Post, error) {
	post, err := s.GetPost(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.repo.IncrementViews(ctx, id); err != nil {
		return nil, err
	}
	post.Views++
	return post, nil
}

// ListPosts 分页检索文章。
func (s *PostService) ListPosts(ctx context.Context, q PostQuery) (*PostPage, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	q.Normalize()

	items, total, err := s.repo.List(ctx, q)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Post{}
	}

	totalPages := 0
	if total > 0 && q.PageSize > 0 {
		totalPages = int(math.Ceil(float64(total) / float64(q.PageSize)))
		if totalPages < 1 {
			totalPages = 1
		}
	}

	return &PostPage{
		Items:      items,
		Total:      total,
		Page:       q.Page,
		PageSize:   q.PageSize,
		TotalPages: totalPages,
	}, nil
}

// ListTags 聚合全站标签及文章数。
func (s *PostService) ListTags(ctx context.Context) ([]TagCount, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	tags, err := s.repo.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []TagCount{}
	}
	return tags, nil
}

// resolveSlug 生成并保证 slug 唯一。
func (s *PostService) resolveSlug(ctx context.Context, raw, title string, excludeID uint64) (string, error) {
	base := Slugify(raw)
	if base == "" {
		base = Slugify(title)
	}
	if base == "" {
		base = "post-" + strconv.FormatInt(s.clock().UnixNano(), 36)
	}
	base = trimSlug(base)

	candidate := base
	for i := 2; i <= 200; i++ {
		existing, err := s.repo.FindBySlug(ctx, candidate)
		if err != nil {
			return "", err
		}
		if existing == nil || (excludeID > 0 && existing.ID == excludeID) {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return "", fmt.Errorf("%w: %s", ErrSlugTaken, base)
}

// validatePostInput 校验创建 / 更新入参。
func validatePostInput(in PostInput) error {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return fmt.Errorf("%w: title 不能为空", ErrInvalidInput)
	}
	if utf8.RuneCountInString(title) > MaxTitleLength {
		return fmt.Errorf("%w: title 长度不能超过 %d", ErrInvalidInput, MaxTitleLength)
	}
	if strings.TrimSpace(in.Content) == "" {
		return fmt.Errorf("%w: content 不能为空", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Slug) != "" && utf8.RuneCountInString(strings.TrimSpace(in.Slug)) > MaxSlugLength {
		return fmt.Errorf("%w: slug 长度不能超过 %d", ErrInvalidInput, MaxSlugLength)
	}
	if len(in.Tags) > MaxTagsPerPost {
		return fmt.Errorf("%w: 标签数量不能超过 %d", ErrInvalidInput, MaxTagsPerPost)
	}
	for _, t := range in.Tags {
		if utf8.RuneCountInString(strings.TrimSpace(t)) > MaxTagLength {
			return fmt.Errorf("%w: 单个标签长度不能超过 %d", ErrInvalidInput, MaxTagLength)
		}
	}
	if utf8.RuneCountInString(strings.TrimSpace(in.Summary)) > MaxSummaryLength {
		return fmt.Errorf("%w: summary 长度不能超过 %d", ErrInvalidInput, MaxSummaryLength)
	}
	st := normalizeStatus(in.Status)
	if st != StatusDraft && st != StatusPublished && st != StatusArchived {
		return fmt.Errorf("%w: 非法状态 %q", ErrInvalidInput, in.Status)
	}
	return nil
}

// normalizeStatus 归一化状态字符串。
func normalizeStatus(raw string) PostStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(StatusDraft):
		return StatusDraft
	case "publish", string(StatusPublished):
		return StatusPublished
	case "archive", "archived", string(StatusArchived):
		return StatusArchived
	default:
		return PostStatus(strings.ToLower(strings.TrimSpace(raw)))
	}
}

// normalizeTags 去空白、去重（忽略大小写）、限量。
func normalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > MaxTagLength {
			t = string([]rune(t)[:MaxTagLength])
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
		if len(out) >= MaxTagsPerPost {
			break
		}
	}
	return out
}

// decorate 计算 Markdown 渲染结果、摘要、字数与阅读时长。
func decorate(post *Post) {
	if post == nil {
		return
	}
	post.ContentHTML = RenderMarkdown(post.Content)
	post.Excerpt = ExtractExcerpt(post.Content, ExcerptLength)
	post.WordCount = CountWords(post.Content)
	post.ReadingMinutes = ReadingMinutes(post.WordCount)
}

// ReadingMinutes 依据字数估算阅读时长（分钟）。
func ReadingMinutes(words int) int {
	if words <= 0 {
		return 1
	}
	minutes := int(math.Ceil(float64(words) / float64(WordsPerMinute)))
	if minutes < 1 {
		minutes = 1
	}
	return minutes
}

// ---------------------------------------------------------------------------
// Markdown 渲染
// ---------------------------------------------------------------------------

var (
	mdFenceRe        = regexp.MustCompile("(?s)```([a-zA-Z0-9+#-]*)[ \t]*\n(.*?)```")
	mdInlineCodeRe   = regexp.MustCompile("`([^`\n]+)`")
	mdHeadingRe      = regexp.MustCompile("^(#{1,6})[ \t]+(.+?)[ \t]*#*[ \t]*$")
	mdImageRe        = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:[ \t]+"([^"]*)")?\)`)
	mdLinkRe         = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)(?:[ \t]+"([^"]*)")?\)`)
	mdBoldRe         = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	mdStrongRe       = regexp.MustCompile(`__([^_\n]+)__`)
	mdItalicRe       = regexp.MustCompile(`(^|[^*\w])\*([^*\n]+)\*(?!\*)`)
	mdItalicURe      = regexp.MustCompile(`(^|[^_\w])_([^_\n]+)_(?!_)`)
	mdStrikeRe       = regexp.MustCompile(`~~([^~\n]+)~~`)
	mdHRRe           = regexp.MustCompile(`^([-*_])([ \t]*\1){2,}[ \t]*$`)
	mdULRe           = regexp.MustCompile("^[ \t]*[-+*][ \t]+(.*)$")
	mdOLRe           = regexp.MustCompile("^[ \t]*\\d+[.)][ \t]+(.*)$")
	mdHeadingStripRe = regexp.MustCompile("(?m)^[ \t]*#{1,6}[ \t]+")
	mdQuoteStripRe   = regexp.MustCompile("(?m)^[ \t]*>[ \t]?")
	mdListStripRe    = regexp.MustCompile("^[ \t]*[-+*][ \t]+")
	mdEmphasisRe     = regexp.MustCompile("([*]{1,2}|_|~{2}|`+)")
)

// RenderMarkdown 将 Markdown 文本渲染为安全的 HTML（先转义再解析，天然防 XSS）。
func RenderMarkdown(src string) string {
	if strings.TrimSpace(src) == "" {
		return ""
	}

	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\t", "    ")

	var codeBlocks []string
	normalized = mdFenceRe.ReplaceAllStringFunc(normalized, func(m string) string {
		g := mdFenceRe.FindStringSubmatch(m)
		lang := ""
		code := ""
		if len(g) >= 3 {
			lang = strings.TrimSpace(g[1])
			code = strings.TrimRight(g[2], "\n")
		}
		idx := len(codeBlocks)
		codeBlocks = append(codeBlocks, renderCodeBlock(lang, code))
		return "\n" + mdBlockPrefix + strconv.Itoa(idx) + "\x00\n"
	})

	lines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(lines))

	i := 0
	for i < len(lines) {
		line := strings.TrimSpace(lines[i])

		if line == "" {
			i++
			continue
		}

		if strings.HasPrefix(line, mdBlockPrefix) {
			if block := resolveBlockToken(line, codeBlocks); block != "" {
				out = append(out, block)
			}
			i++
			continue
		}

		if mdHRRe.MatchString(line) {
			out = append(out, "<hr />")
			i++
			continue
		}

		if g := mdHeadingRe.FindStringSubmatch(line); g != nil {
			level := len(g[1])
			text := renderInline(g[2])
			id := Slugify(g[2])
			if id != "" {
				out = append(out, fmt.Sprintf(`<h%d id="%s">%s</h%d>`, level, html.EscapeString(id), text, level))
			} else {
				out = append(out, fmt.Sprintf(`<h%d>%s</h%d>`, level, text, level))
			}
			i++
			continue
		}

		if strings.HasPrefix(line, ">") {
			quote := make([]string, 0, 2)
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				q := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i]), ">"))
				if q != "" {
					quote = append(quote, renderInline(q))
				}
				i++
			}
			if len(quote) > 0 {
				out = append(out, "<blockquote>\n<p>"+strings.Join(quote, "<br />")+"</p>\n</blockquote>")
			}
			continue
		}

		if mdULRe.MatchString(line) {
			items := make([]string, 0, 4)
			for i < len(lines) {
				g := mdULRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
				if g == nil {
					break
				}
				items = append(items, "<li>"+renderInline(g[1])+"</li>")
				i++
			}
			out = append(out, "<ul>\n"+strings.Join(items, "\n")+"\n</ul>")
			continue
		}

		if mdOLRe.MatchString(line) {
			items := make([]string, 0, 4)
			for i < len(lines) {
				g := mdOLRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
				if g == nil {
					break
				}
				items = append(items, "<li>"+renderInline(g[1])+"</li>")
				i++
			}
			out = append(out, "<ol>\n"+strings.Join(items, "\n")+"\n</ol>")
			continue
		}

		// 普通段落：合并连续文本行
		type paraLine struct {
			text string
			hard bool
		}
		para := make([]paraLine, 0, 4)
		for i < len(lines) {
			raw := lines[i]
			l := strings.TrimSpace(raw)
			if l == "" ||
				strings.HasPrefix(l, mdBlockPrefix) ||
				mdHRRe.MatchString(l) ||
				mdHeadingRe.MatchString(l) ||
				strings.HasPrefix(l, ">") ||
				mdULRe.MatchString(l) ||
				mdOLRe.MatchString(l) {
				break
			}
			para = append(para, paraLine{text: renderInline(l), hard: strings.HasSuffix(raw, "  ")})
			i++
		}
		if len(para) > 0 {
			var sb strings.Builder
			for idx, p := range para {
				if idx > 0 {
					sb.WriteString("\n")
				}
				sb.WriteString(p.text)
				if p.hard {
					sb.WriteString("<br />")
				}
			}
			out = append(out, "<p>"+sb.String()+"</p>")
		}
	}

	return strings.Join(out, "\n")
}

func renderCodeBlock(lang, code string) string {
	escaped := html.EscapeString(code)
	if lang != "" {
		return fmt.Sprintf(`<pre><code class="language-%s">%s</code></pre>`, html.EscapeString(lang), escaped)
	}
	return "<pre><code>" + escaped + "</code></pre>"
}

func resolveBlockToken(token string, blocks []string) string {
	trimmed := strings.Trim(token, "\x00")
	idxStr := strings.TrimPrefix(trimmed, mdBlockPrefix)
	idx, err := strconv.Atoi(idxStr)
	if err != nil || idx < 0 || idx >= len(blocks) {
		return ""
	}
	return blocks[idx]
}

func renderInline(text string) string {
	s := strings.ReplaceAll(strings.TrimSpace(text), "\x00", "")
	if s == "" {
		return ""
	}
	// 先整体转义，后续插入的标签才是唯一可信的 HTML
	s = html.EscapeString(s)

	codes := make([]string, 0, 2)
	s = mdInlineCodeRe.ReplaceAllStringFunc(s, func(m string) string {
		inner := strings.TrimPrefix(m, "`")
		inner = strings.TrimSuffix(inner, "`")
		codes = append(codes, inner)
		return "\x01CODE" + strconv.Itoa(len(codes)-1) + "\x01"
	})

	s = mdImageRe.ReplaceAllStringFunc(s, func(m string) string {
		g := mdImageRe.FindStringSubmatch(m)
		if len(g) < 3 {
			return m
		}
		alt, url, title := g[1], sanitizeURL(g[2]), g[3]
		if title != "" {
			return fmt.Sprintf(`<img src="%s" alt="%s" title="%s" loading="lazy" />`, url, alt, title)
		}
		return fmt.Sprintf(`<img src="%s" alt="%s" loading="lazy" />`, url, alt)
	})

	s = mdLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		g := mdLinkRe.FindStringSubmatch(m)
		if len(g) < 3 {
			return m
		}
		label, url, title := g[1], sanitizeURL(g[2]), g[3]
		if title != "" {
			return fmt.Sprintf(`<a href="%s" title="%s" rel="noopener">%s</a>`, url, title, label)
		}
		return fmt.Sprintf(`<a href="%s" rel="noopener">%s</a>`, url, label)
	})

	s = mdBoldRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = mdStrongRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = mdStrikeRe.ReplaceAllString(s, "<del>$1</del>")
	s = mdItalicRe.ReplaceAllStringFunc(s, func(m string) string {
		g := mdItalicRe.FindStringSubmatch(m)
		if len(g) < 3 {
			return m
		}
		return g[1] + "<em>" + g[2] + "</em>"
	})
	s = mdItalicURe.ReplaceAllStringFunc(s, func(m string) string {
		g := mdItalicURe.FindStringSubmatch(m)
		if len(g) < 3 {
			return m
		}
		return g[1] + "<em>" + g[2] + "</em>"
	})

	for i, c := range codes {
		s = strings.ReplaceAll(s, "\x01CODE"+strconv.Itoa(i)+"\x01", "<code>"+c+"</code>")
	}
	return s
}

func sanitizeURL(raw string) string {
	u := strings.TrimSpace(raw)
	flat := strings.ToLower(strings.ReplaceAll(u, " ", ""))
	for _, bad := range []string{"javascript:", "vbscript:", "file:", "data:text/html"} {
		if strings.HasPrefix(flat, bad) {
			return "#"
		}
	}
	return u
}

// ---------------------------------------------------------------------------
// Markdown 纯文本工具
// ---------------------------------------------------------------------------

// StripMarkdown 去掉 Markdown 语法标记，返回纯文本。
func StripMarkdown(src string) string {
	s := mdFenceRe.ReplaceAllString(src, " ")
	s = mdInlineCodeRe.ReplaceAllString(s, " ")
	s = mdImageRe.ReplaceAllString(s, " ")
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = mdHeadingStripRe.ReplaceAllString(s, " ")
	s = mdQuoteStripRe.ReplaceAllString(s, " ")
	s = mdListStripRe.ReplaceAllString(s, " ")
	s = mdEmphasisRe.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

// CountWords 统计字数：中日韩字符按字计，拉丁文本按词计。
func CountWords(src string) int {
	plain := StripMarkdown(src)
	total := 0
	inWord := false
	for _, r := range plain {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hangul, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hiragana, r) {
			total++
			inWord = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '\'' {
			if !inWord {
				total++
				inWord = true
			}
			continue
		}
		inWord = false
	}
	return total
}

// ExtractExcerpt 从 Markdown 内容中截取纯文本摘要。
func ExtractExcerpt(content string, limit int) string {
	if limit <= 0 {
		limit = ExcerptLength
	}
	plain := strings.Join(strings.Fields(StripMarkdown(content)), " ")
	runes := []rune(plain)
	if len(runes) <= limit {
		return plain
	}
	cut := limit
	for cut > 0 && cut < len(runes) && runes[cut] != ' ' {
		cut--
	}
	if cut <= 0 {
		cut = limit
	}
	return strings.TrimRight(string(runes[:cut]), " ") + "…"
}

// Slugify 将任意标题转换为 URL 安全的 slug（仅保留小写字母、数字与连字符）。
func Slugify(raw string) string {
	src := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range src {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == ' ' || r == '\t' || r == '\n':
			b.WriteRune('-')
		default:
			// 中文等非 ASCII 字符不参与 slug，避免生成不可读 URL
			b.WriteRune('-')
		}
	}
	return trimSlug(b.String())
}

func trimSlug(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' })
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		kept = append(kept, p)
	}
	out := strings.Join(kept, "-")
	if utf8.RuneCountInString(out) > MaxSlugLength {
		out = string([]rune(out)[:MaxSlugLength])
		if idx := strings.LastIndex(out, "-"); idx > 0 {
			out = out[:idx]
		}
	}
	return strings.Trim(out, "-")
}

// ---------------------------------------------------------------------------
// 内存仓储实现（默认实现，可被 GORM/SQLite 实现替换）
// ---------------------------------------------------------------------------

// MemoryPostRepository 基于内存的文章仓储，线程安全。
type MemoryPostRepository struct {
	mu     sync.RWMutex
	posts  map[uint64]*Post
	order  []uint64
	nextID uint64
}

// NewMemoryPostRepository 构造内存仓储。
func NewMemoryPostRepository() *MemoryPostRepository {
	return &MemoryPostRepository{posts: make(map[uint64]*Post), nextID: 1}
}

// Len 返回当前文章数量。
func (r *MemoryPostRepository) Len() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.posts)
}

// Create 新增文章。
func (r *MemoryPostRepository) Create(_ context.Context, post *Post) error {
	if r == nil || post == nil {
		return ErrRepositoryUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if post.ID == 0 {
		post.ID = r.nextID
	} else if post.ID >= r.nextID {
		r.nextID = post.ID + 1
	}
	r.nextID++

	stored := post.clone()
	r.posts[stored.ID] = stored
	r.order = append(r.order, stored.ID)

	*post = *stored
	post.Tags = append([]string(nil), stored.Tags...)
	return nil
}

// Update 更新文章（保留 CreatedAt）。
func (r *MemoryPostRepository) Update(_ context.Context, post *Post) error {
	if r == nil || post == nil {
		return ErrRepositoryUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, ok := r.posts[post.ID]
	if !ok {
		return fmt.Errorf("%w: %d", ErrPostNotFound, post.ID)
	}

	updated := post.clone()
	updated.CreatedAt = existing.CreatedAt
	if updated.CreatedAt.IsZero() {
		updated.CreatedAt = existing.CreatedAt
	}
	if updated.UpdatedAt.IsZero() {
		updated.UpdatedAt = existing.UpdatedAt
	}
	r.posts[updated.ID] = updated

	*post = *updated
	post.Tags = append([]string(nil), updated.Tags...)
	return nil
}

// Delete 删除文章。
func (r *MemoryPostRepository) Delete(_ context.Context, id uint64) error {
	if r == nil {
		return ErrRepositoryUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.posts[id]; !ok {
		return fmt.Errorf("%w: %d", ErrPostNotFound, id)
	}
	delete(r.posts, id)
	filtered := make([]uint64, 0, len(r.order))
	for _, pid := range r.order {
		if pid != id {
			filtered = append(filtered, pid)
		}
	}
	r.order = filtered
	return nil
}

// FindByID 按 ID 查询，未命中返回 (nil, nil)。
func (r *MemoryPostRepository) FindByID(_ context.Context, id uint64) (*Post, error) {
	if r == nil {
		return nil, ErrRepositoryUnavailable
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	p, ok := r.posts[id]
	if !ok {
		return nil, nil
	}
	return p.clone(), nil
}

// FindBySlug 按 slug 查询，未命中返回 (nil, nil)。
func (r *MemoryPostRepository) FindBySlug(_ context.Context, slug string) (*Post, error) {
	if r == nil {
		return nil, ErrRepositoryUnavailable
	}
	slug = strings.TrimSpace(slug)
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, id := range r.order {
		p := r.posts[id]
		if p != nil && p.Slug == slug {
			return p.clone(), nil
		}
	}
	return nil, nil
}

// List 过滤 + 排序 + 分页。
func (r *MemoryPostRepository) List(_ context.Context, q PostQuery) ([]Post, int, error) {
	if r == nil {
		return nil, 0, ErrRepositoryUnavailable
	}
	q.Normalize()

	r.mu.RLock()
	matched := make([]Post, 0, len(r.order))
	for _, id := range r.order {
		p := r.posts[id]
		if !matchQuery(p, q) {
			continue
		}
		matched = append(matched, *p.clone())
	}
	r.mu.RUnlock()

	total := len(matched)
	sortPosts(matched, q.Sort)

	start := (q.Page - 1) * q.PageSize
	if start > total {
		start = total
	}
	end := start + q.PageSize
	if end > total {
		end = total
	}
	if start >= end {
		return []Post{}, total, nil
	}
	return matched[start:end], total, nil
}

// IncrementViews 浏览量 +1。
func (r *MemoryPostRepository) IncrementViews(_ context.Context, id uint64) error {
	if r == nil {
		return ErrRepositoryUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.posts[id]
	if !ok {
		return fmt.Errorf("%w: %d", ErrPostNotFound, id)
	}
	p.Views++
	return nil
}

// ListTags 聚合标签。
func (r *MemoryPostRepository) ListTags(_ context.Context) ([]TagCount, error) {
	if r == nil {
		return nil, ErrRepositoryUnavailable
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	counts := make(map[string]int)
	names := make(map[string]string)
	for _, id := range r.order {
		p := r.posts[id]
		if p == nil {
			continue
		}
		for _, t := range p.Tags {
			key := strings.ToLower(t)
			counts[key]++
			if _, ok := names[key]; !ok {
				names[key] = t
			}
		}
	}

	out := make([]TagCount, 0, len(counts))
	for key, c := range counts {
		out = append(out, TagCount{Name: names[key], Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func matchQuery(p *Post, q PostQuery) bool {
	if p == nil {
		return false
	}
	if q.Status != "" && p.Status != q.Status {
		return false
	}
	if q.Author != "" && !strings.EqualFold(p.Author, q.Author) {
		return false
	}
	if q.Tag != "" {
		found := false
		for _, t := range p.Tags {
			if strings.EqualFold(t, q.Tag) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if q.Keyword != "" {
		kw := strings.ToLower(q.Keyword)
		hay := strings.ToLower(strings.Join([]string{
			p.Title, p.Slug, p.Summary, p.Content, strings.Join(p.Tags, " "),
		}, " "))
		if !strings.Contains(hay, kw) {
			return false
		}
	}
	return true
}

func sortPosts(posts []Post, sortKey string) {
	switch sortKey {
	case SortOldest:
		sort.SliceStable(posts, func(i, j int) bool {
			return posts[i].CreatedAt.Before(posts[j].CreatedAt)
		})
	case SortViews:
		sort.SliceStable(posts, func(i, j int) bool {
			if posts[i].Views != posts[j].Views {
				return posts[i].Views > posts[j].Views
			}
			return posts[i].CreatedAt.After(posts[j].CreatedAt)
		})
	default:
		sort.SliceStable(posts, func(i, j int) bool {
			return postSortTime(posts[i]).After(postSortTime(posts[j]))
		})
	}
}

func postSortTime(p Post) time.Time {
	if p.PublishedAt != nil {
		return *p.PublishedAt
	}
	if !p.CreatedAt.IsZero() {
		return p.CreatedAt
	}
	return time.Time{}
}

// 编译期断言：内存仓储实现了 PostRepository 接口。
var _ PostRepository = (*MemoryPostRepository)(nil)
