<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'

interface Tag {
  id: number
  name: string
  slug: string
}

interface Post {
  id: number
  title: string
  slug: string
  summary: string
  content: string
  author: string
  status: string
  viewCount: number
  commentCount: number
  createdAt: string
  updatedAt: string
  tags: Tag[]
}

const router = useRouter()
const api = axios.create({ baseURL: '/api', timeout: 10000 })

const loading = ref(false)
const errorMessage = ref('')
const posts = ref<Post[]>([])
const tags = ref<Tag[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)
const keyword = ref('')
const activeTagId = ref<number | null>(null)

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))

const pageNumbers = computed<number[]>(() => {
  const result: number[] = []
  const start = Math.max(1, page.value - 2)
  const end = Math.min(totalPages.value, start + 4)
  for (let i = start; i <= end; i += 1) {
    result.push(i)
  }
  return result
})

const activeTag = computed<Tag | null>(() => {
  if (activeTagId.value === null) return null
  for (let i = 0; i < tags.value.length; i += 1) {
    if (tags.value[i].id === activeTagId.value) return tags.value[i]
  }
  return null
})

function pickList(payload: any): any[] {
  if (Array.isArray(payload)) return payload
  if (!payload || typeof payload !== 'object') return []
  const candidates: any[] = [
    payload.list,
    payload.items,
    payload.posts,
    payload.data,
    payload.data && payload.data.list,
    payload.data && payload.data.items
  ]
  for (let i = 0; i < candidates.length; i += 1) {
    if (Array.isArray(candidates[i])) return candidates[i]
  }
  return []
}

function pickTotal(payload: any, fallback: number): number {
  if (!payload || typeof payload !== 'object') return fallback
  const raw = payload.total !== undefined ? payload.total : (payload.data && payload.data.total)
  const num = Number(raw)
  return Number.isFinite(num) && num > 0 ? num : fallback
}

function normalizeTag(item: any, index: number): Tag {
  return {
    id: Number(item && item.id !== undefined ? item.id : index + 1),
    name: String((item && item.name) || '未命名标签'),
    slug: String((item && item.slug) || '')
  }
}

function normalizePost(item: any, index: number): Post {
  const rawTags = item && Array.isArray(item.tags) ? item.tags : []
  return {
    id: Number(item && item.id !== undefined ? item.id : index + 1),
    title: String((item && item.title) || '未命名文章'),
    slug: String((item && item.slug) || ''),
    summary: String((item && item.summary) || ''),
    content: String((item && item.content) || ''),
    author: String((item && (item.author || item.authorName)) || '匿名'),
    status: String((item && item.status) || 'published'),
    viewCount: Number((item && (item.viewCount !== undefined ? item.viewCount : item.views)) || 0),
    commentCount: Number((item && (item.commentCount !== undefined ? item.commentCount : item.comments)) || 0),
    createdAt: String((item && (item.createdAt || item.created_at)) || ''),
    updatedAt: String((item && (item.updatedAt || item.updated_at)) || ''),
    tags: rawTags.map((t: any, i: number) => normalizeTag(t, i))
  }
}

function excerptOf(post: Post): string {
  if (post.summary) return post.summary
  const plain = post.content
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/[#>*_`~]/g, ' ')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\s+/g, ' ')
    .trim()
  return plain.length > 120 ? plain.slice(0, 120) + '...' : plain
}

function formatDate(value: string): string {
  if (!value) return '未知时间'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  return date.getFullYear() + '-' + pad(date.getMonth() + 1) + '-' + pad(date.getDate())
}

async function fetchPosts() {
  loading.value = true
  errorMessage.value = ''
  try {
    const params: Record<string, any> = {
      page: page.value,
      pageSize: pageSize.value
    }
    const kw = keyword.value.trim()
    if (kw) params.keyword = kw
    if (activeTagId.value !== null) params.tagId = activeTagId.value
    const res = await api.get('/posts', { params })
    const payload = res.data
    const rawList = pickList(payload)
    posts.value = rawList.map((item, index) => normalizePost(item, index))
    total.value = pickTotal(payload, posts.value.length)
  } catch (err) {
    errorMessage.value = '加载文章列表失败，请检查后端服务是否已启动。'
    posts.value = []
    total.value = 0
  } finally {
    loading.value = false
  }
}

async function fetchTags() {
  try {
    const res = await api.get('/tags')
    const rawList = pickList(res.data)
    tags.value = rawList.map((item, index) => normalizeTag(item, index))
  } catch (err) {
    tags.value = []
  }
}

function resetAndLoad() {
  if (page.value === 1) {
    fetchPosts()
  } else {
    page.value = 1
  }
}

function refresh() {
  fetchTags()
  fetchPosts()
}

function selectTag(id: number | null) {
  if (activeTagId.value === id) return
  activeTagId.value = id
  resetAndLoad()
}

function goToPage(target: number) {
  if (target < 1 || target > totalPages.value || target === page.value) return
  page.value = target
  if (typeof window !== 'undefined') {
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
}

function openPost(post: Post) {
  const target = post.slug ? '/posts/' + post.slug : '/posts/' + post.id
  router.push(target)
}

let searchTimer: ReturnType<typeof setTimeout> | null = null
watch(keyword, () => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    resetAndLoad()
  }, 300)
})

