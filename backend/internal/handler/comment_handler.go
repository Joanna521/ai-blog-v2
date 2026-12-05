package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"backend/internal/service"
)

// ---------------------------------------------------------------------------
// 常量与依赖
// ---------------------------------------------------------------------------

const (
	// maxCommentContentLen 限制单条评论正文长度，防止恶意刷评论。
	maxCommentContentLen = 2000
	// maxCommentAuthorLen 限制评论人昵称长度。
	maxCommentAuthorLen = 50
	// maxCommentEmailLen 限制评论人邮箱长度。
	maxCommentEmailLen = 120
	// maxCommentWebsiteLen 限制评论人站点地址长度。
	maxCommentWebsiteLen = 200
	// defaultRecentLimit 最近评论接口默认返回条数。
	defaultRecentLimit = 10
	// maxRecentLimit 最近评论接口允许的最大返回条数。
	maxRecentLimit = 50
)

var (
	commentServiceOnce sync.Once
	commentSvc         *service.CommentService
)

// commentService 延迟初始化评论服务，避免包加载阶段就建立数据库连接。
func commentService() *service.CommentService {
	commentServiceOnce.Do(func() {
		commentSvc = service.NewCommentService()
	})
	return commentSvc
}

// ---------------------------------------------------------------------------
// DTO 定义
// ---------------------------------------------------------------------------

// CommentDTO 评论在 HTTP 层的传输结构。
type CommentDTO struct {
	ID        int64     `json:"id"`
	ArticleID int64     `json:"articleId"`
	Author    string    `json:"author"`
	Email     string    `json:"email,omitempty"`
	Website   string    `json:"website,omitempty"`
	Content   string    `json:"content"`
	ParentID  int64     `json:"parentId"`
	CreatedAt time.Time `json:"createdAt"`
}

// CommentCreateRequest 发表评论的请求体。
type CommentCreateRequest struct {
	ArticleID int64  `json:"articleId"`
	Author    string `json:"author"`
	Email     string `json:"email"`
	Website   string `json:"website"`
	Content   string `json:"content"`
	ParentID  int64  `json:"parentId"`
}

// CommentListResponse 评论列表响应。
type CommentListResponse struct {
	Code    int          `json:"code"`
	Message string       `json:"message"`
	Total   int          `json:"total"`
	Data    []CommentDTO `json:"data"`
}

// CommentResponse 单条评论响应。
type CommentResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    *CommentDTO `json:"data"`
}

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

// setCommentCORS 允许前端（Vite 开发服务器）跨域访问评论接口。
func setCommentCORS(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
}

// writeCommentJSON 统一输出 JSON 响应。
func writeCommentJSON(w http.ResponseWriter, status int, payload interface{}) {
	setCommentCORS(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

// writeCommentError 输出统一格式的错误响应。
func writeCommentError(w http.ResponseWriter, status int, message string) {
	writeCommentJSON(w, status, CommentResponse{Code: status, Message: message})
}

// decodeCommentBody 以体积上限解析请求体，防止超大报文攻击。
func decodeCommentBody(r *http.Request, dst interface{}) error {
	if r.Body == nil {
		return errors.New("请求体为空")
	}
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}

// writeCommentServiceError 将 service 层错误映射为合适的 HTTP 状态码。
func writeCommentServiceError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "not found"), strings.Contains(msg, "不存在"):
		writeCommentError(w, http.StatusNotFound, err.Error())
	case strings.Contains(msg, "invalid"), strings.Contains(msg, "非法"), strings.Contains(msg, "必填"):
		writeCommentError(w, http.StatusBadRequest, err.Error())
	default:
		writeCommentError(w, http.StatusInternalServerError, "评论处理失败: "+err.Error())
	}
}

// toCommentDTO 将 service 层实体转换为 HTTP DTO。
func toCommentDTO(c *service.Comment) CommentDTO {
	if c == nil {
		return CommentDTO{}
	}
	return CommentDTO{
		ID:        c.ID,
		ArticleID: c.ArticleID,
		Author:    c.Author,
		Email:     c.Email,
		Website:   c.Website,
		Content:   c.Content,
		ParentID:  c.ParentID,
		CreatedAt: c.CreatedAt,
	}
}

// toCommentDTOPtr 转换并返回指针，便于直接塞进响应结构。
func toCommentDTOPtr(c *service.Comment) *CommentDTO {
	if c == nil {
		return nil
	}
	dto := toCommentDTO(c)
	return &dto
}

// articleIDFromRequest 依次尝试从查询参数 articleId、路径 /api/articles/{id}/comments 中提取文章 ID。
func articleIDFromRequest(r *http.Request) (int64, error) {
	if v := strings.TrimSpace(r.URL.Query().Get("articleId")); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, errors.New("articleId 必须是整数")
		}
		return id, nil
	}
	segments := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	for i, seg := range segments {
		if seg != "articles" || i+1 >= len(segments) {
			continue
		}
		id, err := strconv.ParseInt(segments[i+1], 10, 64)
		if err != nil {
			return 0, errors.New("文章 ID 必须是整数")
		}
		return id, nil
	}
	return 0, errors.New("缺少 articleId 参数")
}

// commentIDFromRequest 先尝试从路径最后一段解析 ID（/api/comments/12），再回退到查询参数 id。
func commentIDFromRequest(r *http.Request) (int64, error) {
	segments := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	for i := len(segments) - 1; i >= 0; i-- {
		id, err := strconv.ParseInt(segments[i], 10, 64)
		if err == nil {
			return id, nil
		}
	}
	if v := strings.TrimSpace(r.URL.Query().Get("id")); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, errors.New("评论 ID 必须是整数")
		}
		return id, nil
	}
	return 0, errors.New("缺少评论 ID")
}

