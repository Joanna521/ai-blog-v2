import request from './request'

/**
 * 评论模块 API 封装
 *
 * 后端路由约定（见 backend/cmd/main.go 注释）：
 *   GET    /api/articles/:articleId/comments   文章评论列表（分页）
 *   GET    /api/comments/:id/replies           某条评论的回复列表
 *   POST   /api/articles/:articleId/comments   发表评论 / 回复
 *   PUT    /api/comments/:id                   编辑评论内容
 *   DELETE /api/comments/:id                   删除评论
 *   POST   /api/comments/:id/like              点赞评论
 */

/** 评论实体 */
export interface Comment {
  id: number
  articleId: number
  /** 父评论 ID，顶级评论为 null / 0 */
  parentId: number | null
  authorId: number
  authorName: string
  authorAvatar: string
  content: string
  likeCount: number
  replyCount: number
  createdAt: string
  updatedAt: string
  /** 前端组装的树形回复，非后端字段 */
  replies?: Comment[]
}

/** 列表查询参数 */
export interface CommentListQuery {
  page?: number
  pageSize?: number
  sortBy?: string
  order?: 'asc' | 'desc'
}

/** 发表评论入参 */
export interface CommentCreatePayload {
  content: string
  parentId?: number | null
}

/** 编辑评论入参 */
export interface CommentUpdatePayload {
  content: string
}

/** 通用分页结构 */
export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
}

/**
 * 兼容两种 axios 拦截器风格：
 * 1) 拦截器返回 response.data.data（业务体）
 * 2) 拦截器返回完整 response（此时取 response.data）
 */
function unwrap<T>(res: unknown): T {
  if (res && typeof res === 'object') {
    const r = res as Record<string, unknown>
    if ('data' in r && 'code' in r) {
      return r.data as T
    }
  }
  return res as T
}

/** 获取某篇文章的评论列表 */
export async function fetchArticleComments(
  articleId: number,
  query: CommentListQuery = {},
): Promise<PageResult<Comment>> {
  const res = await request.get('/api/articles/' + articleId + '/comments', { params: query })
  return unwrap<PageResult<Comment>>(res)
}

/** 获取某条评论的回复列表 */
export async function fetchCommentReplies(
  commentId: number,
  query: CommentListQuery = {},
): Promise<PageResult<Comment>> {
  const res = await request.get('/api/comments/' + commentId + '/replies', { params: query })
  return unwrap<PageResult<Comment>>(res)
}

/** 发表评论（parentId 为空表示顶级评论） */
export async function createComment(
  articleId: number,
  payload: CommentCreatePayload,
): Promise<Comment> {
  const res = await request.post('/api/articles/' + articleId + '/comments', {
    content: payload.content,
    parentId: payload.parentId ?? null,
  })
  return unwrap<Comment>(res)
}

/** 编辑评论内容 */
export async function updateComment(
  commentId: number,
  payload: CommentUpdatePayload,
): Promise<Comment> {
  const res = await request.put('/api/comments/' + commentId, { content: payload.content })
  return unwrap<Comment>(res)
}

/** 删除评论 */
export async function removeComment(commentId: number): Promise<void> {
  await request.delete('/api/comments/' + commentId)
}

/** 点赞评论 */
export async function likeComment(commentId: number): Promise<Comment> {
  const res = await request.post('/api/comments/' + commentId + '/like')
  return unwrap<Comment>(res)
}

/** 将扁平评论列表组装成树形结构（按时间正序） */
export function buildCommentTree(list: Comment[]): Comment[] {
  const map = new Map<number, Comment>()
  const roots: Comment[] = []

  list.forEach((item) => {
    map.set(item.id, { ...item, replies: [] })
  })

  map.forEach((item) => {
    const pid = item.parentId
    if (pid && map.has(pid)) {
      const parent = map.get(pid) as Comment
      parent.replies = parent.replies || []
      parent.replies.push(item)
    } else {
      roots.push(item)
    }
  })

  const sortNodes = (nodes: Comment[]): void => {
    nodes.sort((a, b) => new Date(a.createdAt).getTime() - new Date(b.createdAt).getTime())
    nodes.forEach((node) => {
      if (node.replies && node.replies.length > 0) {
        sortNodes(node.replies)
      }
    })
  }

  sortNodes(roots)
  return roots
}

/** 评论时间友好化展示 */
export function formatCommentTime(value: string): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value

  const diff = Date.now() - date.getTime()
  const minute = 60 * 1000
  const hour = 60 * minute
  const day = 24 * hour

  if (diff < minute) return '刚刚'
  if (diff < hour) return Math.floor(diff / minute) + ' 分钟前'
  if (diff < day) return Math.floor(diff / hour) + ' 小时前'
  if (diff < 30 * day) return Math.floor(diff / day) + ' 天前'

  const y = date.getFullYear()
  const m = String(date.getMonth() + 1).padStart(2, '0')
  const d = String(date.getDate()).padStart(2, '0')
  return y + '-' + m + '-' + d
}

export default {
  fetchArticleComments,
  fetchCommentReplies,
  createComment,
  updateComment,
  removeComment,
  likeComment,
  buildCommentTree,
  formatCommentTime,
}
