/**
 * 文章模块 API 封装（ai-blog-v2）
 *
 * 说明：
 * 1. 本文件自带 axios 实例（baseURL = /api），可独立编译运行；
 *    若后续新增 src/utils/request.ts 统一实例，只需替换本文件的 http 来源即可。
 * 2. 所有方法的返回值即为后端响应体（拦截器已解包 response.data）。
 * 3. 请求自动携带 Authorization: Bearer <token>，token 存放于 localStorage。
 */
import axios, { type AxiosInstance, type AxiosRequestConfig } from "axios";

/* ----------------------------- 类型定义 ----------------------------- */

/** token 在 localStorage 中的键名 */
export const TOKEN_KEY = "token";

/** 文章状态：草稿 / 已发布 */
export type PostStatus = "draft" | "published";

/** 标签 */
export interface Tag {
  id: number;
  name: string;
  slug?: string;
  color?: string;
  postCount?: number;
}

/** 作者 */
export interface Author {
  id: number;
  username: string;
  nickname?: string;
  avatar?: string;
}

/** 文章 */
export interface Post {
  id: number;
  title: string;
  slug?: string;
  /** Markdown 摘要 */
  summary?: string;
  /** Markdown 原文 */
  content: string;
  cover?: string;
  status: PostStatus;
  viewCount: number;
  commentCount: number;
  authorId?: number;
  author?: Author;
  tags?: Tag[];
  createdAt: string;
  updatedAt?: string;
}

/** 文章列表查询参数 */
export interface PostListQuery {
  page?: number;
  pageSize?: number;
  keyword?: string;
  tagId?: number;
  status?: PostStatus;
  sort?: "latest" | "hot";
}

/** 新建 / 更新文章的提交体 */
export interface PostPayload {
  title: string;
  content: string;
  summary?: string;
  cover?: string;
  status?: PostStatus;
  tagIds?: number[];
}

/** 评论 */
export interface Comment {
  id: number;
  postId: number;
  parentId?: number;
  nickname: string;
  email?: string;
  content: string;
  createdAt: string;
  children?: Comment[];
}

/** 发表评论的提交体 */
export interface CommentPayload {
  nickname: string;
  email?: string;
  content: string;
  parentId?: number;
}

/** 通用分页结构 */
export interface PageResult<T> {
  list: T[];
  total: number;
  page: number;
  pageSize: number;
}

/* ----------------------------- HTTP 实例 ----------------------------- */

const http: AxiosInstance = axios.create({
  baseURL: "/api",
  timeout: 15000,
  headers: { "Content-Type": "application/json" },
});

// 请求拦截：自动注入 token
http.interceptors.request.use(
  (config) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (token) {
      config.headers.Authorization = "Bearer " + token;
    }
    return config;
  },
  (error) => Promise.reject(error),
);

// 响应拦截：解包 data + 统一错误处理
http.interceptors.response.use(
  (response) => response.data,
  (error) => {
    const status: number | undefined = error && error.response ? error.response.status : undefined;
    const body = error && error.response ? error.response.data : undefined;
    const message: string =
      (body && (body.message || body.error)) ||
      (error && error.message) ||
      "网络请求失败，请稍后重试";

    // 未登录或 token 失效：清理并跳转登录页（携带回跳地址）
    if (status === 401 && window.location.pathname !== "/login") {
      localStorage.removeItem(TOKEN_KEY);
      const redirect = encodeURIComponent(
        window.location.pathname + window.location.search,
      );
      window.location.href = "/login?redirect=" + redirect;
    }

    return Promise.reject(new Error(message));
  },
);

/** 剔除空值参数，避免把 undefined / 空串拼进 query */
function cleanParams(
  params?: Record<string, unknown>,
): Record<string, unknown> | undefined {
  if (!params) return undefined;
  const result: Record<string, unknown> = {};
  Object.keys(params).forEach((key) => {
    const value = params[key];
    if (value === undefined || value === null || value === "") return;
    result[key] = value;
  });
  return result;
}

