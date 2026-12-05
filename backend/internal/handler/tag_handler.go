package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"backend/internal/service"
)

// tagMaxNameLength 标签名称允许的最大长度。
const tagMaxNameLength = 50

// tagMaxBodyBytes 请求体最大字节数，防止恶意大包。
const tagMaxBodyBytes = 1 << 20

var (
	errTagMissingID = errors.New("缺少标签 ID")
	errTagInvalidID = errors.New("标签 ID 格式不正确")
	errTagNameEmpty = errors.New("标签名称不能为空")
	errTagNameLong  = errors.New("标签名称过长")
)

// APIResponse 统一 API 响应结构（其它 handler 可直接复用）。
type APIResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// TagResponse 标签对外输出的数据结构。
type TagResponse struct {
	ID           uint64 `json:"id"`
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	Color        string `json:"color,omitempty"`
	ArticleCount int64  `json:"article_count"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

// TagListResponse 标签分页列表响应。
type TagListResponse struct {
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
	Items    []TagResponse `json:"items"`
}

// TagCreateRequest 创建标签的请求体。
type TagCreateRequest struct {
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Color string `json:"color"`
}

// TagUpdateRequest 更新标签的请求体，指针用于区分“未传”和“传空”。
type TagUpdateRequest struct {
	Name  *string `json:"name"`
	Slug  *string `json:"slug"`
	Color *string `json:"color"`
}

// RegisterTagRoutes 注册标签相关路由。
// GET    /api/tags            标签列表
// POST   /api/tags            创建标签
// GET    /api/tags/{id}       标签详情
// PUT    /api/tags/{id}       更新标签
// DELETE /api/tags/{id}       删除标签
// GET    /api/tags/{id}/articles  该标签下的文章
func RegisterTagRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/tags", ListTagsHandler)
	mux.HandleFunc("/api/tags/", tagDetailRouter)
}

// tagDetailRouter 处理 /api/tags/{id} 与 /api/tags/{id}/articles。
func tagDetailRouter(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) >= 4 && parts[3] == "articles" {
		TagArticlesHandler(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		GetTagHandler(w, r)
	case http.MethodPost:
		CreateTagHandler(w, r)
	case http.MethodPut, http.MethodPatch:
		UpdateTagHandler(w, r)
	case http.MethodDelete:
		DeleteTagHandler(w, r)
	default:
		tagWriteError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
	}
}

// ListTagsHandler 获取标签列表，支持 keyword / page / page_size 查询参数。
func ListTagsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		tagWriteError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}

	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	page, pageSize := tagParsePaging(r)

	tags, total, err := service.ListTags(keyword, page, pageSize)
	if err != nil {
		tagWriteError(w, http.StatusInternalServerError, "获取标签列表失败: "+err.Error())
		return
	}

	items := make([]TagResponse, 0, len(tags))
	for _, t := range tags {
		items = append(items, toTagResponse(t))
	}

	tagWriteSuccess(w, TagListResponse{
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Items:    items,
	})
}

// GetTagHandler 获取单个标签详情。
func GetTagHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		tagWriteError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}

	id, err := tagParseID(r)
	if err != nil {
		tagWriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tag, err := service.GetTagByID(id)
	if err != nil {
		if errors.Is(err, service.ErrTagNotFound) {
			tagWriteError(w, http.StatusNotFound, "标签不存在")
			return
		}
		tagWriteError(w, http.StatusInternalServerError, "获取标签失败: "+err.Error())
		return
	}

	tagWriteSuccess(w, toTagResponse(*tag))
}

// CreateTagHandler 创建标签。
func CreateTagHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		tagWriteError(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}

	var req TagCreateRequest
	if err := tagDecodeJSON(r, &req); err != nil {
		tagWriteError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		tagWriteError(w, http.StatusBadRequest, errTagNameEmpty.Error())
		return
	}
	if len([]rune(name)) > tagMaxNameLength {
		tagWriteError(w, http.StatusBadRequest, errTagNameLong.Error())
		return
	}

	slug := tagNormalizeSlug(name, req.Slug)
	color := strings.TrimSpace(req.Color)

	tag, err := service.CreateTag(name, slug, color)
	if err != nil {
		if errors.Is(err, service.ErrTagDuplicate) {
			tagWriteError(w, http.StatusConflict, "标签已存在")
			return
		}
		tagWriteError(w, http.StatusInternalServerError, "创建标签失败: "+err.Error())
		return
	}

	tagWriteJSON(w, http.StatusCreated, APIResponse{
		Code:    0,
		Message: "创建成功",
		Data:    toTagResponse(*tag),
	})
}

// UpdateTagHandler 更新标签。
func UpdateTagHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		tagWriteError(w, http.StatusMethodNotAllowed, "仅支持 PUT/PATCH 请求")
		return
	}

	id, err := tagParseID(r)
	if err != nil {
		tagWriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	var req TagUpdateRequest
	if err := tagDecodeJSON(r, &req); err != nil {
		tagWriteError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	name := ""
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			tagWriteError(w, http.StatusBadRequest, errTagNameEmpty.Error())
			return
		}
		if len([]rune(name)) > tagMaxNameLength {
			tagWriteError(w, http.StatusBadRequest, errTagNameLong.Error())
			return
		}
	}

	slug := ""
	if req.Slug != nil {
		slug = tagNormalizeSlug(name, *req.Slug)
	}

	color := ""
	if req.Color != nil {
		color = strings.TrimSpace(*req.Color)
	}

	tag, err := service.UpdateTag(id, name, slug, color)
	if err != nil {
		if errors.Is(err, service.ErrTagNotFound) {
			tagWriteError(w, http.StatusNotFound, "标签不存在")
			return
		}
		if errors.Is(err, service.ErrTagDuplicate) {
			tagWriteError(w, http.StatusConflict, "标签已存在")
			return
		}
		tagWriteError(w, http.StatusInternalServerError, "更新标签失败: "+err.Error())
		return
	}

	tagWriteSuccess(w, toTagResponse(*tag))
}

// DeleteTagHandler 删除标签。
func DeleteTagHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		tagWriteError(w, http.StatusMethodNotAllowed, "仅支持 DELETE 请求")
		return
	}

	id, err := tagParseID(r)
	if err != nil {
		tagWriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := service.DeleteTag(id); err != nil {
		if errors.Is(err, service.ErrTagNotFound) {
			tagWriteError(w, http.StatusNotFound, "标签不存在")
			return
		}
		tagWriteError(w, http.StatusInternalServerError, "删除标签失败: "+err.Error())
		return
	}

	tagWriteSuccess(w, map[string]interface{}{"id": id, "deleted": true})
}

// TagArticlesHandler 获取指定标签下的文章列表（数据由 service 层返回，这里透传）。
func TagArticlesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		tagWriteError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}

	id, err := tagParseID(r)
	if err != nil {
		tagWriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	articles, err := service.ListArticlesByTag(id)
	if err != nil {
		if errors.Is(err, service.ErrTagNotFound) {
			tagWriteError(w, http.StatusNotFound, "标签不存在")
			return
		}
		tagWriteError(w, http.StatusInternalServerError, "获取标签文章失败: "+err.Error())
		return
	}

	tagWriteSuccess(w, articles)
}

// toTagResponse 将 service 层的 Tag 转换为对外响应结构。
func toTagResponse(t service.Tag) TagResponse {
	return TagResponse{
		ID:           t.ID,
		Name:         t.Name,
		Slug:         t.Slug,
		Color:        t.Color,
		ArticleCount: t.ArticleCount,
		CreatedAt:    tagFormatTime(t.CreatedAt),
		UpdatedAt:    tagFormatTime(t.UpdatedAt),
	}
}

// tagWriteJSON 写出 JSON 响应。
func tagWriteJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

// tagWriteSuccess 写出成功响应。
func tagWriteSuccess(w http.ResponseWriter, data interface{}) {
	tagWriteJSON(w, http.StatusOK, APIResponse{Code: 0, Message: "ok", Data: data})
}

// tagWriteError 写出错误响应。
func tagWriteError(w http.ResponseWriter, status int, message string) {
	tagWriteJSON(w, status, APIResponse{Code: status, Message: message})
}

// tagDecodeJSON 解析请求体 JSON。
func tagDecodeJSON(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return errors.New("请求体为空")
	}
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(io.LimitReader(r.Body, tagMaxBodyBytes))
	return dec.Decode(target)
}

// tagParseID 从路径 /api/tags/{id} 或查询参数 id 中解析标签 ID。
func tagParseID(r *http.Request) (uint64, error) {
	raw := ""
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	for i, p := range parts {
		if p == "tags" && i+1 < len(parts) && parts[i+1] != "" {
			raw = parts[i+1]
			break
		}
	}
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if raw == "" {
		return 0, errTagMissingID
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, errTagInvalidID
	}
	return id, nil
}

// tagParsePaging 解析分页参数，page 默认 1，page_size 默认 20，最大 100。
func tagParsePaging(r *http.Request) (int, int) {
	page, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	if err != nil || page < 1 {
		page = 1
	}
	pageSize, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page_size")))
	if err != nil || pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

// tagNormalizeSlug 生成 URL 友好的 slug，仅保留小写字母、数字与连字符。
func tagNormalizeSlug(name, slug string) string {
	src := strings.TrimSpace(slug)
	if src == "" {
		src = strings.TrimSpace(name)
	}
	src = strings.ToLower(src)

	var b strings.Builder
	pendingDash := false
	for _, ch := range src {
		switch {
		case (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9'):
			b.WriteRune(ch)
			pendingDash = false
		case ch == ' ' || ch == '-' || ch == '_' || ch == '.' || ch == '/':
			if b.Len() > 0 && !pendingDash {
				pendingDash = true
			}
		default:
			// 其它字符（含中文）忽略，避免产生非法 URL
		}
	}

	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "tag-" + strconv.FormatInt(time.Now().UnixNano()%100000, 10)
	}
	if len(out) > tagMaxNameLength {
		out = out[:tagMaxNameLength]
	}
	return out
}

// tagFormatTime 格式化时间，零值返回空字符串。
func tagFormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
