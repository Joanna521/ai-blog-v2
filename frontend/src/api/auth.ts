/**
 * 认证模块 API（登录 / 注册 / 当前用户 / 登出）
 *
 * 设计说明：
 * 1. 所有请求统一走 /api 前缀（开发期由 Vite proxy 转发，生产期由 Go 后端直接托管）。
 * 2. 响应拦截器自动解包后端统一结构 { code, message, data }：
 *    - code === 0 或 200 时，直接返回 data；
 *    - 其余情况抛出 BizError，业务层只需 try/catch。
 * 3. token 保存在 localStorage，请求头以 Authorization: Bearer <token> 发送；
 *    收到 401 时自动清理本地登录态并跳转登录页。
 * 4. 本文件自包含，不依赖其它尚未生成的模块，可独立编译。
 */
import axios from 'axios'
import type { AxiosInstance } from 'axios'

/* ------------------------------------------------------------------ */
/* 类型定义                                                            */
/* ------------------------------------------------------------------ */

/** 后端统一响应结构 */
export interface ApiResponse<T> {
  code: number
  message: string
  data: T
}

/** 登录用户信息 */
export interface AuthUser {
  id: number
  username: string
  email: string
  nickname?: string
  avatar?: string
  role?: string
  created_at?: string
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
  email?: string
  nickname?: string
}

/** 登录 / 注册返回结果 */
export interface LoginResult {
  token: string
  user: AuthUser
}

/** 业务异常（含后端返回的业务码或 HTTP 状态码） */
export class BizError extends Error {
  public code: number

  constructor(message: string, code = -1) {
    super(message)
    this.name = 'BizError'
    this.code = code
  }
}

/* ------------------------------------------------------------------ */
/* 本地登录态存储                                                      */
/* ------------------------------------------------------------------ */

const TOKEN_KEY = 'ai-blog-v2:token'
const USER_KEY = 'ai-blog-v2:user'

export function getToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

export function setToken(token: string): void {
  try {
    localStorage.setItem(TOKEN_KEY, token)
  } catch {
    /* 隐私模式下 localStorage 不可用，忽略 */
  }
}

export function getStoredUser(): AuthUser | null {
  try {
    const raw = localStorage.getItem(USER_KEY)
    return raw ? (JSON.parse(raw) as AuthUser) : null
  } catch {
    return null
  }
}

export function setStoredUser(user: AuthUser): void {
  try {
    localStorage.setItem(USER_KEY, JSON.stringify(user))
  } catch {
    /* ignore */
  }
}

export function clearAuth(): void {
  try {
    localStorage.removeItem(TOKEN_KEY)
    localStorage.removeItem(USER_KEY)
  } catch {
    /* ignore */
  }
}

export function isAuthenticated(): boolean {
  return getToken().length > 0
}

/* ------------------------------------------------------------------ */
/* axios 实例与拦截器                                                  */
/* ------------------------------------------------------------------ */

export const http: AxiosInstance = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json;charset=utf-8'
  }
})

http.interceptors.request.use((config) => {
  const token = getToken()
  if (token && config.headers) {
    config.headers.Authorization = 'Bearer ' + token
  }
  return config
})

function isApiResponse(body: unknown): body is ApiResponse<unknown> {
  return (
    !!body &&
    typeof body === 'object' &&
    'code' in (body as Record<string, unknown>)
  )
}

http.interceptors.response.use(
  (response) => {
    const body = response.data
    if (isApiResponse(body)) {
      if (body.code === 0 || body.code === 200) {
        return body.data
      }
      throw new BizError(body.message || '请求失败', body.code)
    }
    return body
  },
  (error) => {
    if (error && error.response) {
      const status: number = error.response.status
      const body = error.response.data
      const message = isApiResponse(body) ? body.message : ''

      if (status === 401) {
        clearAuth()
        if (
          typeof window !== 'undefined' &&
          !window.location.pathname.startsWith('/login')
        ) {
          window.location.href = '/login'
        }
        throw new BizError(message || '登录状态已失效，请重新登录', status)
      }

      throw new BizError(message || '请求失败（HTTP ' + status + '）', status)
    }

    throw new BizError((error && error.message) || '网络异常，请稍后重试', -1)
  }
)

/* 解包后的请求助手：拦截器已返回 data，这里做一次类型断言 */
async function post<T>(url: string, data?: unknown): Promise<T> {
  return (await http.post(url, data)) as unknown as T
}

async function get<T>(url: string): Promise<T> {
  return (await http.get(url)) as unknown as T
}

/* ------------------------------------------------------------------ */
/* 对外 API                                                            */
/* ------------------------------------------------------------------ */

/** 账号密码登录，成功后自动写入 token 与用户信息 */
export async function login(payload: LoginPayload): Promise<LoginResult> {
  const result = await post<LoginResult>('/auth/login', payload)
  if (result && result.token) {
    setToken(result.token)
    if (result.user) {
      setStoredUser(result.user)
    }
  }
  return result
}

/** 注册；若后端注册后直接下发 token，则同样写入登录态 */
export async function register(
  payload: RegisterPayload
): Promise<LoginResult | null> {
  const result = await post<LoginResult | null>('/auth/register', payload)
  if (result && result.token) {
    setToken(result.token)
    if (result.user) {
      setStoredUser(result.user)
    }
  }
  return result
}

/** 获取当前登录用户（需携带 token） */
export async function getCurrentUser(): Promise<AuthUser> {
  const user = await get<AuthUser>('/auth/profile')
  if (user) {
    setStoredUser(user)
  }
  return user
}

/** 登出：通知服务端并清理本地登录态 */
export async function logout(): Promise<void> {
  try {
    await post<unknown>('/auth/logout')
  } catch {
    /* 服务端异常不影响本地清理 */
  }
  clearAuth()
}

export default {
  http,
  login,
  register,
  logout,
  getCurrentUser,
  getToken,
  setToken,
  getStoredUser,
  setStoredUser,
  clearAuth,
  isAuthenticated,
  BizError
}
