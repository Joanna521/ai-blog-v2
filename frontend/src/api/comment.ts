import axios from 'axios'
import type { AxiosInstance } from 'axios'

/**
 * 评论相关接口封装
 * 后端路由约定：
 *   GET    /api/articles/{id}/comments   评论列表（树形）
 *   POST   /api/articles/{id}/comments   发表评论
 *   PUT    /api/comments/{id}            编辑评论
 *   DELETE /api/comments/{id}            删除评论
 */

/** 评论实体 */
export interface Comment {
  id: number
  article_id: number
  parent_id: number
  author_name: string
  author_email?: string
  content: string
  ip?: string
  created_at: string
  /** 子评论（树形结构时由后端返回） */
  children?: Comment[]
}

/** 发表评论入参 */
export interface CommentCreatePayload {
  article_id: number
  parent_id?: number
  author_name: string
  author_email?: string
  content: string
}

/** 编辑评论入参 */
export interface CommentUpdatePayload {
  content: string
}

/** 评论列表查询参数 */
export interface CommentListQuery {
  page?: number
  page_size?: number
  sort?: 'asc' | 'desc'
}

/** 评论列表返回结构 */
export interface CommentListResult {
  total: number
  page: number
  page_size: number
  list: Comment[]
}

const TOKEN_KEY = 'token'

const http: AxiosInstance = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: { 'Content-Type': 'application/json' },
})

// 请求拦截：自动携带登录令牌
http.interceptors.request.use((config) => {
  const token = localStorage.getItem(TOKEN_KEY)
  if (token) {
    config.headers.Authorization = 'Bearer ' + token
  }
  return config
})

// 响应拦截：统一解包 { code, message, data }
http.interceptors.response.use(
  (response) => {
    const body = response.data
    if (body && typeof body === 'object' && typeof body.code === 'number') {
      if (body.code !== 0) {
        return Promise.reject(new Error(body.message || '评论接口请求失败'))
      }
      return body.data
    }
    return body
  },
  (error) => {
    const status = error && error.response ? error.response.status : 0
    if (status === 401) {
      localStorage.removeItem(TOKEN_KEY)
    }
    let message = '网络异常，请稍后重试'
    if (error && error.response && error.response.data && error.response.data.message) {
      message = error.response.data.message
    } else if (error && error.message) {
      message = error.message
    }
    return Promise.reject(new Error(message))
  }
)

/** 拦截器已返回业务数据，这里仅做一次类型断言 */
async function unwrap<T>(promise: Promise<unknown>): Promise<T> {
  return (await promise) as T
}

/** 获取指定文章的评论列表（树形） */
export function fetchComments(articleId: number, query: CommentListQuery = {}) {
  return unwrap<CommentListResult>(
    http.get('/articles/' + articleId + '/comments', { params: query })
  )
}

/** 发表 / 回复评论 */
export function createComment(payload: CommentCreatePayload) {
  return unwrap<Comment>(
    http.post('/articles/' + payload.article_id + '/comments', payload)
  )
}

/** 编辑评论内容 */
export function updateComment(id: number, payload: CommentUpdatePayload) {
  return unwrap<Comment>(http.put('/comments/' + id, payload))
}

/** 删除评论 */
export function deleteComment(id: number) {
  return unwrap<boolean>(http.delete('/comments/' + id))
}

export default {
  fetchComments,
  createComment,
  updateComment,
  deleteComment,
}
