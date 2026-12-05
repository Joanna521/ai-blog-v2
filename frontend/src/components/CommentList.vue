<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import axios from 'axios'

interface CommentItem {
  id: number
  article_id?: number
  parent_id?: number
  nickname: string
  content: string
  created_at?: string
}

interface CommentForm {
  nickname: string
  content: string
}

const props = withDefaults(
  defineProps<{
    articleId?: number
    comments?: CommentItem[]
    pageSize?: number
    isReadonly?: boolean
  }>(),
  {
    articleId: 0,
    comments: () => [],
    pageSize: 50,
    isReadonly: false
  }
)

const emit = defineEmits<{
  (e: 'loaded', payload: CommentItem[]): void
  (e: 'created', payload: CommentItem): void
  (e: 'removed', payload: CommentItem): void
}>()

const list = ref<CommentItem[]>([])
const loading = ref(false)
const submitting = ref(false)
const errorMsg = ref('')
const replyTarget = ref<CommentItem | null>(null)
const form = reactive<CommentForm>({
  nickname: '',
  content: ''
})

const http = axios.create({
  baseURL: '/api',
  timeout: 10000
})

http.interceptors.request.use(function (config) {
  const token = typeof window !== 'undefined' ? window.localStorage.getItem('token') : ''
  if (token) {
    config.headers.Authorization = 'Bearer ' + token
  }
  return config
})

function normalize(raw: any): CommentItem {
  const item = raw || {}
  return {
    id: Number(item.id || 0),
    article_id: item.article_id === undefined ? props.articleId : Number(item.article_id),
    parent_id: item.parent_id === undefined ? 0 : Number(item.parent_id),
    nickname: String(item.nickname || item.author || '游客'),
    content: String(item.content || item.body || ''),
    created_at: String(item.created_at || item.create_time || '')
  }
}

function pad(n: number): string {
  return n < 10 ? '0' + n : String(n)
}

function formatTime(value?: string): string {
  if (!value) return '刚刚'
  const d = new Date(value)
  if (isNaN(d.getTime())) return value
  return (
    d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes())
  )
}

function avatarText(nickname: string): string {
  const name = (nickname || '游客').trim()
  return name.length > 0 ? name.charAt(0).toUpperCase() : '游'
}

const PALETTE = ['#5b8ff9', '#5ad8a6', '#f6bd16', '#e8684a', '#6dc8ec', '#9270ca', '#ff9845']

function avatarColor(nickname: string): string {
  const name = nickname || 'guest'
  let hash = 0
  for (let i = 0; i < name.length; i++) {
    hash = (hash * 31 + name.charCodeAt(i)) % 997
  }
  return PALETTE[hash % PALETTE.length]
}

const sortedComments = computed(function (): CommentItem[] {
  const arr = list.value.slice()
  arr.sort(function (a, b) {
    const ta = a.created_at ? new Date(a.created_at).getTime() : 0
    const tb = b.created_at ? new Date(b.created_at).getTime() : 0
    if (ta !== tb) return tb - ta
    return b.id - a.id
  })
  return arr.slice(0, props.pageSize)
})

const total = computed(function (): number {
  return list.value.length
})

function useLocalComments() {
  list.value = (props.comments || []).map(normalize)
  emit('loaded', list.value)
}

async function loadComments() {
  if (!props.articleId) {
    useLocalComments()
    return
  }
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await http.get('/articles/' + props.articleId + '/comments')
    const data = res.data
    const rows = Array.isArray(data) ? data : data && data.data ? data.data : []
    list.value = rows.map(normalize)
    emit('loaded', list.value)
  } catch (err) {
    useLocalComments()
    errorMsg.value = '评论加载失败，请稍后重试'
  } finally {
    loading.value = false
  }
}

function replyTo(item: CommentItem) {
  replyTarget.value = item
  if (!form.nickname && item.nickname) {
    form.nickname = item.nickname
  }
}

function cancelReply() {
  replyTarget.value = null
}

