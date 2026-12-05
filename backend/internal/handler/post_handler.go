package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// PostStatus* 文章状态常量
const (
	PostStatusDraft     = "draft"
	PostStatusPublished = "published"
	PostStatusArchived  = "archived"
)

// 分页与校验相关常量
const (
	defaultPostPage    = 1
	defaultPostPageSize = 10
	maxPostPageSize    = 100
	maxPostTitleLen    = 200
	maxPostTagLen      = 30
	maxPostTagCount    = 10
	maxRequestBodySize = 4 << 20
	postSummaryRunes   = 120
)

// 业务错误
var (
	ErrPostNotFound = errors.New("文章不存在")
	ErrPostConflict = errors.New("文章已存在")
	ErrInvalidParam = errors.New("参数不合法")
)

// Markdown 相关字符常量（使用转义写法，避免源码中出现反引号）
const (
	mdCodeFence   = "\u0060\u0060\u0060"
	mdCodeTick    = "\u0060"
	mdPlaceholder = "\u0001"
)

var (
	mdImageRe    = regexp.MustCompile("!\\[([^\\]]*)\\]\\(([^)\\s]+)\\)")
	mdLinkRe     = regexp.MustCompile("\\[([^\\]]*)\\]\\(([^)\\s]+)\\)")
	mdBoldRe     = regexp.MustCompile("\\*\\*([^*]+)\\*\\*")
	mdItalicRe   = regexp.MustCompile("\\*([^*]+)\\*")
	mdStrikeRe   = regexp.MustCompile("~~([^~]+)~~")
	mdInlineCode = regexp.MustCompile(mdCodeTick + "([^" + mdCodeTick + "]+)" + mdCodeTick)
	htmlTagRe    = regexp.MustCompile("<[^>]*>")
	slugRe       = regexp.MustCompile("^[a-z0-9_-]+$")
)

var htmlUnescapeReplacer = strings.NewReplacer(
	"&amp;", "&",
	"&lt;", "<",
	"&gt;", ">",
	"&quot;", "\"",
	"&#39;", "'",
	"&nbsp;", " ",
)

// Post 文章实体
type Post struct {
	ID          uint64     `json:"id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	Content     string     `json:"content"`
	ContentHTML string     `json:"content_html"`
	Cover       string     `json:"cover"`
	Tags        []string   `json:"tags"`
	Status      string     `json:"status"`
	Author      string     `json:"author"`
	ViewCount   int64      `json:"view_count"`
	LikeCount   int64      `json:"like_count"`
	WordCount   int64      `json:"word_count"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// PostInput 创建 / 更新文章的请求体
type PostInput struct {
	Title   string   `json:"title"`
	Slug    string   `json:"slug"`
	Summary string   `json:"summary"`
	Content string   `json:"content"`
	Cover   string   `json:"cover"`
	Tags    []string `json:"tags"`
	Status  string   `json:"status"`
	Author  string   `json:"author"`
}

// PostStatusInput 修改文章状态的请求体
type PostStatusInput struct {
	Status string `json:"status"`
}

// PostQuery 文章列表查询条件
type PostQuery struct {
	Page     int
	PageSize int
	Keyword  string
	Status   string
	Tag      string
	Author   string
	SortBy   string
	Order    string
}

// PostListResponse 文章列表响应
type PostListResponse struct {
	List     []Post `json:"list"`
	Total    int64  `json:"total"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	Pages    int64  `json:"pages"`
}

// APIResponse 统一响应结构
type APIResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data"`
}

// PostService 文章业务接口，后续可替换为基于 GORM 的实现
type PostService interface {
	ListPosts(ctx context.Context, q PostQuery) ([]Post, int64, error)
	GetPost(ctx context.Context, id uint64) (*Post, error)
	GetPostBySlug(ctx context.Context, slug string) (*Post, error)
	CreatePost(ctx context.Context, in PostInput) (*Post, error)
	UpdatePost(ctx context.Context, id uint64, in PostInput) (*Post, error)
	UpdatePostStatus(ctx context.Context, id uint64, status string) (*Post, error)
	DeletePost(ctx context.Context, id uint64) error
	IncreasePostView(ctx context.Context, id uint64) error
}

// defaultPostService 默认使用内存实现，保证本文件可独立编译运行
var defaultPostService PostService = NewMemoryPostStore()

// SetPostService 注入真实业务实现（例如 service 包中的文章服务）
func SetPostService(s PostService) {
	if s != nil {
		defaultPostService = s
	}
}

// GetPostService 返回当前使用的文章服务实现
func GetPostService() PostService {
	return defaultPostService
}

// ---------------------------------------------------------------------------
// 路由注册
// ---------------------------------------------------------------------------

// RegisterPostRoutes 注册文章相关路由，例如：handler.RegisterPostRoutes(mux, "/api/posts")
func RegisterPostRoutes(mux *http.ServeMux, prefix string) {
	if strings.TrimSpace(prefix) == "" {
		prefix = "/api/posts"
	}
	mux.HandleFunc(prefix, PostCollectionHandler)
	mux.HandleFunc(prefix+"/", PostItemHandler)
}

// PostCollectionHandler 处理集合路径：GET 列表 / POST 新建
func PostCollectionHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch r.Method {
	case http.MethodGet:
		ListPosts(w, r)
	case http.MethodPost:
		CreatePost(w, r)
	default:
		writeMethodNotAllowed(w)
	}
}

