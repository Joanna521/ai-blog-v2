<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'

interface Props {
  /** 站点名称，显示在 Logo 右侧 */
  title?: string
}

const props = withDefaults(defineProps<Props>(), {
  title: 'AI Blog'
})

const route = useRoute()
const router = useRouter()

const TOKEN_KEY = 'token'
const USER_KEY = 'user'

const menuOpen = ref(false)
const keyword = ref(false as unknown as string)
const loggedIn = ref(false)
const userName = ref('')

interface NavItem {
  label: string
  path: string
}

const navItems: NavItem[] = [
  { label: '首页', path: '/' },
  { label: '文章', path: '/articles' },
  { label: '标签', path: '/tags' },
  { label: '关于', path: '/about' }
]

function readUser(): string {
  const raw = localStorage.getItem(USER_KEY)
  if (!raw) return ''
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>
    const name = parsed.nickname ?? parsed.username ?? parsed.name
    return typeof name === 'string' ? name : ''
  } catch {
    return ''
  }
}

function syncAuth(): void {
  loggedIn.value = Boolean(localStorage.getItem(TOKEN_KEY))
  userName.value = readUser()
}

onMounted(() => {
  keyword.value = typeof route.query.keyword === 'string' ? route.query.keyword : ''
  syncAuth()
  window.addEventListener('storage', syncAuth)
})

onBeforeUnmount(() => {
  window.removeEventListener('storage', syncAuth)
})

function isActive(path: string): boolean {
  if (path === '/') return route.path === '/'
  return route.path === path || route.path.startsWith(path + '/')
}

function go(path: string): void {
  menuOpen.value = false
  if (route.path !== path) {
    router.push(path)
  }
}

function onSearch(): void {
  const kw = (keyword.value || '').trim()
  menuOpen.value = false
  router.push({ path: '/articles', query: kw ? { keyword: kw } : {} })
}

function onLogout(): void {
  localStorage.removeItem(TOKEN_KEY)
  localStorage.removeItem(USER_KEY)
  syncAuth()
  menuOpen.value = false
  router.push('/login')
}

const siteTitle = computed(() => props.title)

defineExpose({ syncAuth })
</script>

<template>
  <header class="navbar">
    <div class="navbar__inner">
      <div class="navbar__brand" role="button" tabindex="0" @click="go('/')" @keyup.enter="go('/')">
        <span class="navbar__logo">✦</span>
        <span class="navbar__title">{{ siteTitle }}</span>
      </div>

      <button
        class="navbar__toggle"
        type="button"
        :aria-expanded="menuOpen"
        aria-label="切换导航菜单"
        @click="menuOpen = !menuOpen"
      >
        <span></span>
        <span></span>
        <span></span>
      </button>

      <nav class="navbar__menu" :class="{ 'is-open': menuOpen }">
        <ul class="navbar__links">
          <li v-for="item in navItems" :key="item.path">
            <a
              :href="item.path"
              class="navbar__link"
              :class="{ 'is-active': isActive(item.path) }"
              @click.prevent="go(item.path)"
            >
              {{ item.label }}
            </a>
          </li>
        </ul>

        <form class="navbar__search" @submit.prevent="onSearch">
          <input
            v-model="keyword"
            type="search"
            placeholder="搜索文章…"
            aria-label="搜索文章"
          />
          <button type="submit">搜索</button>
        </form>

        <div class="navbar__actions">
          <template v-if="loggedIn">
            <button class="navbar__btn navbar__btn--primary" type="button" @click="go('/editor')">
              写文章
            </button>
            <button class="navbar__btn" type="button" @click="go('/me')">
              {{ userName || '我的主页' }}
            </button>
            <button class="navbar__btn navbar__btn--ghost" type="button" @click="onLogout">
              退出
            </button>
          </template>
          <template v-else>
            <button class="navbar__btn navbar__btn--ghost" type="button" @click="go('/login')">
              登录
            </button>
            <button class="navbar__btn navbar__btn--primary" type="button" @click="go('/register')">
              注册
            </button>
          </template>
        </div>
      </nav>
    </div>
  </header>
</template>

