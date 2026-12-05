import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'

const routes: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'home',
    component: () => import('../views/HomeView.vue'),
    meta: { title: '首页' }
  },
  {
    path: '/articles',
    name: 'article-list',
    component: () => import('../views/ArticleList.vue'),
    meta: { title: '文章列表' }
  },
  {
    path: '/articles/:id',
    name: 'article-detail',
    component: () => import('../views/ArticleDetail.vue'),
    props: route => ({ id: String(route.params.id ?? '') }),
    meta: { title: '文章详情' }
  },
  {
    path: '/articles/:id/edit',
    name: 'article-edit',
    component: () => import('../views/ArticleEditor.vue'),
    props: route => ({ id: String(route.params.id ?? '') }),
    meta: { title: '编辑文章', requiresAuth: true }
  },
  {
    path: '/editor',
    name: 'article-create',
    component: () => import('../views/ArticleEditor.vue'),
    meta: { title: '写文章', requiresAuth: true }
  },
  {
    path: '/tags/:tag',
    name: 'tag-articles',
    component: () => import('../views/ArticleList.vue'),
    props: route => ({ tag: String(route.params.tag ?? '') }),
    meta: { title: '标签' }
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('../views/Login.vue'),
    meta: { title: '登录', guestOnly: true }
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('../views/NotFound.vue'),
    meta: { title: '页面不存在' }
  }
]

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL ?? '/'),
  routes,
  scrollBehavior(_to, _from, savedPosition) {
    if (savedPosition) {
      return savedPosition
    }
    return { top: 0, left: 0, behavior: 'smooth' }
  }
})

const defaultTitle = 'ai-blog-v2'

router.beforeEach((to) => {
  const title = typeof to.meta.title === 'string' ? to.meta.title : ''
  document.title = title ? `${title} · ${defaultTitle}` : defaultTitle
  return true
})

export default router
