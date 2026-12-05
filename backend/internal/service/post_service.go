package service

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ============================================================================
// ai-blog-v2 —— 文章 / 标签 / 评论 服务层
//
// 说明：本文件自带一套内存版 PostRepository，可独立编译、独立运行。
//      后续接入 SQLite / GORM 时，只要在 dao 层实现 PostRepository 接口，
//      然后调用 NewPostServiceWithRepo(dao.NewPostRepository()) 即可无缝替换，
//      handler 层代码无需任何改动。
// ============================================================================

// ------------------------------- 错误定义 -------------------------------

var (
	ErrInvalidPost     = errors.New("invalid post data")
	ErrInvalidComment  = errors.New("invalid comment data")
	ErrPostNotFound    = errors.New("post not found")
	ErrCommentNotFound = errors.New("comment not found")
	ErrTagNotFound     = errors.New("tag not found")
	ErrUnauthorized    = errors.New("unauthorized")
)

// ------------------------------- 领域模型 -------------------------------

// PostStatus 文章状态：draft 草稿 / published 已发布
type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
)

// Tag 标签
type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Count int    `json:"count"`
}

// Comment 文章评论
type Comment struct {
	ID        int64     `json:"id"`
	PostID    int64     `json:"post_id"`
	Author    string    `json:"author"`
	Content   string    `json:"content"`
	ParentID  int64     `json:"parent_id"`
	CreatedAt time.Time `json:"created_at"`
}

