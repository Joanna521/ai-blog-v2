/**
 * request.ts —— 全局 HTTP 请求封装（axios）
 *
 * 约定：
 *  1. 后端所有接口以 /api 前缀暴露，开发环境通过 vite server.proxy 转发到 http://localhost:8080
 *  2. 后端统一响应结构：{ code: 0, message: 'ok', data: {} }
 *     code === 0 或 code === 200 视为成功，其余一律抛出 ApiError
 *  3. token 保存在 localStorage，请求头以 'Authorization: Bearer <token>' 发送
 *  4. 收到 401 自动清理登录态并跳转登录页，可通过 onUnauthorized 覆盖默认行为
 *
 * 使用示例：
 *   import { get, post } from '@/utils/request'
 *   const article = await get<Article>('/articles/1')
 *   await post<LoginResult>('/auth/login', { username, password })
 */

import axios from 'axios'
import type {
  AxiosError,
  AxiosInstance,
  AxiosRequestConfig,
  AxiosResponse,
  InternalAxiosRequestConfig
} from 'axios'

/* ----------------------------- 类型定义 ----------------------------- */

/** 后端统一响应结构 */
export interface ApiResult<T = unknown> {
  code: number
  message: string
  data: T
}

/** 分页响应结构 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  page_size: number
}

/** 业务 / 网络错误 */
export class ApiError extends Error {
  /** 业务码；网络层错误时为负数 */
  public readonly code: number
  /** HTTP 状态码，0 表示未拿到响应 */
  public readonly status: number
  /** 原始响应体 */
  public readonly payload: unknown

  constructor(message: string, code: number, status: number, payload: unknown = null) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
    this.payload = payload
  }
}

/* ----------------------------- 登录态存储 ----------------------------- */

export const TOKEN_KEY = 'ai-blog-v2:token'
export const USER_KEY = 'ai-blog-v2:user'

