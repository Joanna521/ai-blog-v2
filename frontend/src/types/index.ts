/**
 * ai-blog-v2 前端全局类型定义
 *
 * 约定：
 * 1. 所有后端返回的时间字段统一为 ISO8601 字符串（Go time.Time 序列化结果）。
 * 2. 字段命名与后端 JSON tag 保持一致（下划线风格），避免映射层。
 * 3. 请求体类型与响应体类型分离，便于表单校验与接口签名。
 */

// ==================== 通用 ====================

/** 可空值 */
export type Nullable<T> = T | null

/** 排序方向 */
export type SortOrder = 'asc' | 'desc'

/** 后端统一响应包裹结构 */
export interface ApiResponse<T = null> {
  /** 业务码，0 表示成功 */
  code: number
  /** 提示信息 */
  message: string
  /** 业务数据 */
  data: T
}

/** 分页请求基础参数 */
export interface PageQuery {
  page: number
  page_size: number
}

/** 分页响应结构 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  page_size: number
  total_pages: number
}

// ==================== 用户 / 认证 ====================

/** 用户角色 */
export type UserRole = 'admin' | 'author'

/** 用户状态 */
export type UserStatus = 'active' | 'disabled' | 'banned'

/** 用户信息 */
export interface User {
  id: number
  username: string
  nickname: string
  email: string
  avatar: string
  bio: string
  role: UserRole
  status: UserStatus
  last_login_at: string
  created_at: string
  updated_at: string
}

/** 登录用户（不含敏感字段） */
export type CurrentUser = Omit<User, 'email'> & { email: string }

/** 登录请求 */
export interface LoginRequest {
  username: string
  password: string
  /** 记住我，延长 token 有效期 */
  remember?: boolean
}

/** 注册请求 */
export interface RegisterRequest {
  username: string
  password: string
  confirm_password: string
  nickname?: string
  email?: string
}

/** 修改个人资料请求 */
export interface UpdateProfileRequest {
  nickname?: string
  email?: string
  avatar?: string
  bio?: string
}

/** 修改密码请求 */
export interface ChangePasswordRequest {
  old_password: string
  new_password: string
  confirm_password: string
}

/** 令牌信息 */
export interface AuthToken {
  token: string
  token_type: string
  /** 有效期（秒） */
  expires_in: number
  /** 过期时间 ISO 字符串 */
  expires_at: string
}

/** 登录 / 注册成功返回 */
export interface LoginResult extends AuthToken {
  user: CurrentUser
}

/** JWT 载荷（前端仅用于展示与过期判断） */
export interface TokenPayload {
  user_id: number
  username: string
  role: UserRole
  iat: number
  exp: number
}

// ==================== 标签 / 分类 ====================

/** 标签 */
export interface Tag {
  id: number
  name: string
  slug: string
  description: string
  /** 前端展示用的颜色值，如 #409EFF */
  color: string
  /** 关联文章数 */
  article_count: number
  created_at: string
  updated_at: string
}

/** 分类 */
export interface Category {
  id: number
  name: string
  slug: string
  description: string
  /** 父级分类 id，0 表示顶级 */
  parent_id: number
  sort: number
  article_count: number
  created_at: string
  updated_at: string
}

/** 标签创建请求 */
export interface TagCreateRequest {
  name: string
  slug?: string
  description?: string
  color?: string
}

/** 标签更新请求 */
export type TagUpdateRequest = Partial<TagCreateRequest>

/** 分类创建请求 */
export interface CategoryCreateRequest {
  name: string
  slug?: string
  description?: string
  parent_id?: number
  sort?: number
}

/** 分类更新请求 */
export type CategoryUpdateRequest = Partial<CategoryCreateRequest>

/** 标签列表查询 */
export interface TagQuery extends PageQuery {
  keyword?: string
}

// ==================== 文章 ====================

/** 文章状态 */
export type ArticleStatus = 'draft' | 'published' | 'archived'