// Post 文章
type Post struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	Content     string     `json:"content"`
	HTML        string     `json:"html,omitempty"`
	Author      string     `json:"author"`
	Status      PostStatus `json:"status"`
	Tags        []string   `json:"tags"`
	ViewCount   int64      `json:"view_count"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
}

// PostInput 新建 / 更新文章的入参
type PostInput struct {
	Title   string   `json:"title"`
	Slug    string   `json:"slug"`
	Summary string   `json:"summary"`
	Content string   `json:"content"`
	Author  string   `json:"author"`
	Tags    []string `json:"tags"`
	Status  string   `json:"status"`
}

// PostQuery 文章列表查询条件
type PostQuery struct {
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	Status   string `json:"status"` // 空 = 只查已发布
	Tag      string `json:"tag"`
	Author   string `json:"author"`
	Keyword  string `json:"keyword"`
	Sort     string `json:"sort"` // latest(默认) / popular
}

// PageResult 通用分页结果
type PageResult struct {
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
	Items    interface{} `json:"items"`
}

// ---------------------------- 数据访问接口 ----------------------------

// PostRepository 数据访问接口，后续由 dao 层（SQLite / GORM）实现
type PostRepository interface {
	NextID() int64
	ListPosts(q PostQuery) ([]Post, int64, error)
	FindPost(id int64) (*Post, error)
	FindPostBySlug(slug string) (*Post, error)
	ExistsSlug(slug string, excludeID int64) bool
	SavePost(p *Post) error
	DeletePost(id int64) error
	ListTags() ([]Tag, error)
	SaveTag(t *Tag) error
	ListComments(postID int64) ([]Comment, error)
	SaveComment(c *Comment) error
	DeleteComment(id int64) error
}

// --------------------------- 内存版仓储实现 ---------------------------

type memoryPostRepository struct {
	mu       sync.RWMutex
	posts    map[int64]*Post
	comments map[int64]*Comment
	tags     map[int64]*Tag
	seq      int64
}

// NewMemoryPostRepository 创建内存版仓储（开发 / 演示 / 单元测试用）
func NewMemoryPostRepository() PostRepository {
	return &memoryPostRepository{
		posts:    make(map[int64]*Post),
		comments: make(map[int64]*Comment),
		tags:     make(map[int64]*Tag),
	}
}

func (r *memoryPostRepository) NextID() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	return r.seq
}

func (r *memoryPostRepository) nextIDLocked() int64 {
	r.seq++
	return r.seq
}

func clonePost(p *Post) *Post {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Tags = append([]string(nil), p.Tags...)
	if p.PublishedAt != nil {
		t := *p.PublishedAt
		cp.PublishedAt = &t
	}
	return &cp
}

func (r *memoryPostRepository) SavePost(p *Post) error {
	if p == nil {
		return ErrInvalidPost
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.ID <= 0 {
		p.ID = r.nextIDLocked()
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now()
	}
	if p.Status == "" {
		p.Status = PostStatusDraft
	}
	r.posts[p.ID] = clonePost(p)
	return nil
}

func (r *memoryPostRepository) FindPost(id int64) (*Post, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.posts[id]
	if !ok {
		return nil, nil
	}
	return clonePost(p), nil
}

func (r *memoryPostRepository) FindPostBySlug(slug string) (*Post, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.posts {
		if p.Slug == slug {
			return clonePost(p), nil
		}
	}
	return nil, nil
}

func (r *memoryPostRepository) ExistsSlug(slug string, excludeID int64) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.posts {
		if p.Slug == slug && p.ID != excludeID {
			return true
		}
	}
	return false
}

func (r *memoryPostRepository) DeletePost(id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.posts[id]; !ok {
		return ErrPostNotFound
	}
	delete(r.posts, id)
	return nil
}

func (r *memoryPostRepository) ListPosts(q PostQuery) ([]Post, int64, error) {
	r.mu.RLock()
	items := make([]Post, 0, len(r.posts))
	for _, p := range r.posts {
		items = append(items, *clonePost(p))
	}
	r.mu.RUnlock()

	status := PostStatus(q.Status)
	if status == "" {
		status = PostStatusPublished
	}
	keyword := strings.ToLower(strings.TrimSpace(q.Keyword))
	tag := strings.TrimSpace(q.Tag)
	author := strings.TrimSpace(q.Author)

	filtered := make([]Post, 0, len(items))
	for _, p := range items {
		if p.Status != status {
			continue
		}
		if author != "" && p.Author != author {
			continue
		}
		if tag != "" && !hasTag(p.Tags, tag) {
			continue
		}
		if keyword != "" &&
			!strings.Contains(strings.ToLower(p.Title), keyword) &&
			!strings.Contains(strings.ToLower(p.Content), keyword) {
			continue
		}
		filtered = append(filtered, p)
	}

	sort.Slice(filtered, func(i, j int) bool {
		if q.Sort == "popular" && filtered[i].ViewCount != filtered[j].ViewCount {
			return filtered[i].ViewCount > filtered[j].ViewCount
		}
		return postTime(filtered[i]).After(postTime(filtered[j]))
	})

	total := int64(len(filtered))
	page := q.Page
	if page <= 0 {
		page = 1
	}
	size := q.PageSize
	if size <= 0 {
		size = 10
	}
	start := (page - 1) * size
	if start >= len(filtered) {
		return []Post{}, total, nil
	}
	end := start + size
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

func postTime(p Post) time.Time {
	if p.PublishedAt != nil {
		return *p.PublishedAt
	}
	return p.CreatedAt
}

func hasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}

func (r *memoryPostRepository) ListTags() ([]Tag, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	counts := make(map[string]int)
	for _, p := range r.posts {
		if p.Status != PostStatusPublished {
			continue
		}
		for _, t := range p.Tags {
			counts[t]++
		}
	}

	out := make([]Tag, 0, len(r.tags)+len(counts))
	seen := make(map[string]bool)
	for _, t := range r.tags {
		out = append(out, Tag{ID: t.ID, Name: t.Name, Slug: t.Slug, Count: counts[t.Slug]})
		seen[t.Slug] = true
	}
	for slug, c := range counts {
		if seen[slug] {
			continue
		}
		out = append(out, Tag{ID: 0, Name: slug, Slug: slug, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

func (r *memoryPostRepository) SaveTag(t *Tag) error {
	if t == nil || strings.TrimSpace(t.Slug) == "" {
		return ErrTagNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	slug := Slugify(t.Slug)
	if slug == "" {
		return ErrTagNotFound
	}
	for _, exist := range r.tags {
		if exist.Slug == slug {
			if strings.TrimSpace(t.Name) != "" {
				exist.Name = strings.TrimSpace(t.Name)
			}
			return nil
		}
	}
	r.seq++
	name := strings.TrimSpace(t.Name)
	if name == "" {
		name = slug
	}
	r.tags[r.seq] = &Tag{ID: r.seq, Name: name, Slug: slug}
	return nil
}

func (r *memoryPostRepository) ListComments(postID int64) ([]Comment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]Comment, 0)
	for _, c := range r.comments {
		if c.PostID == postID {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (r *memoryPostRepository) SaveComment(c *Comment) error {
	if c == nil {
		return ErrInvalidComment
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if c.ID <= 0 {
		c.ID = r.nextIDLocked()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	cp := *c
	r.comments[c.ID] = &cp
	return nil
}

func (r *memoryPostRepository) DeleteComment(id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.comments[id]; !ok {
		return ErrCommentNotFound
	}
	delete(r.comments, id)
	return nil
}

// ------------------------------ 文章服务 ------------------------------

// PostService 文章业务逻辑
type PostService struct {
	repo PostRepository
}

// NewPostService 使用默认内存仓储创建服务
func NewPostService() *PostService {
	return NewPostServiceWithRepo(NewMemoryPostRepository())
}

// NewPostServiceWithRepo 使用指定仓储创建服务（生产环境注入 dao 实现）
func NewPostServiceWithRepo(repo PostRepository) *PostService {
	if repo == nil {
		repo = NewMemoryPostRepository()
	}
	return &PostService{repo: repo}
}

var (
	postServiceOnce sync.Once
	postServiceInst *PostService
)

// PostServiceInstance 全局单例，供 handler 层直接调用
func PostServiceInstance() *PostService {
	postServiceOnce.Do(func() {
		postServiceInst = NewPostService()
	})
	return postServiceInst
}

// ListPosts 分页查询文章（列表不返回正文，减少传输体积）
func (s *PostService) ListPosts(q PostQuery) (*PageResult, error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 10
	}
	if q.PageSize > 100 {
		q.PageSize = 100
	}

	items, total, err := s.repo.ListPosts(q)
	if err != nil {
		return nil, err
	}
	list := make([]Post, 0, len(items))
	for _, p := range items {
		p.Content = ""
		p.HTML = ""
		list = append(list, p)
	}
	return &PageResult{Total: total, Page: q.Page, PageSize: q.PageSize, Items: list}, nil
}

// GetPost 按 ID 获取文章详情，countView 为 true 时累加阅读量
func (s *PostService) GetPost(id int64, countView bool) (*Post, error) {
	if id <= 0 {
		return nil, ErrInvalidPost
	}
	p, err := s.repo.FindPost(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPostNotFound
	}
	if countView && p.Status == PostStatusPublished {
		p.ViewCount++
		if err := s.repo.SavePost(p); err != nil {
			return nil, err
		}
	}
	p.HTML = RenderMarkdown(p.Content)
	return p, nil
}

// GetPostBySlug 按 slug 获取文章详情
func (s *PostService) GetPostBySlug(slug string) (*Post, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, ErrInvalidPost
	}
	p, err := s.repo.FindPostBySlug(slug)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPostNotFound
	}
	p.ViewCount++
	if err := s.repo.SavePost(p); err != nil {
		return nil, err
	}
	p.HTML = RenderMarkdown(p.Content)
	return p, nil
}

// CreatePost 新建文章
func (s *PostService) CreatePost(in PostInput) (*Post, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(in.Content)
	if in.Title == "" || in.Content == "" {
		return nil, ErrInvalidPost
	}
	if in.Author == "" {
		in.Author = "anonymous"
	}

	status := PostStatus(strings.TrimSpace(string(in.Status)))
	if status == "" {
		status = PostStatusPublished
	}
	if status != PostStatusDraft && status != PostStatusPublished {
		return nil, ErrInvalidPost
	}

	slug, err := s.uniqueSlug(in.Slug, in.Title, 0)
	if err != nil {
		return nil, err
	}

	tags := normalizeTags(in.Tags)
	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		summary = Summarize(in.Content, 140)
	}

	now := time.Now()
	p := &Post{
		Title:     in.Title,
		Slug:      slug,
		Summary:   summary,
		Content:   in.Content,
		HTML:      RenderMarkdown(in.Content),
		Author:    in.Author,
		Status:    status,
		Tags:      tags,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if status == PostStatusPublished {
		p.PublishedAt = &now
	}

	if err := s.repo.SavePost(p); err != nil {
		return nil, err
	}
	s.ensureTags(tags)
	return s.repo.FindPost(p.ID)
}

// UpdatePost 更新文章
func (s *PostService) UpdatePost(id int64, in PostInput) (*Post, error) {
	p, err := s.repo.FindPost(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPostNotFound
	}

	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || content == "" {
		return nil, ErrInvalidPost
	}

	p.Title = title
	p.Content = content
	p.HTML = RenderMarkdown(content)

	if strings.TrimSpace(in.Summary) != "" {
		p.Summary = strings.TrimSpace(in.Summary)
	} else {
		p.Summary = Summarize(content, 140)
	}
	if strings.TrimSpace(in.Author) != "" {
		p.Author = strings.TrimSpace(in.Author)
	}
	if strings.TrimSpace(string(in.Status)) != "" {
		st := PostStatus(strings.TrimSpace(string(in.Status)))
		if st != PostStatusDraft && st != PostStatusPublished {
			return nil, ErrInvalidPost
		}
		if st == PostStatusPublished && p.PublishedAt == nil {
			now := time.Now()
			p.PublishedAt = &now
		}
		p.Status = st
	}
	if strings.TrimSpace(in.Slug) != "" {
		slug, err := s.uniqueSlug(in.Slug, title, id)
		if err != nil {
			return nil, err
		}
		p.Slug = slug
	}
	p.Tags = normalizeTags(in.Tags)
	p.UpdatedAt = time.Now()

	if err := s.repo.SavePost(p); err != nil {
		return nil, err
	}
	s.ensureTags(p.Tags)
	return s.repo.FindPost(id)
}

// DeletePost 删除文章（同时清理其下所有评论）
func (s *PostService) DeletePost(id int64) error {
	p, err := s.repo.FindPost(id)
	if err != nil {
		return err
	}
	if p == nil {
		return ErrPostNotFound
	}
	comments, err := s.repo.ListComments(id)
	if err != nil {
		return err
	}
	for _, c := range comments {
		if err := s.repo.DeleteComment(c.ID); err != nil {
			return err
		}
	}
	return s.repo.DeletePost(id)
}

// PublishPost 发布文章（草稿 -> 已发布）
func (s *PostService) PublishPost(id int64) (*Post, error) {
	p, err := s.repo.FindPost(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPostNotFound
	}
	if p.Status == PostStatusPublished {
		return p, nil
	}
	now := time.Now()
	p.Status = PostStatusPublished
	p.PublishedAt = &now
	p.UpdatedAt = now
	if err := s.repo.SavePost(p); err != nil {
		return nil, err
	}
	return s.repo.FindPost(id)
}

// ------------------------------ 标签服务 ------------------------------

// ListTags 返回全部标签及其文章数量（按数量倒序）
func (s *PostService) ListTags() ([]Tag, error) {
	return s.repo.ListTags()
}

// ListPostsByTag 按标签查询文章
func (s *PostService) ListPostsByTag(tag string, q PostQuery) (*PageResult, error) {
	q.Tag = tag
	return s.ListPosts(q)
}

func (s *PostService) ensureTags(tags []string) {
	for _, t := range tags {
		_ = s.repo.SaveTag(&Tag{Name: t, Slug: t})
	}
}

func (s *PostService) uniqueSlug(raw, title string, excludeID int64) (string, error) {
	base := strings.TrimSpace(raw)
	if base == "" {
		base = Slugify(title)
	}
	base = Slugify(base)
	if base == "" {
		base = "post"
	}
	slug := base
	for i := 2; i < 1000; i++ {
		if !s.repo.ExistsSlug(slug, excludeID) {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return "", ErrInvalidPost
}

// ------------------------------ 评论服务 ------------------------------

// ListComments 获取某篇文章的评论列表
func (s *PostService) ListComments(postID int64) ([]Comment, error) {
	if postID <= 0 {
		return nil, ErrInvalidComment
	}
	p, err := s.repo.FindPost(postID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPostNotFound
	}
	return s.repo.ListComments(postID)
}

// AddComment 发表评论
func (s *PostService) AddComment(postID int64, author, content string) (*Comment, error) {
	author = strings.TrimSpace(author)
	content = strings.TrimSpace(content)
	if author == "" || content == "" {
		return nil, ErrInvalidComment
	}
	if len([]rune(content)) > 1000 {
		return nil, ErrInvalidComment
	}
	p, err := s.repo.FindPost(postID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPostNotFound
	}
	c := &Comment{
		PostID:    postID,
		Author:    author,
		Content:   content,
		CreatedAt: time.Now(),
	}
	if err := s.repo.SaveComment(c); err != nil {
		return nil, err
	}
	return c, nil
}

// DeleteComment 删除评论
func (s *PostService) DeleteComment(id int64) error {
	if id <= 0 {
		return ErrInvalidComment
	}
	return s.repo.DeleteComment(id)
}

// --------------------------- Markdown 工具函数 ---------------------------

var (
	reFence   = regexp.MustCompile("^(```|~~~)\\s*([A-Za-z0-9+-]*)\\s*$")
	reHeading = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reHr      = regexp.MustCompile(`^(-{3,}|\*{3,}|_{3,})$`)
	reUl      = regexp.MustCompile(`^[*+-]\s+(.*)$`)
	reOl      = regexp.MustCompile(`^\d+[.)]\s+(.*)$`)
	reCode    = regexp.MustCompile("`([^`]+)`")
	reImage   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	reLink    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	reBold    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalic  = regexp.MustCompile(`\*([^*]+)\*`)
	reStrike  = regexp.MustCompile(`~~([^~]+)~~`)
)

