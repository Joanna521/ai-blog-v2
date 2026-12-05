package router

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"

	"backend/internal/handler"
)

// APIPrefix 是后端业务接口的统一前缀，需与前端 axios 的 baseURL 保持一致。
const APIPrefix = "/api/v1"

// 路由路径常量集中定义，避免字符串拼写错误。
const (
	healthPath            = APIPrefix + "/health"
	routesPath            = APIPrefix + "/routes"
	statsPath             = APIPrefix + "/stats/overview"

	articlesPath          = APIPrefix + "/articles"
	articlePath           = APIPrefix + "/articles/{id}"
	articleSlugPath       = APIPrefix + "/articles/slug/{slug}"
	articlePublishPath    = APIPrefix + "/articles/{id}/publish"
	articleArchivePath    = APIPrefix + "/articles/{id}/archive"

	categoriesPath        = APIPrefix + "/categories"
	categoryPath          = APIPrefix + "/categories/{id}"

	tagsPath              = APIPrefix + "/tags"
	tagPath               = APIPrefix + "/tags/{id}"

	markdownPreviewPath   = APIPrefix + "/markdown/preview"
	markdownGeneratePath  = APIPrefix + "/markdown/generate"

	uploadPath            = APIPrefix + "/uploads"

	loginPath             = APIPrefix + "/auth/login"
	logoutPath            = APIPrefix + "/auth/logout"
	profilePath           = APIPrefix + "/auth/profile"
)

// Response 是接口统一返回结构。
type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Route 描述一条已注册路由，用于自检与接口清单输出。
type Route struct {
	Method  string `json:"method"`
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Desc    string `json:"desc"`
}

type routeEntry struct {
	method  string
	pattern string
	path    string
	desc    string
	handler http.HandlerFunc
}

// NewRouter 创建 ai-blog-v2 使用的 HTTP 处理器。
// 使用标准库 *http.ServeMux（Go 1.22 路由语法），不引入第三方路由库。
func NewRouter() http.Handler {
	mux := http.NewServeMux()
	mux.NotFoundHandler = http.HandlerFunc(NotFound)
	mux.MethodNotAllowedHandler = http.HandlerFunc(MethodNotAllowed)
	RegisterRoutes(mux)
	return mux
}

// RegisterRoutes 将全部路由注册到给定的 ServeMux，便于单元测试复用。
func RegisterRoutes(mux *http.ServeMux) {
	for _, entry := range routeTable() {
		mux.HandleFunc(entry.pattern, entry.handler)
	}
}

// Routes 返回全部已注册路由的元信息（按路径排序）。
func Routes() []Route {
	entries := routeTable()
	list := make([]Route, 0, len(entries))
	for _, entry := range entries {
		list = append(list, Route{
			Method:  entry.method,
			Pattern: entry.pattern,
			Path:    entry.path,
			Desc:    entry.desc,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Path != list[j].Path {
			return list[i].Path < list[j].Path
		}
		return list[i].Method < list[j].Method
	})
	return list
}

// routeTable 是路由与 handler 的唯一映射表。
func routeTable() []routeEntry {
	return []routeEntry{
		{method: http.MethodGet, pattern: "GET " + healthPath, path: healthPath, desc: "健康检查", handler: handler.HealthCheck},
		{method: http.MethodGet, pattern: "GET " + routesPath, path: routesPath, desc: "接口清单", handler: ListRoutes},
		{method: http.MethodGet, pattern: "GET " + statsPath, path: statsPath, desc: "博客统计概览", handler: handler.StatsOverview},

		{method: http.MethodGet, pattern: "GET " + articlesPath, path: articlesPath, desc: "文章列表（分页/搜索）", handler: handler.ListArticles},
		{method: http.MethodPost, pattern: "POST " + articlesPath, path: articlesPath, desc: "新建文章", handler: handler.CreateArticle},
		{method: http.MethodGet, pattern: "GET " + articlePath, path: articlePath, desc: "文章详情", handler: handler.GetArticle},
		{method: http.MethodPut, pattern: "PUT " + articlePath, path: articlePath, desc: "更新文章", handler: handler.UpdateArticle},
		{method: http.MethodDelete, pattern: "DELETE " + articlePath, path: articlePath, desc: "删除文章", handler: handler.DeleteArticle},
		{method: http.MethodGet, pattern: "GET " + articleSlugPath, path: articleSlugPath, desc: "按 slug 获取文章", handler: handler.GetArticleBySlug},
		{method: http.MethodPost, pattern: "POST " + articlePublishPath, path: articlePublishPath, desc: "发布文章", handler: handler.PublishArticle},
		{method: http.MethodPost, pattern: "POST " + articleArchivePath, path: articleArchivePath, desc: "归档文章", handler: handler.ArchiveArticle},

		{method: http.MethodGet, pattern: "GET " + categoriesPath, path: categoriesPath, desc: "分类列表", handler: handler.ListCategories},
		{method: http.MethodPost, pattern: "POST " + categoriesPath, path: categoriesPath, desc: "新建分类", handler: handler.CreateCategory},
		{method: http.MethodPut, pattern: "PUT " + categoryPath, path: categoryPath, desc: "更新分类", handler: handler.UpdateCategory},
		{method: http.MethodDelete, pattern: "DELETE " + categoryPath, path: categoryPath, desc: "删除分类", handler: handler.DeleteCategory},

		{method: http.MethodGet, pattern: "GET " + tagsPath, path: tagsPath, desc: "标签列表", handler: handler.ListTags},
		{method: http.MethodPost, pattern: "POST " + tagsPath, path: tagsPath, desc: "新建标签", handler: handler.CreateTag},
		{method: http.MethodDelete, pattern: "DELETE " + tagPath, path: tagPath, desc: "删除标签", handler: handler.DeleteTag},

		{method: http.MethodPost, pattern: "POST " + markdownPreviewPath, path: markdownPreviewPath, desc: "Markdown 实时预览渲染", handler: handler.PreviewMarkdown},
		{method: http.MethodPost, pattern: "POST " + markdownGeneratePath, path: markdownGeneratePath, desc: "AI 生成 Markdown 内容", handler: handler.GenerateMarkdown},

		{method: http.MethodPost, pattern: "POST " + uploadPath, path: uploadPath, desc: "图片/附件上传", handler: handler.UploadFile},

		{method: http.MethodPost, pattern: "POST " + loginPath, path: loginPath, desc: "登录", handler: handler.Login},
		{method: http.MethodPost, pattern: "POST " + logoutPath, path: logoutPath, desc: "退出登录", handler: handler.Logout},
		{method: http.MethodGet, pattern: "GET " + profilePath, path: profilePath, desc: "当前登录用户信息", handler: handler.CurrentUser},
	}
}

// ListRoutes 输出接口清单，方便前端联调与自检。
func ListRoutes(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, Response{Code: 0, Message: "ok", Data: Routes()})
}

// NotFound 处理未匹配到任何路由的请求。
func NotFound(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusNotFound, Response{Code: 404, Message: "接口不存在: " + r.URL.Path})
}

// MethodNotAllowed 处理路径匹配但请求方法不匹配的情况。
func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusMethodNotAllowed, Response{Code: 405, Message: "请求方法不被允许: " + r.Method})
}

// WriteJSON 以统一结构写出 JSON 响应。
func WriteJSON(w http.ResponseWriter, status int, payload Response) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("[router] write json response failed: %v", err)
	}
}
