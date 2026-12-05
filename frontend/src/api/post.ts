/**
 * 文章（Post）模块 API 封装
 *
 * 后端对应：backend/internal/handler/post.go
 * 统一响应结构：{ code: number; message: string; data: any }
 *   - code === 0 表示成功，拦截器会自动把 data 拆出来返回
 * 文章正文统一使用 Markdown 原文存储，列表/详情接口返回 content（Markdown）
 */
import axios, { type AxiosInstance } from 'axios';

/** 文章发布状态 */
export type PostStatus = 'draft' | 'published' | 'archived';

/** 文章实体 */
export interface Post {
  id: number;
  title: string;
  slug: string;
  /** 摘要，为空时由后端从 Markdown 正文截取 */
  summary: string;
  /** Markdown 原文 */
  content: string;
  /** 封面图地址 */
  cover: string;
  author: string;
  tags: string[];
  status: PostStatus;
  view_count: number;
  like_count: number;
  /** 正文字数（按 Markdown 纯文本统计） */
  word_count: number;
  published_at: string;
  created_at: string;
  updated_at: string;
}

/** 文章列表查询参数 */
export interface PostListQuery {
  page?: number;
  page_size?: number;
  /** 标题 / 摘要 / 正文 模糊搜索 */
  keyword?: string;
  tag?: string;
  status?: PostStatus | '';
  /** latest | hot | title */
  sort?: 'latest' | 'hot' | 'title';
}

/** 分页结果 */
export interface PageResult<T> {
  list: T[];
  total: number;
  page: number;
  page_size: number;
}

/** 新建 / 更新文章入参 */
export interface PostPayload {
  id?: number;
  title: string;
  slug?: string;
  summary?: string;
  /** Markdown 原文 */
  content: string;
  cover?: string;
  author?: string;
  tags?: string[];
  status?: PostStatus;
}

/** AI 生成 Markdown 入参 */
export interface MarkdownGenerateParams {
  topic: string;
  keywords?: string[];
  tone?: 'professional' | 'casual' | 'humorous';
  language?: 'zh' | 'en';
  word_count?: number;
}

/** AI 生成 Markdown 结果 */
export interface MarkdownGenerateResult {
  title: string;
  summary: string;
  /** Markdown 原文 */
  content: string;
}

/** AI 润色 / 扩写 / 续写 Markdown 入参 */
export interface MarkdownRefineParams {
  content: string;
  instruction?: string;
  action?: 'polish' | 'expand' | 'continue' | 'summarize';
}

/** 后端统一响应信封 */
interface ApiEnvelope<T> {
  code: number;
  message: string;
  data: T;
}

const baseURL = (import.meta.env.VITE_API_BASE as string) || '/api';

const http: AxiosInstance = axios.create({
  baseURL,
  timeout: 30000,
  headers: { 'Content-Type': 'application/json' }
});

/**
 * 响应拦截器：
 * 1. 业务 code !== 0 时抛错，调用方只需 catch
 * 2. 成功时直接返回 data，避免每个接口都写 res.data.data
 */
http.interceptors.response.use(
  (response) => {
    const body = response.data as ApiEnvelope<unknown> | unknown;
    if (body && typeof body === 'object' && 'code' in (body as Record<string, unknown>)) {
      const envelope = body as ApiEnvelope<unknown>;
      if (envelope.code !== 0) {
        return Promise.reject(new Error(envelope.message || '请求失败'));
      }
      return envelope.data as never;
    }
    return body as never;
  },
  (error) => {
    const message: string =
      error && error.response && error.response.data && error.response.data.message
        ? error.response.data.message
        : error && error.message
          ? error.message
          : '网络异常，请稍后重试';
    return Promise.reject(new Error(message));
  }
);

/** 过滤掉空值，避免把 undefined / 空串拼进 query string */
function buildQuery(params: Record<string, unknown>): Record<string, string | number> {
  const query: Record<string, string | number> = {};
  Object.keys(params).forEach((key) => {
    const value = params[key];
    if (value === undefined || value === null || value === '') {
      return;
    }
    if (Array.isArray(value)) {
      if (value.length === 0) {
        return;
      }
      query[key] = value.join(',');
      return;
    }
    query[key] = value as string | number;
  });
  return query;
}