// RenderMarkdown 将 Markdown 渲染为安全的 HTML（先做 HTML 转义，再解析语法）
func RenderMarkdown(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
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

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])

		// 围栏代码块
		if m := reFence.FindStringSubmatch(trimmed); m != nil {
			flushPara()
			lang := m[2]
			var code strings.Builder
			i++
			for i < len(lines) {
				cur := strings.TrimSpace(lines[i])
				if strings.HasPrefix(cur, m[1]) {
					break
				}
				if code.Len() > 0 {
					code.WriteString("\n")
				}
				code.WriteString(html.EscapeString(lines[i]))
				i++
			}
			if lang == "" {
				out.WriteString("<pre><code>" + code.String() + "</code></pre>\n")
			} else {
				out.WriteString(fmt.Sprintf("<pre><code %s>%s</code></pre>\n",
					fmt.Sprintf("%q", "language-"+html.EscapeString(lang)), code.String()))
			}
			continue
		}

		if trimmed == "" {
			flushPara()
			continue
		}

		// 标题
		if m := reHeading.FindStringSubmatch(trimmed); m != nil {
			flushPara()
			level := len(m[1])
			out.WriteString(fmt.Sprintf("<h%d>%s</h%d>\n", level, renderInline(m[2]), level))
			continue
		}

		// 分割线
		if reHr.MatchString(trimmed) {
			flushPara()
			out.WriteString("<hr />\n")
			continue
		}

		// 引用块
		if strings.HasPrefix(trimmed, ">") {
			flushPara()
			quote := make([]string, 0, 4)
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">"))
				quote = append(quote, q)
				i++
			}
			i--
			out.WriteString("<blockquote><p>" + renderInline(strings.Join(quote, " ")) + "</p></blockquote>\n")
			continue
		}

		// 无序列表
		if m := reUl.FindStringSubmatch(trimmed); m != nil {
			flushPara()
			out.WriteString("<ul>\n")
			for i < len(lines) {
				mm := reUl.FindStringSubmatch(strings.TrimSpace(lines[i]))
				if mm == nil {
					break
				}
				out.WriteString("<li>" + renderInline(mm[1]) + "</li>\n")
				i++
			}
			i--
			out.WriteString("</ul>\n")
			continue
		}

		// 有序列表
		if m := reOl.FindStringSubmatch(trimmed); m != nil {
			flushPara()
			out.WriteString("<ol>\n")
			for i < len(lines) {
				mm := reOl.FindStringSubmatch(strings.TrimSpace(lines[i]))
				if mm == nil {
					break
				}
				out.WriteString("<li>" + renderInline(mm[1]) + "</li>\n")
				i++
			}
			i--
			out.WriteString("</ol>\n")
			continue
		}

		para = append(para, trimmed)
	}
	flushPara()
	return out.String()
}