// PostItemHandler 处理个体路径：/api/posts/{id} 与 /api/posts/{id}/{action}
func PostItemHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if postPathTail(r.URL.Path) == "" {
		PostCollectionHandler(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		GetPost(w, r)
	case http.MethodPut, http.MethodPatch, http.MethodPost:
		if postActionOf(r.URL.Path) != "" {
			UpdatePostStatus(w, r)
			return
		}
		UpdatePost(w, r)
	case http.MethodDelete:
		DeletePost(w, r)
	default:
		writeMethodNotAllowed(w)
	}
}

// ---------------------------------------------------------------------------
// HTTP Handler
// ---------------------------------------------------------------------------

// ListPosts GET /api/posts?page=1&page_size=10&keyword=&status=&tag=&author=&sort=&order=
func ListPosts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w)
		return
	}
	q, err := parsePostQuery(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	list, total, err := defaultPostService.ListPosts(r.Context(), q)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if list == nil {
		list = []Post{}
	}
	pages := int64(0)
	if q.PageSize > 0 {
		pages = (total + int64(q.PageSize) - 1) / int64(q.PageSize)
	}
	writeSuccess(w, PostListResponse{
		List:     list,
		Total:    total,
		Page:     q.Page,
		PageSize: q.PageSize,
		Pages:    pages,
	})
}

// CreatePost POST /api/posts
func CreatePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}
	var in PostInput
	if err := decodeJSON(r, &in); err != nil {
		writeServiceError(w, err)
		return
	}
	post, err := defaultPostService.CreatePost(r.Context(), in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, APIResponse{Code: 0, Message: "创建成功", Data: post})
}

// GetPost GET /api/posts/{id} 或 GET /api/posts/{slug}，支持 ?inc_view=1 自增阅读量
func GetPost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w)
		return
	}
	id, slug, action, err := parsePostPath(r.URL.Path)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if action != "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%w: 不支持的操作 %s", ErrInvalidParam, action))
		return
	}
	if id == 0 && slug == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%w: 缺少文章 ID 或 slug", ErrInvalidParam))
		return
	}

	var post *Post
	if id > 0 {
		post, err = defaultPostService.GetPost(r.Context(), id)
	} else {
		post, err = defaultPostService.GetPostBySlug(r.Context(), slug)
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if post != nil && r.URL.Query().Get("inc_view") == "1" {
		_ = defaultPostService.IncreasePostView(r.Context(), post.ID)
		post.ViewCount++
	}
	writeSuccess(w, post)
}

