<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import axios from 'axios'

interface CommentItem {
  id: number
  articleId?: number
  authorId?: number
  authorName: string
  content: string
  createdAt?: string
}

interface Props {
  articleId: number | string
  comments?: CommentItem[]
  canDelete?: boolean
  autoLoad?: boolean
  maxContentLength?: number
}

const props = withDefaults(defineProps<Props>(), {
  comments: () => [],
  canDelete: true,
  autoLoad: true,
  maxContentLength: 500
})

const emit = defineEmits<{
  (e: 'loaded', list: CommentItem[]): void
  (e: 'submitted', item: CommentItem): void
  (e: 'deleted', id: number): void
  (e: 'error', err: unknown): void
}>()

const list = ref<CommentItem[]>([])
const loading = ref(false)
const submitting = ref(false)
const errorMsg = ref('')
const draft = ref('')
const sortByNewest = ref(true)

function authHeaders(): Record<string, string> {
  const token = localStorage.getItem('token') || localStorage.getItem('auth_token') || ''
  return token ? { Authorization: 'Bearer ' + token } : {}
}

function toTimestamp(value?: string): number {
  if (!value) return 0
  const t = new Date(value).getTime()
  return Number.isNaN(t) ? 0 : t
}

function normalizeOne(raw: any): CommentItem | null {
  if (!raw || typeof raw !== 'object') return null
  const data = raw.data && typeof raw.data === 'object' && !Array.isArray(raw.data) ? raw.data : raw
  if (typeof data.id === 'undefined' || data.id === null) return null
  const authorName = data.author_name ?? data.authorName ?? data.author ?? data.nickname ?? ''
  const articleId = data.article_id ?? data.articleId
  const authorId = data.author_id ?? data.authorId ?? data.user_id ?? data.userId
  return {
    id: Number(data.id),
    articleId: typeof articleId === 'undefined' || articleId === null ? undefined : Number(articleId),
    authorId: typeof authorId === 'undefined' || authorId === null ? undefined : Number(authorId),
    authorName: String(authorName || ''),
    content: String(data.content ?? data.body ?? ''),
    createdAt: data.created_at ?? data.createdAt ?? data.create_time ?? ''
  }
}

function normalizeList(payload: any): CommentItem[] {
  let source: any = payload
  if (source && typeof source === 'object' && !Array.isArray(source)) {
    source = source.data ?? source.list ?? source.items ?? source.comments ?? source.records ?? []
  }
  if (!Array.isArray(source)) return []
  return source.map(normalizeOne).filter((item: CommentItem | null): item is CommentItem => item !== null)
}

const sortedList = computed<CommentItem[]>(() => {
  const arr = list.value.slice()
  arr.sort((a, b) => {
    const ta = toTimestamp(a.createdAt)
    const tb = toTimestamp(b.createdAt)
    return sortByNewest.value ? tb - ta : ta - tb
  })
  return arr
})

const total = computed(() => list.value.length)
const remaining = computed(() => props.maxContentLength - draft.value.length)
const canSubmit = computed(() => !submitting.value && draft.value.trim().length > 0)

async function fetchComments() {
  if (props.articleId === '' || props.articleId === null || typeof props.articleId === 'undefined') {
    list.value = []
    return
  }
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await axios.get('/api/articles/' + props.articleId + '/comments')
    list.value = normalizeList(res.data)
    emit('loaded', list.value)
  } catch (err) {
    list.value = []
    errorMsg.value = '评论加载失败，请稍后重试。'
    emit('error', err)
  } finally {
    loading.value = false
  }
}

async function submitComment() {
  const content = draft.value.trim()
  if (!content) {
    errorMsg.value = '评论内容不能为空。'
    return
  }
  if (content.length > props.maxContentLength) {
    errorMsg.value = '评论内容超出长度限制。'
    return
  }
  submitting.value = true
  errorMsg.value = ''
  try {
    const res = await axios.post(
      '/api/articles/' + props.articleId + '/comments',
      { article_id: Number(props.articleId), content: content },
      { headers: authHeaders() }
    )
    const created = normalizeOne(res.data)
    if (created) {
      list.value = [created].concat(list.value)
      draft.value = ''
      emit('submitted', created)
    } else {
      await fetchComments()
    }
  } catch (err) {
    errorMsg.value = '评论发布失败，请登录后再试。'
    emit('error', err)
  } finally {
    submitting.value = false
  }
}

async function removeComment(id: number) {
  if (!window.confirm('确定要删除这条评论吗？')) return
  try {
    await axios.delete('/api/comments/' + id, { headers: authHeaders() })
    list.value = list.value.filter((item) => item.id !== id)
    emit('deleted', id)
  } catch (err) {
    errorMsg.value = '删除失败，你可能没有权限执行该操作。'
    emit('error', err)
  }
}

function formatTime(value?: string): string {
  const ts = toTimestamp(value)
  if (!ts) return '刚刚'
  const diff = Date.now() - ts
  const minute = 60 * 1000
  const hour = 60 * minute
  const day = 24 * hour
  if (diff < minute) return '刚刚'
  if (diff < hour) return Math.floor(diff / minute) + ' 分钟前'
  if (diff < day) return Math.floor(diff / hour) + ' 小时前'
  if (diff < 30 * day) return Math.floor(diff / day) + ' 天前'
  const d = new Date(ts)
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes())
}

function avatarText(name?: string): string {
  const text = (name || '匿名').trim()
  return text ? text.charAt(0).toUpperCase() : '匿'
}