async function submitComment() {
  const content = form.content.trim()
  if (!content) {
    errorMsg.value = '评论内容不能为空'
    return
  }
  if (content.length > 1000) {
    errorMsg.value = '评论内容不能超过 1000 字'
    return
  }
  const nickname = form.nickname.trim() || '游客'
  const payload: any = {
    article_id: props.articleId,
    nickname: nickname,
    content: content
  }
  if (replyTarget.value) {
    payload.parent_id = replyTarget.value.id
  }
  submitting.value = true
  errorMsg.value = ''
  try {
    const res = await http.post('/articles/' + props.articleId + '/comments', payload)
    const raw = res.data && res.data.data ? res.data.data : res.data
    const created = normalize(raw && raw.id ? raw : payload)
    if (!created.id) created.id = Date.now()
    if (!created.created_at) created.created_at = new Date().toISOString()
    list.value = [created].concat(list.value)
    emit('created', created)
    form.content = ''
    replyTarget.value = null
  } catch (err) {
    errorMsg.value = '评论发布失败，请检查网络或登录状态'
  } finally {
    submitting.value = false
  }
}

async function removeComment(item: CommentItem) {
  if (!window.confirm('确定要删除这条评论吗？')) {
    return
  }
  try {
    await http.delete('/comments/' + item.id)
    list.value = list.value.filter(function (c) {
      return c.id !== item.id
    })
    emit('removed', item)
    if (replyTarget.value && replyTarget.value.id === item.id) {
      replyTarget.value = null
    }
  } catch (err) {
    errorMsg.value = '删除失败，你可能没有权限操作该评论'
  }
}

watch(
  function () {
    return props.articleId
  },
  function () {
    replyTarget.value = null
    loadComments()
  }
)

watch(
  function () {
    return props.comments
  },
  function (val) {
    if (!props.articleId && val) {
      list.value = val.map(normalize)
    }
  },
  { deep: true }
)

onMounted(function () {
  loadComments()
})

defineExpose({
  loadComments,
  list
})
</script>

<template>
  <section class="comment-list">
    <header class="comment-list__header">
      <h3 class="comment-list__title">
        评论
        <span class="comment-list__count">{{ total }}</span>
      </h3>
      <button type="button" class="comment-list__refresh" :disabled="loading" @click="loadComments">
        {{ loading ? '加载中…' : '刷新' }}
      </button>
    </header>

    <p v-if="errorMsg" class="comment-list__error">{{ errorMsg }}</p>

    <form v-if="!isReadonly" class="comment-form" @submit.prevent="submitComment">
      <div v-if="replyTarget" class="comment-form__reply">
        <span>回复 @{{ replyTarget.nickname }}</span>
        <button type="button" class="comment-form__cancel" @click="cancelReply">取消</button>
      </div>
      <div class="comment-form__row">
        <input
          v-model.trim="form.nickname"
          class="comment-form__input"
          type="text"
          maxlength="24"
          placeholder="你的昵称（可留空）"
        />
      </div>
      <textarea
        v-model="form.content"
        class="comment-form__textarea"
        rows="4"
        maxlength="1000"
        placeholder="友善发言，理性讨论…"
      ></textarea>
      <div class="comment-form__footer">
        <span class="comment-form__hint">{{ form.content.length }} / 1000</span>
        <button type="submit" class="comment-form__submit" :disabled="submitting">
          {{ submitting ? '发布中…' : '发表评论' }}
        </button>
      </div>
    </form>

    <div v-if="loading" class="comment-list__empty">正在加载评论…</div>
    <div v-else-if="sortedComments.length === 0" class="comment-list__empty">还没有评论，来抢沙发吧～</div>
    <ul v-else class="comment-list__items">
      <li v-for="item in sortedComments" :key="item.id" class="comment-item">
        <span class="comment-item__avatar" :style="{ backgroundColor: avatarColor(item.nickname) }">
          {{ avatarText(item.nickname) }}
        </span>
        <div class="comment-item__body">
          <div class="comment-item__meta">
            <span class="comment-item__nick">{{ item.nickname }}</span>
            <span class="comment-item__time">{{ formatTime(item.created_at) }}</span>
          </div>
          <p class="comment-item__content">{{ item.content }}</p>
          <div class="comment-item__actions">
            <button v-if="!isReadonly" type="button" class="comment-item__action" @click="replyTo(item)">回复</button>
            <button
              v-if="!isReadonly"
              type="button"
              class="comment-item__action comment-item__action--danger"
              @click="removeComment(item)"
            >
              删除
            </button>
          </div>
        </div>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.comment-list {
  width: 100%;
  margin-top: 24px;
  color: #24292f;
}

