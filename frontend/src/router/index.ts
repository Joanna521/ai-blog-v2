import { createRouter, createWebHistory } from 'vue-router'
import type { NavigationGuardNext, RouteLocationNormalized, Router, RouteRecordRaw } from 'vue-router'

/**
 * ai-blog-v2 路由表
 *
 * 页面规划：
 *   /login                登录
 *   /register             注册
 *   /articles             文章列表（支持 ?page=&tag=&q= 查询参数）
 *   /articles/:id         文章详情（含评论区）
 *   /tags                 标签总览
 *   /tags/:name           按标签筛选的文章列表
 *   /editor/new           写文章（需登录）
 *   /editor/:id           编辑文章（需登录）
 *   /profile              个人主页（需登录）
 *   /:pathMatch(.*)*      404
 */
const routes: RouteRecordRaw[] = [
  {
    path: '/',
    redirect: '/articles',
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('../views/LoginView.vue'),
    meta: { title: '登录', guestOnly: true },
  },
  {
    path: '/register',
    name: 'register',
    component: () => import('../views/RegisterView.vue'),
    meta: { title: '注册', guestOnly: true },
  },
  {
    path: '/articles',
    name: 'article-list',
    component: () => import('../views/ArticleListView.vue'),
    meta: { title: '文章列表' },
  },
  {
    path: '/articles/:id(\\d+)',
    name: 'article-detail',
    component: () => import('../views/ArticleDetailView.vue'),
    props: true,
    meta: { title: '文章详情' },
  },
  {
    path: '/tags',
    name: 'tag-list',
    component: () => import('../views/TagListView.vue'),
    meta: { title: '标签分类' },
  },
  {
    path: '/tags/:name',
    name: 'tag-detail',
    component: () => import('../views/TagDetailView.vue'),
    props: true,
    meta: { title: '标签' },
  },
  {
    path: '/editor/new',
    name: 'article-create',
    component: () => import('../views/ArticleEditorView.vue'),
    meta: { title: '写文章', requiresAuth: true },
  },
  {
    path: '/editor/:id(\\d+)',
    name: 'article-edit',
    component: () => import('../views/ArticleEditorView.vue'),
    props: true,
    meta: { title: '编辑文章', requiresAuth: true },
  },
  {
    path: '/profile',
    name: 'profile',
    component: () => import('../views/ProfileView.vue'),
    meta: { title: '个人中心', requiresAuth: true },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('../views/NotFoundView.vue'),
    meta: { title: '页面不存在' },
  },
]

const router: Router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior(_to, _from, savedPosition) {
    if (savedPosition) {
      return savedPosition
    }
    return { top: 0, left: 0 }
  },
})

/** 登录态 token 的存储 key，与 axios 拦截器保持一致 */
export const TOKEN_KEY = 'token'
export const USER_KEY = 'user'

/** 读取本地 token（不依赖其它模块，避免循环引用） */
export function getToken(): string {
  try {
    return window.localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

/** 是否已登录 */
export function isAuthenticated(): boolean {
  return getToken().length > 0
}

/** 清除登录态 */
export function clearAuth(): void {
  try {
    window.localStorage.removeItem(TOKEN_KEY)
    window.localStorage.removeItem(USER_KEY)
  } catch {
    /* ignore */
  }
}

const DEFAULT_TITLE = 'ai-blog-v2'

router.beforeEach(
  (
    to: RouteLocationNormalized,
    _from: RouteLocationNormalized,
    next: NavigationGuardNext,
  ) => {
    const authed = isAuthenticated()

    // 需要登录的页面：未登录则跳去登录页，并记录回跳地址
    if (to.meta.requiresAuth && !authed) {
      next({ name: 'login', query: { redirect: to.fullPath } })
      return
    }

    // 登录/注册页：已登录则直接回首页
    if (to.meta.guestOnly && authed) {
      next({ name: 'article-list' })
      return
    }

    next()
  },
)

router.afterEach((to: RouteLocationNormalized) => {
  const title = (to.meta.title as string) || ''
  document.title = title ? `${title} · ${DEFAULT_TITLE}` : DEFAULT_TITLE
})

export default router
