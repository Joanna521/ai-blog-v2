import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import axios from 'axios'

/**
 * 用户状态仓库（Pinia）
 *
 * 职责：
 *  1. 维护登录态（token + 用户信息），并持久化到 localStorage
 *  2. 提供 login / register / logout / fetchProfile 等动作
 *  3. 提供 isLoggedIn / isAdmin / displayName 等派生状态供组件使用
 *
 * 后端约定接口（后续 handler 注册即可对接）：
 *  POST /api/auth/login     -> { token, user }
 *  POST /api/auth/register  -> { token, user }
 *  GET  /api/auth/me        -> { user }
 *  POST /api/auth/logout    -> {}
 */

/** 后端统一响应结构 */
export interface ApiResponse<T> {
  code: number
  message: string
  data: T
}

/** 登录用户信息 */
export interface User {
  id: number
  username: string
  email: string
  nickname: string
  avatar: string
  role: string
  bio: string
  created_at: string
}

export interface LoginPayload {
  username: string
  password: string
}

export interface RegisterPayload {
  username: string
  email: string
  password: string
}

export interface AuthResult {
  token: string
  user: User
}

const TOKEN_KEY = 'ai-blog-v2:token'
const USER_KEY = 'ai-blog-v2:user'

/** 内置 axios 实例，自动附加 Authorization 头 */
const http = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: { 'Content-Type': 'application/json' },
})

http.interceptors.request.use((config) => {
  const raw = localStorage.getItem(TOKEN_KEY)
  if (raw) {
    config.headers.Authorization = 'Bearer ' + raw
  }
  return config
})

http.interceptors.response.use(
  (response) => response,
  (error) => {
    // token 失效时清理本地缓存，避免带着脏 token 继续请求
    if (error && error.response && error.response.status === 401) {
      localStorage.removeItem(TOKEN_KEY)
      localStorage.removeItem(USER_KEY)
    }
    return Promise.reject(error)
  }
)

/** 兼容 { code, message, data } 与直接返回业务数据两种响应格式 */
function unwrap<T>(payload: any): T {
  if (payload && typeof payload === 'object' && payload.data !== undefined) {
    return payload.data as T
  }
  return payload as T
}

/** 把后端返回的任意用户结构规整成前端 User */
function normalizeUser(raw: any): User {
  const src = raw || {}
  const username = String(src.username ?? src.UserName ?? src.login ?? '')
  return {
    id: Number(src.id ?? src.ID ?? src.user_id ?? 0),
    username,
    email: String(src.email ?? src.Email ?? ''),
    nickname: String(src.nickname ?? src.Nickname ?? src.name ?? username),
    avatar: String(src.avatar ?? src.Avatar ?? ''),
    role: String(src.role ?? src.Role ?? 'author'),
    bio: String(src.bio ?? src.Bio ?? ''),
    created_at: String(src.created_at ?? src.CreatedAt ?? ''),
  }
}

function readUser(): User | null {
  const raw = localStorage.getItem(USER_KEY)
  if (!raw) return null
  try {
    return normalizeUser(JSON.parse(raw))
  } catch {
    localStorage.removeItem(USER_KEY)
    return null
  }
}

/** 统一错误文案提取 */
function readErrorMessage(error: unknown, fallback: string): string {
  if (axios.isAxiosError(error)) {
    const status = error.response ? error.response.status : 0
    const data: any = error.response ? error.response.data : null
    if (data && typeof data === 'object') {
      const msg = data.message || data.error || data.msg
      if (typeof msg === 'string' && msg.length > 0) return msg
    }
    if (status === 401) return '用户名或密码错误'
    if (status === 400) return '请求参数有误'
    if (status === 409) return '用户名或邮箱已被占用'
    if (status === 403) return '没有操作权限'
    if (status === 0) return '无法连接服务器，请稍后重试'
    return '请求失败（HTTP ' + status + '）'
  }
  if (error instanceof Error && error.message.length > 0) return error.message
  return fallback
}

export const useUserStore = defineStore('user', () => {
  const token = ref<string>(localStorage.getItem(TOKEN_KEY) || '')
  const user = ref<User | null>(readUser())
  const loading = ref(false)

  const isLoggedIn = computed(() => token.value.length > 0 && user.value !== null)
  const isAdmin = computed(() => !!user.value && user.value.role === 'admin')
  const displayName = computed(
    () => (user.value && (user.value.nickname || user.value.username)) || '游客'
  )
  const avatar = computed(() => (user.value && user.value.avatar) || '')
  const userId = computed(() => (user.value ? user.value.id : 0))

  function persist(nextToken: string, nextUser: User | null) {
    token.value = nextToken
    user.value = nextUser
    if (nextToken) localStorage.setItem(TOKEN_KEY, nextToken)
    if (nextUser) localStorage.setItem(USER_KEY, JSON.stringify(nextUser))
  }

  function reset() {
    token.value = ''
    user.value = null
    localStorage.removeItem(TOKEN_KEY)
    localStorage.removeItem(USER_KEY)
  }

  /** 从登录/注册响应中解析 token 与用户信息 */
  function applyAuth(raw: any) {
    const payload = unwrap<any>(raw) || {}
    const rawToken = payload.token ?? payload.access_token ?? payload.accessToken ?? ''
    const rawUser = payload.user ?? payload.profile ?? payload
    persist(String(rawToken), normalizeUser(rawUser))
  }

  async function login(payload: LoginPayload): Promise<User> {
    loading.value = true
    try {
      const res = await http.post('/auth/login', payload)
      applyAuth(res.data)
      if (!token.value) {
        throw new Error('登录失败：服务端未返回 token')
      }
      return user.value as User
    } catch (error) {
      throw new Error(readErrorMessage(error, '登录失败'))
    } finally {
      loading.value = false
    }
  }

  async function register(payload: RegisterPayload): Promise<User> {
    loading.value = true
    try {
      const res = await http.post('/auth/register', payload)
      applyAuth(res.data)
      return user.value as User
    } catch (error) {
      throw new Error(readErrorMessage(error, '注册失败'))
    } finally {
      loading.value = false
    }
  }

  async function fetchProfile(): Promise<User | null> {
    if (!token.value) return null
    loading.value = true
    try {
      const res = await http.get('/auth/me')
      const next = normalizeUser(unwrap<any>(res.data))
      persist(token.value, next)
      return next
    } catch (error) {
      throw new Error(readErrorMessage(error, '获取用户信息失败'))
    } finally {
      loading.value = false
    }
  }

  async function logout(): Promise<void> {
    if (token.value) {
      try {
        await http.post('/auth/logout')
      } catch {
        // 登出接口异常不影响本地状态清理
      }
    }
    reset()
  }

  /** 局部更新用户信息（如修改昵称、头像后同步） */
  function updateProfile(patch: Partial<User>) {
    if (!user.value) return
    const next: User = { ...user.value, ...patch }
    user.value = next
    localStorage.setItem(USER_KEY, JSON.stringify(next))
  }

  return {
    token,
    user,
    loading,
    isLoggedIn,
    isAdmin,
    displayName,
    avatar,
    userId,
    login,
    register,
    fetchProfile,
    logout,
    updateProfile,
    reset,
  }
})