// UpdatePost PUT|PATCH /api/posts/{id}
func UpdatePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		writeMethodNotAllowed(w)
		return
	}
	id, _, action, err := parsePostPath(r.URL.Path)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if action != "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%w: 状态修改请使用 /api/posts/{id}/status", ErrInvalidParam))
		return
	}
	if id == 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%w: 缺少文章 ID", ErrInvalidParam))
		return
	}
	var in PostInput
	if err := decodeJSON(r, &in); err != nil {
		writeServiceError(w, err)
		return
	}
	post, err := defaultPostService.UpdatePost(r.Context(), id, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeSuccess(w, post)
}

// DeletePost DELETE /api/posts/{id}
func DeletePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeMethodNotAllowed(w)
		return
	}
	id, _, action, err := parsePostPath(r.URL.Path)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if action != "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%w: 不支持的操作 %s", ErrInvalidParam, action))
		return
	}
	if id == 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%w: 缺少文章 ID", ErrInvalidParam))
		return
	}
	if err := defaultPostService.DeletePost(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	writeSuccess(w, map[string]interface{}{"id": id, "deleted": true})
}

// UpdatePostStatus PATCH|PUT|POST /api/posts/{id}/status|publish|unpublish|archive
func UpdatePostStatus(w http.ResponseWriter, r *http.Request) {
	id, _, action, err := parsePostPath(r.URL.Path)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if id == 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%w: 缺少文章 ID", ErrInvalidParam))
		return
	}

	status := ""
	switch action {
	case "publish":
		status = PostStatusPublished
	case "unpublish":
		status = PostStatusDraft
	case "archive":
		status = PostStatusArchived
	default:
		var in PostStatusInput
		if err := decodeJSON(r, &in); err != nil {
			writeServiceError(w, err)
			return
		}
		status = in.Status
	}

	post, err := defaultPostService.UpdatePostStatus(r.Context(), id, status)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeSuccess(w, post)
}

// ---------------------------------------------------------------------------
// 通用工具
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, payload APIResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeSuccess(w http.ResponseWriter, data interface{}) {
	writeJSON(w, http.StatusOK, APIResponse{Code: 0, Message: "ok", Data: data})
}

func writeError(w http.ResponseWriter, status int, err error) {
	message := "服务器内部错误"
	if err != nil {
		message = err.Error()
	}
	writeJSON(w, status, APIResponse{Code: status, Message: message})
}

func writeServiceError(w http.ResponseWriter, err error) {
	if err == nil {
		writeError(w, http.StatusInternalServerError, nil)
		return
	}
	switch {
	case errors.Is(err, ErrInvalidParam):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, ErrPostNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, ErrPostConflict):
		writeError(w, http.StatusConflict, err)
	default:
		writeError(w, http.StatusInternalServerError, err)
	}
}

func writeMethodNotAllowed(w http.ResponseWriter) {
	writeError(w, http.StatusMethodNotAllowed, errors.New("不支持的请求方法"))
}

func decodeJSON(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return fmt.Errorf("%w: 请求体不能为空", ErrInvalidParam)
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxRequestBodySize))
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%w: 请求体不是合法的 JSON", ErrInvalidParam)
	}
	return nil
}

func parsePostQuery(r *http.Request) (PostQuery, error) {
	q := r.URL.Query()
	query := PostQuery{
		Page:     defaultPostPage,
		PageSize: defaultPostPageSize,
		SortBy:   "created_at",
		Order:    "desc",
	}

	if v := strings.TrimSpace(q.Get("page")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return query, fmt.Errorf("%w: page 必须是正整数", ErrInvalidParam)
		}
		query.Page = n
	}
	if v := strings.TrimSpace(q.Get("page_size")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return query, fmt.Errorf("%w: page_size 必须是正整数", ErrInvalidParam)
		}
		if n > maxPostPageSize {
			n = maxPostPageSize
		}
		query.PageSize = n
	}

	query.Keyword = strings.TrimSpace(q.Get("keyword"))
	query.Status = normalizeStatus(q.Get("status"))
	query.Tag = strings.TrimSpace(q.Get("tag"))
	query.Author = strings.TrimSpace(q.Get("author"))
	if v := strings.TrimSpace(q.Get("sort")); v != "" {
		query.SortBy = v
	}
	if v := strings.TrimSpace(q.Get("order")); v != "" {
		if strings.EqualFold(v, "asc") || strings.EqualFold(v, "desc") {
			query.Order = strings.ToLower(v)
		}
	}
	return query, nil
}

