<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import axios from 'axios'

interface Tag {
  id: number
  name: string
}

interface Post {
  id: number
  title: string
  summary?: string
  content?: string
  cover?: string
  author?: string
  view_count?: number
  created_at?: string
  updated_at?: string
  tags?: Tag[]
}

interface CommentItem {
  id: number
  post_id?: number
  author?: string
  content: string
  created_at?: string
}

const route = useRoute()
const router = useRouter()

const http = axios.create({
  baseURL: '/api',
  timeout: 15000
})

const loading = ref(false)
const commentsLoading = ref(false)
const submitting = ref(false)
const notFound = ref(false)
const errorMsg = ref('')
const message = ref('')
const messageOk = ref(true)

const post = ref<Post | null>(null)
const comments = ref<CommentItem[]>([])

const form = reactive({
  author: '',
  content: ''
})

const token = ref(localStorage.getItem('token') || '')
const loginName = ref(localStorage.getItem('username') || '')

const postId = computed(() => Number(route.params.id))
const tagList = computed<Tag[]>(() => post.value?.tags || [])

const htmlContent = computed(() => renderMarkdown(post.value?.content || ''))

const readingMinutes = computed(() => {
  const text = (post.value?.content || '').replace(/\s+/g, '')
  return Math.max(1, Math.round(text.length / 400))
})

function escapeHtml(input: string): string {
  return input
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function renderInline(text: string): string {
  let out = escapeHtml(text)
  out = out.replace(/`([^`]+)`/g, '<code class="inline-code">$1</code>')
  out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
  out = out.replace(/(^|[^*])\*([^*\n]+)\*/g, '$1<em>$2</em>')
  out = out.replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, '<img src="$2" alt="$1" />')
  out = out.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>')
  return out
}

function renderMarkdown(source: string): string {
  const lines = source.replace(/\r\n/g, '\n').split('\n')
  const out: string[] = []
  const paragraph: string[] = []
  let inCode = false
  let codeLang = ''
  let codeBuffer: string[] = []
  let listType: 'ul' | 'ol' | null = null

  const flushParagraph = () => {
    if (paragraph.length > 0) {
      out.push('<p>' + paragraph.map((l) => renderInline(l)).join('<br />') + '</p>')
      paragraph.length = 0
    }
  }
  const flushList = () => {
    if (listType !== null) {
      out.push('</' + listType + '>')
      listType = null
    }
  }
  const flushCode = () => {
    out.push(
      '<pre class="code-block" data-lang="' + escapeHtml(codeLang) + '"><code>' + escapeHtml(codeBuffer.join('\n')) + '</code></pre>'
    )
    codeBuffer = []
    codeLang = ''
  }

  for (const rawLine of lines) {
    const line = rawLine
    const trimmed = line.trim()

    if (trimmed.indexOf('```') === 0) {
      if (inCode) {
        flushCode()
        inCode = false
      } else {
        flushParagraph()
        flushList()
        inCode = true
        codeLang = trimmed.slice(3).trim()
      }
      continue
    }

    if (inCode) {
      codeBuffer.push(line)
      continue
    }

    if (trimmed === '') {
      flushParagraph()
      flushList()
      continue
    }

    const heading = /^(#{1,6})\s+(.*)$/.exec(trimmed)
    if (heading) {
      flushParagraph()
      flushList()
      const level = heading[1].length
      out.push('<h' + level + '>' + renderInline(heading[2]) + '</h' + level + '>')
      continue
    }

    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      flushParagraph()
      flushList()
      out.push('<hr />')
      continue
    }

    if (/^>\s?/.test(trimmed)) {
      flushParagraph()
      flushList()
      out.push('<blockquote>' + renderInline(trimmed.replace(/^>\s?/, '')) + '</blockquote>')
      continue
    }

    const unordered = /^[-*+]\s+(.*)$/.exec(trimmed)
    const ordered = /^\d+[.)]\s+(.*)$/.exec(trimmed)
    if (unordered || ordered) {
      flushParagraph()
      const want: 'ul' | 'ol' = unordered ? 'ul' : 'ol'
      if (listType !== want) {
        flushList()
        out.push('<' + want + '>')
        listType = want
      }
      out.push('<li>' + renderInline(unordered ? unordered[1] : ordered?.[1] || '') + '</li>')
      continue
    }

    paragraph.push(trimmed)
  }

  flushParagraph()
  flushList()
  if (inCode && codeBuffer.length > 0) {
    flushCode()
  }
  return out.join('\n')
}

