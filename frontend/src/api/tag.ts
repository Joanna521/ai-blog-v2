import request from '../utils/request'

/**
 * 标签相关接口封装
 * 对应后端路由：/api/tags、/api/tags/{id}、/api/tags/{id}/articles
 * 依赖 frontend/src/utils/request.ts（axios 实例，baseURL = '/api'）
 */

/** 标签实体，与后端 model.Tag 对应 */
export interface Tag {
  id: number
  name: string
  slug: string
  description?: string
  article_count?: number
  created_at?: string
  updated_at?: string
}

/** 创建 / 更新标签的入参 */
export interface TagPayload {
  name: string
  slug?: string
  description?: string
}

/** 标签列表查询参数 */
export interface TagListQuery {
  keyword?: string
  page?: number
  page_size?: number
}

/** 分页返回结构 */
export interface PageResult<T> {
  list: T[]
  total: number
}

/** 标签下的文章摘要（字段与 api/article.ts 中的 Article 保持一致） */
export interface TagArticleBrief {
  id: number
  title: string
  summary?: string
  cover?: string
  view_count?: number
  created_at?: string
}

/**
 * 统一解包：兼容三种返回形态
 * 1. axios 原始响应 { data: ... }
 * 2. 后端包装 { code, message, data }
 * 3. 拦截器已解包后的业务数据本身
 */
function unwrap<T>(payload: unknown): T {
  if (!payload || typeof payload !== 'object') {
    return payload as T
  }
  const obj = payload as Record<string, unknown>
  if ('code' in obj) {
    const code = Number(obj.code)
    if (code !== 0 && code !== 200) {
      const msg = typeof obj.message === 'string' && obj.message ? obj.message : '请求失败'
      throw new Error(msg)
    }
    return obj.data as T
  }
  if ('data' in obj && !Array.isArray(obj.data)) {
    return obj.data as T
  }
  return payload as T
}

/** 把后端可能返回的数组或分页对象统一成 PageResult */
function toPageResult<T>(data: T[] | PageResult<T> | null | undefined): PageResult<T> {
  if (!data) {
    return { list: [], total: 0 }
  }
  if (Array.isArray(data)) {
    return { list: data, total: data.length }
  }
  const list = Array.isArray(data.list) ? data.list : []
  return { list, total: typeof data.total === 'number' ? data.total : list.length }
}

/** GET /api/tags  获取标签列表（支持关键词与分页） */
export async function fetchTags(query: TagListQuery = {}): Promise<PageResult<Tag>> {
  const res = await request.get('/tags', { params: query })
  return toPageResult<Tag>(unwrap<Tag[] | PageResult<Tag>>(res))
}

/** GET /api/tags/{id}  获取单个标签详情 */
export async function fetchTagById(id: number): Promise<Tag> {
  const res = await request.get(`/tags/${id}`)
  return unwrap<Tag>(res)
}

/** GET /api/tags/slug/:slug  按 slug 获取标签（用于标签详情页） */
export async function fetchTagBySlug(slug: string): Promise<Tag> {
  const res = await request.get(`/tags/slug/${encodeURIComponent(slug)}`)
  return unwrap<Tag>(res)
}

/** GET /api/tags/{id}/articles  获取某个标签下的文章 */
export async function fetchTagArticles(
  id: number,
  query: { page?: number; page_size?: number } = {},
): Promise<PageResult<TagArticleBrief>> {
  const res = await request.get(`/tags/${id}/articles`, { params: query })
  return toPageResult<TagArticleBrief>(
    unwrap<TagArticleBrief[] | PageResult<TagArticleBrief>>(res),
  )
}

/** POST /api/tags  新建标签（需登录） */
export async function createTag(payload: TagPayload): Promise<Tag> {
  const res = await request.post('/tags', payload)
  return unwrap<Tag>(res)
}

/** PUT /api/tags/{id}  更新标签（需登录） */
export async function updateTag(id: number, payload: TagPayload): Promise<Tag> {
  const res = await request.put(`/tags/${id}`, payload)
  return unwrap<Tag>(res)
}

/** DELETE /api/tags/{id}  删除标签（需登录） */
export async function deleteTag(id: number): Promise<void> {
  await request.delete(`/tags/${id}`)
}

/** 便捷方法：生成标签的 slug，前端新建表单可预填 */
export function buildTagSlug(name: string): string {
  return name
    .trim()
    .toLowerCase()
    .replace(/\s+/g, '-')
    .replace(/[^\w\u4e00-\u9fa5-]/g, '')
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '')
}

export default {
  fetchTags,
  fetchTagById,
  fetchTagBySlug,
  fetchTagArticles,
  createTag,
  updateTag,
  deleteTag,
  buildTagSlug,
}