func postPathTail(path string) string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i := len(segments) - 1; i >= 0; i-- {
		if segments[i] == "posts" || segments[i] == "post" {
			return strings.Join(segments[i+1:], "/")
		}
	}
	return ""
}

func postActionOf(path string) string {
	_, _, action, err := parsePostPath(path)
	if err != nil {
		return ""
	}
	return action
}

func parsePostPath(path string) (uint64, string, string, error) {
	tail := postPathTail(path)
	parts := make([]string, 0, 3)
	for _, p := range strings.Split(tail, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return 0, "", "", nil
	}
	if len(parts) == 1 {
		if id, err := strconv.ParseUint(parts[0], 10, 64); err == nil {
			return id, "", "", nil
		}
		return 0, parts[0], "", nil
	}
	if len(parts) == 2 {
		if parts[0] == "slug" {
			return 0, parts[1], "", nil
		}
		if action := normalizeAction(parts[1]); action != "" {
			id, err := strconv.ParseUint(parts[0], 10, 64)
			if err != nil {
				return 0, "", "", fmt.Errorf("%w: 文章 ID 不合法", ErrInvalidParam)
			}
			return id, "", action, nil
		}
	}
	return 0, "", "", fmt.Errorf("%w: 无法解析的文章路径 %s", ErrInvalidParam, path)
}

func normalizeAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "publish", "unpublish", "archive", "status":
		return strings.ToLower(strings.TrimSpace(action))
	}
	return ""
}

// ---------------------------------------------------------------------------
// 内存实现（默认，可被 SetPostService 替换）
// ---------------------------------------------------------------------------

type memoryPostStore struct {
	mu    sync.RWMutex
	posts map[uint64]*Post
	next  uint64
}

// NewMemoryPostStore 创建内置内存文章存储（含两条示例数据）
func NewMemoryPostStore() PostService {
	s := &memoryPostStore{posts: make(map[uint64]*Post), next: 1}
	s.seed()
	return s
}

func (s *memoryPostStore) seed() {
	base := time.Now().Add(-48 * time.Hour)
	samples := []PostInput{
		{
			Title:   "欢迎使用 AI Blog V2",
			Summary: "一篇用于演示 Markdown 渲染能力的示例文章。",
			Content: "# 欢迎使用 AI Blog V2\n\n这是一个 **支持 Markdown** 的博客系统，本文用于演示排版效果。\n\n## 支持的语法\n\n- 标题、**加粗**、*斜体*、~~删除线~~\n- 无序列表与有序列表\n- 行内代码与围栏代码块\n- 链接、图片与引用块\n\n> 好的内容，值得被好好排版。\n\n\u0060\u0060\u0060go\nfunc main() {\n    println(\"hello, ai-blog-v2\")\n}\n\u0060\u0060\u0060\n\n更多用法请参考 [Markdown 指南](https://www.markdownguide.org)。\n",
			Tags:    []string{"教程", "Markdown"},
			Status:  PostStatusPublished,
			Author:  "admin",
		},
		{
			Title:   "写作清单",
			Summary: "把想法先写下来，再慢慢打磨。",
			Content: "# 写作清单\n\n1. 确定主题\n2. 收集素材\n3. 完成初稿\n4. 发布文章\n\n写作是一个 *持续迭代* 的过程，先把想法写下来，再慢慢打磨。\n",
			Tags:    []string{"随笔"},
			Status:  PostStatusDraft,
			Author:  "admin",
		},
	}
	for idx, in := range samples {
		post, err := s.createLocked(in)
		if err != nil {
			continue
		}
		stored, ok := s.posts[post.ID]
		if !ok {
			continue
		}
		stored.CreatedAt = base.Add(time.Duration(idx) * time.Hour)
		stored.UpdatedAt = stored.CreatedAt
	}
}