function formatDate(value?: string): string {
  if (!value) return '刚刚'
  const d = new Date(value)
  if (isNaN(d.getTime())) return value
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  return (
    d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes())
  )
}

function unwrap<T>(payload: any): T {
  if (payload && typeof payload === 'object' && 'data' in payload) {
    return (payload as any).data as T
  }
  return payload as T
}

async function fetchPost() {
  if (!postId.value || isNaN(postId.value)) {
    notFound.value = true
    return
  }
  loading.value = true
  errorMsg.value = ''
  notFound.value = false
  try {
    const res = await http.get('/posts/' + postId.value)
    post.value = unwrap<Post>(res.data)
    if (post.value && post.value.title) {
      document.title = post.value.title + ' - ai-blog-v2'
    }
  } catch (err: any) {
    const status = err?.response?.status
    if (status === 404) {
      notFound.value = true
    } else {
      errorMsg.value = err?.response?.data?.message || err?.message || '文章加载失败，请稍后重试'
    }
  } finally {
    loading.value = false
  }
}

async function fetchComments() {
  commentsLoading.value = true
  try {
    const res = await http.get('/posts/' + postId.value + '/comments')
    const data = unwrap<any>(res.data)
    comments.value = Array.isArray(data) ? (data as CommentItem[]) : data?.list || []
  } catch (err) {
    comments.value = []
  } finally {
    commentsLoading.value = false
  }
}

function setMessage(text: string, ok: boolean) {
  message.value = text
  messageOk.value = ok
  window.setTimeout(() => {
    message.value = ''
  }, 3000)
}

async function submitComment() {
  const content = form.content.trim()
  if (!content) {
    setMessage('评论内容不能为空', false)
    return
  }
  if (!token.value) {
    setMessage('请先登录后再发表评论', false)
    router.push({ path: '/login', query: { redirect: route.fullPath } })
    return
  }
  submitting.value = true
  try {
    await http.post(
      '/posts/' + postId.value + '/comments',
      {
        post_id: postId.value,
        author: form.author.trim() || loginName.value || '匿名',
        content: content
      },
      { headers: { Authorization: 'Bearer ' + token.value } }
    )
    form.content = ''
    setMessage('评论发表成功', true)
    await fetchComments()
  } catch (err: any) {
    const status = err?.response?.status
    if (status === 401) {
      token.value = ''
      setMessage('登录已过期，请重新登录', false)
    } else {
      setMessage(err?.response?.data?.message || '评论发表失败', false)
    }
  } finally {
    submitting.value = false
  }
}

function refresh() {
  fetchPost()
  fetchComments()
}

function goBack() {
  if (window.history.state && window.history.state.back) {
    router.back()
  } else {
    router.push('/posts')
  }
}

function goToTag(name: string) {
  router.push('/tags/' + encodeURIComponent(name))
}

watch(postId, () => {
  refresh()
})

onMounted(() => {
  token.value = localStorage.getItem('token') || ''
  loginName.value = localStorage.getItem('username') || ''
  refresh()
})
</script>

