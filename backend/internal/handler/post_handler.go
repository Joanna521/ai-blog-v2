package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// =============================================================================
// 常量与错误定义
// =============================================================================

const (
	// 文章状态
	PostStatusDraft     = "draft"
	PostStatusPublished = "published"

	// 分页参数
	defaultPostPage     = 1
	defaultPostPageSize = 10
	maxPostPageSize     = 100

	// 请求体上限（Markdown 正文可能较大，2MB）
	maxPostRequestBody = 2 << 20

	// 列表排序方式
	postSortLatest = "latest"
	postSortOldest = "oldest"
	postSortHot    = "hot"

	// 路由前缀
	postRoutePrefix = "/api/posts"
)

var (
	ErrPostNotFound   = errors.New("文章不存在")
	ErrInvalidPostReq = errors.New("请求参数不合法")
	ErrPostServiceNil = errors.New("文章服务尚未初始化")
	ErrMethodNotAllow = errors.New("不支持的请求方法")
	ErrRouteNotFound  = errors.New("接口不存在")
)

// =============================================================================
// 数据模型（handler 层视图对象）
// =============================================================================

// Post 文章实体。Content 保存 Markdown 原文，ContentHTML 为渲染后的 HTML。
type Post struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	Content     string     `json:"content"`
	ContentHTML string     `json:"content_html"`
	Tags        []string   `json:"tags"`
	Status      string     `json:"status"`
	Author      string     `json:"author"`
	ViewCount   int64      `json:"view_count"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// PostQuery 文章列表查询条件。
type PostQuery struct {
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	Keyword  string `json:"keyword"`
	Tag      string `json:"tag"`
	Status   string `json:"status"`
	Sort     string `json:"sort"`
}

// PostPage 分页结果。
type PostPage struct {
	Items      []Post `json:"items"`
	Total      int64  `json:"total"`
	Page       int    `json:"page"`
	PageSize   int    `json:"page_size"`
	TotalPages int    `json:"total_pages"`
}

// PostInput 创建 / 更新文章的入参。
type PostInput struct {
	Title   string   `json:"title"`
	Slug    string   `json:"slug"`
	Summary string   `json:"summary"`
	Content string   `json:"content"`
	Tags    []string `json:"tags"`
	Status  string   `json:"status"`
}

// TagCount 标签及其文章数量。
type TagCount struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}

// APIResponse 统一响应结构。
type APIResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// publishRequest 发布 / 撤回请求体。
type publishRequest struct {
	Published *bool `json:"published"`
}

// PostService 文章业务接口，由 internal/service 包实现。
type PostService interface {
	ListPosts(ctx context.Context, q PostQuery) (PostPage, error)
	GetPost(ctx context.Context, idOrSlug string) (*Post, error)
	CreatePost(ctx context.Context, in PostInput) (*Post, error)
	UpdatePost(ctx context.Context, id int64, in PostInput) (*Post, error)
	DeletePost(ctx context.Context, id int64) error
	PublishPost(ctx context.Context, id int64, published bool) (*Post, error)
	ListTags(ctx context.Context) ([]TagCount, error)
}

// =============================================================================
// 入参校验与规范化
// =============================================================================

// Validate 校验创建 / 更新文章的入参。
func (in PostInput) Validate() error {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return fmt.Errorf("%w：标题不能为空", ErrInvalidPostReq)
	}
	if len([]rune(title)) > 200 {
		return fmt.Errorf("%w：标题长度不能超过 200 个字符", ErrInvalidPostReq)
	}
	if strings.TrimSpace(in.Content) == "" {
		return fmt.Errorf("%w：正文（Markdown）不能为空", ErrInvalidPostReq)
	}
	if len([]rune(in.Content)) > 200000 {
		return fmt.Errorf("%w：正文长度不能超过 200000 个字符", ErrInvalidPostReq)
	}
	switch strings.TrimSpace(in.Status) {
	case "", PostStatusDraft, PostStatusPublished:
	default:
		return fmt.Errorf("%w：status 只能是 draft 或 published", ErrInvalidPostReq)
	}
	return nil
}

// Normalize 清理空白、标签去重、补齐默认状态与摘要。
func (in PostInput) Normalize() PostInput {
	out := in
	out.Title = strings.TrimSpace(in.Title)
	out.Slug = strings.TrimSpace(in.Slug)
	out.Summary = strings.TrimSpace(in.Summary)
	out.Content = strings.TrimSpace(in.Content)

	tags := make([]string, 0, len(in.Tags))
	seen := make(map[string]struct{}, len(in.Tags))
	for _, raw := range in.Tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		tags = append(tags, tag)
	}
	out.Tags = tags

	switch status := strings.TrimSpace(out.Status); status {
	case PostStatusDraft, PostStatusPublished:
		out.Status = status
	default:
		out.Status = PostStatusDraft
	}

	if out.Summary == "" {
		out.Summary = summarizeMarkdown(out.Content, 160)
	}
	return out
}

// =============================================================================
// PostHandler
// =============================================================================

// PostHandler 文章模块的 HTTP 处理器。
type PostHandler struct {
	svc PostService
}

// NewPostHandler 创建文章处理器。
func NewPostHandler(svc PostService) *PostHandler {
	return &PostHandler{svc: svc}
}

// Service 返回内部业务实现（可能为 nil）。
func (h *PostHandler) Service() PostService {
	if h == nil {
		return nil
	}
	return h.svc
}

// ListPosts GET /api/posts?page=1&page_size=10&keyword=&tag=&status=&sort=latest
func (h *PostHandler) ListPosts(w http.ResponseWriter, r *http.Request) {
	svc := h.Service()
	if svc == nil {
		writeAPIError(w, r, http.StatusInternalServerError, ErrPostServiceNil)
		return
	}

	query, err := parsePostQuery(r)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}

	page, err := svc.ListPosts(r.Context(), query)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	if page.Items == nil {
		page.Items = make([]Post, 0)
	}
	if page.Page <= 0 {
		page.Page = query.Page
	}
	if page.PageSize <= 0 {
		page.PageSize = query.PageSize
	}
	for i := range page.Items {
		ensurePostHTML(&page.Items[i])
	}

	writeAPISuccess(w, r, page)
}

// GetPost GET /api/posts/{id}
func (h *PostHandler) GetPost(w http.ResponseWriter, r *http.Request) {
	svc := h.Service()
	if svc == nil {
		writeAPIError(w, r, http.StatusInternalServerError, ErrPostServiceNil)
		return
	}

	idOrSlug := requestPostIdentifier(r)
	if idOrSlug == "" {
		writeAPIError(w, r, http.StatusBadRequest, fmt.Errorf("%w：缺少文章 id 或 slug", ErrInvalidPostReq))
		return
	}

	post, err := svc.GetPost(r.Context(), idOrSlug)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if post == nil {
		writeAPIError(w, r, http.StatusNotFound, ErrPostNotFound)
		return
	}

	ensurePostHTML(post)
	writeAPISuccess(w, r, post)
}

// CreatePost POST /api/posts
func (h *PostHandler) CreatePost(w http.ResponseWriter, r *http.Request) {
	svc := h.Service()
	if svc == nil {
		writeAPIError(w, r, http.StatusInternalServerError, ErrPostServiceNil)
		return
	}

	var in PostInput
	if err := decodeJSONBody(r, &in); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}
	if err := in.Validate(); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}

	post, err := svc.CreatePost(r.Context(), in.Normalize())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	ensurePostHTML(post)

	writeAPIJSON(w, http.StatusCreated, APIResponse{Code: 0, Message: "创建成功", Data: post})
}

// UpdatePost PUT|PATCH /api/posts/{id}
func (h *PostHandler) UpdatePost(w http.ResponseWriter, r *http.Request) {
	svc := h.Service()
	if svc == nil {
		writeAPIError(w, r, http.StatusInternalServerError, ErrPostServiceNil)
		return
	}

	id, err := requestPostID(r)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}

	var in PostInput
	if err := decodeJSONBody(r, &in); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}
	if err := in.Validate(); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}

	post, err := svc.UpdatePost(r.Context(), id, in.Normalize())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	ensurePostHTML(post)

	writeAPIJSON(w, http.StatusOK, APIResponse{Code: 0, Message: "更新成功", Data: post})
}

// DeletePost DELETE /api/posts/{id}
func (h *PostHandler) DeletePost(w http.ResponseWriter, r *http.Request) {
	svc := h.Service()
	if svc == nil {
		writeAPIError(w, r, http.StatusInternalServerError, ErrPostServiceNil)
		return
	}

	id, err := requestPostID(r)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}

	if err := svc.DeletePost(r.Context(), id); err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeAPIJSON(w, http.StatusOK, APIResponse{Code: 0, Message: "删除成功"})
}

// PublishPost PATCH /api/posts/{id}/publish
func (h *PostHandler) PublishPost(w http.ResponseWriter, r *http.Request) {
	svc := h.Service()
	if svc == nil {
		writeAPIError(w, r, http.StatusInternalServerError, ErrPostServiceNil)
		return
	}

	id, err := requestPostID(r)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err)
		return
	}

	published := true
	var body publishRequest
	if r.Body != nil && strings.TrimSpace(r.Header.Get("Content-Type")) != "" {
		if err := decodeJSONBody(r, &body); err == nil && body.Published != nil {
			published = *body.Published
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("published")); raw != "" {
		if flag, parseErr := strconv.ParseBool(raw); parseErr == nil {
			published = flag
		}
	}

	post, err := svc.PublishPost(r.Context(), id, published)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	ensurePostHTML(post)

	message := "已发布"
	if !published {
		message = "已撤回为草稿"
	}
	writeAPIJSON(w, http.StatusOK, APIResponse{Code: 0, Message: message, Data: post})
}

// ListTags GET /api/posts/tags
func (h *PostHandler) ListTags(w http.ResponseWriter, r *http.Request) {
	svc := h.Service()
	if svc == nil {
		writeAPIError(w, r, http.StatusInternalServerError, ErrPostServiceNil)
		return
	}

	tags, err := svc.ListTags(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if tags == nil {
		tags = make([]TagCount, 0)
	}

	writeAPISuccess(w, r, tags)
}

// =============================================================================
// 路由注册
// =============================================================================

// RegisterPostRoutes 注册文章模块的全部路由。
func RegisterPostRoutes(mux *http.ServeMux, h *PostHandler) {
	if mux == nil {
		return
	}
	if h == nil {
		h = NewPostHandler(nil)
	}

	mux.HandleFunc(postRoutePrefix, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			h.ListPosts(w, r)
		case http.MethodPost:
			h.CreatePost(w, r)
		default:
			writeAPIError(w, r, http.StatusMethodNotAllowed, ErrMethodNotAllow)
		}
	})

	mux.HandleFunc(postRoutePrefix+"/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.Trim(strings.TrimPrefix(r.URL.Path, postRoutePrefix+"/"), "/")
		if rest == "" {
			writeAPIError(w, r, http.StatusNotFound, ErrPostNotFound)
			return
		}

		segments := strings.Split(rest, "/")

		if len(segments) == 1 && segments[0] == "tags" && r.Method == http.MethodGet {
			h.ListTags(w, r)
			return
		}

		if len(segments) == 1 {
			switch r.Method {
			case http.MethodGet:
				h.GetPost(w, r)
			case http.MethodPut, http.MethodPatch:
				h.UpdatePost(w, r)
			case http.MethodDelete:
				h.DeletePost(w, r)
			default:
				writeAPIError(w, r, http.StatusMethodNotAllowed, ErrMethodNotAllow)
			}
			return
		}

		if len(segments) == 2 && segments[1] == "publish" && r.Method == http.MethodPatch {
			h.PublishPost(w, r)
			return
		}

		writeAPIError(w, r, http.StatusNotFound, fmt.Errorf("%w：%s", ErrRouteNotFound, r.URL.Path))
	})
}

// =============================================================================
// 请求解析辅助
// =============================================================================

// requestPostIdentifier 从 /api/posts/{idOrSlug} 中提取文章标识。
func requestPostIdentifier(r *http.Request) string {
	const prefix = postRoutePrefix + "/"
	if idx := strings.Index(r.URL.Path, prefix); idx >= 0 {
		rest := r.URL.Path[idx+len(prefix):]
		if rest != "" {
			segment := strings.SplitN(rest, "/", 2)[0]
			if segment = strings.TrimSpace(segment); segment != "" {
				return segment
			}
		}
	}
	return strings.TrimSpace(r.URL.Query().Get("id"))
}

// requestPostID 提取数字主键。
func requestPostID(r *http.Request) (int64, error) {
	raw := requestPostIdentifier(r)
	if raw == "" {
		return 0, fmt.Errorf("%w：缺少文章 id", ErrInvalidPostReq)
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w：文章 id 必须为正整数", ErrInvalidPostReq)
	}
	return id, nil
}

// parsePostQuery 解析列表查询参数。
func parsePostQuery(r *http.Request) (PostQuery, error) {
	values := r.URL.Query()

	page, err := parsePositiveInt(values.Get("page"), defaultPostPage)
	if err != nil {
		return PostQuery{}, fmt.Errorf("%w：page 必须为正整数", ErrInvalidPostReq)
	}
	pageSize, err := parsePositiveInt(values.Get("page_size"), defaultPostPageSize)
	if err != nil {
		return PostQuery{}, fmt.Errorf("%w：page_size 必须为正整数", ErrInvalidPostReq)
	}
	if pageSize > maxPostPageSize {
		pageSize = maxPostPageSize
	}

	status := strings.ToLower(strings.TrimSpace(values.Get("status")))
	if status != "" && status != PostStatusDraft && status != PostStatusPublished {
		return PostQuery{}, fmt.Errorf("%w：status 只能是 draft 或 published", ErrInvalidPostReq)
	}

	sortBy := strings.ToLower(strings.TrimSpace(values.Get("sort")))
	if sortBy == "" {
		sortBy = postSortLatest
	}
	switch sortBy {
	case postSortLatest, postSortOldest, postSortHot:
	default:
		return PostQuery{}, fmt.Errorf("%w：sort 只能是 latest、oldest 或 hot", ErrInvalidPostReq)
	}

	keyword := strings.TrimSpace(values.Get("keyword"))
	if len([]rune(keyword)) > 100 {
		return PostQuery{}, fmt.Errorf("%w：keyword 长度不能超过 100 个字符", ErrInvalidPostReq)
	}

	return PostQuery{
		Page:     page,
		PageSize: pageSize,
		Keyword:  keyword,
		Tag:      strings.TrimSpace(values.Get("tag")),
		Status:   status,
		Sort:     sortBy,
	}, nil
}

// parsePositiveInt 解析正整数，空值返回默认值。
func parsePositiveInt(raw string, def int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	if value <= 0 {
		return 0, errors.New("must be a positive integer")
	}
	return value, nil
}

// decodeJSONBody 读取并解析 JSON 请求体。
func decodeJSONBody(r *http.Request, dst interface{}) error {
	if r.Body == nil {
		return fmt.Errorf("%w：请求体不能为空", ErrInvalidPostReq)
	}
	defer r.Body.Close()

	decoder := json.NewDecoder(io.LimitReader(r.Body, maxPostRequestBody))
	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%w：请求体不能为空", ErrInvalidPostReq)
		}
		return fmt.Errorf("%w：请求体不是合法的 JSON（%v）", ErrInvalidPostReq, err)
	}
	return nil
}

// =============================================================================
// 响应辅助
// =============================================================================

func writeAPIJSON(w http.ResponseWriter, status int, payload APIResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAPISuccess(w http.ResponseWriter, r *http.Request, data interface{}) {
	writeAPIJSON(w, http.StatusOK, APIResponse{Code: 0, Message: "ok", Data: data})
}

func writeAPIError(w http.ResponseWriter, r *http.Request, status int, err error) {
	message := "服务器内部错误"
	if err != nil {
		message = err.Error()
	}
	writeAPIJSON(w, status, APIResponse{Code: status, Message: message})
}

func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		writeAPISuccess(w, r, nil)
		return
	}
	switch {
	case errors.Is(err, ErrInvalidPostReq):
		writeAPIError(w, r, http.StatusBadRequest, err)
	case errors.Is(err, ErrPostNotFound):
		writeAPIError(w, r, http.StatusNotFound, ErrPostNotFound)
	default:
		log.Printf("[post-handler] %s %s 处理失败: %v", r.Method, r.URL.Path, err)
		writeAPIJSON(w, http.StatusInternalServerError, APIResponse{
			Code:    http.StatusInternalServerError,
			Message: "服务器内部错误",
		})
	}
}

// =============================================================================
// Markdown 渲染（service 未渲染时的兜底实现）
// =============================================================================

var (
	mdFenceRe      = regexp.MustCompile("^\\s*```\\s*([A-Za-z0-9+#_-]*)\\s*$")
	mdHeadingRe    = regexp.MustCompile("^(#{1,6})\\s+(.*)$")
	mdUnorderedRe  = regexp.MustCompile("^[-*+]\\s+(.*)$")
	mdOrderedRe    = regexp.MustCompile("^\\d+\\.\\s+(.*)$")
	mdQuoteRe      = regexp.MustCompile("^>\\s?(.*)$")
	mdHorizontalRe = regexp.MustCompile("^(-{3,}|\\*{3,}|_{3,})$")
	mdImageRe      = regexp.MustCompile("!\\[([^\\]]*)\\]\\(([^)]+)\\)")
	mdLinkRe       = regexp.MustCompile("\\[([^\\]]+)\\]\\(([^)]+)\\)")
	mdInlineCodeRe = regexp.MustCompile("`([^`]+)`")
	mdBoldRe       = regexp.MustCompile("\\*\\*([^*]+)\\*\\*")
	mdItalicRe     = regexp.MustCompile("\\*([^*\\n]+)\\*")
	mdStripRe      = regexp.MustCompile("[#>*`~]+")
)

// ensurePostHTML 当 service 未返回 HTML 时，用内置渲染器补齐。
func ensurePostHTML(post *Post) {
	if post == nil {
		return
	}
	if strings.TrimSpace(post.ContentHTML) == "" && strings.TrimSpace(post.Content) != "" {
		post.ContentHTML = renderPostMarkdown(post.Content)
	}
}

// renderPostMarkdown 将 Markdown 渲染为 HTML，支持标题、列表、引用、代码块、
// 行内代码、粗体、斜体、链接、图片与分割线。
func renderPostMarkdown(src string) string {
	if strings.TrimSpace(src) == "" {
		return ""
	}

	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")

	var out strings.Builder
	var paragraph []string
	var codeLines []string
	inCodeBlock := false
	codeLang := ""
	listType := ""

	flushParagraph := func() {
		if len(paragraph) == 0 {
			return
		}
		out.WriteString("<p>" + renderInlineMarkdown(strings.Join(paragraph, " ")) + "</p>\n")
		paragraph = paragraph[:0]
	}
	closeList := func() {
		if listType != "" {
			out.WriteString("</" + listType + ">\n")
			listType = ""
		}
	}
	flushCodeBlock := func() {
		if !inCodeBlock {
			return
		}
		out.WriteString("<pre><code")
		if codeLang != "" {
			out.WriteString(" class=\"language-" + escapeMarkdownHTML(codeLang) + "\"")
		}
		out.WriteString(">" + escapeMarkdownHTML(strings.Join(codeLines, "\n")) + "</code></pre>\n")
		inCodeBlock = false
		codeLang = ""
		codeLines = nil
	}

	for _, raw := range lines {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)

		if m := mdFenceRe.FindStringSubmatch(trimmed); m != nil {
			if inCodeBlock {
				flushCodeBlock()
			} else {
				flushParagraph()
				closeList()
				inCodeBlock = true
				codeLang = strings.TrimSpace(m[1])
			}
			continue
		}
		if inCodeBlock {
			codeLines = append(codeLines, line)
			continue
		}

		if trimmed == "" {
			flushParagraph()
			closeList()
			continue
		}

		if m := mdHeadingRe.FindStringSubmatch(trimmed); m != nil {
			flushParagraph()
			closeList()
			level := strconv.Itoa(len(m[1]))
			out.WriteString("<h" + level + ">" + renderInlineMarkdown(strings.TrimSpace(m[2])) + "</h" + level + ">\n")
			continue
		}

		if mdHorizontalRe.MatchString(trimmed) {
			flushParagraph()
			closeList()
			out.WriteString("<hr />\n")
			continue
		}

		if m := mdQuoteRe.FindStringSubmatch(trimmed); m != nil {
			flushParagraph()
			closeList()
			out.WriteString("<blockquote><p>" + renderInlineMarkdown(strings.TrimSpace(m[1])) + "</p></blockquote>\n")
			continue
		}

		if m := mdUnorderedRe.FindStringSubmatch(trimmed); m != nil {
			flushParagraph()
			if listType != "ul" {
				closeList()
				out.WriteString("<ul>\n")
				listType = "ul"
			}
			out.WriteString("<li>" + renderInlineMarkdown(strings.TrimSpace(m[1])) + "</li>\n")
			continue
		}

		if m := mdOrderedRe.FindStringSubmatch(trimmed); m != nil {
			flushParagraph()
			if listType != "ol" {
				closeList()
				out.WriteString("<ol>\n")
				listType = "ol"
			}
			out.WriteString("<li>" + renderInlineMarkdown(strings.TrimSpace(m[1])) + "</li>\n")
			continue
		}

		closeList()
		paragraph = append(paragraph, trimmed)
	}

	flushParagraph()
	closeList()
	flushCodeBlock()

	return out.String()
}