// ---------------------------------------------------------------------------
// Handler
// ---------------------------------------------------------------------------

// ListCommentsHandler 返回指定文章的评论列表。
// 路由：GET /api/comments?articleId=1 或 GET /api/articles/{articleId}/comments
func ListCommentsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		setCommentCORS(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		writeCommentError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}

	articleID, err := articleIDFromRequest(r)
	if err != nil {
		writeCommentError(w, http.StatusBadRequest, err.Error())
		return
	}

	comments, err := commentService().ListByArticle(articleID)
	if err != nil {
		writeCommentServiceError(w, err)
		return
	}

	list := make([]CommentDTO, 0, len(comments))
	for i := range comments {
		list = append(list, toCommentDTO(&comments[i]))
	}
	writeCommentJSON(w, http.StatusOK, CommentListResponse{
		Code:    0,
		Message: "ok",
		Total:   len(list),
		Data:    list,
	})
}

// CreateCommentHandler 发表一条评论。
// 路由：POST /api/comments
func CreateCommentHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		setCommentCORS(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		writeCommentError(w, http.StatusMethodNotAllowed, "仅支持 POST 请求")
		return
	}

	var req CommentCreateRequest
	if err := decodeCommentBody(r, &req); err != nil {
		writeCommentError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	author := strings.TrimSpace(req.Author)
	content := strings.TrimSpace(req.Content)
	email := strings.TrimSpace(req.Email)
	website := strings.TrimSpace(req.Website)

	if req.ArticleID <= 0 {
		writeCommentError(w, http.StatusBadRequest, "articleId 必须大于 0")
		return
	}
	if author == "" {
		writeCommentError(w, http.StatusBadRequest, "昵称不能为空")
		return
	}
	if len([]rune(author)) > maxCommentAuthorLen {
		writeCommentError(w, http.StatusBadRequest, "昵称长度不能超过 "+strconv.Itoa(maxCommentAuthorLen)+" 个字符")
		return
	}
	if content == "" {
		writeCommentError(w, http.StatusBadRequest, "评论内容不能为空")
		return
	}
	if len([]rune(content)) > maxCommentContentLen {
		writeCommentError(w, http.StatusBadRequest, "评论内容长度不能超过 "+strconv.Itoa(maxCommentContentLen)+" 个字符")
		return
	}
	if email != "" {
		if !strings.Contains(email, "@") {
			writeCommentError(w, http.StatusBadRequest, "邮箱格式不正确")
			return
		}
		if len([]rune(email)) > maxCommentEmailLen {
			writeCommentError(w, http.StatusBadRequest, "邮箱长度不能超过 "+strconv.Itoa(maxCommentEmailLen)+" 个字符")
			return
		}
	}
	if len([]rune(website)) > maxCommentWebsiteLen {
		writeCommentError(w, http.StatusBadRequest, "站点地址长度不能超过 "+strconv.Itoa(maxCommentWebsiteLen)+" 个字符")
		return
	}

	created, err := commentService().Create(service.CommentCreateInput{
		ArticleID: req.ArticleID,
		Author:    author,
		Email:     email,
		Website:   website,
		Content:   content,
		ParentID:  req.ParentID,
	})
	if err != nil {
		writeCommentServiceError(w, err)
		return
	}

	writeCommentJSON(w, http.StatusCreated, CommentResponse{
		Code:    0,
		Message: "评论发表成功",
		Data:    toCommentDTOPtr(created),
	})
}

// DeleteCommentHandler 删除一条评论。
// 路由：DELETE /api/comments/{id} 或 DELETE /api/comments?id=1
func DeleteCommentHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		setCommentCORS(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodDelete {
		writeCommentError(w, http.StatusMethodNotAllowed, "仅支持 DELETE 请求")
		return
	}

	id, err := commentIDFromRequest(r)
	if err != nil {
		writeCommentError(w, http.StatusBadRequest, err.Error())
		return
	}
	if id <= 0 {
		writeCommentError(w, http.StatusBadRequest, "评论 ID 必须大于 0")
		return
	}

	if err := commentService().Delete(id); err != nil {
		writeCommentServiceError(w, err)
		return
	}

	writeCommentJSON(w, http.StatusOK, CommentResponse{
		Code:    0,
		Message: "评论已删除",
	})
}

// RecentCommentsHandler 返回全站最近评论，用于首页侧边栏展示。
// 路由：GET /api/comments/recent?limit=10
func RecentCommentsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		setCommentCORS(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		writeCommentError(w, http.StatusMethodNotAllowed, "仅支持 GET 请求")
		return
	}

	limit := defaultRecentLimit
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeCommentError(w, http.StatusBadRequest, "limit 必须是正整数")
			return
		}
		limit = n
	}
	if limit > maxRecentLimit {
		limit = maxRecentLimit
	}

	comments, err := commentService().ListRecent(limit)
	if err != nil {
		writeCommentServiceError(w, err)
		return
	}

	list := make([]CommentDTO, 0, len(comments))
	for i := range comments {
		list = append(list, toCommentDTO(&comments[i]))
	}
	writeCommentJSON(w, http.StatusOK, CommentListResponse{
		Code:    0,
		Message: "ok",
		Total:   len(list),
		Data:    list,
	})
}