func (s *memoryPostStore) ListPosts(ctx context.Context, q PostQuery) ([]Post, int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	keyword := strings.ToLower(strings.TrimSpace(q.Keyword))
	items := make([]Post, 0, len(s.posts))
	for _, p := range s.posts {
		if q.Status != "" && p.Status != q.Status {
			continue
		}
		if q.Tag != "" && !hasTag(p.Tags, q.Tag) {
			continue
		}
		if q.Author != "" && !strings.EqualFold(p.Author, q.Author) {
			continue
		}
		if keyword != "" {
			hay := strings.ToLower(p.Title + " " + p.Summary + " " + p.Content + " " + strings.Join(p.Tags, " "))
			if !strings.Contains(hay, keyword) {
				continue
			}
		}
		items = append(items, *p)
	}

	sort.SliceStable(items, func(i, j int) bool {
		cmp := comparePosts(items[i], items[j], q.SortBy)
		if strings.EqualFold(q.Order, "asc") {
			return cmp < 0
		}
		return cmp > 0
	})

	total := int64(len(items))
	start := (q.Page - 1) * q.PageSize
	if start < 0 {
		start = 0
	}
	if start > int(total) {
		start = int(total)
	}
	end := start + q.PageSize
	if q.PageSize <= 0 || end > int(total) {
		end = int(total)
	}
	if end < start {
		end = start
	}
	return items[start:end], total, nil
}

func (s *memoryPostStore) GetPost(ctx context.Context, id uint64) (*Post, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.posts[id]
	if !ok {
		return nil, ErrPostNotFound
	}
	cp := *p
	return &cp, nil
}

func (s *memoryPostStore) GetPostBySlug(ctx context.Context, slug string) (*Post, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.posts {
		if p.Slug == slug {
			cp := *p
			return &cp, nil
		}
	}
	return nil, ErrPostNotFound
}

func (s *memoryPostStore) CreatePost(ctx context.Context, in PostInput) (*Post, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createLocked(in)
}

func (s *memoryPostStore) UpdatePost(ctx context.Context, id uint64, in PostInput) (*Post, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.posts[id]
	if !ok {
		return nil, ErrPostNotFound
	}

	merged := normalizePostInput(PostInput{
		Title:   pickString(in.Title, p.Title),
		Slug:    in.Slug,
		Summary: in.Summary,
		Content: pickString(in.Content, p.Content),
		Cover:   in.Cover,
		Tags:    in.Tags,
		Status:  pickString(in.Status, p.Status),
		Author:  pickString(in.Author, p.Author),
	})
	if err := merged.validate(); err != nil {
		return nil, err
	}

	if merged.Slug != "" && merged.Slug != p.Slug {
		for _, other := range s.posts {
			if other.ID != id && other.Slug == merged.Slug {
				return nil, ErrPostConflict
			}
		}
	} else {
		merged.Slug = p.Slug
	}

	p.Title = merged.Title
	p.Slug = merged.Slug
	p.Summary = merged.Summary
	p.Content = merged.Content
	p.Cover = merged.Cover
	p.Tags = merged.Tags
	p.Status = merged.Status
	p.Author = merged.Author
	p.ContentHTML = RenderMarkdown(p.Content)
	p.WordCount = int64(utf8.RuneCountInString(stripMarkdown(p.Content)))
	if p.Summary == "" {
		p.Summary = summarize(p.Content, postSummaryRunes)
	}
	if p.Status == PostStatusPublished {
		if p.PublishedAt == nil {
			now := time.Now()
			p.PublishedAt = &now
		}
	} else {
		p.PublishedAt = nil
	}
	p.UpdatedAt = time.Now()

	cp := *p
	return &cp, nil
}

