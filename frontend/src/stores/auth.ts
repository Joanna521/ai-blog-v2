import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import axios, { type AxiosInstance } from 'axios'

/** 用户信息 */
export interface UserInfo {
  id: number
  username: string
  email: string
  avatar?: string
  bio?: string
  role?: string
  createdAt?: string
}

/** 登录参数 */
export interface LoginPayload {
  username: string
  password: string
}

/** 注册参数 */
export interface RegisterPayload {
  username: string
  email: string
  password: string
}

/** 登录 / 注册接口返回 */
export interface AuthResult {
  token: string
  user: UserInfo
}

const TOKEN_KEY = 'ai_blog_v2_token'
const USER_KEY = 'ai_blog_v2_user'

const env = ((import.meta as any).env || {}) as Record<string, string | undefined>

/** 独立的 axios 实例，自动携带 token */
const http: AxiosInstance = axios.create({
  baseURL: env.VITE_API_BASE || '/api',
  timeout: 15000,
  headers: { 'Content-Type': 'application/json' },
})

http.interceptors.request.use((config) => {
  const tk = localStorage.getItem(TOKEN_KEY)
  if (tk && config.headers) {
    config.headers.Authorization = 'Bearer ' + tk
  }
  return config
})

/** 统一解包后端响应：兼容 { code, data, message } 与裸数据两种格式 */
function unwrap<T>(payload: any): T {
  if (payload && typeof payload === 'object' && 'code' in payload) {
    const code = Number(payload.code)
    if (code !== 0 && code !== 200) {
      throw new Error(payload.message || '请求失败')
    }
    return payload.data as T
  }
  return payload as T
}

/** 把后端返回的用户对象归一化成前端结构（兼容 snake_case） */
function normalizeUser(raw: any): UserInfo {
  return {
    id: Number(raw?.id ?? 0),
    username: String(raw?.username ?? ''),
    email: String(raw?.email ?? ''),
    avatar: raw?.avatar ? String(raw.avatar) : '',
    bio: raw?.bio ? String(raw.bio) : '',
    role: raw?.role ? String(raw.role) : 'user',
    createdAt: raw?.created_at ? String(raw.created_at) : undefined,
  }
}

function readErrorMessage(err: unknown): string {
  if (axios.isAxiosError(err)) {
    const data: any = err.response?.data
    if (data && typeof data === 'object' && data.message) return String(data.message)
    if (err.response) return '请求失败（HTTP ' + err.response.status + '）'
    return '网络异常，请稍后重试'
  }
  if (err instanceof Error) return err.message
  return '未知错误'
}

export const useAuthStore = defineStore('auth', () => {
  const token = ref<string>(localStorage.getItem(TOKEN_KEY) || '')
  const user = ref<UserInfo | null>(null)
  const loading = ref(false)
  const error = ref<string>('')

  const isLoggedIn = computed(() => !!token.value)
  const isAdmin = computed(() => user.value?.role === 'admin' || user.value?.role === 'owner')
  const displayName = computed(() => user.value?.username || '未登录')
  const avatar = computed(() => user.value?.avatar || '')

  function persist(): void {
    if (token.value) {
      localStorage.setItem(TOKEN_KEY, token.value)
    } else {
      localStorage.removeItem(TOKEN_KEY)
    }
    if (user.value) {
      localStorage.setItem(USER_KEY, JSON.stringify(user.value))
    } else {
      localStorage.removeItem(USER_KEY)
    }
  }

  /** 从 localStorage 恢复登录态（store 创建时自动执行一次） */
  function restore(): void {
    token.value = localStorage.getItem(TOKEN_KEY) || ''
    const raw = localStorage.getItem(USER_KEY)
    if (raw) {
      try {
        user.value = JSON.parse(raw) as UserInfo
      } catch {
        user.value = null
      }
    } else {
      user.value = null
    }
  }

  function setAuth(result: AuthResult): void {
    token.value = result.token || ''
    user.value = result.user || null
    persist()
  }

  function clearAuth(): void {
    token.value = ''
    user.value = null
    error.value = ''
    persist()
  }

  /** 登录 */
  async function login(payload: LoginPayload): Promise<boolean> {
    loading.value = true
    error.value = ''
    try {
      const res = await http.post('/auth/login', payload)
      const data = unwrap<any>(res.data) || {}
      const nextToken = String(data.token || data.access_token || '')
      const rawUser = data.user || data.profile || data
      setAuth({ token: nextToken, user: normalizeUser(rawUser) })
      return true
    } catch (e) {
      error.value = readErrorMessage(e)
      return false
    } finally {
      loading.value = false
    }
  }

  /** 注册（若后端未直接下发 token，则注册成功后自动登录一次） */
  async function register(payload: RegisterPayload): Promise<boolean> {
    loading.value = true
    error.value = ''
    try {
      const res = await http.post('/auth/register', payload)
      const data = unwrap<any>(res.data) || {}
      const nextToken = String(data.token || data.access_token || '')
      if (nextToken) {
        const rawUser = data.user || data.profile || data
        setAuth({ token: nextToken, user: normalizeUser(rawUser) })
      } else {
        await login({ username: payload.username, password: payload.password })
      }
      return true
    } catch (e) {
      error.value = readErrorMessage(e)
      return false
    } finally {
      loading.value = false
    }
  }

  /** 拉取当前登录用户资料 */
  async function fetchProfile(): Promise<UserInfo | null> {
    if (!token.value) return null
    loading.value = true
    error.value = ''
    try {
      const res = await http.get('/auth/profile')
      const data = unwrap<any>(res.data) || {}
      user.value = normalizeUser(data.user || data)
      persist()
      return user.value
    } catch (e) {
      error.value = readErrorMessage(e)
      return null
    } finally {
      loading.value = false
    }
  }

  /** 退出登录 */
  async function logout(): Promise<void> {
    if (token.value) {
      try {
        await http.post('/auth/logout')
      } catch {
        // 忽略登出接口异常，本地状态照常清理
      }
    }
    clearAuth()
  }

  restore()

  return {
    token,
    user,
    loading,
    error,
    isLoggedIn,
    isAdmin,
    displayName,
    avatar,
    setAuth,
    clearAuth,
    restore,
    login,
    register,
    logout,
    fetchProfile,
  }
})

export default useAuthStore
