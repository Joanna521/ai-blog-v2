package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"backend/internal/service"
)

// ===========================================================================
// 常量定义
// ===========================================================================

const (
	// 文章状态
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusArchived  = "archived"

	// 分页默认值与上限
	defaultPageSize = 10
	maxPageSize     = 100

	// 请求体大小上限 4MB
	maxBodySize = 4 << 20
)

// 业务错误码（前端可据此做统一提示）
const (
	CodeBadRequest   = 40001
	CodeUnauthorized = 40101
	CodeForbidden    = 40301
	CodeNotFound     = 40401
	CodeInternal     = 50001
)

// ===========================================================================
// 通用响应结构
// ===========================================================================

// APIResponse 全局统一响应信封。
type APIResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// PostListData 文章列表分页数据结构。
type PostListData struct {
	Items    any `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Pages    int   `json:"pages"`
}

// PostRequest 文章创建 / 更新的请求体。
type PostRequest struct {
	Title      string   `json:"title"`
	Slug       string   `json:"slug"`
	Summary    string   `json:"summary"`
	Content    string   `json:"content"`
	Cover      string   `json:"cover"`
	Status     string   `json:"status"`
	CategoryID uint64   `json:"category_id"`
	Tags       []string `json:"tags"`
}

// toServiceInput 转换为 service 层入参。
func (p PostRequest) toServiceInput() service.PostInput {
	return service.PostInput{
		Title:      strings.TrimSpace(p.Title),
		Slug:       strings.TrimSpace(p.Slug),
		Summary:    strings.TrimSpace(p.Summary),
		Content:    p.Content,
		Cover:      strings.TrimSpace(p.Cover),
		Status:     strings.TrimSpace(p.Status),
		CategoryID: p.CategoryID,
		Tags:       normalizeTags(p.Tags),
	}
}

// ===========================================================================
// 路由注册（Go 1.22+ ServeMux 方法路由）
// ===========================================================================

// RegisterPostRoutes 注册文章相关的全部路由。
func RegisterPostRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/posts", ListPostsHandler)
	mux.HandleFunc("GET /api/posts/{id}", GetPostHandler)
	mux.HandleFunc("GET /api/posts/slug/{slug}", GetPostBySlugHandler)
	mux.HandleFunc("POST /api/posts", CreatePostHandler)
	mux.HandleFunc("PUT /api/posts/{id}", UpdatePostHandler)
	mux.HandleFunc("DELETE /api/posts/{id}", DeletePostHandler)
	mux.HandleFunc("POST /api/posts/{id}/publish", PublishPostHandler)
	mux.HandleFunc("POST /api/posts/{id}/unpublish", UnpublishPostHandler)
}

// ===========================================================================
// Handler 实现
// ===========================================================================

// ListPostsHandler 处理 GET /api/posts
// 查询参数：page、page_size、tag、category、keyword、status、author_id
func ListPostsHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	q := service.PostQuery{
		Page:     queryInt(r, "page", 1),
		PageSize: queryInt(r, "page_size", defaultPageSize),
		Tag:      strings.TrimSpace(query.Get("tag")),
		Category: strings.TrimSpace(query.Get("category")),
		Keyword:  strings.TrimSpace(query.Get("keyword")),
		Status:   strings.TrimSpace(query.Get("status")),
		AuthorID: queryUint(r, "author_id"),
	}

	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = defaultPageSize
	}
	if q.PageSize > maxPageSize {
		q.PageSize = maxPageSize
	}

	// 未登录访客只能看到已发布的文章
	if q.Status == "" && UserIDFromRequest(r) == 0 {
		q.Status = StatusPublished
	}
	if q.Status != "" && !isValidStatus(q.Status) {
		writeBadRequest(w, "非法的文章状态")
		return
	}

	items, total, err := service.ListPosts(q)
	if err != nil {
		log.Printf("[post] list posts failed: %v", err)
		writeInternal(w, "获取文章列表失败")
		return
	}
	if items == nil {
		items = []service.Post{}
	}

	pages := 0
	if total > 0 {
		pages = int((total + int64(q.PageSize) - 1) / int64(q.PageSize))
	}

	writeSuccess(w, PostListData{
		Items:    items,
		Total:    total,
		Page:     q.Page,
		PageSize: q.PageSize,
		Pages:    pages,
	})
}

// GetPostHandler 处理 GET /api/posts/{id}
func GetPostHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathUint(w, r, "id")
	if !ok {
		return
	}

	post, err := service.GetPostByID(id)
	if err != nil {
		if errors.Is(err, service.ErrPostNotFound) {
			writeNotFound(w, "文章不存在")
			return
		}
		log.Printf("[post] get post %d failed: %v", id, err)
		writeInternal(w, "获取文章详情失败")
		return
	}

	// 浏览量累加为旁路逻辑，失败不影响正文返回
	go func(pid uint64) {
		if err := service.IncreasePostView(pid); err != nil {
			log.Printf("[post] increase view of %d failed: %v", pid, err)
		}
	}(id)

	writeSuccess(w, post)
}

// GetPostBySlugHandler 处理 GET /api/posts/slug/{slug}
func GetPostBySlugHandler(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		writeBadRequest(w, "文章短链接不能为空")
		return
	}

	post, err := service.GetPostBySlug(slug)
	if err != nil {
		if errors.Is(err, service.ErrPostNotFound) {
			writeNotFound(w, "文章不存在")
			return
		}
		log.Printf("[post] get post by slug %s failed: %v", slug, err)
		writeInternal(w, "获取文章详情失败")
		return
	}

	go func(pid uint64) {
		if err := service.IncreasePostView(pid); err != nil {
			log.Printf("[post] increase view of %d failed: %v", pid, err)
		}
	}(post.ID)

	writeSuccess(w, post)
}

// CreatePostHandler 处理 POST /api/posts（需登录）
func CreatePostHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	var req PostRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}

	in := req.toServiceInput()
	if in.Title == "" {
		writeBadRequest(w, "标题不能为空")
		return
	}
	if in.Content == "" {
		writeBadRequest(w, "正文内容不能为空")
		return
	}
	if in.Status == "" {
		in.Status = StatusDraft
	}
	if !isValidStatus(in.Status) {
		writeBadRequest(w, "非法的文章状态")
		return
	}

	post, err := service.CreatePost(userID, in)
	if err != nil {
		log.Printf("[post] create post failed: %v", err)
		writeInternal(w, "创建文章失败")
		return
	}

	writeCreated(w, post)
}

// UpdatePostHandler 处理 PUT /api/posts/{id}（需登录，仅作者本人）
// 空字符串字段表示“不修改”，实现部分更新语义。
func UpdatePostHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	id, ok := parsePathUint(w, r, "id")
	if !ok {
		return
	}

	var req PostRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}

	in := req.toServiceInput()
	if in.Status != "" && !isValidStatus(in.Status) {
		writeBadRequest(w, "非法的文章状态")
		return
	}

	post, err := service.UpdatePost(id, userID, in)
	if err != nil {
		if errors.Is(err, service.ErrPostNotFound) {
			writeNotFound(w, "文章不存在")
			return
		}
		if errors.Is(err, service.ErrPostForbidden) {
			writeError(w, http.StatusForbidden, CodeForbidden, "无权修改该文章")
			return
		}
		log.Printf("[post] update post %d failed: %v", id, err)
		writeInternal(w, "更新文章失败")
		return
	}

	writeSuccess(w, post)
}

// DeletePostHandler 处理 DELETE /api/posts/{id}（需登录，仅作者本人）
func DeletePostHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	id, ok := parsePathUint(w, r, "id")
	if !ok {
		return
	}

	if err := service.DeletePost(id, userID); err != nil {
		if errors.Is(err, service.ErrPostNotFound) {
			writeNotFound(w, "文章不存在")
			return
		}
		if errors.Is(err, service.ErrPostForbidden) {
			writeError(w, http.StatusForbidden, CodeForbidden, "无权删除该文章")
			return
		}
		log.Printf("[post] delete post %d failed: %v", id, err)
		writeInternal(w, "删除文章失败")
		return
	}

	writeSuccess(w, map[string]any{"id": id})
}

// PublishPostHandler 处理 POST /api/posts/{id}/publish（需登录）
func PublishPostHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	id, ok := parsePathUint(w, r, "id")
	if !ok {
		return
	}

	post, err := service.ChangePostStatus(id, userID, StatusPublished)
	if err != nil {
		writeServicePostError(w, err, "发布文章失败", id)
		return
	}

	writeSuccess(w, post)
}

// UnpublishPostHandler 处理 POST /api/posts/{id}/unpublish（需登录）
func UnpublishPostHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	id, ok := parsePathUint(w, r, "id")
	if !ok {
		return
	}

	post, err := service.ChangePostStatus(id, userID, StatusDraft)
	if err != nil {
		writeServicePostError(w, err, "撤回文章失败", id)
		return
	}

	writeSuccess(w, post)
}

// ===========================================================================
// 登录态工具（供认证中间件使用）
// ===========================================================================

type contextKey string

const userIDContextKey contextKey = "auth.user_id"

// WithUserID 供认证中间件把当前登录用户 ID 写入请求上下文。
func WithUserID(r *http.Request, userID uint64) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), userIDContextKey, userID))
}

// UserIDFromRequest 返回当前登录用户 ID，未登录时返回 0。
func UserIDFromRequest(r *http.Request) uint64 {
	if v, ok := r.Context().Value(userIDContextKey).(uint64); ok {
		return v
	}
	return 0
}

// requireUserID 校验登录态，未登录时直接写出 401 响应并返回 false。
func requireUserID(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	userID := UserIDFromRequest(r)
	if userID == 0 {
		writeError(w, http.StatusUnauthorized, CodeUnauthorized, "请先登录")
		return 0, false
	}
	return userID, true
}

// ===========================================================================
// 内部辅助函数
// ===========================================================================

// writeServicePostError 统一处理 service 层返回的文章类错误。
func writeServicePostError(w http.ResponseWriter, err error, fallbackMsg string, id uint64) {
	switch {
	case errors.Is(err, service.ErrPostNotFound):
		writeNotFound(w, "文章不存在")
	case errors.Is(err, service.ErrPostForbidden):
		writeError(w, http.StatusForbidden, CodeForbidden, "无权操作该文章")
	default:
		log.Printf("[post] post %d failed: %v", id, err)
		writeInternal(w, fallbackMsg)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("[handler] encode response failed: %v", err)
	}
}

func writeSuccess(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, APIResponse{Code: 0, Message: "ok", Data: data})
}

func writeCreated(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusCreated, APIResponse{Code: 0, Message: "created", Data: data})
}

func writeError(w http.ResponseWriter, status int, code int, message string) {
	writeJSON(w, status, APIResponse{Code: code, Message: message})
}

func writeBadRequest(w http.ResponseWriter, message string) {
	writeError(w, http.StatusBadRequest, CodeBadRequest, message)
}

func writeNotFound(w http.ResponseWriter, message string) {
	writeError(w, http.StatusNotFound, CodeNotFound, message)
}

func writeInternal(w http.ResponseWriter, message string) {
	writeError(w, http.StatusInternalServerError, CodeInternal, message)
}

// parsePathUint 解析路径参数中的无符号整数。
func parsePathUint(w http.ResponseWriter, r *http.Request, name string) (uint64, bool) {
	raw := strings.TrimSpace(r.PathValue(name))
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 {
		writeBadRequest(w, "非法的 "+name+" 参数")
		return 0, false
	}
	return value, true
}

// queryInt 读取整型查询参数，缺省或非法时返回默认值。
func queryInt(r *http.Request, key string, def int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return value
}

// queryUint 读取无符号整型查询参数，缺省或非法时返回 0。
func queryUint(r *http.Request, key string) uint64 {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return value
}

// decodeJSONBody 解析并校验请求体 JSON。
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		writeBadRequest(w, "请求体不能为空")
		return false
	}
	defer r.Body.Close()

	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodySize))
	if err := decoder.Decode(dst); err != nil {
		writeBadRequest(w, "请求参数解析失败: "+err.Error())
		return false
	}
	return true
}

// normalizeTags 去除标签首尾空格、过滤空值并按顺序去重。
func normalizeTags(tags []string) []string {
	result := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
	}
	return result
}

// isValidStatus 判断文章状态是否合法。
func isValidStatus(status string) bool {
	switch status {
	case StatusDraft, StatusPublished, StatusArchived:
		return true
	default:
		return false
	}
}