<template>
  <div class="post-detail">
    <div class="toolbar">
      <button class="btn ghost" type="button" @click="goBack">&larr; 返回列表</button>
      <button class="btn ghost" type="button" @click="refresh">刷新</button>
    </div>

    <div v-if="loading" class="state">文章加载中…</div>

    <div v-else-if="notFound" class="state error">
      <p>文章不存在或已被删除。</p>
      <button class="btn" type="button" @click="goBack">返回文章列表</button>
    </div>

    <div v-else-if="errorMsg" class="state error">
      <p>{{ errorMsg }}</p>
      <button class="btn" type="button" @click="refresh">重试</button>
    </div>

    <article v-else-if="post" class="article">
      <header class="article-header">
        <h1 class="title">{{ post.title }}</h1>
        <div class="meta">
          <span class="author">{{ post.author || '匿名' }}</span>
          <span class="dot">·</span>
          <span>{{ formatDate(post.created_at) }}</span>
          <span class="dot">·</span>
          <span>{{ readingMinutes }} 分钟阅读</span>
          <span class="dot">·</span>
          <span>{{ post.view_count || 0 }} 次阅读</span>
        </div>
        <div v-if="tagList.length" class="tags">
          <button v-for="tag in tagList" :key="tag.id" class="tag" type="button" @click="goToTag(tag.name)">
            #{{ tag.name }}
          </button>
        </div>
      </header>

      <img v-if="post.cover" :src="post.cover" :alt="post.title" class="cover" />

      <section class="content markdown-body" v-html="htmlContent"></section>

      <p v-if="post.summary" class="summary">{{ post.summary }}</p>
    </article>

    <section class="comments">
      <h2 class="comments-title">评论（{{ comments.length }}）</h2>

      <div v-if="commentsLoading" class="state small">评论加载中…</div>

      <ul v-else-if="comments.length" class="comment-list">
        <li v-for="item in comments" :key="item.id" class="comment-item">
          <div class="comment-head">
            <span class="comment-author">{{ item.author || '匿名' }}</span>
            <span class="comment-time">{{ formatDate(item.created_at) }}</span>
          </div>
          <p class="comment-body">{{ item.content }}</p>
        </li>
      </ul>

      <p v-else class="state small">还没有评论，来说两句吧～</p>

      <form class="comment-form" @submit.prevent="submitComment">
        <input v-model="form.author" class="input" type="text" placeholder="昵称（留空则使用当前登录用户）" maxlength="32" />
        <textarea v-model="form.content" class="input textarea" rows="4" placeholder="写下你的评论…" maxlength="1000"></textarea>
        <div class="form-actions">
          <span v-if="message" class="message" :class="{ ok: messageOk }">{{ message }}</span>
          <button class="btn primary" type="submit" :disabled="submitting || !form.content.trim()">
            {{ submitting ? '提交中…' : '发表评论' }}
          </button>
        </div>
      </form>
    </section>
  </div>
</template>

<style scoped>
.post-detail {
  max-width: 820px;
  margin: 0 auto;
  padding: 24px 16px 64px;
  color: #24292f;
  line-height: 1.7;
}

.toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 20px;
}

.btn {
  border: 1px solid #d0d7de;
  background: #ffffff;
  color: #24292f;
  border-radius: 6px;
  padding: 6px 14px;
  font-size: 14px;
  cursor: pointer;
  transition: all 0.2s ease;
}

.btn:hover:not(:disabled) {
  background: #f3f4f6;
}

.btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
}

.btn.primary:hover:not(:disabled) {
  background: #1d4ed8;
}

.btn.ghost {
  background: transparent;
}

.state {
  padding: 32px 0;
  text-align: center;
  color: #57606a;
}

.state.small {
  padding: 16px 0;
  font-size: 14px;
}

.state.error {
  color: #b91c1c;
}

.article {
  background: #ffffff;
  border: 1px solid #eaecef;
  border-radius: 10px;
  padding: 28px 28px 32px;
  margin-bottom: 28px;
}

.article-header {
  border-bottom: 1px solid #eaecef;
  padding-bottom: 16px;
  margin-bottom: 20px;
}

.title {
  font-size: 30px;
  line-height: 1.35;
  margin: 0 0 12px;
}

.meta {
  font-size: 13px;
  color: #6b7280;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.meta .author {
  font-weight: 600;
  color: #374151;
}

