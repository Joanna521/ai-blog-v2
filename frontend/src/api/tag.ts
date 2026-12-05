/**
 * 标签（Tag）相关接口封装
 *
 * 后端路由约定：
 *   GET    /api/tags                 标签列表（支持 keyword / page / page_size）
 *   GET    /api/tags/hot             热门标签（按文章数倒序）
 *   GET    /api/tags/article/:id     某篇文章关联的标签
 *   GET    /api/tags/:id             标签详情
 *   POST   /api/tags                 新建标签
 *   PUT    /api/tags/:id             更新标签
 *   DELETE /api/tags/:id             删除标签
 *
 * 统一约定：后端返回 { code, message, data } 信封结构时自动解包 data，
 * 直接返回裸数据时也原样透出。
 */
import axios, { type AxiosInstance, type AxiosResponse, type AxiosRequestConfig } from 'axios'

/** 标签实体 */
export interface Tag {
  id: number
  name: string
  slug: string
  description?: string
  color?: string
  article_count?: number
  created_at?: string
  updated_at?: string
}

/** 新建 / 更新标签的提交体 */
export interface TagPayload {
  name: string
  slug?: string
  description?: string
  color?: string
}

/** 列表查询参数 */
export interface TagQuery {
  keyword?: string
  page?: number
  page_size?: number
}

/** 分页结果 */
export interface TagPage {
  list: Tag[]
  total: number
  page: number
  page_size: number
}

/** 后端统一响应信封 */
interface ApiEnvelope<T> {
  code?: number
  message?: string
  msg?: string
  data?: T
}

const http: AxiosInstance = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json;charset=utf-8',
  },
})

// ---- 请求拦截：自动携带登录态 ----
http.interceptors.request.use(
  (config) => {
    const token = localStorage.getItem('token')
    if (token) {
      config.headers.Authorization = 'Bearer ' + token
    }
    return config
  },
  (error) => Promise.reject(error),
)

// ---- 响应拦截：解包信封 + 统一错误 ----
http.interceptors.response.use(
  (response: AxiosResponse) => {
    const body = response.data
    if (body && typeof body === 'object' && !Array.isArray(body) && 'code' in body) {
      const env = body as ApiEnvelope<unknown>
      if (env.code !== undefined && env.code !== 0) {
        return Promise.reject(new Error(env.message || env.msg || '请求失败'))
      }
      return env.data
    }
    return body
  },
  (error) => {
    const status: number | undefined = error?.response?.status
    const serverMsg: string | undefined =
      error?.response?.data?.message || error?.response?.data?.msg
    if (status === 401) {
      localStorage.removeItem('token')
    }
    const message = serverMsg || error?.message || '网络异常，请稍后重试'
    return Promise.reject(new Error(message))
  },
)

/** 泛型请求包装：屏蔽 axios 默认返回类型，直接拿到业务数据 */
async function request<T>(config: AxiosRequestConfig): Promise<T> {
  const res = await http.request<T>(config)
  return res as unknown as T
}

/** 兜底把任意后端字段规整成 Tag，避免 undefined 导致页面渲染报错 */
function normalizeTag(raw: unknown): Tag {
  const item = (raw ?? {}) as Record<string, unknown>
  return {
    id: Number(item.id ?? 0),
    name: String(item.name ?? ''),
    slug: String(item.slug ?? item.name ?? ''),
    description: item.description ? String(item.description) : undefined,
    color: item.color ? String(item.color) : undefined,
    article_count: Number(item.article_count ?? item.articleCount ?? 0),
    created_at: item.created_at ? String(item.created_at) : undefined,
    updated_at: item.updated_at ? String(item.updated_at) : undefined,
  }
}

function normalizeTagList(raw: unknown): Tag[] {
  if (Array.isArray(raw)) {
    return raw.map(normalizeTag)
  }
  // 兼容后端返回 { list: [...] } 的情况
  const obj = (raw ?? {}) as Record<string, unknown>
  const list = obj.list ?? obj.items ?? obj.data
  return Array.isArray(list) ? list.map(normalizeTag) : []
}

/**
 * 标签列表
 * 始终返回 Tag[]，分页信息可通过 fetchTagPage 获取
 */
export async function listTags(params?: TagQuery): Promise<Tag[]> {
  const data = await request<unknown>({ url: '/tags', method: 'get', params })
  return normalizeTagList(data)
}

/** 标签分页列表 */
export async function fetchTagPage(params?: TagQuery): Promise<TagPage> {
  const page = params?.page ?? 1
  const pageSize = params?.page_size ?? 20
  const data = await request<unknown>({ url: '/tags', method: 'get', params })
  if (Array.isArray(data)) {
    return { list: data.map(normalizeTag), total: data.length, page, page_size: pageSize }
  }
  const obj = (data ?? {}) as Record<string, unknown>
  const rawList = obj.list ?? obj.items ?? obj.data
  const list = Array.isArray(rawList) ? rawList.map(normalizeTag) : []
  return {
    list,
    total: Number(obj.total ?? list.length),
    page: Number(obj.page ?? page),
    page_size: Number(obj.page_size ?? obj.pageSize ?? pageSize),
  }
}

/** 热门标签（侧边栏 / 首页展示用） */
export async function listHotTags(limit = 10): Promise<Tag[]> {
  const data = await request<unknown>({ url: '/tags/hot', method: 'get', params: { limit } })
  return normalizeTagList(data).slice(0, limit)
}

/** 某篇文章关联的标签（文章编辑页回填用） */
export async function listTagsByArticle(articleId: number): Promise<Tag[]> {
  const data = await request<unknown>({
    url: '/tags/article/' + articleId,
    method: 'get',
  })
  return normalizeTagList(data)
}

/** 标签详情 */
export async function getTag(id: number): Promise<Tag> {
  const data = await request<unknown>({ url: '/tags/' + id, method: 'get' })
  return normalizeTag(data)
}

/** 新建标签 */
export async function createTag(payload: TagPayload): Promise<Tag> {
  const data = await request<unknown>({ url: '/tags', method: 'post', data: payload })
  return normalizeTag(data)
}

/** 更新标签 */
export async function updateTag(id: number, payload: TagPayload): Promise<Tag> {
  const data = await request<unknown>({ url: '/tags/' + id, method: 'put', data: payload })
  return normalizeTag(data)
}

/** 删除标签 */
export async function deleteTag(id: number): Promise<void> {
  await request<unknown>({ url: '/tags/' + id, method: 'delete' })
}

export default {
  listTags,
  fetchTagPage,
  listHotTags,
  listTagsByArticle,
  getTag,
  createTag,
  updateTag,
  deleteTag,
}