func (s *memoryPostStore) UpdatePostStatus(ctx context.Context, id uint64, status string) (*Post, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.posts[id]
	if !ok {
		return nil, ErrPostNotFound
	}
	st := normalizeStatus(status)
	if st == "" {
		return nil, fmt.Errorf("%w: status 只能是 draft / published / archived", ErrInvalidParam)
	}
	p.Status = st
	if st == PostStatusPublished {
		if p.PublishedAt == nil {
			now := time.Now()
			p.PublishedAt = &now
		}
	} else {
		p.PublishedAt = nil
	}
	p.UpdatedAt = time.Now()

	cp := *p
	return &cp, nil
}

func (s *memoryPostStore) DeletePost(ctx context.Context, id uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.posts[id]; !ok {
		return ErrPostNotFound
	}
	delete(s.posts, id)
	return nil
}

func (s *memoryPostStore) IncreasePostView(ctx context.Context, id uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.posts[id]
	if !ok {
		return ErrPostNotFound
	}
	p.ViewCount++
	return nil
}

func (s *memoryPostStore) createLocked(in PostInput) (*Post, error) {
	normalized := normalizePostInput(in)
	if err := normalized.validate(); err != nil {
		return nil, err
	}

	now := time.Now()
	slug := normalized.Slug
	if slug == "" {
		slug = uniqueSlug(s.posts, slugify(normalized.Title), now)
	}

	post := &Post{
		ID:          s.next,
		Title:       normalized.Title,
		Slug:        slug,
		Summary:     normalized.Summary,
		Content:     normalized.Content,
		ContentHTML: RenderMarkdown(normalized.Content),
		Cover:       normalized.Cover,
		Tags:        normalized.Tags,
		Status:      normalized.Status,
		Author:      normalized.Author,
		WordCount:   int64(utf8.RuneCountInString(stripMarkdown(normalized.Content))),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if post.Summary == "" {
		post.Summary = summarize(normalized.Content, postSummaryRunes)
	}
	if post.Status == PostStatusPublished {
		post.PublishedAt = &now
	}

	s.posts[post.ID] = post
	s.next++

	cp := *post
	return &cp, nil
}

// ---------------------------------------------------------------------------
// 数据规整与校验
// ---------------------------------------------------------------------------

func normalizePostInput(in PostInput) PostInput {
	in.Title = strings.TrimSpace(in.Title)
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	in.Summary = strings.TrimSpace(in.Summary)
	in.Content = strings.TrimSpace(in.Content)
	in.Cover = strings.TrimSpace(in.Cover)
	in.Author = strings.TrimSpace(in.Author)
	in.Status = normalizeStatus(in.Status)
	if in.Status == "" {
		in.Status = PostStatusPublished
	}

	tags := make([]string, 0, len(in.Tags))
	seen := make(map[string]bool, len(in.Tags))
	for _, tag := range in.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > maxPostTagLen {
			tag = string([]rune(tag)[:maxPostTagLen])
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		tags = append(tags, tag)
		if len(tags) >= maxPostTagCount {
			break
		}
	}
	in.Tags = tags
	return in
}

func (in PostInput) validate() error {
	if in.Title == "" {
		return fmt.Errorf("%w: 标题不能为空", ErrInvalidParam)
	}
	if utf8.RuneCountInString(in.Title) > maxPostTitleLen {
		return fmt.Errorf("%w: 标题长度不能超过 %d 个字符", ErrInvalidParam, maxPostTitleLen)
	}
	if in.Content == "" {
		return fmt.Errorf("%w: 正文不能为空", ErrInvalidParam)
	}
	if in.Slug != "" && !slugRe.MatchString(in.Slug) {
		return fmt.Errorf("%w: slug 只能包含小写字母、数字、中划线和下划线", ErrInvalidParam)
	}
	if in.Status != "" && normalizeStatus(in.Status) == "" {
		return fmt.Errorf("%w: status 只能是 draft / published / archived", ErrInvalidParam)
	}
	return nil
}

func normalizeStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case PostStatusDraft, PostStatusPublished, PostStatusArchived:
		return strings.ToLower(strings.TrimSpace(status))
	}
	return ""
}