.comment-list__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 12px;
  border-bottom: 1px solid #eaecef;
}

.comment-list__title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
}

.comment-list__count {
  margin-left: 6px;
  padding: 2px 8px;
  font-size: 12px;
  font-weight: 500;
  color: #5b8ff9;
  background: rgba(91, 143, 249, 0.12);
  border-radius: 10px;
}

.comment-list__refresh {
  padding: 4px 12px;
  font-size: 13px;
  color: #57606a;
  cursor: pointer;
  background: #fff;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  transition: all 0.2s;
}

.comment-list__refresh:hover:not(:disabled) {
  color: #5b8ff9;
  border-color: #5b8ff9;
}

.comment-list__refresh:disabled {
  cursor: not-allowed;
  opacity: 0.6;
}

.comment-list__error {
  margin: 12px 0 0;
  padding: 8px 12px;
  font-size: 13px;
  color: #d03050;
  background: rgba(208, 48, 80, 0.08);
  border-radius: 6px;
}

.comment-form {
  margin: 16px 0 24px;
  padding: 16px;
  background: #f8f9fb;
  border: 1px solid #eaecef;
  border-radius: 8px;
}

.comment-form__reply {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
  font-size: 13px;
  color: #5b8ff9;
}

.comment-form__cancel {
  padding: 2px 8px;
  font-size: 12px;
  color: #57606a;
  cursor: pointer;
  background: transparent;
  border: 1px solid #dcdfe6;
  border-radius: 4px;
}

.comment-form__row {
  margin-bottom: 10px;
}

.comment-form__input {
  width: 220px;
  max-width: 100%;
  padding: 8px 12px;
  font-size: 14px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  outline: none;
  transition: border-color 0.2s;
}

.comment-form__input:focus,
.comment-form__textarea:focus {
  border-color: #5b8ff9;
}

.comment-form__textarea {
  width: 100%;
  padding: 10px 12px;
  font-size: 14px;
  line-height: 1.6;
  resize: vertical;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  outline: none;
  box-sizing: border-box;
  transition: border-color 0.2s;
}

.comment-form__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
}

.comment-form__hint {
  font-size: 12px;
  color: #8c93a0;
}

.comment-form__submit {
  padding: 8px 20px;
  font-size: 14px;
  color: #fff;
  cursor: pointer;
  background: #5b8ff9;
  border: none;
  border-radius: 6px;
  transition: background 0.2s;
}

.comment-form__submit:hover:not(:disabled) {
  background: #4a7de8;
}

.comment-form__submit:disabled {
  cursor: not-allowed;
  opacity: 0.6;
}

.comment-list__empty {
  padding: 32px 0;
  font-size: 14px;
  color: #8c93a0;
  text-align: center;
}

.comment-list__items {
  margin: 0;
  padding: 0;
  list-style: none;
}

.comment-item {
  display: flex;
  gap: 12px;
  padding: 16px 0;
  border-bottom: 1px dashed #eaecef;
}

.comment-item__avatar {
  flex: 0 0 36px;
  width: 36px;
  height: 36px;
  font-size: 14px;
  font-weight: 600;
  color: #fff;
  line-height: 36px;
  text-align: center;
  border-radius: 50%;
  user-select: none;
}

.comment-item__body {
  flex: 1;
  min-width: 0;
}

.comment-item__meta {
  display: flex;
  align-items: center;
  gap: 10px;
}

.comment-item__nick {
  font-size: 14px;
  font-weight: 600;
}

.comment-item__time {
  font-size: 12px;
  color: #8c93a0;
}

.comment-item__content {
  margin: 6px 0 0;
  font-size: 14px;
  line-height: 1.7;
  color: #333;
  white-space: pre-wrap;
  word-break: break-word;
}

.comment-item__actions {
  display: flex;
  gap: 12px;
  margin-top: 8px;
}

.comment-item__action {
  padding: 0;
  font-size: 12px;
  color: #8c93a0;
  cursor: pointer;
  background: transparent;
  border: none;
  transition: color 0.2s;
}

.comment-item__action:hover {
  color: #5b8ff9;
}

.comment-item__action--danger:hover {
  color: #d03050;
}

@media (max-width: 640px) {
  .comment-form__input {
    width: 100%;
  }
}
</style>