watch(activeTagId, () => {
  resetAndLoad()
})

watch(page, () => {
  fetchPosts()
})

onMounted(() => {
  fetchTags()
  fetchPosts()
})
</script>

<template>
  <div class="post-list-view">
    <header class="page-header">
      <div class="header-text">
        <h1 class="page-title">文章列表</h1>
        <p class="page-desc">
          共 {{ total }} 篇文章<span v-if="activeTag">，当前标签：{{ activeTag.name }}</span>
        </p>
      </div>
      <button class="btn btn-ghost" type="button" :disabled="loading" @click="refresh">
        {{ loading ? '加载中…' : '刷新' }}
      </button>
    </header>

    <section class="toolbar">
      <input
        v-model="keyword"
        class="search-input"
        type="search"
        placeholder="搜索标题或内容关键词…"
      />
      <div class="tag-filter">
        <button
          class="tag-chip"
          :class="{ active: activeTagId === null }"
          type="button"
          @click="selectTag(null)"
        >
          全部
        </button>
        <button
          v-for="tag in tags"
          :key="tag.id"
          class="tag-chip"
          :class="{ active: activeTagId === tag.id }"
          type="button"
          @click="selectTag(tag.id)"
        >
          {{ tag.name }}
        </button>
        <span v-if="!tags.length" class="tag-empty">暂无标签</span>
      </div>
    </section>

    <p v-if="errorMessage" class="error-banner">{{ errorMessage }}</p>

    <div v-if="loading" class="post-grid">
      <div v-for="n in 3" :key="'skeleton-' + n" class="post-card skeleton"></div>
    </div>

    <div v-else-if="posts.length" class="post-grid">
      <article
        v-for="post in posts"
        :key="post.id"
        class="post-card"
        @click="openPost(post)"
      >
        <h2 class="post-title">{{ post.title }}</h2>
        <p class="post-excerpt">{{ excerptOf(post) }}</p>
        <div v-if="post.tags.length" class="post-tags">
          <span v-for="tag in post.tags" :key="tag.id" class="tag-mini">#{{ tag.name }}</span>
        </div>
        <footer class="post-meta">
          <span class="meta-item">{{ post.author }}</span>
          <span class="meta-item">{{ formatDate(post.createdAt) }}</span>
          <span class="meta-item">阅读 {{ post.viewCount }}</span>
          <span class="meta-item">评论 {{ post.commentCount }}</span>
        </footer>
      </article>
    </div>

    <div v-else class="empty-state">
      <p class="empty-title">暂无文章</p>
      <p class="empty-desc">换个关键词或标签试试吧。</p>
    </div>

    <nav v-if="!loading && totalPages > 1" class="pagination">
      <button class="page-btn" type="button" :disabled="page <= 1" @click="goToPage(page - 1)">
        上一页
      </button>
      <button
        v-for="p in pageNumbers"
        :key="p"
        class="page-btn"
        :class="{ active: p === page }"
        type="button"
        @click="goToPage(p)"
      >
        {{ p }}
      </button>
      <button
        class="page-btn"
        type="button"
        :disabled="page >= totalPages"
        @click="goToPage(page + 1)"
      >
        下一页
      </button>
    </nav>
  </div>