/** 归一化分页参数 */
function normalizePage(page?: number, pageSize?: number) {
  const safePage = page && page > 0 ? page : 1;
  const safeSize = pageSize && pageSize > 0 ? pageSize : 10;
  return { page: safePage, page_size: safeSize };
}

/**
 * 文章列表（分页 + 关键字 + 标签 + 状态过滤）
 */
export async function listPosts(query: PostListQuery = {}): Promise<PageResult<Post>> {
  const { page, page_size } = normalizePage(query.page, query.page_size);
  const params = buildQuery({
    page,
    page_size,
    keyword: query.keyword,
    tag: query.tag,
    status: query.status,
    sort: query.sort
  });
  return http.get<PageResult<Post>, PageResult<Post>>('/posts', { params });
}

/**
 * 文章详情（按主键 ID）
 */
export async function getPost(id: number): Promise<Post> {
  return http.get<Post, Post>(`/posts/${id}`);
}

/**
 * 文章详情（按 slug，用于前台文章详情页）
 */
export async function getPostBySlug(slug: string): Promise<Post> {
  return http.get<Post, Post>(`/posts/slug/${encodeURIComponent(slug)}`);
}

/**
 * 新建文章（content 为 Markdown 原文）
 */
export async function createPost(payload: PostPayload): Promise<Post> {
  return http.post<Post, Post>('/posts', payload);
}

/**
 * 更新文章（全量更新，content 为 Markdown 原文）
 */
export async function updatePost(id: number, payload: PostPayload): Promise<Post> {
  return http.put<Post, Post>(`/posts/${id}`, payload);
}

/**
 * 删除文章
 */
export async function deletePost(id: number): Promise<boolean> {
  const data = await http.delete<boolean | null, boolean | null>(`/posts/${id}`);
  return data === null || data === undefined ? true : Boolean(data);
}

/**
 * 修改文章状态（发布 / 撤回草稿 / 归档）
 */
export async function updatePostStatus(id: number, status: PostStatus): Promise<Post> {
  return http.patch<Post, Post>(`/posts/${id}/status`, { status });
}

/**
 * 发布文章（等价于 updatePostStatus(id, 'published')）
 */
export async function publishPost(id: number): Promise<Post> {
  return updatePostStatus(id, 'published');
}

/**
 * 点赞数 +1（后端幂等处理由业务层决定）
 */
export async function likePost(id: number): Promise<Post> {
  return http.post<Post, Post>(`/posts/${id}/like`);
}

/**
 * AI 根据主题生成一篇完整的 Markdown 文章
 */
export async function generateMarkdown(
  params: MarkdownGenerateParams
): Promise<MarkdownGenerateResult> {
  return http.post<MarkdownGenerateResult, MarkdownGenerateResult>('/posts/ai/generate', {
    topic: params.topic,
    keywords: params.keywords ?? [],
    tone: params.tone ?? 'professional',
    language: params.language ?? 'zh',
    word_count: params.word_count ?? 1200
  });
}

/**
 * AI 对已有 Markdown 进行润色 / 扩写 / 续写 / 生成摘要
 */
export async function refineMarkdown(
  params: MarkdownRefineParams
): Promise<{ content: string; summary: string }> {
  return http.post<{ content: string; summary: string }, { content: string; summary: string }>(
    '/posts/ai/refine',
    {
      content: params.content,
      instruction: params.instruction ?? '',
      action: params.action ?? 'polish'
    }
  );
}

/**
 * 统计信息：总文章数 / 已发布数 / 草稿数 / 总字数
 */
export async function getPostStats(): Promise<{
  total: number;
  published: number;
  draft: number;
  archived: number;
  word_count: number;
}> {
  return http.get<{
    total: number;
    published: number;
    draft: number;
    archived: number;
    word_count: number;
  }, {
    total: number;
    published: number;
    draft: number;
    archived: number;
    word_count: number;
  }>('/posts/stats');
}

export default {
  listPosts,
  getPost,
  getPostBySlug,
  createPost,
  updatePost,
  deletePost,
  updatePostStatus,
  publishPost,
  likePost,
  generateMarkdown,
  refineMarkdown,
  getPostStats
};
