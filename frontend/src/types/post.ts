/**
 * 博客系统核心类型定义
 * 与后端 Go 结构体（backend/internal/model）保持字段命名一致（JSON 序列化为小写下划线或驼峰，
 * 此处统一使用驼峰，若后端使用下划线请在 axios 层做 key 转换）。
 */

/** 用户角色 */
export type UserRole = 'admin' | 'author' | 'reader'

/** 用户信息 */
export interface User {
  id: number
  username: string
  nickname: string
  avatar: string
  email: string
  role: UserRole
  createdAt: string
}

/** 登录请求参数 */
export interface LoginPayload {
  username: string
  password: string
}

/** 注册请求参数 */
export interface RegisterPayload {
  username: string
  password: string
  nickname?: string
  email?: string
}

/** 登录响应 */
export interface LoginResult {
  token: string
  user: User
}

/** 标签 */
export interface Tag {
  id: number
  name: string
  slug: string
  color?: string
  /** 该标签下的文章数量，列表接口可选返回 */
  postCount?: number
  createdAt: string
}

/** 创建/更新标签的入参 */
export interface TagPayload {
  name: string
  slug?: string
  color?: string
}

/** 评论 */
export interface Comment {
  id: number
  postId: number
  /** 父评论 id，顶级评论为 0 */
  parentId: number
  authorId: number
  authorName: string
  authorAvatar: string
  content: string
  createdAt: string
  /** 子评论，详情接口可选返回 */
  children?: Comment[]
}

/** 提交评论的入参 */
export interface CommentPayload {
  postId: number
  parentId?: number
  content: string
}

/** 文章状态 */
export type PostStatus = 'draft' | 'published' | 'archived'

/** 文章列表项（不含正文，减小传输体积） */
export interface PostSummary {
  id: number
  title: string
  /** 摘要，后端未提供时前端可由正文截取 */
  summary: string
  /** Markdown 正文的纯文本预览，可选 */
  excerpt: string
  cover: string
  status: PostStatus
  authorId: number
  authorName: string
  authorAvatar: string
  tags: Tag[]
  /** 所属分类（单分类） */
  category?: string
  viewCount: number
  commentCount: number
  likeCount: number
  createdAt: string
  updatedAt: string
  /** 预计阅读时长（分钟） */
  readingMinutes?: number
}

/** 文章详情（含 Markdown 正文与 HTML 渲染结果） */
export interface PostDetail extends PostSummary {
  /** Markdown 原文 */
  content: string
  /** 后端渲染好的 HTML，若为空则前端自行渲染 content */
  contentHtml?: string
  /** 是否允许评论 */
  allowComment: boolean
  /** 是否置顶 */
  top: boolean
  /** 当前登录用户是否已点赞 */
  liked?: boolean
}

/** 文章列表查询参数 */
export interface PostQuery {
  page?: number
  pageSize?: number
  /** 标题/正文关键字搜索 */
  keyword?: string
  /** 按标签 id 过滤 */
  tagId?: number
  /** 按标签 slug 过滤 */
  tagSlug?: string
  /** 按分类过滤 */
  category?: string
  /** 按作者过滤 */
  authorId?: number
  status?: PostStatus
  /** 排序字段：createdAt | viewCount | commentCount */
  orderBy?: 'createdAt' | 'viewCount' | 'commentCount'
  /** 排序方向 */
  order?: 'asc' | 'desc'
}

/** 创建文章入参 */
export interface PostCreatePayload {
  title: string
  content: string
  summary?: string
  cover?: string
  status?: PostStatus
  /** 标签 id 集合，不存在时后端自动创建 */
  tagIds?: number[]
  category?: string
  allowComment?: boolean
  top?: boolean
}

/** 更新文章入参（字段均可选，仅传需要修改的字段） */
export interface PostUpdatePayload extends Partial<PostCreatePayload> {
  id: number
}

/** 分页结果 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** 统一 API 响应包装 */
export interface ApiResponse<T = unknown> {
  code: number
  message: string
  data: T
}

/** 标签树（含文章数统计） */
export interface TagWithCount extends Tag {
  postCount: number
}

/** 归档分组项（按月份聚合） */
export interface ArchiveItem {
  /** 形如 2026-12 */
  month: string
  count: number
  posts: PostSummary[]
}

export default {
  type: 'post'
} as const