</template>

<style scoped>
.post-list-view {
  max-width: 960px;
  margin: 0 auto;
  padding: 24px 16px 48px;
  color: #1f2933;
  font-family: 'Helvetica Neue', Helvetica, 'PingFang SC', 'Microsoft YaHei', sans-serif;
}

.page-header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 20px;
}

.page-title {
  margin: 0;
  font-size: 26px;
  font-weight: 700;
}

.page-desc {
  margin: 6px 0 0;
  font-size: 14px;
  color: #6b7280;
}

.btn {
  border: 1px solid #d1d5db;
  background: #ffffff;
  border-radius: 8px;
  padding: 8px 16px;
  font-size: 14px;
  cursor: pointer;
  transition: all 0.2s ease;
}

.btn:hover:not(:disabled) {
  border-color: #2563eb;
  color: #2563eb;
}

.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.toolbar {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 20px;
}

.search-input {
  width: 100%;
  box-sizing: border-box;
  padding: 10px 14px;
  border: 1px solid #d1d5db;
  border-radius: 8px;
  font-size: 14px;
  outline: none;
  transition: border-color 0.2s ease;
}

.search-input:focus {
  border-color: #2563eb;
}

.tag-filter {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.tag-chip {
  border: 1px solid #e5e7eb;
  background: #f9fafb;
  color: #4b5563;
  border-radius: 999px;
  padding: 5px 14px;
  font-size: 13px;
  cursor: pointer;
  transition: all 0.2s ease;
}

.tag-chip:hover {
  border-color: #2563eb;
  color: #2563eb;
}

.tag-chip.active {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
}

.tag-empty {
  font-size: 13px;
  color: #9ca3af;
}

.error-banner {
  margin: 0 0 16px;
  padding: 10px 14px;
  border-radius: 8px;
  background: #fef2f2;
  border: 1px solid #fecaca;
  color: #b91c1c;
  font-size: 14px;
}

.post-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 16px;
}

.post-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 18px;
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  background: #ffffff;
  cursor: pointer;
  transition: transform 0.2s ease, box-shadow 0.2s ease, border-color 0.2s ease;
}

.post-card:hover {
  transform: translateY(-2px);
  border-color: #bfdbfe;
  box-shadow: 0 8px 24px rgba(37, 99, 235, 0.12);
}

.post-card.skeleton {
  min-height: 150px;
  cursor: default;
  background: linear-gradient(90deg, #f3f4f6 25%, #e5e7eb 37%, #f3f4f6 63%);
  background-size: 400% 100%;
  animation: shimmer 1.4s ease infinite;
}

@keyframes shimmer {
  0% {
    background-position: 100% 50%;
  }
  100% {
    background-position: 0 50%;
  }
}

.post-title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  line-height: 1.4;
  color: #111827;
}

.post-excerpt {
  margin: 0;
  font-size: 14px;
  line-height: 1.6;
  color: #4b5563;
}

.post-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.tag-mini {
  font-size: 12px;
  color: #2563eb;
  background: #eff6ff;
  border-radius: 6px;
  padding: 2px 8px;
}

.post-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  margin-top: auto;
  padding-top: 10px;
  border-top: 1px dashed #e5e7eb;
  font-size: 12px;
  color: #9ca3af;
}

.meta-item {
  white-space: nowrap;
}

.empty-state {
  padding: 48px 16px;
  text-align: center;
  border: 1px dashed #e5e7eb;
  border-radius: 12px;
  background: #fafafa;
}

.empty-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: #374151;
}

.empty-desc {
  margin: 8px 0 0;
  font-size: 14px;
  color: #9ca3af;
}

.pagination {
  display: flex;
  justify-content: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 28px;
}

.page-btn {
  min-width: 38px;
  padding: 6px 12px;
  border: 1px solid #e5e7eb;
  background: #ffffff;
  border-radius: 8px;
  font-size: 14px;
  color: #4b5563;
  cursor: pointer;
  transition: all 0.2s ease;
}

.page-btn:hover:not(:disabled) {
  border-color: #2563eb;
  color: #2563eb;
}

.page-btn.active {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
}

.page-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

@media (max-width: 600px) {
  .page-header {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
