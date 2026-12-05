/**
 * 认证状态管理（Pinia Store）
 *
 * 职责：
 *  1. 维护登录态（token + 当前用户信息）
 *  2. 提供 login / logout / fetchProfile 等动作
 *  3. 将 token 持久化到 localStorage，刷新页面后自动恢复
 *  4. 内置 axios 实例，自动为请求附加 Authorization 头，401 时自动清理登录态
 *
 * 使用示例：
 *   const auth = useAuthStore()
 *   await auth.login({ username: 'admin', password: '123456' })
 */
import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import axios, {
  type AxiosInstance,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios'

/* ------------------------------------------------------------------ */
/* 类型定义                                                             */
/* ------------------------------------------------------------------ */

/** 当前登录用户信息，字段与后端 user 实体对应 */
export interface UserInfo {
  id: number
  username: string
  email: string
  nickname: string
  avatar: string
  role: string
  createdAt?: string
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

/** 登录接口返回结果 */
export interface LoginResult {
  token: string
  user: UserInfo
}

/** 后端统一响应包装（兼容裸对象返回） */
interface ApiEnvelope<T> {
  code?: number
  message?: string
  msg?: string
  data?: T
}

/* ------------------------------------------------------------------ */
/* 常量与本地存储 key                                                   */
/* ------------------------------------------------------------------ */

const TOKEN_KEY = 'ai-blog-v2:token'
const USER_KEY = 'ai-blog-v2:user'

/* ------------------------------------------------------------------ */
/* 内置 axios 实例                                                      */
/* ------------------------------------------------------------------ */

export const authHttp: AxiosInstance = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json',
  },
})

// 请求拦截：自动注入 token
authHttp.interceptors.request.use(
  (config: InternalAxiosRequestConfig) => {
    const token = window.localStorage.getItem(TOKEN_KEY)
    if (token) {
      config.headers.set('Authorization', `Bearer ${token}`)
    }
    return config
  },
  (error) => Promise.reject(error),
)

// 响应拦截：401 时清理本地登录态
authHttp.interceptors.response.use(
  (response: AxiosResponse) => response,
  (error) => {
    const status = error?.response?.status
    if (status === 401) {
      window.localStorage.removeItem(TOKEN_KEY)
      window.localStorage.removeItem(USER_KEY)
    }
    return Promise.reject(error)
  },
)

/**
 * 统一解包后端响应：
 *  - 若返回 { code, message, data } 包装体，则校验 code 并取出 data
 *  - 否则原样返回
 */
function unwrap<T>(payload: unknown): T {
  if (payload && typeof payload === 'object' && 'data' in (payload as Record<string, unknown>)) {
    const envelope = payload as ApiEnvelope<T>
    const code = envelope.code
    if (code !== undefined && code !== 0 && code !== 200) {
      throw new Error(envelope.message || envelope.msg || '请求失败')
    }
    return (envelope.data as T) ?? (undefined as unknown as T)
  }
  return payload as T
}

/** 从 axios 错误中提取可读的错误信息 */
function resolveErrorMessage(error: unknown, fallback = '操作失败，请稍后重试'): string {
  if (axios.isAxiosError(error)) {
    const data = error.response?.data as ApiEnvelope<unknown> | undefined
    const message = data?.message || data?.msg
    if (message) return message
    if (error.code === 'ECONNABORTED') return '请求超时，请检查网络'
    if (!error.response) return '无法连接服务器'
    return `请求失败（HTTP ${error.response.status}）`
  }
  if (error instanceof Error && error.message) return error.message
  return fallback
}

/* ------------------------------------------------------------------ */
/* Store                                                               */
/* ------------------------------------------------------------------ */

