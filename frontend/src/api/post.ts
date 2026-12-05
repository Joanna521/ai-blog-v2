/**
 * 文章（Post）相关 API 封装
 *
 * 约定：
 * 1. 统一使用 /api 前缀，开发环境请在 vite.config.ts 中把 /api 代理到 http://localhost:8080
 * 2. 后端统一响应结构为 { code: number, message: string, data: T }，
 *    响应拦截器已自动解包，业务代码直接拿到 data
 * 3. token 存放在 localStorage('ai_blog_token')，请求头自动附加 Authorization: Bearer xxx
 * 4. 标签接口位于 src/api/tag.ts，登录接口位于 src/api/auth.ts
 */
import axios, {
  type AxiosInstance,
  type AxiosRequestConfig,
} from 'axios'

// ------------------------------------------------------------------ types

export type PostStatus = 'draft' | 'published'

export interface Tag {
  id: number
  name: string
  slug: string
  postCount?: number
}

export interface Post {
  id: number
  title: string
  slug: string
  summary: string
  content: string
  cover: string
  status: PostStatus
  authorId: number
  authorName: string
  viewCount: number
  commentCount: number
  tags: Tag[]
  createdAt: string
  updatedAt: string
}

export interface Comment {
  id: number
  postId: number
  parentId: number | null
  authorId: number
  authorName: string
  content: string
  children: Comment[]
  createdAt: string
}

export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
  totalPages: number
}

export interface PostListQuery {
  page?: number
  pageSize?: number
  keyword?: string
  tagId?: number
  tagSlug?: string
  status?: PostStatus
  sort?: 'latest' | 'hot'
}

export interface PostPayload {
  title: string
  slug?: string
  summary?: string
  content: string
  cover?: string
  status?: PostStatus
  tagIds?: number[]
}

export interface CommentPayload {
  content: string
  parentId?: number | null
}

export interface ApiEnvelope<T> {
  code: number
  message: string
  data: T
}

// ------------------------------------------------------------- token util

const TOKEN_KEY = 'ai_blog_token'

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) || ''
}

export function setToken(token: string): void {
  localStorage.setItem(TOKEN_KEY, token)
}

export function clearToken(): void {
  localStorage.removeItem(TOKEN_KEY)
}

// ----------------------------------------------------------------- client

export const http: AxiosInstance = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json',
  },
})

http.interceptors.request.use((config) => {
  const token = getToken()
  if (token) {
    config.headers.Authorization = 'Bearer ' + token
  }
  return config
})

http.interceptors.response.use(
  (response) => {
    const body = response.data as ApiEnvelope<unknown> | undefined
    if (body && typeof body === 'object' && typeof body.code === 'number') {
      if (body.code !== 0 && body.code !== 200) {
        return Promise.reject(new Error(body.message || '请求失败'))
      }
      return body.data
    }
    return response.data
  },
  (error) => {
    const status: number | undefined = error && error.response ? error.response.status : undefined
    const serverMsg: string | undefined =
      error && error.response && error.response.data ? error.response.data.message : undefined
    const message = serverMsg || (error && error.message) || '网络异常，请稍后重试'

    if (status === 401) {
      clearToken()
      if (typeof window !== 'undefined' && window.location.pathname !== '/login') {
        window.location.href = '/login'
      }
    }
    return Promise.reject(new Error(message))
  },
)

/** 统一请求方法：拦截器已完成解包，这里只做类型断言 */
async function request<T>(config: AxiosRequestConfig): Promise<T> {
  const res = await http.request<unknown>(config)
  return res as T
}

// ------------------------------------------------------------------- APIs

/** 分页获取文章列表 */
export function fetchPosts(query: PostListQuery = {}): Promise<PageResult<Post>> {
  return request<PageResult<Post>>({
    url: '/articles',
    method: 'get',
    params: {
      page: query.page ?? 1,
      pageSize: query.pageSize ?? 10,
      keyword: query.keyword || undefined,
      tagId: query.tagId ?? undefined,
      tagSlug: query.tagSlug || undefined,
      status: query.status ?? undefined,
      sort: query.sort ?? 'latest',
    },
  })
}

/** 获取文章详情（按 id） */
export function fetchPost(id: number | string): Promise<Post> {
  return request<Post>({
    url: '/articles/' + id,
    method: 'get',
  })
}

/** 获取文章详情（按 slug） */
export function fetchPostBySlug(slug: string): Promise<Post> {
  return request<Post>({
    url: '/articles/by-slug/' + encodeURIComponent(slug),
    method: 'get',
  })
}

/** 新建文章 */
export function createPost(payload: PostPayload): Promise<Post> {
  return request<Post>({
    url: '/articles',
    method: 'post',
    data: payload,
  })
}

/** 更新文章 */
export function updatePost(id: number, payload: PostPayload): Promise<Post> {
  return request<Post>({
    url: '/articles/' + id,
    method: 'put',
    data: payload,
  })
}

/** 删除文章 */
export function deletePost(id: number): Promise<boolean> {
  return request<boolean>({
    url: '/articles/' + id,
    method: 'delete',
  })
}

/** 发布 / 撤回文章 */
export function updatePostStatus(id: number, status: PostStatus): Promise<Post> {
  return request<Post>({
    url: '/articles/' + id + '/status',
    method: 'patch',
    data: { status },
  })
}

/** 获取某篇文章的评论列表（树形结构） */
export function fetchComments(postId: number): Promise<Comment[]> {
  return request<Comment[]>({
    url: '/articles/' + postId + '/comments',
    method: 'get',
  })
}

/** 发表评论 / 回复评论 */
export function createComment(postId: number, payload: CommentPayload): Promise<Comment> {
  return request<Comment>({
    url: '/articles/' + postId + '/comments',
    method: 'post',
    data: {
      content: payload.content,
      parentId: payload.parentId ?? null,
    },
  })
}

/** 删除评论 */
export function deleteComment(id: number): Promise<boolean> {
  return request<boolean>({
    url: '/comments/' + id,
    method: 'delete',
  })
}

/** 上传 Markdown 正文中引用的图片，返回可访问的 url */
export function uploadPostImage(file: File): Promise<{ url: string }> {
  const form = new FormData()
  form.append('file', file)
  return request<{ url: string }>({
    url: '/upload/image',
    method: 'post',
    data: form,
    headers: { 'Content-Type': 'multipart/form-data' },
  })
}

export default {
  fetchPosts,
  fetchPost,
  fetchPostBySlug,
  createPost,
  updatePost,
  deletePost,
  updatePostStatus,
  fetchComments,
  createComment,
  deleteComment,
  uploadPostImage,
  getToken,
  setToken,
  clearToken,
}