func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == ' ' || r == '\t':
			if b.Len() > 0 && !prevDash {
				b.WriteRune('-')
				prevDash = true
			}
		default:
			prevDash = false
		}
	}
	return strings.Trim(b.String(), "-")
}

func uniqueSlug(posts map[uint64]*Post, base string, now time.Time) string {
	if base == "" {
		base = "post-" + strconv.FormatInt(now.Unix(), 36)
	}
	slug := base
	for i := 2; i < 10000; i++ {
		exists := false
		for _, p := range posts {
			if p.Slug == slug {
				exists = true
				break
			}
		}
		if !exists {
			return slug
		}
		slug = base + "-" + strconv.Itoa(i)
	}
	return base + "-" + strconv.FormatInt(now.UnixNano(), 36)
}

func pickString(primary, fallback string) string {
	if strings.TrimSpace(primary) != "" {
		return primary
	}
	return fallback
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), strings.TrimSpace(want)) {
			return true
		}
	}
	return false
}

func comparePosts(a, b Post, key string) int {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "updated_at":
		return compareTime(a.UpdatedAt, b.UpdatedAt)
	case "view_count":
		return compareInt64(a.ViewCount, b.ViewCount)
	case "like_count":
		return compareInt64(a.LikeCount, b.LikeCount)
	case "title":
		return strings.Compare(a.Title, b.Title)
	default:
		return compareTime(a.CreatedAt, b.CreatedAt)
	}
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

// ---------------------------------------------------------------------------
// 内置轻量 Markdown 渲染（无第三方依赖）
// ---------------------------------------------------------------------------

// RenderMarkdown 将 Markdown 文本渲染为 HTML
func RenderMarkdown(src string) string {
	if strings.TrimSpace(src) == "" {
		return ""
	}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	lines := strings.Split(src, "\n")

	var buf strings.Builder
	paragraph := make([]string, 0, 8)

	flushParagraph := func() {
		if len(paragraph) == 0 {
			return
		}
		buf.WriteString("<p>")
		buf.WriteString(strings.Join(paragraph, "<br />\n"))
		buf.WriteString("</p>\n")
		paragraph = paragraph[:0]
	}

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])

		if trimmed == "" {
			flushParagraph()
			continue
		}

		// 围栏代码块
		if strings.HasPrefix(trimmed, mdCodeFence) {
			flushParagraph()
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, mdCodeFence))
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), mdCodeFence) {
				codeLines = append(codeLines, lines[i])
				i++
			}
			attrs := ""
			if lang != "" {
				attrs = " class=\"language-" + escapeHTML(lang) + "\""
			}
			buf.WriteString("<pre><code" + attrs + ">" + escapeHTML(strings.Join(codeLines, "\n")) + "</code></pre>\n")
			continue
		}

		// 标题
		if strings.HasPrefix(trimmed, "#") {
			level := 0
			for level < len(trimmed) && trimmed[level] == '#' {
				level++
			}
			if level >= 1 && level <= 6 {
				flushParagraph()
				text := strings.TrimSpace(strings.Trim(trimmed[level:], "#"))
				buf.WriteString("<h" + strconv.Itoa(level) + ">" + renderInline(text) + "</h" + strconv.Itoa(level) + ">\n")
				continue
			}
		}

		// 分隔线
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			flushParagraph()
			buf.WriteString("<hr />\n")
			continue
		}

		// 引用块
		if strings.HasPrefix(trimmed, ">") {
			flushParagraph()
			var quotes []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				line := strings.TrimSpace(lines[i])
				line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
				quotes = append(quotes, line)
				i++
			}
			i--
			buf.WriteString("<blockquote>\n")
			for _, q := range quotes {
				if q == "" {
					continue
				}
				buf.WriteString("<p>" + renderInline(q) + "</p>\n")
			}
			buf.WriteString("</blockquote>\n")
			continue
		}

		// 无序列表
		if isUnorderedItem(trimmed) {
			flushParagraph()
			buf.WriteString("<ul>\n")
			for i < len(lines) && isUnorderedItem(strings.TrimSpace(lines[i])) {
				item := stripListMarker(strings.TrimSpace(lines[i]))
				buf.WriteString("<li>" + renderInline(item) + "</li>\n")
				i++
			}
			i--
			buf.WriteString("</ul>\n")
			continue
		}

		// 有序列表
		if isOrderedItem(trimmed) {
			flushParagraph()
			buf.WriteString("<ol>\n")
			for i < len(lines) && isOrderedItem(strings.TrimSpace(lines[i])) {
				item := stripOrderedMarker(strings.TrimSpace(lines[i]))
				buf.WriteString("<li>" + renderInline(item) + "</li>\n")
				i++
			}
			i--
			buf.WriteString("</ol>\n")
			continue
		}

		paragraph = append(paragraph, renderInline(trimmed))
	}

	flushParagraph()
	return strings.TrimSpace(buf.String())
}