/** 统一请求封装：返回值已是响应体，无需再取 .data */
const request = {
  get<T>(
    url: string,
    params?: Record<string, unknown>,
    config?: AxiosRequestConfig,
  ): Promise<T> {
    return http.get(url, { params: cleanParams(params), ...config }) as unknown as Promise<T>;
  },
  post<T>(
    url: string,
    data?: unknown,
    config?: AxiosRequestConfig,
  ): Promise<T> {
    return http.post(url, data, config) as unknown as Promise<T>;
  },
  put<T>(
    url: string,
    data?: unknown,
    config?: AxiosRequestConfig,
  ): Promise<T> {
    return http.put(url, data, config) as unknown as Promise<T>;
  },
  patch<T>(
    url: string,
    data?: unknown,
    config?: AxiosRequestConfig,
  ): Promise<T> {
    return http.patch(url, data, config) as unknown as Promise<T>;
  },
  delete<T>(url: string, config?: AxiosRequestConfig): Promise<T> {
    return http.delete(url, config) as unknown as Promise<T>;
  },
};

/* ----------------------------- 文章接口 ----------------------------- */

/** 文章列表（分页 / 关键字 / 标签 / 状态 / 排序） */
export function fetchPostList(
  query: PostListQuery = {},
): Promise<PageResult<Post>> {
  return request.get<PageResult<Post>>("/posts", query as Record<string, unknown>);
}

/** 文章详情（含 Markdown 原文与标签） */
export function fetchPostDetail(id: number): Promise<Post> {
  return request.get<Post>("/posts/" + id);
}

/** 通过 slug 获取文章详情 */
export function fetchPostBySlug(slug: string): Promise<Post> {
  return request.get<Post>("/posts/slug/" + encodeURIComponent(slug));
}

/** 新建文章 */
export function createPost(payload: PostPayload): Promise<Post> {
  return request.post<Post>("/posts", payload);
}

/** 更新文章（局部字段） */
export function updatePost(
  id: number,
  payload: Partial<PostPayload>,
): Promise<Post> {
  return request.put<Post>("/posts/" + id, payload);
}

/** 删除文章 */
export function deletePost(id: number): Promise<void> {
  return request.delete<void>("/posts/" + id);
}

/** 修改发布状态（草稿 <-> 发布） */
export function updatePostStatus(
  id: number,
  status: PostStatus,
): Promise<Post> {
  return request.patch<Post>("/posts/" + id + "/status", { status });
}

/** 相关文章推荐 */
export function fetchRelatedPosts(id: number, limit = 5): Promise<Post[]> {
  return request.get<Post[]>("/posts/" + id + "/related", { limit });
}

/** 某个标签下的文章列表 */
export function fetchPostsByTag(
  tagId: number,
  query: Omit<PostListQuery, "tagId"> = {},
): Promise<PageResult<Post>> {
  return request.get<PageResult<Post>>(
    "/tags/" + tagId + "/posts",
    query as Record<string, unknown>,
  );
}

/* ----------------------------- 评论接口 ----------------------------- */

/** 获取某篇文章的评论（树形结构） */
export function fetchComments(postId: number): Promise<Comment[]> {
  return request.get<Comment[]>("/posts/" + postId + "/comments");
}

/** 发表评论（parentId 存在时为回复） */
export function createComment(
  postId: number,
  payload: CommentPayload,
): Promise<Comment> {
  return request.post<Comment>("/posts/" + postId + "/comments", payload);
}

/** 删除评论 */
export function deleteComment(commentId: number): Promise<void> {
  return request.delete<void>("/comments/" + commentId);
}

/* ----------------------------- 聚合导出 ----------------------------- */

const postApi = {
  fetchPostList,
  fetchPostDetail,
  fetchPostBySlug,
  createPost,
  updatePost,
  deletePost,
  updatePostStatus,
  fetchRelatedPosts,
  fetchPostsByTag,
  fetchComments,
  createComment,
  deleteComment,
};

export default postApi;
