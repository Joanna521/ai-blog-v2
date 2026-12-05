<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'

const route = useRoute()

const navItems: Array<{ name: string; path: string }> = [
  { name: '首页', path: '/' },
  { name: '文章', path: '/posts' },
  { name: '归档', path: '/archive' },
  { name: '关于', path: '/about' },
]

const currentPath = computed(() => route.path)

const isActive = (path: string): boolean => {
  if (path === '/') {
    return currentPath.value === '/'
  }
  return currentPath.value === path || currentPath.value.startsWith(path + '/')
}

const year = new Date().getFullYear()
</script>

<template>
  <div class="app-shell">
    <header class="app-header">
      <div class="header-inner">
        <router-link class="brand" to="/">
          <span class="brand-mark">AI</span>
          <span class="brand-name">ai-blog-v2</span>
        </router-link>

        <nav class="nav">
          <router-link
            v-for="item in navItems"
            :key="item.path"
            :to="item.path"
            class="nav-link"
            :class="{ 'is-active': isActive(item.path) }"
          >
            {{ item.name }}
          </router-link>
        </nav>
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
      <span>© {{ year }} ai-blog-v2 · Go + Vue 3</span>
      <span class="footer-sep">/</span>
      <span>Markdown 渲染已启用</span>
    </footer>
  </div>
</template>

<style scoped>
.app-shell {
  display: flex;
  flex-direction: column;
  min-height: 100vh;
  background-color: #f7f8fa;
  color: #1f2328;
}

.app-header {
  position: sticky;
  top: 0;
  z-index: 100;
  background-color: #ffffff;
  border-bottom: 1px solid #e5e7eb;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.04);
}

.header-inner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  max-width: 960px;
  margin: 0 auto;
  padding: 14px 20px;
}

.brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  text-decoration: none;
  color: inherit;
}

.brand-mark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 8px;
  background: linear-gradient(135deg, #4f46e5, #06b6d4);
  color: #ffffff;
  font-size: 13px;
  font-weight: 700;
  letter-spacing: 0.5px;
}

.brand-name {
  font-size: 16px;
  font-weight: 600;
}

.nav {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.nav-link {
  padding: 6px 12px;
  border-radius: 8px;
  font-size: 14px;
  color: #4b5563;
  text-decoration: none;
  transition: background-color 0.18s ease, color 0.18s ease;
}

.nav-link:hover {
  background-color: #f1f5f9;
  color: #111827;
}

.nav-link.is-active {
  background-color: #eef2ff;
  color: #4f46e5;
  font-weight: 600;
}

.app-main {
  flex: 1;
  width: 100%;
  max-width: 960px;
  margin: 0 auto;
  padding: 28px 20px 48px;
  box-sizing: border-box;
}

.app-footer {
  border-top: 1px solid #e5e7eb;
  background-color: #ffffff;
  padding: 16px 20px;
  text-align: center;
  font-size: 13px;
  color: #6b7280;
}

.footer-sep {
  margin: 0 8px;
  color: #d1d5db;
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.18s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}

/* Markdown 渲染内容样式：通过 :deep 穿透到子组件渲染的 HTML */
:deep(.markdown-body) {
  font-size: 16px;
  line-height: 1.8;
  color: #1f2328;
  word-wrap: break-word;
}

:deep(.markdown-body) > *:first-child {
  margin-top: 0;
}

:deep(.markdown-body) h1,
:deep(.markdown-body) h2,
:deep(.markdown-body) h3,
:deep(.markdown-body) h4,
:deep(.markdown-body) h5,
:deep(.markdown-body) h6 {
  margin: 1.6em 0 0.6em;
  font-weight: 600;
  line-height: 1.35;
  color: #111827;
}

:deep(.markdown-body) h1 {
  font-size: 1.9em;
  padding-bottom: 0.3em;
  border-bottom: 1px solid #e5e7eb;
}

:deep(.markdown-body) h2 {
  font-size: 1.5em;
  padding-bottom: 0.25em;
  border-bottom: 1px solid #eef0f3;
}

:deep(.markdown-body) h3 {
  font-size: 1.25em;
}

:deep(.markdown-body) p {
  margin: 0 0 1em;
}

:deep(.markdown-body) a {
  color: #4f46e5;
  text-decoration: none;
  border-bottom: 1px solid rgba(79, 70, 229, 0.35);
}

:deep(.markdown-body) a:hover {
  border-bottom-color: #4f46e5;
}

:deep(.markdown-body) ul,
:deep(.markdown-body) ol {
  margin: 0 0 1em;
  padding-left: 1.6em;
}

:deep(.markdown-body) li {
  margin: 0.3em 0;
}

:deep(.markdown-body) blockquote {
  margin: 1em 0;
  padding: 0.6em 1em;
  border-left: 4px solid #c7d2fe;
  background-color: #f8fafc;
  color: #4b5563;
}

:deep(.markdown-body) blockquote p:last-child {
  margin-bottom: 0;
}

:deep(.markdown-body) code {
  padding: 0.15em 0.4em;
  border-radius: 4px;
  background-color: #f1f5f9;
  color: #b91c1c;
  font-family: 'SFMono-Regular', Consolas, 'Liberation Mono', Menlo, monospace;
  font-size: 0.9em;
}

:deep(.markdown-body) pre {
  margin: 1em 0;
  padding: 14px 16px;
  overflow-x: auto;
  border-radius: 10px;
  background-color: #0f172a;
  line-height: 1.6;
}

:deep(.markdown-body) pre code {
  padding: 0;
  background-color: transparent;
  color: #e2e8f0;
  font-size: 14px;
}

:deep(.markdown-body) img {
  max-width: 100%;
  height: auto;
  border-radius: 8px;
  display: block;
  margin: 1em auto;
}

:deep(.markdown-body) hr {
  margin: 2em 0;
  border: none;
  border-top: 1px solid #e5e7eb;
}

:deep(.markdown-body) table {
  width: 100%;
  margin: 1em 0;
  border-collapse: collapse;
  font-size: 15px;
}

:deep(.markdown-body) th,
:deep(.markdown-body) td {
  padding: 8px 12px;
  border: 1px solid #e5e7eb;
  text-align: left;
}

:deep(.markdown-body) th {
  background-color: #f8fafc;
  font-weight: 600;
}

@media (max-width: 640px) {
  .header-inner {
    flex-direction: column;
    align-items: flex-start;
    gap: 10px;
  }

  .app-main {
    padding: 20px 14px 40px;
  }

  :deep(.markdown-body) {
    font-size: 15px;
  }
}
</style>