<style scoped>
.navbar {
  position: sticky;
  top: 0;
  z-index: 100;
  width: 100%;
  background: rgba(255, 255, 255, 0.88);
  backdrop-filter: saturate(180%) blur(12px);
  border-bottom: 1px solid rgba(15, 23, 42, 0.08);
}

.navbar__inner {
  max-width: 1120px;
  margin: 0 auto;
  padding: 0 16px;
  height: 60px;
  display: flex;
  align-items: center;
  gap: 16px;
}

.navbar__brand {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  user-select: none;
  flex-shrink: 0;
}

.navbar__logo {
  font-size: 20px;
  line-height: 1;
  color: #4f46e5;
}

.navbar__title {
  font-size: 18px;
  font-weight: 700;
  letter-spacing: 0.5px;
  color: #0f172a;
}

.navbar__toggle {
  display: none;
  margin-left: auto;
  width: 36px;
  height: 32px;
  border: none;
  background: transparent;
  cursor: pointer;
  padding: 6px;
  flex-direction: column;
  justify-content: space-between;
}

.navbar__toggle span {
  display: block;
  height: 2px;
  width: 100%;
  background: #0f172a;
  border-radius: 2px;
}

.navbar__menu {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 16px;
}

.navbar__links {
  display: flex;
  align-items: center;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.navbar__link {
  display: inline-block;
  padding: 6px 12px;
  border-radius: 8px;
  font-size: 15px;
  color: #475569;
  text-decoration: none;
  transition: background-color 0.18s ease, color 0.18s ease;
}

.navbar__link:hover {
  background: rgba(79, 70, 229, 0.08);
  color: #4f46e5;
}

.navbar__link.is-active {
  color: #4f46e5;
  font-weight: 600;
  background: rgba(79, 70, 229, 0.12);
}

.navbar__search {
  display: flex;
  align-items: center;
  margin-left: auto;
  gap: 6px;
}

.navbar__search input {
  width: 180px;
  height: 32px;
  padding: 0 10px;
  font-size: 14px;
  border: 1px solid rgba(15, 23, 42, 0.14);
  border-radius: 8px;
  outline: none;
  background: #fff;
  color: #0f172a;
  transition: border-color 0.18s ease, width 0.18s ease;
}

.navbar__search input:focus {
  border-color: #4f46e5;
  width: 220px;
}

.navbar__search button {
  height: 32px;
  padding: 0 12px;
  font-size: 14px;
  border: none;
  border-radius: 8px;
  background: #eef2ff;
  color: #4f46e5;
  cursor: pointer;
}

.navbar__search button:hover {
  background: #e0e7ff;
}

.navbar__actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.navbar__btn {
  height: 32px;
  padding: 0 14px;
  font-size: 14px;
  border-radius: 8px;
  border: 1px solid rgba(15, 23, 42, 0.14);
  background: #fff;
  color: #0f172a;
  cursor: pointer;
  transition: all 0.18s ease;
}

.navbar__btn:hover {
  border-color: #4f46e5;
  color: #4f46e5;
}

.navbar__btn--primary {
  background: #4f46e5;
  border-color: #4f46e5;
  color: #fff;
}

.navbar__btn--primary:hover {
  background: #4338ca;
  border-color: #4338ca;
  color: #fff;
}

.navbar__btn--ghost {
  background: transparent;
  border-color: transparent;
  color: #64748b;
}

.navbar__btn--ghost:hover {
  background: rgba(15, 23, 42, 0.06);
  color: #0f172a;
}

@media (max-width: 860px) {
  .navbar__toggle {
    display: flex;
  }

  .navbar__menu {
    position: absolute;
    left: 0;
    right: 0;
    top: 60px;
    flex-direction: column;
    align-items: stretch;
    gap: 12px;
    padding: 16px;
    background: #fff;
    border-bottom: 1px solid rgba(15, 23, 42, 0.08);
    box-shadow: 0 12px 24px rgba(15, 23, 42, 0.08);
    display: none;
  }

  .navbar__menu.is-open {
    display: flex;
  }

  .navbar__links {
    flex-direction: column;
    align-items: stretch;
    gap: 2px;
  }

  .navbar__search {
    margin-left: 0;
  }

  .navbar__search input,
  .navbar__search input:focus {
    width: 100%;
    flex: 1;
  }

  .navbar__actions {
    flex-wrap: wrap;
  }
}
</style>