/** 文章排序字段 */
export type ArticleSortField =
  | 'created_at'
  | 'updated_at'
  | 'published_at'
  | 'view_count'
  | 'comment_count'

/** 文章完整信息（含 Markdown 正文） */
export interface Article {
  id: number
  title: string
  slug: string
  /** 摘要，为空时由后端截取正文生成 */
  summary: string
  /** Markdown 原文 */
  content: string
  /** 服务端渲染后的 HTML */
  content_html: string
  /** 封面图地址 */
  cover: string
  status: ArticleStatus
  /** 是否置顶 */
  is_top: boolean
  /** 是否允许评论 */
  allow_comment: boolean
  author_id: number
  author: User
  category_id: number
  category: Nullable<Category>
  tags: Tag[]
  view_count: number
  comment_count: number
  like_count: number
  /** 正文字数 */
  word_count: number
  /** 预计阅读时长（分钟） */
  reading_time: number
  published_at: string
  created_at: string
  updated_at: string
}

/** 文章列表项（不含正文，减少传输体积） */
export type ArticleListItem = Omit<Article, 'content' | 'content_html'>

/** 文章创建请求 */
export interface ArticleCreateRequest {
  title: string
  slug?: string
  summary?: string
  content: string
  cover?: string
  status?: ArticleStatus
  is_top?: boolean
  allow_comment?: boolean
  category_id?: number
  /** 标签 id 列表，不存在时后端自动创建 */
  tag_ids?: number[]
  /** 标签名列表，与 tag_ids 二选一 */
  tags?: string[]
}

/** 文章更新请求 */
export type ArticleUpdateRequest = Partial<ArticleCreateRequest>

/** 文章列表查询参数 */
export interface ArticleQuery extends PageQuery {
  /** 标题 / 正文关键字 */
  keyword?: string
  tag_id?: number
  tag_slug?: string
  category_id?: number
  status?: ArticleStatus
  author_id?: number
  sort?: ArticleSortField
  order?: SortOrder
}

/** 文章列表分页结果 */
export type ArticlePage = PageResult<ArticleListItem>

// ==================== 评论 ====================

/** 评论状态 */
export type CommentStatus = 'visible' | 'hidden' | 'pending'

/** 单条评论 */
export interface Comment {
  id: number
  article_id: number
  /** 顶级评论为 0 */
  parent_id: number
  /** 直接回复的评论 id，顶级为 0 */
  root_id: number
  user_id: number
  user: User
  /** 被回复者昵称，顶级为空字符串 */
  reply_to_nickname: string
  content: string
  status: CommentStatus
  like_count: number
  ip_region: string
  created_at: string
  updated_at: string
}

/** 评论树节点 */
export interface CommentTree extends Comment {
  children: CommentTree[]
}

/** 发表评论请求 */
export interface CommentCreateRequest {
  article_id: number
  content: string
  /** 回复某条评论时传入 */
  parent_id?: number
}

/** 评论列表查询参数 */
export interface CommentQuery extends PageQuery {
  article_id?: number
  status?: CommentStatus
  keyword?: string
}

/** 评论分页结果 */
export type CommentPage = PageResult<Comment>

/** 评论树分页结果（树形结构下 total 为扁平总数） */
export interface CommentTreePage {
  list: CommentTree[]
  total: number
}

// ==================== 其它 ====================

/** 文件上传结果 */
export interface UploadResult {
  id: number
  url: string
  filename: string
  size: number
  mime_type: string
  created_at: string
}

/** 后台首页统计 */
export interface DashboardStat {
  article_count: number
  draft_count: number
  tag_count: number
  comment_count: number
  user_count: number
  view_count: number
  /** 最近 7 天访问趋势 */
  daily_views: DailyStat[]
}

/** 单日统计项 */
export interface DailyStat {
  date: string
  views: number
  comments: number
}

/** 站点配置 */
export interface SiteConfig {
  site_name: string
  site_description: string
  icp: string
  logo: string
  beian: string
}

/** 下拉选项 */
export interface Option<T = number> {
  label: string
  value: T
}
