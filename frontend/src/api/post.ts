import axios, { AxiosError, type AxiosInstance, type AxiosRequestConfig, type AxiosResponse } from 'axios'

/**
 * 文章（Post）相关接口封装
 * 后端路由前缀：/api/posts
 */

export type PostStatus = 'draft' | 'published' | 'archived'

export type PostSortField = 'created_at' | 'updated_at' | 'published_at' | 'view_count'

export type PostSortOrder = 'asc' | 'desc'

export interface Post {
  id: number
  title: string
  slug: string
  /** Markdown 原文 */
  content: string
  /** 渲染后的 HTML（后端可选返回） */
  contentHtml?: string
  summary: string
  cover?: string
  author?: string
  status: PostStatus
  tags: string[]
  viewCount: number
  likeCount: number
  commentCount: number
  publishedAt?: string
  createdAt?: string
  updatedAt?: string
}

export interface PostPayload {
  title: string
  slug?: string
  content: string
  summary?: string
  cover?: string
  author?: string
  status?: PostStatus
  tags?: string[]
}

export interface PostListQuery {
  page?: number
  pageSize?: number
  keyword?: string
  status?: PostStatus | ''
  tag?: string
  author?: string
  sortBy?: PostSortField
  order?: PostSortOrder
}

export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
}

interface ApiEnvelope<T> {
  code?: number
  message?: string
  data?: T
}

const http: AxiosInstance = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json'
  }
})

http.interceptors.response.use(
  (response: AxiosResponse) => response,
  (error: AxiosError<ApiEnvelope<unknown>>) => {
    const backendMessage = error.response?.data?.message
    const message = backendMessage || error.message || '网络请求失败，请稍后重试'
    return Promise.reject(new Error(message))
  }
)

function unwrap<T>(payload: unknown): T {
  if (payload && typeof payload === 'object' && 'data' in (payload as Record<string, unknown>)) {
    const envelope = payload as ApiEnvelope<T>
    const code = envelope.code
    if (code !== undefined && code !== 0 && code !== 200) {
      throw new Error(envelope.message || '请求失败')
    }
    return (envelope.data as T) as T
  }
  return payload as T
}

async function request<T>(config: AxiosRequestConfig): Promise<T> {
  const response = await http.request<unknown>(config)
  return unwrap<T>(response.data)
}

function buildQuery(params: Record<string, unknown> = {}): Record<string, string> {
  const query: Record<string, string> = {}
  Object.keys(params).forEach((key) => {
    const value = params[key]
    if (value === undefined || value === null || value === '') {
      return
    }
    query[key] = String(value)
  })
  return query
}

function normalizePage<T>(raw: unknown, fallback: PostListQuery): PageResult<T> {
  const page = Number(fallback.page ?? 1) || 1
  const pageSize = Number(fallback.pageSize ?? 10) || 10

  if (Array.isArray(raw)) {
    return { list: raw as T[], total: (raw as T[]).length, page, pageSize }
  }

  if (raw && typeof raw === 'object') {
    const obj = raw as Record<string, unknown>
    const list = (obj.list ?? obj.items ?? obj.records ?? []) as T[]
    const total = Number(obj.total ?? obj.count ?? list.length) || list.length
    const respPage = Number(obj.page ?? obj.pageNum ?? page) || page
    const respSize = Number(obj.pageSize ?? obj.page_size ?? pageSize) || pageSize
    return { list, total, page: respPage, pageSize: respSize }
  }

  return { list: [], total: 0, page, pageSize }
}

/** 分页查询文章列表 */
export async function fetchPosts(query: PostListQuery = {}): Promise<PageResult<Post>> {
  const data = await request<unknown>({
    url: '/posts',
    method: 'get',
    params: buildQuery({
      page: query.page ?? 1,
      page_size: query.pageSize ?? 10,
      keyword: query.keyword,
      status: query.status,
      tag: query.tag,
      author: query.author,
      sort_by: query.sortBy,
      order: query.order
    })
  })
  return normalizePage<Post>(data, query)
}

/** 按 id 获取文章详情 */
export async function fetchPostById(id: number | string): Promise<Post> {
  return request<Post>({ url: `/posts/${id}`, method: 'get' })
}

/** 按 slug 获取文章详情 */
export async function fetchPostBySlug(slug: string): Promise<Post> {
  return request<Post>({ url: `/posts/slug/${encodeURIComponent(slug)}`, method: 'get' })
}

/** 新建文章 */
export async function createPost(payload: PostPayload): Promise<Post> {
  return request<Post>({ url: '/posts', method: 'post', data: payload })
}

/** 更新文章 */
export async function updatePost(id: number | string, payload: Partial<PostPayload>): Promise<Post> {
  return request<Post>({ url: `/posts/${id}`, method: 'put', data: payload })
}

/** 删除文章 */
export async function deletePost(id: number | string): Promise<void> {
  await request<unknown>({ url: `/posts/${id}`, method: 'delete' })
}

/** 修改文章状态（草稿 / 发布 / 归档） */
export async function updatePostStatus(id: number | string, status: PostStatus): Promise<Post> {
  return request<Post>({ url: `/posts/${id}/status`, method: 'patch', data: { status } })
}

/** 发布文章 */
export async function publishPost(id: number | string): Promise<Post> {
  return updatePostStatus(id, 'published')
}

/** 归档文章 */
export async function archivePost(id: number | string): Promise<Post> {
  return updatePostStatus(id, 'archived')
}

/** 点赞 */
export async function likePost(id: number | string): Promise<Post> {
  return request<Post>({ url: `/posts/${id}/like`, method: 'post' })
}

/** 浏览量 +1 */
export async function increaseView(id: number | string): Promise<void> {
  await request<unknown>({ url: `/posts/${id}/view`, method: 'post' })
}

/** 关键字搜索 */
export async function searchPosts(keyword: string, query: PostListQuery = {}): Promise<PageResult<Post>> {
  return fetchPosts({ ...query, keyword })
}

/** 按标签筛选 */
export async function fetchPostsByTag(tag: string, query: PostListQuery = {}): Promise<PageResult<Post>> {
  return fetchPosts({ ...query, tag })
}

/** 最新文章 */
export async function fetchRecentPosts(limit = 5): Promise<Post[]> {
  const page = await fetchPosts({ page: 1, pageSize: limit, status: 'published', sortBy: 'published_at', order: 'desc' })
  return page.list
}

export default {
  fetchPosts,
  fetchPostById,
  fetchPostBySlug,
  createPost,
  updatePost,
  deletePost,
  updatePostStatus,
  publishPost,
  archivePost,
  likePost,
  increaseView,
  searchPosts,
  fetchPostsByTag,
  fetchRecentPosts
}