export function getToken(): string {
  try {
    return window.localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

export function setToken(token: string): void {
  try {
    window.localStorage.setItem(TOKEN_KEY, token)
  } catch {
    /* ignore quota / privacy mode */
  }
}

export function clearToken(): void {
  try {
    window.localStorage.removeItem(TOKEN_KEY)
    window.localStorage.removeItem(USER_KEY)
  } catch {
    /* ignore */
  }
}

/* ----------------------------- 401 处理钩子 ----------------------------- */

export type UnauthorizedHandler = () => void

let unauthorizedHandler: UnauthorizedHandler | null = null

/** 注册自定义的未授权处理逻辑（例如跳转路由、弹出登录框） */
export function onUnauthorized(fn: UnauthorizedHandler): void {
  unauthorizedHandler = fn
}

function redirectToLogin(): void {
  clearToken()
  if (typeof window === 'undefined') return
  if (window.location.pathname.indexOf('/login') === 0) return
  if (typeof unauthorizedHandler === 'function') {
    unauthorizedHandler()
    return
  }
  const current = window.location.pathname + window.location.search
  window.location.href = '/login?redirect=' + encodeURIComponent(current)
}

/* ----------------------------- axios 实例 ----------------------------- */

const envAny = import.meta as unknown as { env?: Record<string, string | undefined> }
const apiBaseURL: string = (envAny.env && envAny.env.VITE_API_BASE_URL) || '/api'

const service: AxiosInstance = axios.create({
  baseURL: apiBaseURL,
  timeout: 15000,
  withCredentials: false,
  headers: {
    'Content-Type': 'application/json;charset=utf-8'
  }
})

/** 暴露原始实例，便于特殊场景追加拦截器 */
export function getAxiosInstance(): AxiosInstance {
  return service
}

/* ----------------------------- 请求拦截器 ----------------------------- */

service.interceptors.request.use(
  (config: InternalAxiosRequestConfig) => {
    const token = getToken()
    if (token && config.headers) {
      config.headers.set('Authorization', 'Bearer ' + token)
    }
    // GET 请求追加时间戳，规避代理/浏览器缓存
    if (config.method && config.method.toUpperCase() === 'GET') {
      config.params = Object.assign({}, config.params || {}, { _t: Date.now() })
    }
    return config
  },
  (error: AxiosError) => Promise.reject(new ApiError('请求发送失败', -1, 0, error))
)

/* ----------------------------- 响应拦截器 ----------------------------- */

function httpMessage(status: number): string {
  switch (status) {
    case 400:
      return '请求参数有误'
    case 401:
      return '登录状态已失效，请重新登录'
    case 403:
      return '没有权限执行该操作'
    case 404:
      return '请求的资源不存在'
    case 405:
      return '请求方法不被允许'
    case 413:
      return '上传内容过大'
    case 429:
      return '操作过于频繁，请稍后再试'
    case 500:
      return '服务器开小差了，请稍后再试'
    case 502:
    case 503:
    case 504:
      return '服务暂时不可用'
    default:
      return '请求失败（HTTP ' + status + '）'
  }
}

function isApiResult(raw: unknown): raw is ApiResult {
  return (
    raw !== null &&
    typeof raw === 'object' &&
    typeof (raw as ApiResult).code === 'number' &&
    'message' in (raw as Record<string, unknown>)
  )
}

service.interceptors.response.use(
  (response: AxiosResponse) => {
    const raw = response.data

    // 非标准结构（文件流、纯文本等）原样返回
    if (!isApiResult(raw)) {
      return raw as unknown
    }

    const body = raw as ApiResult

    if (body.code === 0 || body.code === 200) {
      return body.data as unknown
    }

    if (body.code === 401) {
      redirectToLogin()
    }

    return Promise.reject(
      new ApiError(body.message || httpMessage(response.status || 500), body.code, response.status || 0, body)
    )
  },
  (error: AxiosError<ApiResult>) => {
    if (error.response) {
      const status = error.response.status
      const body = error.response.data
      const serverMsg = isApiResult(body) ? body.message : ''
      const message = serverMsg || httpMessage(status)

      if (status === 401) {
        redirectToLogin()
      }
      return Promise.reject(new ApiError(message, status, status, body || null))
    }

    if (error.code === 'ECONNABORTED' || /timeout/i.test(error.message || '')) {
      return Promise.reject(new ApiError('请求超时，请稍后重试', -2, 0, error))
    }

    return Promise.reject(new ApiError('网络异常，请检查网络连接', -3, 0, error))
  }
)

/* ----------------------------- 请求方法封装 ----------------------------- */

/** 通用请求：返回值已被拦截器解包为 data 字段 */
export function request<T = unknown>(config: AxiosRequestConfig): Promise<T> {
  return service.request(config) as unknown as Promise<T>
}

export function get<T = unknown>(
  url: string,
  params?: Record<string, unknown>,
  config?: AxiosRequestConfig
): Promise<T> {
  return request<T>(Object.assign({}, config, { url, method: 'GET', params }))
}

export function post<T = unknown>(
  url: string,
  data?: unknown,
  config?: AxiosRequestConfig
): Promise<T> {
  return request<T>(Object.assign({}, config, { url, method: 'POST', data }))
}

export function put<T = unknown>(
  url: string,
  data?: unknown,
  config?: AxiosRequestConfig
): Promise<T> {
  return request<T>(Object.assign({}, config, { url, method: 'PUT', data }))
}

export function patch<T = unknown>(
  url: string,
  data?: unknown,
  config?: AxiosRequestConfig
): Promise<T> {
  return request<T>(Object.assign({}, config, { url, method: 'PATCH', data }))
}

export function del<T = unknown>(
  url: string,
  params?: Record<string, unknown>,
  config?: AxiosRequestConfig
): Promise<T> {
  return request<T>(Object.assign({}, config, { url, method: 'DELETE', params }))
}

/** 文件上传（multipart/form-data） */
export function upload<T = unknown>(url: string, formData: FormData): Promise<T> {
  return request<T>({
    url,
    method: 'POST',
    data: formData,
    headers: { 'Content-Type': 'multipart/form-data' },
    timeout: 60000
  })
}

export default service
