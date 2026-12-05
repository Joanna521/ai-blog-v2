/**
 * 文章（Post）相关类型定义
 * 字段命名与后端 backend/internal/handler、backend/internal/service 返回的 JSON 保持一致
 * 时间字段统一使用后端返回的 RFC3339 字符串
 */

/** 文章发布状态：草稿 / 已发布 / 已归档 */
export type PostStatus = 'draft' | 'published' | 'archived'

/** 文章列表排序字段 */
export type PostSortField =
  | 'created_at'
  | 'updated_at'
  | 'published_at'
  | 'view_count'
  | 'like_count'
  | 'comment_count'

/** 排序方向 */
export type SortOrder = 'asc' | 'desc'

/** 标签 */
export interface Tag {
  id: number
  name: string
  slug: string
  color?: string
  postCount?: number
  createdAt?: string
  updatedAt?: string
}

/** 分类 */
export interface Category {
  id: number
  name: string
  slug: string
  description?: string
  postCount?: number
  createdAt?: string
  updatedAt?: string
}

/** 文章详情：包含 Markdown 原文与渲染后的 HTML */
export interface Post {
  id: number
  title: string
  slug: string
  summary: string
  /** Markdown 原文 */
  content: string
  /** 后端渲染好的 HTML，前端可直接 v-html */
  contentHtml: string
  /** 封面图地址，可能为空字符串 */
  cover: string
  authorId: number
  authorName: string
  authorAvatar?: string
  categoryId: number
  categoryName?: string
  tags: Tag[]
  status: PostStatus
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
  /** 发布时间，未发布为 null */
  publishedAt: string | null
  createdAt: string
  updatedAt: string
}

/** 列表项：不含 Markdown 正文，减少传输体积 */
export type PostListItem = Omit<Post, 'content' | 'contentHtml'>

/** 创建文章入参 */
export interface PostCreateInput {
  title: string
  /** 不传时由后端根据标题生成 */
  slug?: string
  summary?: string
  /** Markdown 原文 */
  content: string
  cover?: string
  categoryId?: number
  /** 标签名，不存在的标签由后端自动创建 */
  tagNames?: string[]
  status?: PostStatus
  isTop?: boolean
  allowComment?: boolean
  publishedAt?: string | null
}

/** 更新文章入参：id 必填，其余字段按需局部更新 */
export type PostUpdateInput = Partial<PostCreateInput> & { id: number }

/** 文章列表查询条件 */
export interface PostQuery {
  page: number
  pageSize: number
  /** 标题 / 摘要 / 正文 模糊搜索 */
  keyword?: string
  status?: PostStatus | ''
  categoryId?: number
  tagId?: number
  authorId?: number
  sortField?: PostSortField
  sortOrder?: SortOrder
  /** 发布时间范围，格式 YYYY-MM-DD */
  startDate?: string
  endDate?: string
}

/** 通用分页结构 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** 文章列表返回结构 */
export type PostListResult = PageResult<PostListItem>

/** 后端统一响应包装 */
export interface ApiResponse<T> {
  code: number
  message: string
  data: T
}

/** 文章统计数据 */
export interface PostStats {
  totalPosts: number
  publishedPosts: number
  draftPosts: number
  totalViews: number
  totalLikes: number
  totalComments: number
  totalWords: number
}

/** 编辑器表单状态 */
export interface PostEditorState {
  /** null 表示新建 */
  id: number | null
  title: string
  slug: string
  summary: string
  content: string
  cover: string
  categoryId: number | null
  tagNames: string[]
  status: PostStatus
  isTop: boolean
  allowComment: boolean
}

/** 新建文章时的空表单 */
export const EMPTY_POST_EDITOR: PostEditorState = {
  id: null,
  title: '',
  slug: '',
  summary: '',
  content: '',
  cover: '',
  categoryId: null,
  tagNames: [],
  status: 'draft',
  isTop: false,
  allowComment: true
}

/** 状态展示文案映射 */
export const POST_STATUS_LABEL: Record<PostStatus, string> = {
  draft: '草稿',
  published: '已发布',
  archived: '已归档'
}

/** 状态对应的 Element Plus / 自定义标签类型 */
export const POST_STATUS_TAG_TYPE: Record<PostStatus, 'info' | 'success' | 'warning'> = {
  draft: 'info',
  published: 'success',
  archived: 'warning'
}

/** 默认查询条件 */
export const DEFAULT_POST_QUERY: PostQuery = {
  page: 1,
  pageSize: 10,
  keyword: '',
  status: '',
  sortField: 'published_at',
  sortOrder: 'desc'
}

/** 判断是否为已发布文章 */
export function isPublished(post: Pick<Post, 'status'>): boolean {
  return post.status === 'published'
}

/** 由文章详情构造编辑器表单状态 */
export function toPostEditorState(post: Post): PostEditorState {
  return {
    id: post.id,
    title: post.title,
    slug: post.slug,
    summary: post.summary,
    content: post.content,
    cover: post.cover,
    categoryId: post.categoryId > 0 ? post.categoryId : null,
    tagNames: (post.tags || []).map(function (tag) {
      return tag.name
    }),
    status: post.status,
    isTop: post.isTop,
    allowComment: post.allowComment
  }
}
