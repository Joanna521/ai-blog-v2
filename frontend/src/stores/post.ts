/**
 * 文章（Post）模块 Store
 *
 * 统一管理：
 *  - 文章列表（分页 / 关键字搜索 / 标签筛选 / 排序）
 *  - 文章详情与增删改
 *  - 标签列表
 *  - 文章评论（列表 / 发布 / 删除）
 *
 * 说明：后端统一响应结构约定为 { code, message, data }，
 * 若后端直接返回裸数据，request() 也会自动兼容。
 */
import { defineStore } from 'pinia'
import axios from 'axios'
import type { AxiosInstance, AxiosRequestConfig } from 'axios'

/* ------------------------------------------------------------------ */
/* 类型定义                                                            */
/* ------------------------------------------------------------------ */

/** 后端统一响应包装 */
export interface ApiResponse<T> {
  code: number
  message: string
  data: T
}

/** 标签 */
export interface Tag {
  id: number
  name: string
  slug?: string
  color?: string
  article_count?: number
}

/** 评论 */
export interface Comment {
  id: number
  article_id: number
  parent_id?: number
  author: string
  avatar?: string
  content: string
  created_at?: string
  children?: Comment[]
}

/** 文章 */
export interface Article {
  id: number
  title: string
  summary?: string
  content?: string
  cover?: string
  author?: string
  status?: string
  view_count?: number
  comment_count?: number
  tags?: Tag[]
  created_at?: string
  updated_at?: string
}

/** 列表查询参数 */
export interface ArticleQuery {
  page?: number
  page_size?: number
  keyword?: string
  tag_id?: number
  tag?: string
  sort?: string
}

/** 分页结果 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  page_size: number
}

/** 文章创建 / 更新载荷 */
export interface ArticlePayload {
  id?: number
  title: string
  summary?: string
  content: string
  cover?: string
  status?: string
  tag_ids?: number[]
}

/** 评论提交载荷 */
export interface CommentPayload {
  author?: string
  content: string
  parent_id?: number
}

/* ------------------------------------------------------------------ */
/* HTTP 客户端                                                         */
/* ------------------------------------------------------------------ */

const http: AxiosInstance = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json'
  }
})

// 请求拦截：自动附带登录 token（由 auth store 写入 localStorage）
http.interceptors.request.use((config) => {
  const token = localStorage.getItem('token')
  if (token) {
    config.headers = config.headers ?? {}
    config.headers.Authorization = 'Bearer ' + token
  }
  return config
})

// 响应拦截：统一记录错误日志，业务错误交给 request() 处理
http.interceptors.response.use(
  (response) => response,
  (error) => {
    if (error && error.response) {
      const status = error.response.status
      if (status === 401) {
        localStorage.removeItem('token')
      }
      console.error('[post store] request error:', status, error.response.data)
    }
    return Promise.reject(error)
  }
)

/** 统一请求：自动拆包 ApiResponse，异常统一抛出 Error */
async function request<T>(config: AxiosRequestConfig): Promise<T> {
  const resp = await http.request<unknown>(config)
  const body = resp.data
  if (body && typeof body === 'object' && 'code' in (body as Record<string, unknown>)) {
    const envelope = body as ApiResponse<T>
    if (envelope.code !== 0 && envelope.code !== 200) {
      throw new Error(envelope.message || '请求失败')
    }
    return envelope.data
  }
  return body as T
}

/** 兼容多种后端分页结构（list / items / records / 纯数组） */
function normalizePage<T>(raw: unknown, fallback: ArticleQuery): PageResult<T> {
  const page = fallback.page ?? 1
  const pageSize = fallback.page_size ?? 10

  if (!raw) {
    return { list: [], total: 0, page, page_size: pageSize }
  }

  if (Array.isArray(raw)) {
    const arr = raw as T[]
    return { list: arr, total: arr.length, page, page_size: pageSize }
  }

  const obj = raw as Record<string, unknown>
  const rawList = obj.list ?? obj.items ?? obj.records ?? obj.data ?? []
  const list = Array.isArray(rawList) ? (rawList as T[]) : []
  const total = Number(obj.total ?? obj.count ?? list.length) || 0

  return {
    list,
    total,
    page: Number(obj.page ?? page) || page,
    page_size: Number(obj.page_size ?? obj.pageSize ?? pageSize) || pageSize
  }
}