export const useAuthStore = defineStore('auth', () => {
  /* ---------------------------- state ---------------------------- */
  const token = ref<string>('')
  const user = ref<UserInfo | null>(null)
  /** 登录/拉取资料请求进行中 */
  const loading = ref<boolean>(false)
  /** 最近一次错误信息，供页面直接展示 */
  const errorMessage = ref<string>('')

  /* --------------------------- getters --------------------------- */
  const isLoggedIn = computed<boolean>(() => Boolean(token.value))
  const nickname = computed<string>(() => user.value?.nickname || user.value?.username || '')
  const isAdmin = computed<boolean>(() => user.value?.role === 'admin' || user.value?.role === 'owner')

  /* -------------------------- helpers ---------------------------- */

  function persistToken(value: string): void {
    token.value = value
    if (value) {
      window.localStorage.setItem(TOKEN_KEY, value)
    } else {
      window.localStorage.removeItem(TOKEN_KEY)
    }
  }

  function persistUser(value: UserInfo | null): void {
    user.value = value
    if (value) {
      window.localStorage.setItem(USER_KEY, JSON.stringify(value))
    } else {
      window.localStorage.removeItem(USER_KEY)
    }
  }

  /** 从 localStorage 恢复登录态（应用启动时调用一次） */
  function restore(): void {
    const rawToken = window.localStorage.getItem(TOKEN_KEY)
    const rawUser = window.localStorage.getItem(USER_KEY)
    if (rawToken) {
      token.value = rawToken
    }
    if (rawUser) {
      try {
        user.value = JSON.parse(rawUser) as UserInfo
      } catch {
        window.localStorage.removeItem(USER_KEY)
        user.value = null
      }
    }
  }

  function clearError(): void {
    errorMessage.value = ''
  }

  /* --------------------------- actions --------------------------- */

  /** 登录 */
  async function login(payload: LoginPayload): Promise<boolean> {
    loading.value = true
    clearError()
    try {
      const res = await authHttp.post<unknown>('/auth/login', payload)
      const result = unwrap<LoginResult>(res.data)
      if (!result || !result.token) {
        throw new Error('登录响应缺少 token')
      }
      persistToken(result.token)
      persistUser(result.user ?? null)
      return true
    } catch (error) {
      errorMessage.value = resolveErrorMessage(error, '登录失败')
      persistToken('')
      persistUser(null)
      return false
    } finally {
      loading.value = false
    }
  }

  /** 注册（后端未实现时也不影响页面运行） */
  async function register(payload: RegisterPayload): Promise<boolean> {
    loading.value = true
    clearError()
    try {
      await authHttp.post<unknown>('/auth/register', payload)
      return true
    } catch (error) {
      errorMessage.value = resolveErrorMessage(error, '注册失败')
      return false
    } finally {
      loading.value = false
    }
  }

  /** 拉取当前登录用户资料 */
  async function fetchProfile(): Promise<UserInfo | null> {
    if (!token.value) return null
    loading.value = true
    clearError()
    try {
      const res = await authHttp.get<unknown>('/auth/profile')
      const info = unwrap<UserInfo>(res.data)
      if (info) {
        persistUser(info)
      }
      return info
    } catch (error) {
      // token 失效则直接登出，避免页面停留在假登录态
      if (axios.isAxiosError(error) && error.response?.status === 401) {
        logout()
      } else {
        errorMessage.value = resolveErrorMessage(error, '获取用户信息失败')
      }
      return null
    } finally {
      loading.value = false
    }
  }

  /** 修改密码 */
  async function changePassword(oldPassword: string, newPassword: string): Promise<boolean> {
    loading.value = true
    clearError()
    try {
      await authHttp.post<unknown>('/auth/password', {
        old_password: oldPassword,
        new_password: newPassword,
      })
      return true
    } catch (error) {
      errorMessage.value = resolveErrorMessage(error, '修改密码失败')
      return false
    } finally {
      loading.value = false
    }
  }

  /** 登出：清空状态与本地存储 */
  function logout(): void {
    persistToken('')
    persistUser(null)
    errorMessage.value = ''
  }

  /** 初始化：恢复登录态并尝试刷新用户资料 */
  async function init(): Promise<void> {
    restore()
    if (token.value) {
      await fetchProfile()
    }
  }

  // 应用启动时自动恢复一次登录态
  restore()

  return {
    // state
    token,
    user,
    loading,
    errorMessage,
    // getters
    isLoggedIn,
    nickname,
    isAdmin,
    // actions
    login,
    register,
    fetchProfile,
    changePassword,
    logout,
    restore,
    init,
    clearError,
  }
})

export default useAuthStore