func renderInline(text string) string {
	s := escapeHTML(text)

	var codeSpans []string
	s = mdInlineCode.ReplaceAllStringFunc(s, func(match string) string {
		inner := strings.Trim(match, mdCodeTick)
		codeSpans = append(codeSpans, "<code>"+inner+"</code>")
		return mdPlaceholder + strconv.Itoa(len(codeSpans)-1) + mdPlaceholder
	})

	s = mdImageRe.ReplaceAllStringFunc(s, func(match string) string {
		groups := mdImageRe.FindStringSubmatch(match)
		if len(groups) < 3 {
			return match
		}
		return "<img src=\"" + groups[2] + "\" alt=\"" + groups[1] + "\" loading=\"lazy\" />"
	})

	s = mdLinkRe.ReplaceAllStringFunc(s, func(match string) string {
		groups := mdLinkRe.FindStringSubmatch(match)
		if len(groups) < 3 {
			return match
		}
		return "<a href=\"" + groups[2] + "\" target=\"_blank\" rel=\"noopener noreferrer\">" + groups[1] + "</a>"
	})

	s = mdBoldRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = mdItalicRe.ReplaceAllString(s, "<em>$1</em>")
	s = mdStrikeRe.ReplaceAllString(s, "<del>$1</del>")

	for idx, span := range codeSpans {
		s = strings.ReplaceAll(s, mdPlaceholder+strconv.Itoa(idx)+mdPlaceholder, span)
	}
	return s
}

func escapeHTML(s string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"'", "&#39;",
	).Replace(s)
}

func stripMarkdown(md string) string {
	text := htmlTagRe.ReplaceAllString(RenderMarkdown(md), " ")
	text = htmlUnescapeReplacer.Replace(text)
	return strings.Join(strings.Fields(text), " ")
}

func summarize(md string, limit int) string {
	text := stripMarkdown(md)
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
}

func isUnorderedItem(s string) bool {
	if s == "" {
		return false
	}
	switch s[0] {
	case '-', '*', '+':
		return len(s) > 1 && (s[1] == ' ' || s[1] == '\t')
	}
	return false
}

func isOrderedItem(s string) bool {
	idx := 0
	for idx < len(s) && s[idx] >= '0' && s[idx] <= '9' {
		idx++
	}
	if idx == 0 || idx >= len(s) || s[idx] != '.' {
		return false
	}
	return idx+1 < len(s) && (s[idx+1] == ' ' || s[idx+1] == '\t')
}

func stripListMarker(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return s
	}
	return strings.TrimSpace(string(runes[1:]))
}

func stripOrderedMarker(s string) string {
	idx := strings.Index(s, ".")
	if idx < 0 || idx+1 >= len(s) {
		return s
	}
	return strings.TrimSpace(s[idx+1:])
}
