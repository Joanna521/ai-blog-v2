/**
 * 文章（Post）相关的类型定义
 *
 * 说明：
 * - content 字段保存 Markdown 原文，contentHtml 保存后端渲染后的 HTML
 * - 所有时间字段统一使用后端返回的 ISO 8601 字符串
 */

/** 文章发布状态 */
export type PostStatus = 'draft' | 'published' | 'archived'

/** 文章排序方式 */
export type PostSortBy = 'created_at' | 'updated_at' | 'published_at' | 'view_count' | 'like_count'

/** 排序方向 */
export type SortOrder = 'asc' | 'desc'

/** 文章作者（列表/详情中携带的简要信息） */
export interface PostAuthor {
  id: number
  name: string
  avatar?: string
}

/** 文章标签 */
export interface PostTag {
  id: number
  name: string
  slug: string
  color?: string
}

/** 文章分类 */
export interface PostCategory {
  id: number
  name: string
  slug: string
}

/** 文章实体 */
export interface Post {
  id: number
  title: string
  slug: string
  /** 摘要，为空时由前端从 Markdown 正文截取 */
  summary: string
  /** Markdown 原文 */
  content: string
  /** 渲染后的 HTML（后端生成，可能为空字符串） */
  contentHtml: string
  status: PostStatus
  /** 封面图地址 */
  cover?: string
  authorId?: number
  author?: PostAuthor
  categoryId?: number
  category?: PostCategory
  tags?: PostTag[]
  /** 是否置顶 */
  isTop: boolean
  /** 是否允许评论 */
  allowComment: boolean
  viewCount: number
  likeCount: number
  commentCount: number
  /** 正文字数 */
  wordCount: number
  /** 预计阅读时长（分钟） */
  readingMinutes: number
  /** 发布时间，草稿为空 */
  publishedAt?: string
  createdAt: string
  updatedAt: string
}

/** 新建文章请求体 */
export interface PostCreateRequest {
  title: string
  slug?: string
  summary?: string
  content: string
  status?: PostStatus
  cover?: string
  categoryId?: number
  tagNames?: string[]
  tagIds?: number[]
  isTop?: boolean
  allowComment?: boolean
}

/** 更新文章请求体（字段均可选，按需提交） */
export interface PostUpdateRequest {
  id: number
  title?: string
  slug?: string
  summary?: string
  content?: string
  status?: PostStatus
  cover?: string
  categoryId?: number
  tagNames?: string[]
  tagIds?: number[]
  isTop?: boolean
  allowComment?: boolean
}

/** 文章列表查询参数 */
export interface PostListQuery {
  page: number
  pageSize: number
  keyword?: string
  status?: PostStatus
  categoryId?: number
  tagId?: number
  authorId?: number
  sortBy?: PostSortBy
  sortOrder?: SortOrder
  /** 起始时间（含），ISO 字符串 */
  startDate?: string
  /** 结束时间（含），ISO 字符串 */
  endDate?: string
}

/** 通用分页结果 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** 文章列表响应 */
export type PostListResponse = PageResult<Post>

/** 列表项（不含正文，减小传输体积） */
export interface PostListItem {
  id: number
  title: string
  slug: string
  summary: string
  cover?: string
  status: PostStatus
  author?: PostAuthor
  tags?: PostTag[]
  isTop: boolean
  viewCount: number
  likeCount: number
  commentCount: number
  wordCount: number
  readingMinutes: number
  publishedAt?: string
  createdAt: string
  updatedAt: string
}

/** 文章列表响应（精简版） */
export type PostListItemListResponse = PageResult<PostListItem>

/** 文章详情响应 */
export interface PostDetailResponse {
  post: Post
  /** 相邻文章导航 */
  prev?: PostBrief
  next?: PostBrief
  /** 相关推荐 */
  related?: PostBrief[]
}

/** 文章简要信息（用于导航/推荐位） */
export interface PostBrief {
  id: number
  title: string
  slug: string
  cover?: string
  publishedAt?: string
}

/** 文章统计信息 */
export interface PostStats {
  total: number
  draft: number
  published: number
  archived: number
  totalWords: number
  totalViews: number
  totalLikes: number
}

/** 编辑器表单数据 */
export interface PostFormData {
  id?: number
  title: string
  slug: string
  summary: string
  content: string
  status: PostStatus
  cover: string
  categoryId?: number
  tagNames: string[]
  isTop: boolean
  allowComment: boolean
}

/** 创建空表单的默认值 */
export const emptyPostFormData = (): PostFormData => ({
  title: '',
  slug: '',
  summary: '',
  content: '',
  status: 'draft',
  cover: '',
  categoryId: undefined,
  tagNames: [],
  isTop: false,
  allowComment: true,
})

/** 状态展示文案 */
export const postStatusOptions: Array<{ label: string; value: PostStatus }> = [
  { label: '草稿', value: 'draft' },
  { label: '已发布', value: 'published' },
  { label: '已归档', value: 'archived' },
]

/** 排序选项 */
export const postSortOptions: Array<{ label: string; value: PostSortBy }> = [
  { label: '最近更新', value: 'updated_at' },
  { label: '最近发布', value: 'published_at' },
  { label: '最新创建', value: 'created_at' },
  { label: '最多浏览', value: 'view_count' },
  { label: '最多点赞', value: 'like_count' },
]

/** 默认查询参数 */
export const defaultPostListQuery = (): PostListQuery => ({
  page: 1,
  pageSize: 10,
  sortBy: 'created_at',
  sortOrder: 'desc',
})