/* ------------------------------------------------------------------ */
/* Store                                                              */
/* ------------------------------------------------------------------ */

export const usePostStore = defineStore('post', {
  state: () => ({
    // 列表相关
    list: [] as Article[],
    total: 0,
    page: 1,
    pageSize: 10,
    keyword: '',
    activeTagId: 0,
    activeTag: '',
    sort: 'latest',

    // 详情 / 标签 / 评论
    current: null as Article | null,
    tags: [] as Tag[],
    comments: [] as Comment[],

    // 加载状态
    listLoading: false,
    detailLoading: false,
    tagsLoading: false,
    commentsLoading: false,
    saving: false,

    // 错误信息
    error: null as string | null
  }),

  getters: {
    /** 总页数 */
    totalPages: (state): number => {
      const size = state.pageSize > 0 ? state.pageSize : 10
      return Math.max(1, Math.ceil(state.total / size))
    },

    /** 列表是否为空（且不在加载中） */
    isEmpty: (state): boolean => !state.listLoading && state.list.length === 0,

    /** 是否有下一页 */
    hasMore: (state): boolean => state.list.length < state.total,

    /** 标签 id -> 标签 映射，便于列表页渲染标签名 */
    tagMap: (state): Record<number, Tag> => {
      const map: Record<number, Tag> = {}
      state.tags.forEach((tag) => {
        map[tag.id] = tag
      })
      return map
    },

    /** 当前文章标题 */
    currentTitle: (state): string => state.current?.title ?? ''
  },

  actions: {
    /* ---------------- 基础工具 ---------------- */

    setError(err: unknown): void {
      this.error = err instanceof Error ? err.message : String(err)
    },

    clearError(): void {
      this.error = null
    },

    /* ---------------- 文章列表 ---------------- */

    async fetchArticles(query?: ArticleQuery): Promise<PageResult<Article>> {
      this.listLoading = true
      this.error = null

      const q: ArticleQuery = {
        page: query?.page ?? this.page,
        page_size: query?.page_size ?? this.pageSize,
        keyword: query?.keyword ?? this.keyword,
        tag_id: query?.tag_id ?? this.activeTagId,
        tag: query?.tag ?? this.activeTag,
        sort: query?.sort ?? this.sort
      }

      try {
        const raw = await request<unknown>({
          url: '/articles',
          method: 'get',
          params: {
            page: q.page,
            page_size: q.page_size,
            keyword: q.keyword || undefined,
            tag_id: q.tag_id || undefined,
            tag: q.tag || undefined,
            sort: q.sort || undefined
          }
        })

        const result = normalizePage<Article>(raw, q)

        this.list = result.list
        this.total = result.total
        this.page = result.page
        this.pageSize = result.page_size

        if (query?.keyword !== undefined) this.keyword = query.keyword
        if (query?.tag_id !== undefined) this.activeTagId = query.tag_id
        if (query?.tag !== undefined) this.activeTag = query.tag
        if (query?.sort !== undefined) this.sort = query.sort

        return result
      } catch (err) {
        this.list = []
        this.total = 0
        this.setError(err)
        return { list: [], total: 0, page: this.page, page_size: this.pageSize }
      } finally {
        this.listLoading = false
      }
    },

    async refreshList(): Promise<PageResult<Article>> {
      return this.fetchArticles({ page: this.page })
    },

    setKeyword(keyword: string): Promise<PageResult<Article>> {
      this.keyword = keyword
      return this.fetchArticles({ page: 1, keyword })
    },

    setTag(tagId: number, tagName?: string): Promise<PageResult<Article>> {
      this.activeTagId = tagId
      this.activeTag = tagName ?? ''
      return this.fetchArticles({ page: 1, tag_id: tagId, tag: tagName ?? '' })
    },

    setSort(sort: string): Promise<PageResult<Article>> {
      this.sort = sort
      return this.fetchArticles({ page: 1, sort })
    },

    setPage(page: number): Promise<PageResult<Article>> {
      return this.fetchArticles({ page })
    },

    resetQuery(): Promise<PageResult<Article>> {
      this.keyword = ''
      this.activeTagId = 0
      this.activeTag = ''
      this.sort = 'latest'
      this.page = 1
      this.pageSize = 10
      return this.fetchArticles({ page: 1, page_size: 10, keyword: '', tag_id: 0, tag: '', sort: 'latest' })
    },

    /* ---------------- 文章详情 / 增删改 ---------------- */

    async fetchArticle(id: number): Promise<Article | null> {
      this.detailLoading = true
      this.error = null
      try {
        const data = await request<Article>({ url: '/articles/' + id, method: 'get' })
        this.current = data ?? null
        return this.current
      } catch (err) {
        this.current = null
        this.setError(err)
        return null
      } finally {
        this.detailLoading = false
      }
    },

    clearCurrent(): void {
      this.current = null
      this.comments = []
    },

    async createArticle(payload: ArticlePayload): Promise<Article | null> {
      this.saving = true
      this.error = null
      try {
        const data = await request<Article>({ url: '/articles', method: 'post', data: payload })
        await this.fetchArticles({ page: 1 })
        return data ?? null
      } catch (err) {
        this.setError(err)
        return null
      } finally {
        this.saving = false
      }
    },

    async updateArticle(payload: ArticlePayload): Promise<Article | null> {
      const id = payload.id ?? this.current?.id
      if (!id) {
        this.setError('缺少文章 id，无法更新')
        return null
      }
      this.saving = true
      this.error = null
      try {
        const data = await request<Article>({ url: '/articles/' + id, method: 'put', data: payload })
        this.current = data ?? this.current
        await this.fetchArticles({ page: this.page })
        return data ?? null
      } catch (err) {
        this.setError(err)
        return null
      } finally {
        this.saving = false
      }
    },

    async deleteArticle(id: number): Promise<boolean> {
      this.saving = true
      this.error = null
      try {
        await request<unknown>({ url: '/articles/' + id, method: 'delete' })
        if (this.current && this.current.id === id) {
          this.current = null
        }
        await this.fetchArticles({ page: this.page })
        return true
      } catch (err) {
        this.setError(err)
        return false
      } finally {
        this.saving = false
      }
    },

    /* ---------------- 标签 ---------------- */

    async fetchTags(): Promise<Tag[]> {
      this.tagsLoading = true
      this.error = null
      try {
        const raw = await request<unknown>({ url: '/tags', method: 'get' })
        const result = normalizePage<Tag>(raw, { page: 1, page_size: 1000 })
        this.tags = result.list
        return this.tags
      } catch (err) {
        this.tags = []
        this.setError(err)
        return []
      } finally {
        this.tagsLoading = false
      }
    },

    /* ---------------- 评论 ---------------- */

    async fetchComments(articleId: number): Promise<Comment[]> {
      this.commentsLoading = true
      this.error = null
      try {
        const raw = await request<unknown>({ url: '/articles/' + articleId + '/comments', method: 'get' })
        const result = normalizePage<Comment>(raw, { page: 1, page_size: 1000 })
        this.comments = result.list
        return this.comments
      } catch (err) {
        this.comments = []
        this.setError(err)
        return []
      } finally {
        this.commentsLoading = false
      }
    },

    async addComment(articleId: number, payload: CommentPayload): Promise<Comment | null> {
      this.error = null
      try {
        const data = await request<Comment>({
          url: '/articles/' + articleId + '/comments',
          method: 'post',
          data: payload
        })
        await this.fetchComments(articleId)
        if (this.current && this.current.id === articleId) {
          this.current.comment_count = (this.current.comment_count ?? 0) + 1
        }
        return data ?? null
      } catch (err) {
        this.setError(err)
        return null
      }
    },

    async deleteComment(commentId: number): Promise<boolean> {
      const articleId = this.current?.id
      this.error = null
      try {
        await request<unknown>({ url: '/comments/' + commentId, method: 'delete' })
        this.comments = this.comments.filter((c) => c.id !== commentId)
        if (articleId) {
          await this.fetchComments(articleId)
        }
        return true
      } catch (err) {
        this.setError(err)
        return false
      }
    },

    /* ---------------- 重置 ---------------- */

    $resetPost(): void {
      this.list = []
      this.total = 0
      this.page = 1
      this.pageSize = 10
      this.keyword = ''
      this.activeTagId = 0
      this.activeTag = ''
      this.sort = 'latest'
      this.current = null
      this.tags = []
      this.comments = []
      this.listLoading = false
      this.detailLoading = false
      this.tagsLoading = false
      this.commentsLoading = false
      this.saving = false
      this.error = null
    }
  }
})

export default usePostStore
