<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

interface UserInfo {
  id: number
  username: string
  nickname?: string
  avatar?: string
}

const STORAGE_KEY = 'ai_blog_v2_user'

const route = useRoute()
const router = useRouter()

const keyword = ref('')
const mobileOpen = ref(false)
const userMenuOpen = ref(false)
const user = ref<UserInfo | null>(readUser())

const navItems = [
  { label: '首页', path: '/' },
  { label: '文章', path: '/posts' },
  { label: '标签', path: '/tags' },
  { label: '关于', path: '/about' }
]

const isLogin = computed(() => !!user.value)
const displayName = computed(() => user.value?.nickname || user.value?.username || '')
const avatarText = computed(() => displayName.value.charAt(0).toUpperCase() || 'U')

function readUser(): UserInfo | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    return raw ? (JSON.parse(raw) as UserInfo) : null
  } catch (e) {
    return null
  }
}

function isActive(path: string): boolean {
  if (path === '/') {
    return route.path === '/'
  }
  return route.path === path || route.path.indexOf(path + '/') === 0
}

function toggleMenu(): void {
  mobileOpen.value = !mobileOpen.value
}

function toggleUserMenu(): void {
  userMenuOpen.value = !userMenuOpen.value
}

function handleSearch(): void {
  const kw = keyword.value.trim()
  router.push({ path: '/posts', query: kw ? { keyword: kw } : {} })
  mobileOpen.value = false
  userMenuOpen.value = false
}

function goWrite(): void {
  router.push(isLogin.value ? '/posts/editor' : '/login')
  mobileOpen.value = false
  userMenuOpen.value = false
}

function handleLogout(): void {
  localStorage.removeItem(STORAGE_KEY)
  user.value = null
  userMenuOpen.value = false
  mobileOpen.value = false
  router.push('/login')
}

function onDocumentClick(e: MouseEvent): void {
  const target = e.target as HTMLElement | null
  if (!target) {
    return
  }
  if (!target.closest('.user')) {
    userMenuOpen.value = false
  }
}

watch(
  () => route.fullPath,
  () => {
    mobileOpen.value = false
    userMenuOpen.value = false
  }
)

onMounted(() => {
  document.addEventListener('click', onDocumentClick)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', onDocumentClick)
})
</script>

<template>
  <header class="app-header">
    <div class="header-inner">
      <router-link class="brand" to="/">
        <span class="brand-logo">AI</span>
        <span class="brand-text">AI Blog</span>
      </router-link>

      <nav class="nav" :class="{ 'nav--open': mobileOpen }">
        <router-link
          v-for="item in navItems"
          :key="item.path"
          :to="item.path"
          class="nav-link"
          :class="{ 'nav-link--active': isActive(item.path) }"
        >
          {{ item.label }}
        </router-link>
      </nav>

      <form class="search" @submit.prevent="handleSearch">
        <input
          v-model="keyword"
          class="search-input"
          type="text"
          name="keyword"
          placeholder="搜索文章 / 标签"
        />
        <button class="search-btn" type="submit">搜索</button>
      </form>

      <div class="actions">
        <button class="btn btn-primary" type="button" @click="goWrite">写文章</button>

        <div v-if="isLogin" class="user">
          <button class="user-btn" type="button" @click="toggleUserMenu">
            <img v-if="user && user.avatar" :src="user.avatar" class="avatar" alt="avatar" />
            <span v-else class="avatar avatar--text">{{ avatarText }}</span>
            <span class="user-name">{{ displayName }}</span>
            <span class="caret">&#9662;</span>
          </button>
          <div v-show="userMenuOpen" class="user-menu">
            <router-link class="user-menu-item" to="/me">我的主页</router-link>
            <router-link class="user-menu-item" to="/me/posts">我的文章</router-link>
            <button class="user-menu-item" type="button" @click="handleLogout">退出登录</button>
          </div>
        </div>
        <router-link v-else class="btn btn-ghost" to="/login">登录</router-link>

        <button class="menu-toggle" type="button" aria-label="切换菜单" @click="toggleMenu">
          <span></span>
          <span></span>
          <span></span>
        </button>
      </div>
    </div>
  </header>
</template>

<style scoped>
.app-header {
  position: sticky;
  top: 0;
  z-index: 100;
  width: 100%;
  background: rgba(255, 255, 255, 0.9);
  backdrop-filter: blur(10px);
  border-bottom: 1px solid #ececf1;
}

.header-inner {
  max-width: 1180px;
  margin: 0 auto;
  padding: 0 16px;
  height: 60px;
  display: flex;
  align-items: center;
  gap: 16px;
}