watch(
  () => props.articleId,
  () => {
    draft.value = ''
    fetchComments()
  }
)

watch(
  () => props.comments,
  (val) => {
    if (val && val.length > 0) {
      list.value = normalizeList(val)
    }
  },
  { immediate: true }
)

onMounted(() => {
  if (props.autoLoad && list.value.length === 0) {
    fetchComments()
  }
})

defineExpose({
  refresh: fetchComments,
  comments: sortedList
})
</script>

<template>
  <section class="comment-list">
    <header class="comment-list__header">
      <h3 class="comment-list__title">
        评论
        <span class="comment-list__count">{{ total }}</span>
      </h3>
      <label class="comment-list__sort">
        <input v-model="sortByNewest" type="checkbox" />
        <span>{{ sortByNewest ? '最新在前' : '最早在前' }}</span>
      </label>
    </header>

    <p v-if="errorMsg" class="comment-list__error">{{ errorMsg }}</p>

    <div v-if="loading" class="comment-list__loading">评论加载中…</div>

    <ul v-else-if="sortedList.length" class="comment-list__items">
      <li v-for="item in sortedList" :key="item.id" class="comment-item">
        <div class="comment-item__avatar">{{ avatarText(item.authorName) }}</div>
        <div class="comment-item__body">
          <div class="comment-item__meta">
            <span class="comment-item__author">{{ item.authorName || '匿名' }}</span>
            <time class="comment-item__time">{{ formatTime(item.createdAt) }}</time>
          </div>
          <p class="comment-item__content">{{ item.content }}</p>
        </div>
        <button
          v-if="canDelete"
          class="comment-item__delete"
          type="button"
          @click="removeComment(item.id)"
        >
          删除
        </button>
      </li>
    </ul>

    <p v-else class="comment-list__empty">还没有评论，来抢沙发吧～</p>

    <form class="comment-editor" @submit.prevent="submitComment">
      <textarea
        v-model="draft"
        :maxlength="maxContentLength"
        rows="4"
        placeholder="友善发言，理性评论…"
      ></textarea>
      <footer class="comment-editor__footer">
        <span class="comment-editor__counter">{{ remaining }} / {{ maxContentLength }}</span>
        <button type="submit" :disabled="!canSubmit">
          {{ submitting ? '发布中…' : '发表评论' }}
        </button>
      </footer>
    </form>
  </section>
</template>

<style scoped>
.comment-list {
  margin-top: 32px;
  padding-top: 20px;
  border-top: 1px solid #e8e8ee;
  font-size: 14px;
  color: #303133;
}

.comment-list__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.comment-list__title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
}

.comment-list__count {
  display: inline-block;
  margin-left: 6px;
  padding: 0 8px;
  border-radius: 10px;
  background: #eef2ff;
  color: #4f46e5;
  font-size: 12px;
  line-height: 20px;
  vertical-align: middle;
}

.comment-list__sort {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #6b7280;
  cursor: pointer;
  user-select: none;
  font-size: 13px;
}

.comment-list__error {
  margin: 0 0 12px;
  padding: 8px 12px;
  border: 1px solid #fecaca;
  border-radius: 6px;
  background: #fef2f2;
  color: #dc2626;
}

.comment-list__loading,
.comment-list__empty {
  padding: 24px 0;
  text-align: center;
  color: #9ca3af;
}

.comment-list__items {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.comment-item {
  display: flex;
  gap: 12px;
  padding: 12px;
  border-radius: 8px;
  background: #fafafa;
  transition: background 0.2s ease;
}

.comment-item:hover {
  background: #f3f4f8;
}

.comment-item__avatar {
  flex: 0 0 36px;
  width: 36px;
  height: 36px;
  border-radius: 50%;
  background: #4f46e5;
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 600;
}

.comment-item__body {
  flex: 1;
  min-width: 0;
}

.comment-item__meta {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.comment-item__author {
  font-weight: 600;
}

.comment-item__time {
  color: #9ca3af;
  font-size: 12px;
}

.comment-item__content {
  margin: 0;
  line-height: 1.7;
  white-space: pre-wrap;
  word-break: break-word;
}

.comment-item__delete {
  align-self: flex-start;
  border: none;
  background: transparent;
  color: #9ca3af;
  font-size: 12px;
  cursor: pointer;
}

.comment-item__delete:hover {
  color: #dc2626;
}

.comment-editor {
  margin-top: 20px;
}

.comment-editor textarea {
  width: 100%;
  box-sizing: border-box;
  padding: 10px 12px;
  border: 1px solid #dcdfe6;
  border-radius: 8px;
  font-family: inherit;
  font-size: 14px;
  line-height: 1.6;
  resize: vertical;
  outline: none;
}

.comment-editor textarea:focus {
  border-color: #4f46e5;
  box-shadow: 0 0 0 3px rgba(79, 70, 229, 0.12);
}

.comment-editor__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
}

.comment-editor__counter {
  color: #9ca3af;
  font-size: 12px;
}

.comment-editor__footer button {
  border: none;
  border-radius: 6px;
  padding: 8px 18px;
  background: #4f46e5;
  color: #fff;
  font-size: 14px;
  cursor: pointer;
}

.comment-editor__footer button:hover:enabled {
  background: #4338ca;
}

.comment-editor__footer button:disabled {
  background: #c7c9d6;
  cursor: not-allowed;
}
</style>