.dot {
  color: #d0d7de;
}

.tags {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.tag {
  border: none;
  background: #eef2ff;
  color: #4338ca;
  border-radius: 999px;
  padding: 4px 12px;
  font-size: 13px;
  cursor: pointer;
}

.tag:hover {
  background: #e0e7ff;
}

.cover {
  width: 100%;
  max-height: 380px;
  object-fit: cover;
  border-radius: 8px;
  margin-bottom: 20px;
}

.summary {
  margin-top: 24px;
  padding: 12px 16px;
  background: #f8fafc;
  border-left: 3px solid #94a3b8;
  color: #475569;
  font-size: 14px;
}

.markdown-body :deep(h1),
.markdown-body :deep(h2),
.markdown-body :deep(h3),
.markdown-body :deep(h4) {
  margin: 24px 0 12px;
  line-height: 1.4;
  font-weight: 700;
}

.markdown-body :deep(h1) {
  font-size: 26px;
}

.markdown-body :deep(h2) {
  font-size: 22px;
  border-bottom: 1px solid #eaecef;
  padding-bottom: 6px;
}

.markdown-body :deep(h3) {
  font-size: 18px;
}

.markdown-body :deep(p) {
  margin: 12px 0;
}

.markdown-body :deep(a) {
  color: #2563eb;
  text-decoration: none;
}

.markdown-body :deep(a:hover) {
  text-decoration: underline;
}

.markdown-body :deep(ul),
.markdown-body :deep(ol) {
  padding-left: 24px;
  margin: 12px 0;
}

.markdown-body :deep(blockquote) {
  margin: 16px 0;
  padding: 8px 16px;
  border-left: 4px solid #d0d7de;
  color: #57606a;
  background: #f9fafb;
}

.markdown-body :deep(hr) {
  border: none;
  border-top: 1px solid #eaecef;
  margin: 24px 0;
}

.markdown-body :deep(.inline-code) {
  background: #f1f5f9;
  color: #b91c1c;
  padding: 2px 6px;
  border-radius: 4px;
  font-size: 0.9em;
  font-family: 'SFMono-Regular', Consolas, monospace;
}

.markdown-body :deep(.code-block) {
  background: #0d1117;
  color: #e6edf3;
  padding: 16px;
  border-radius: 8px;
  overflow-x: auto;
  margin: 16px 0;
  font-size: 13px;
  line-height: 1.6;
}

.markdown-body :deep(img) {
  max-width: 100%;
  border-radius: 6px;
}

.comments {
  background: #ffffff;
  border: 1px solid #eaecef;
  border-radius: 10px;
  padding: 24px 28px 28px;
}

.comments-title {
  font-size: 20px;
  margin: 0 0 16px;
}

.comment-list {
  list-style: none;
  margin: 0 0 24px;
  padding: 0;
}

.comment-item {
  padding: 14px 0;
  border-bottom: 1px dashed #eaecef;
}

.comment-item:last-child {
  border-bottom: none;
}

.comment-head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 6px;
}

.comment-author {
  font-weight: 600;
  font-size: 14px;
}

.comment-time {
  font-size: 12px;
  color: #9ca3af;
}

.comment-body {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  color: #374151;
}

.comment-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
  border-top: 1px solid #eaecef;
  padding-top: 20px;
}

.input {
  width: 100%;
  box-sizing: border-box;
  border: 1px solid #d0d7de;
  border-radius: 6px;
  padding: 8px 12px;
  font-size: 14px;
  font-family: inherit;
  outline: none;
}

.input:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.12);
}

.textarea {
  resize: vertical;
  min-height: 96px;
}

.form-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.message {
  font-size: 13px;
  color: #b91c1c;
}

.message.ok {
  color: #15803d;
}

@media (max-width: 640px) {
  .article,
  .comments {
    padding: 18px 16px;
  }

  .title {
    font-size: 24px;
  }
}
</style>
