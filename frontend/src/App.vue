<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'

const route = useRoute()
const router = useRouter()
const menuOpen = ref(false)

interface NavItem {
  label: string
  path: string
}

const navItems: NavItem[] = [
  { label: '文章', path: '/' },
  { label: '标签', path: '/tags' },
  { label: '归档', path: '/archive' },
  { label: '关于', path: '/about' }
]

const token = computed(() => localStorage.getItem('token') || '')
const username = computed(() => localStorage.getItem('username') || '游客')

function isActive(path: string): boolean {
  if (path === '/') {
    return route.path === '/'
  }
  return route.path === path || route.path.startsWith(path + '/')
}

function closeMenu(): void {
  menuOpen.value = false
}

function logout(): void {
  localStorage.removeItem('token')
  localStorage.removeItem('username')
  closeMenu()
  router.push('/login')
}
</script>

<template>
  <div class="app-shell">
    <header class="app-header">
      <div class="header-inner">
        <router-link to="/" class="brand" @click="closeMenu">
          <span class="brand-mark">AI</span>
          <span class="brand-text">ai-blog-v2</span>
        </router-link>

        <button
          class="menu-toggle"
          type="button"
          :aria-expanded="menuOpen"
          aria-label="切换导航菜单"
          @click="menuOpen = !menuOpen"
        >
          <span></span>
          <span></span>
          <span></span>
        </button>

        <nav class="nav" :class="{ 'nav--open': menuOpen }">
          <router-link
            v-for="item in navItems"
            :key="item.path"
            :to="item.path"
            class="nav-link"
            :class="{ 'nav-link--active': isActive(item.path) }"
            @click="closeMenu"
          >
            {{ item.label }}
          </router-link>
          <router-link
            v-if="token"
            to="/editor"
            class="nav-link"
            @click="closeMenu"
          >
            写文章
          </router-link>
        </nav>

        <div class="user-area">
          <template v-if="token">
            <span class="user-name">{{ username }}</span>
            <button class="btn btn-ghost" type="button" @click="logout">退出</button>
          </template>
          <router-link v-else to="/login" class="btn btn-primary">登录</router-link>
        </div>
      </div>
    </header>

    <main class="app-main">
      <router-view v-slot="{ Component }">
        <transition name="fade" mode="out-in">
          <component :is="Component" />
        </transition>
      </router-view>
    </main>

    <footer class="app-footer">
      <p>© 2026 ai-blog-v2 · Go + Vue 3 构建</p>
    </footer>
  </div>
</template>

<style scoped>
.app-shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background: #f6f7fb;
  color: #1f2933;
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif;
}

.app-header {
  position: sticky;
  top: 0;
  z-index: 100;
  background: #ffffff;
  border-bottom: 1px solid #e5e7eb;
  box-shadow: 0 1px 4px rgba(15, 23, 42, 0.04);
}

.header-inner {
  max-width: 1080px;
  margin: 0 auto;
  padding: 0 20px;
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
  color: #111827;
  font-weight: 700;
  letter-spacing: 0.3px;
}

.brand-mark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 8px;
  background: linear-gradient(135deg, #4f46e5, #06b6d4);
  color: #ffffff;
  font-size: 12px;
  font-weight: 700;
}

.brand-text {
  font-size: 16px;
}

.nav {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 1;
}

.nav-link {
  padding: 6px 12px;
  border-radius: 8px;
  font-size: 14px;
  color: #4b5563;
  text-decoration: none;
  transition: background-color 0.2s ease, color 0.2s ease;
}

.nav-link:hover {
  background: #eef2ff;
  color: #4338ca;
}

.nav-link--active {
  background: #eef2ff;
  color: #4338ca;
  font-weight: 600;
}

.user-area {
  display: flex;
  align-items: center;
  gap: 10px;
}

.user-name {
  font-size: 13px;
  color: #6b7280;
}

.btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 6px 14px;
  border-radius: 8px;
  border: 1px solid transparent;
  font-size: 13px;
  cursor: pointer;
  text-decoration: none;
  transition: background-color 0.2s ease, color 0.2s ease, border-color 0.2s ease;
}

.btn-primary {
  background: #4f46e5;
  color: #ffffff;
}

.btn-primary:hover {
  background: #4338ca;
}

.btn-ghost {
  background: transparent;
  color: #6b7280;
  border-color: #e5e7eb;
}

.btn-ghost:hover {
  color: #dc2626;
  border-color: #fecaca;
  background: #fef2f2;
}

.menu-toggle {
  display: none;
  flex-direction: column;
  justify-content: center;
  gap: 4px;
  width: 34px;
  height: 34px;
  padding: 6px;
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  background: #ffffff;
  cursor: pointer;
}

.menu-toggle span {
  display: block;
  height: 2px;
  width: 100%;
  background: #4b5563;
  border-radius: 2px;
}

.app-main {
  flex: 1;
  width: 100%;
  max-width: 1080px;
  margin: 0 auto;
  padding: 24px 20px 48px;
}

.app-footer {
  border-top: 1px solid #e5e7eb;
  background: #ffffff;
  padding: 16px 20px;
  text-align: center;
  font-size: 12px;
  color: #9ca3af;
}

.app-footer p {
  margin: 0;
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.18s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}

@media (max-width: 768px) {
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
    background: #ffffff;
    border-bottom: 1px solid #e5e7eb;
    box-shadow: 0 8px 16px rgba(15, 23, 42, 0.06);
    display: none;
  }

  .nav--open {
    display: flex;
  }

  .brand-text {
    font-size: 15px;
  }

  .user-name {
    display: none;
  }
}
</style>