.brand {
  display: flex;
  align-items: center;
  gap: 8px;
  text-decoration: none;
  flex-shrink: 0;
}

.brand-logo {
  width: 30px;
  height: 30px;
  border-radius: 8px;
  background: linear-gradient(135deg, #6366f1, #8b5cf6);
  color: #fff;
  font-size: 12px;
  font-weight: 700;
  display: flex;
  align-items: center;
  justify-content: center;
}

.brand-text {
  font-size: 17px;
  font-weight: 700;
  color: #1f2937;
}

.nav {
  display: flex;
  align-items: center;
  gap: 4px;
}

.nav-link {
  padding: 6px 12px;
  border-radius: 8px;
  font-size: 14px;
  color: #4b5563;
  text-decoration: none;
  transition: background-color 0.2s, color 0.2s;
}

.nav-link:hover {
  background: #f3f4f6;
  color: #111827;
}

.nav-link--active {
  color: #4f46e5;
  background: #eef2ff;
  font-weight: 600;
}

.search {
  flex: 1;
  display: flex;
  align-items: center;
  max-width: 320px;
  margin-left: auto;
}

.search-input {
  flex: 1;
  min-width: 0;
  height: 34px;
  padding: 0 12px;
  font-size: 13px;
  color: #1f2937;
  border: 1px solid #e5e7eb;
  border-right: none;
  border-radius: 8px 0 0 8px;
  outline: none;
  background: #fff;
}

.search-input:focus {
  border-color: #a5b4fc;
}

.search-btn {
  height: 34px;
  padding: 0 14px;
  font-size: 13px;
  color: #fff;
  background: #4f46e5;
  border: none;
  border-radius: 0 8px 8px 0;
  cursor: pointer;
}

.search-btn:hover {
  background: #4338ca;
}

.actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.btn {
  display: inline-flex;
  align-items: center;
  height: 34px;
  padding: 0 14px;
  font-size: 13px;
  border-radius: 8px;
  border: 1px solid transparent;
  cursor: pointer;
  text-decoration: none;
  transition: background-color 0.2s, color 0.2s, border-color 0.2s;
}

.btn-primary {
  color: #fff;
  background: #4f46e5;
}

.btn-primary:hover {
  background: #4338ca;
}

.btn-ghost {
  color: #4f46e5;
  border-color: #c7d2fe;
  background: #fff;
}

.btn-ghost:hover {
  background: #eef2ff;
}

.user {
  position: relative;
}

.user-btn {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 8px;
  background: transparent;
  border: none;
  border-radius: 8px;
  cursor: pointer;
}

.user-btn:hover {
  background: #f3f4f6;
}

.avatar {
  width: 26px;
  height: 26px;
  border-radius: 50%;
  object-fit: cover;
}

.avatar--text {
  display: flex;
  align-items: center;
  justify-content: center;
  background: #6366f1;
  color: #fff;
  font-size: 12px;
  font-weight: 600;
}

.user-name {
  font-size: 13px;
  color: #374151;
  max-width: 90px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.caret {
  font-size: 10px;
  color: #9ca3af;
}

.user-menu {
  position: absolute;
  right: 0;
  top: 42px;
  min-width: 150px;
  padding: 6px;
  background: #fff;
  border: 1px solid #ececf1;
  border-radius: 10px;
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.12);
  display: flex;
  flex-direction: column;
}

.user-menu-item {
  padding: 8px 10px;
  font-size: 13px;
  color: #374151;
  text-align: left;
  text-decoration: none;
  background: transparent;
  border: none;
  border-radius: 6px;
  cursor: pointer;
}

.user-menu-item:hover {
  background: #f3f4f6;
  color: #111827;
}

.menu-toggle {
  display: none;
  flex-direction: column;
  justify-content: center;
  gap: 4px;
  width: 34px;
  height: 34px;
  padding: 0 6px;
  background: transparent;
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  cursor: pointer;
}

.menu-toggle span {
  display: block;
  height: 2px;
  width: 100%;
  background: #4b5563;
  border-radius: 2px;
}

@media (max-width: 860px) {
  .search {
    display: none;
  }

  .menu-toggle {
    display: flex;
  }

  .nav {
    position: absolute;
    left: 0;
    right: 0;
    top: 60px;
    flex-direction: column;
    align-items: stretch;
    gap: 2px;
    padding: 8px 16px 12px;
    background: #fff;
    border-bottom: 1px solid #ececf1;
    box-shadow: 0 10px 20px rgba(15, 23, 42, 0.08);
    display: none;
  }

  .nav--open {
    display: flex;
  }

  .btn-primary {
    display: none;
  }

  .user-name {
    display: none;
  }
}
</style>
