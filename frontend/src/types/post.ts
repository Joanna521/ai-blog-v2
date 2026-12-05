/**
 * ai-blog-v2 前端类型定义：文章 / 标签 / 评论
 *
 * 约定：
 * 1. 所有时间字段统一使用后端返回的 ISO8601 字符串（如 "2026-12-05T22:16:58+08:00"）。
 * 2. 所有接口返回统一走 ApiResponse<T> 包装。
 * 3. 列表接口统一走 PageResult<T> 包装。
 */

/** 通用 API 响应包装 */
export interface ApiResponse<T> {
  code: number
  message: string
  data: T
}

/** 通用分页结果 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
}

/** 用户简要信息（文章作者、评论作者共用） */
export interface UserBrief {
  id: number
  username: string
  nickname?: string
  avatar?: string
}

/** 标签 */
export interface Tag {
  id: number
  name: string
  slug?: string
  color?: string
  description?: string
  postCount?: number
  createdAt?: string
}

/** 评论（支持一级嵌套回复） */
export interface Comment {
  id: number
  postId: number
  parentId?: number | null
  authorId?: number | null
  authorName: string
  authorAvatar?: string
  content: string
  createdAt: string
  children?: Comment[]
}

/** 文章状态：草稿 / 已发布 / 已归档 */
export type PostStatus = 'draft' | 'published' | 'archived'

/** 文章排序方式 */
export type PostSort = 'latest' | 'hot' | 'views'

/** 文章列表项（不含正文，字段精简） */
export interface PostSummary {
  id: number
  title: string
  summary: string
  cover?: string
  status: PostStatus
  viewCount: number
  commentCount: number
  likeCount?: number
  wordCount?: number
  tags?: Tag[]
  author?: UserBrief
  createdAt: string
  updatedAt?: string
  publishedAt?: string
}

/** 文章正文目录树节点 */
export interface TocItem {
  id: string
  title: string
  level: number
  children: TocItem[]
}

/** 文章详情（含 Markdown 正文与渲染后的 HTML） */
export interface PostDetail extends PostSummary {
  content: string
  contentHtml?: string
  toc?: TocItem[]
  readingMinutes?: number
}

/** 新建文章入参 */
export interface PostCreatePayload {
  title: string
  content: string
  summary?: string
  cover?: string
  status?: PostStatus
  tagIds?: number[]
  tags?: string[]
  publishedAt?: string
}

/** 更新文章入参 */
export type PostUpdatePayload = Partial<PostCreatePayload> & {
  id: number
}

/** 文章列表查询参数 */
export interface PostQuery {
  page?: number
  pageSize?: number
  keyword?: string
  tagId?: number
  tagSlug?: string
  status?: PostStatus
  sort?: PostSort
  authorId?: number
}

/** 评论列表查询参数 */
export interface CommentQuery {
  postId: number
  page?: number
  pageSize?: number
}

/** 发表评论入参 */
export interface CommentCreatePayload {
  postId: number
  content: string
  parentId?: number | null
  nickname?: string
  email?: string
}

/** 标签查询参数 */
export interface TagQuery {
  keyword?: string
  limit?: number
}

/** 标签树节点（含子标签） */
export interface TagTreeNode extends Tag {
  children?: TagTreeNode[]
}

/** 文章列表分页结果 */
export type PostListResult = PageResult<PostSummary>

/** 评论分页结果 */
export type CommentListResult = PageResult<Comment>

/** 标签列表结果（后端可能返回数组或分页结构） */
export type TagListResult = Tag[] | PageResult<Tag>

/** 文章状态展示文案映射 */
export const POST_STATUS_TEXT: Record<PostStatus, string> = {
  draft: '草稿',
  published: '已发布',
  archived: '已归档',
}

/** 文章排序展示文案映射 */
export const POST_SORT_TEXT: Record<PostSort, string> = {
  latest: '最新发布',
  hot: '最多评论',
  views: '最多浏览',
}

/** 类型守卫：判断是否为分页结构 */
export function isPageResult<T>(value: unknown): value is PageResult<T> {
  if (typeof value !== 'object' || value === null) {
    return false
  }
  const candidate = value as Record<string, unknown>
  return Array.isArray(candidate.list) && typeof candidate.total === 'number'
}

/** 类型守卫：判断是否为文章详情 */
export function isPostDetail(value: unknown): value is PostDetail {
  if (typeof value !== 'object' || value === null) {
    return false
  }
  return typeof (value as Record<string, unknown>).content === 'string'
}

export default {
  POST_STATUS_TEXT,
  POST_SORT_TEXT,
  isPageResult,
  isPostDetail,
}