// renderInlineMarkdown 渲染行内元素（图片、链接、代码、粗体、斜体）。
func renderInlineMarkdown(text string) string {
	s := escapeMarkdownHTML(text)

	s = mdImageRe.ReplaceAllStringFunc(s, func(match string) string {
		m := mdImageRe.FindStringSubmatch(match)
		if len(m) < 3 {
			return match
		}
		return "<img src=\"" + m[2] + "\" alt=\"" + m[1] + "\" loading=\"lazy\" />"
	})

	s = mdLinkRe.ReplaceAllStringFunc(s, func(match string) string {
		m := mdLinkRe.FindStringSubmatch(match)
		if len(m) < 3 {
			return match
		}
		return "<a href=\"" + m[2] + "\" target=\"_blank\" rel=\"noopener noreferrer\">" + m[1] + "</a>"
	})

	s = mdInlineCodeRe.ReplaceAllString(s, "<code>$1</code>")
	s = mdBoldRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = mdItalicRe.ReplaceAllString(s, "<em>$1</em>")
	return s
}

// escapeMarkdownHTML 转义 HTML 敏感字符，避免 XSS。
func escapeMarkdownHTML(s string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")
	return replacer.Replace(s)
}

// summarizeMarkdown 从 Markdown 正文提取纯文本摘要。
func summarizeMarkdown(md string, limit int) string {
	if limit <= 0 {
		limit = 160
	}

	src := strings.ReplaceAll(md, "\r\n", "\n")

	// 去掉围栏代码块内容
	if strings.Contains(src, "```") {
		parts := strings.Split(src, "```")
		kept := make([]string, 0, len(parts)/2+1)
		for i, part := range parts {
			if i%2 == 0 {
				kept = append(kept, part)
			}
		}
		src = strings.Join(kept, " ")
	}

	src = mdImageRe.ReplaceAllString(src, "$1")
	src = mdLinkRe.ReplaceAllString(src, "$1")
	src = mdStripRe.ReplaceAllString(src, " ")
	src = strings.Join(strings.Fields(src), " ")

	runes := []rune(src)
	if len(runes) <= limit {
		return src
	}
	return string(runes[:limit]) + "..."
}
