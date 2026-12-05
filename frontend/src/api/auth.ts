/**
 * 认证模块 API 封装（登录 / 注册 / 登出 / 当前用户 / 修改资料）
 *
 * 说明：
 * 1. 本文件自带一个 axios 实例 authHttp，若后续新增 frontend/src/api/request.ts，
 *    可把这里的实例与拦截器迁移过去，本文件改为复用共享实例。
 * 2. 所有请求以 /api 为前缀，与 Go 后端 http.ServeMux 注册的路由保持一致。
 * 3. token 存放在 localStorage，请求头使用 Authorization: Bearer <token>。
 * 4. 兼容后端两种返回格式：裸数据 或 { code, message, data } 统一信封。
 */
import axios from 'axios'
import type { AxiosError, AxiosInstance } from 'axios'

/** 后端统一响应信封（可选） */
export interface ApiEnvelope<T> {
  code: number
  message: string
  data: T
}

/** 用户实体 */
export interface User {
  id: number
  username: string
  email: string
  nickname?: string
  avatar?: string
  created_at?: string
}

/** 登录入参 */
export interface LoginPayload {
  username: string
  password: string
  remember?: boolean
}

/** 注册入参 */
export interface RegisterPayload {
  username: string
  password: string
  email?: string
  nickname?: string
}

/** 认证结果 */
export interface AuthResult {
  token: string
  expires_at?: string
  user: User
}

/** 修改资料入参 */
export interface ProfilePayload {
  nickname?: string
  email?: string
  avatar?: string
}

/** 修改密码入参 */
export interface PasswordPayload {
  old_password: string
  new_password: string
}

export const TOKEN_STORAGE_KEY = 'ai-blog-v2:token'
export const USER_STORAGE_KEY = 'ai-blog-v2:user'

/** 认证专用 axios 实例 */
export const authHttp: AxiosInstance = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json'
  }
})

/** 请求拦截：自动注入 token */
authHttp.interceptors.request.use(
  (config) => {
    const token = getToken()
    if (token && config.headers) {
      config.headers.Authorization = 'Bearer ' + token
    }
    return config
  },
  (error) => Promise.reject(error)
)

/** 响应拦截：401 自动清理登录态并跳转登录页 */
authHttp.interceptors.response.use(
  (response) => response,
  (error: AxiosError<ApiEnvelope<unknown>>) => {
    const status = error.response ? error.response.status : 0
    if (status === 401) {
      clearAuth()
      if (typeof window !== 'undefined') {
        const path = window.location.pathname + window.location.search
        if (!window.location.pathname.startsWith('/login')) {
          window.location.assign('/login?redirect=' + encodeURIComponent(path))
        }
      }
    }
    return Promise.reject(error)
  }
)

/**
 * 解包响应：兼容 { code, message, data } 与裸数据两种格式。
 */
export function unwrap<T>(payload: unknown): T {
  if (payload && typeof payload === 'object' && 'data' in payload) {
    const envelope = payload as ApiEnvelope<T>
    if (envelope.code !== undefined && envelope.code !== 0 && envelope.code !== 200) {
      throw new Error(envelope.message || '请求失败')
    }
    return envelope.data
  }
  return payload as T
}

/** 统一错误文案提取 */
export function getErrorMessage(error: unknown): string {
  if (axios.isAxiosError(error)) {
    const body = error.response ? (error.response.data as ApiEnvelope<unknown> | undefined) : undefined
    if (body && body.message) {
      return body.message
    }
    if (error.response) {
      return '请求失败（HTTP ' + error.response.status + '）'
    }
    if (error.code === 'ECONNABORTED') {
      return '请求超时，请稍后重试'
    }
    return '网络异常，请检查服务是否已启动'
  }
  if (error instanceof Error) {
    return error.message
  }
  return '未知错误'
}

/** 读取本地 token */
export function getToken(): string | null {
  if (typeof window === 'undefined') {
    return null
  }
  try {
    const value = window.localStorage.getItem(TOKEN_STORAGE_KEY)
    return value && value.length > 0 ? value : null
  } catch {
    return null
  }
}

/** 读取本地缓存的用户信息 */
export function getStoredUser(): User | null {
  if (typeof window === 'undefined') {
    return null
  }
  try {
    const raw = window.localStorage.getItem(USER_STORAGE_KEY)
    if (!raw) {
      return null
    }
    return JSON.parse(raw) as User
  } catch {
    return null
  }
}

/** 写入登录态 */
export function setAuth(token: string, user?: User | null): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    window.localStorage.setItem(TOKEN_STORAGE_KEY, token)
    if (user) {
      window.localStorage.setItem(USER_STORAGE_KEY, JSON.stringify(user))
    }
  } catch (e) {
    console.warn('[auth] 写入 localStorage 失败', e)
  }
}

/** 清除登录态 */
export function clearAuth(): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    window.localStorage.removeItem(TOKEN_STORAGE_KEY)
    window.localStorage.removeItem(USER_STORAGE_KEY)
  } catch (e) {
    console.warn('[auth] 清除 localStorage 失败', e)
  }
}

/** 是否已登录 */
export function isAuthenticated(): boolean {
  return getToken() !== null
}

/** 当前用户（优先本地缓存） */
export function getCurrentUser(): User | null {
  return getStoredUser()
}

/** 登录 */
export async function login(payload: LoginPayload): Promise<AuthResult> {
  const res = await authHttp.post('/auth/login', payload)
  const data = unwrap<AuthResult>(res.data)
  if (data && data.token) {
    setAuth(data.token, data.user)
  }
  return data
}

/** 注册 */
export async function register(payload: RegisterPayload): Promise<AuthResult> {
  const res = await authHttp.post('/auth/register', payload)
  const data = unwrap<AuthResult>(res.data)
  if (data && data.token) {
    setAuth(data.token, data.user)
  }
  return data
}

/** 登出：调用后端接口失败也不阻塞本地清理 */
export async function logout(): Promise<void> {
  try {
    await authHttp.post('/auth/logout')
  } catch {
    // 忽略登出接口异常，本地状态仍需清理
  } finally {
    clearAuth()
  }
}

/** 获取当前登录用户（服务端校验 token） */
export async function fetchCurrentUser(): Promise<User> {
  const res = await authHttp.get('/auth/me')
  const user = unwrap<User>(res.data)
  if (user) {
    setAuth(getToken() || '', user)
  }
  return user
}

/** 更新个人资料 */
export async function updateProfile(payload: ProfilePayload): Promise<User> {
  const res = await authHttp.patch('/auth/profile', payload)
  const user = unwrap<User>(res.data)
  if (user) {
    setAuth(getToken() || '', user)
  }
  return user
}

/** 修改密码 */
export async function changePassword(payload: PasswordPayload): Promise<void> {
  await authHttp.post('/auth/change-password', payload)
}

export default {
  authHttp,
  login,
  register,
  logout,
  fetchCurrentUser,
  updateProfile,
  changePassword,
  getToken,
  setAuth,
  clearAuth,
  isAuthenticated,
  getCurrentUser,
  getErrorMessage
}