// renderInline 处理行内语法：行内代码 / 图片 / 链接 / 加粗 / 斜体 / 删除线
func renderInline(text string) string {
	s := html.EscapeString(text)
	s = reCode.ReplaceAllString(s, "<code>$1</code>")
	s = reImage.ReplaceAllString(s, "<img src=\"$2\" alt=\"$1\" />")
	s = reLink.ReplaceAllString(s, "<a href=\"$2\" target=\"_blank\" rel=\"noopener\">$1</a>")
	s = reBold.ReplaceAllString(s, "<strong>$1</strong>")
	s = reItalic.ReplaceAllString(s, "<em>$1</em>")
	s = reStrike.ReplaceAllString(s, "<del>$1</del>")
	return s
}

// Summarize 去掉 Markdown 标记后截取纯文本摘要
func Summarize(md string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = 140
	}
	s := strings.ReplaceAll(md, "\r\n", "\n")

	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		t = strings.TrimLeft(t, "#>*-+ ")
		if t == "" {
			continue
		}
		b.WriteString(t)
		b.WriteString(" ")
	}
	s = b.String()

	s = reImage.ReplaceAllString(s, "$1")
	s = reLink.ReplaceAllString(s, "$1")
	s = reCode.ReplaceAllString(s, "$1")
	s = reBold.ReplaceAllString(s, "$1")
	s = reItalic.ReplaceAllString(s, "$1")
	s = reStrike.ReplaceAllString(s, "$1")
	s = strings.Join(strings.Fields(s), " ")

	runes := []rune(s)
	if len(runes) > maxLen {
		return string(runes[:maxLen]) + "..."
	}
	return s
}

// Slugify 生成 URL 友好的 slug（保留中文等 Unicode 字母数字）
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteRune('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "post"
	}
	return out
}

// normalizeTags 标签去重 + 转 slug
func normalizeTags(tags []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		slug := Slugify(t)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, slug)
	}
	return out
}
