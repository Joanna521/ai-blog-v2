<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import axios from 'axios'

interface PostForm {
  title: string
  summary: string
  content: string
  tags: string[]
  status: string
}

interface ToolItem {
  label: string
  before: string
  after: string
  placeholder: string
}

const DRAFT_KEY = 'ai-blog-v2:post-draft'

const route = useRoute()
const router = useRouter()

const form = reactive<PostForm>({
  title: '',
  summary: '',
  content: '',
  tags: [],
  status: 'published'
})

const editorRef = ref<HTMLTextAreaElement | null>(null)
const tagInput = ref('')
const viewMode = ref<'split' | 'edit' | 'preview'>('split')
const loading = ref(false)
const saving = ref(false)
const errorMsg = ref('')
const savedAt = ref('')

const postId = computed<string>(() => {
  const raw = route.params.id
  if (Array.isArray(raw)) return raw[0] ? String(raw[0]) : ''
  return raw ? String(raw) : ''
})

const isEdit = computed<boolean>(() => postId.value.length > 0)

const wordCount = computed<number>(() => form.content.replace(/\s/g, '').length)

const html = computed<string>(() => renderMarkdown(form.content))

const toolbar: ToolItem[] = [
  { label: 'H1', before: '\n# ', after: '\n', placeholder: '一级标题' },
  { label: 'H2', before: '\n## ', after: '\n', placeholder: '二级标题' },
  { label: 'H3', before: '\n### ', after: '\n', placeholder: '三级标题' },
  { label: 'B', before: '**', after: '**', placeholder: '加粗文字' },
  { label: 'I', before: '*', after: '*', placeholder: '斜体文字' },
  { label: 'S', before: '~~', after: '~~', placeholder: '删除线' },
  { label: '代码', before: '`', after: '`', placeholder: 'inline code' },
  { label: '代码块', before: '\n```\n', after: '\n```\n', placeholder: 'code block' },
  { label: '链接', before: '[', after: '](https://)', placeholder: '链接文字' },
  { label: '图片', before: '![', after: '](https://)', placeholder: '图片描述' },
  { label: '引用', before: '\n> ', after: '\n', placeholder: '引用内容' },
  { label: '无序列表', before: '\n- ', after: '\n', placeholder: '列表项' },
  { label: '有序列表', before: '\n1. ', after: '\n', placeholder: '列表项' },
  { label: '分割线', before: '\n---\n', after: '', placeholder: '' }
]

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function renderInline(text: string): string {
  let out = escapeHtml(text)
  out = out.replace(/`([^`]+)`/g, '<code>$1</code>')
  out = out.replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, '<img src="$2" alt="$1" />')
  out = out.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, '<a href="$2" target="_blank" rel="noopener">$1</a>')
  out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
  out = out.replace(/(^|[^*])\*([^*\n]+)\*/g, '$1<em>$2</em>')
  out = out.replace(/~~([^~]+)~~/g, '<del>$1</del>')
  return out
}

function renderMarkdown(md: string): string {
  const lines = (md || '').split('\n')
  const out: string[] = []
  let inCode = false
  let codeLang = ''
  let codeBuf: string[] = []
  let listType = ''
  let paragraph: string[] = []

  const flushParagraph = () => {
    if (paragraph.length > 0) {
      out.push('<p>' + renderInline(paragraph.join(' ')) + '</p>')
      paragraph = []
    }
  }

  const flushList = () => {
    if (listType !== '') {
      out.push('</' + listType + '>')
      listType = ''
    }
  }

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    const fence = line.match(/^```(\w*)$/)
    if (fence) {
      if (!inCode) {
        flushParagraph()
        flushList()
        inCode = true
        codeLang = fence[1] || ''
        codeBuf = []
      } else {
        const cls = codeLang !== '' ? ' class="language-' + codeLang + '"' : ''
        out.push('<pre><code' + cls + '>' + escapeHtml(codeBuf.join('\n')) + '</code></pre>')
        inCode = false
        codeLang = ''
      }
      continue
    }

    if (inCode) {
      codeBuf.push(line)
      continue
    }

    const trimmed = line.trim()
    if (trimmed === '') {
      flushParagraph()
      flushList()
      continue
    }

    const heading = trimmed.match(/^(#{1,6})\s+(.*)$/)
    if (heading) {
      flushParagraph()
      flushList()
      const level = heading[1].length
      out.push('<h' + level + '>' + renderInline(heading[2]) + '</h' + level + '>')
      continue
    }

    if (/^(-{3,}|\*{3,})$/.test(trimmed)) {
      flushParagraph()
      flushList()
      out.push('<hr />')
      continue
    }

    const quote = trimmed.match(/^>\s?(.*)$/)
    if (quote) {
      flushParagraph()
      flushList()
      out.push('<blockquote>' + renderInline(quote[1]) + '</blockquote>')
      continue
    }

    const ulItem = trimmed.match(/^[-*+]\s+(.*)$/)
    if (ulItem) {
      flushParagraph()
      if (listType !== 'ul') {
        flushList()
        out.push('<ul>')
        listType = 'ul'
      }
      out.push('<li>' + renderInline(ulItem[1]) + '</li>')
      continue
    }

    const olItem = trimmed.match(/^\d+\.\s+(.*)$/)
    if (olItem) {
      flushParagraph()
      if (listType !== 'ol') {
        flushList()
        out.push('<ol>')
        listType = 'ol'
      }
      out.push('<li>' + renderInline(olItem[1]) + '</li>')
      continue
    }

    flushList()
    paragraph.push(trimmed)
  }

  if (inCode && codeBuf.length > 0) {
    out.push('<pre><code>' + escapeHtml(codeBuf.join('\n')) + '</code></pre>')
  }
  flushParagraph()
  flushList()
  return out.join('\n')
}

function normalizeTags(raw: unknown): string[] {
  if (Array.isArray(raw)) {
    return raw
      .map((item) => String(item).trim())
      .filter((item) => item.length > 0)
  }
  if (typeof raw === 'string') {
    return raw
      .split(',')
      .map((item) => item.trim())
      .filter((item) => item.length > 0)
  }
  return []
}

function addTag() {
  const value = tagInput.value.trim().replace(/,/g, '')
  tagInput.value = ''
  if (value === '') return
  if (form.tags.indexOf(value) === -1) form.tags.push(value)
}

function removeTag(index: number) {
  form.tags.splice(index, 1)
}

function onTagKeyup(event: KeyboardEvent) {
  if (event.key === 'Enter' || event.key === ',') {
    event.preventDefault()
    addTag()
  }
}

function insertSnippet(before: string, after: string, placeholder: string) {
  const el = editorRef.value
  if (!el) {
    form.content = form.content + before + placeholder + after
    return
  }
  const start = el.selectionStart
  const end = el.selectionEnd
  const selected = form.content.slice(start, end) || placeholder
  const next = form.content.slice(0, start) + before + selected + after + form.content.slice(end)
  form.content = next
  requestAnimationFrame(() => {
    el.focus()
    el.selectionStart = start + before.length
    el.selectionEnd = start + before.length + selected.length
  })
}

function handleTab() {
  const el = editorRef.value
  if (!el) return
  const start = el.selectionStart
  const end = el.selectionEnd
  form.content = form.content.slice(0, start) + '  ' + form.content.slice(end)
  requestAnimationFrame(() => {
    el.selectionStart = start + 2
    el.selectionEnd = start + 2
  })
}

function saveDraft() {
  try {
    const payload = {
      title: form.title,
      summary: form.summary,
      content: form.content,
      tags: form.tags,
      status: form.status
    }
    localStorage.setItem(DRAFT_KEY, JSON.stringify(payload))
    const now = new Date()
    savedAt.value = '草稿已保存到本地 ' + now.toLocaleTimeString()
  } catch (e) {
    savedAt.value = ''
  }
}

function restoreDraft() {
  try {
    const raw = localStorage.getItem(DRAFT_KEY)
    if (!raw) return
    const data = JSON.parse(raw) as PostForm
    if (!data || !data.content) return
    form.title = data.title || ''
    form.summary = data.summary || ''
    form.content = data.content || ''
    form.tags = normalizeTags(data.tags)
    form.status = data.status || 'published'
    savedAt.value = '已恢复上次未发布的本地草稿'
  } catch (e) {
    savedAt.value = ''
  }
}

async function loadPost(id: string) {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await axios.get('/api/posts/' + id)
    const data = res.data && res.data.data ? res.data.data : res.data
    form.title = data.title || ''
    form.summary = data.summary || ''
    form.content = data.content || ''
    form.tags = normalizeTags(data.tags)
    form.status = data.status || 'published'
    savedAt.value = ''
  } catch (e) {
    errorMsg.value = '加载文章失败，请确认文章存在且后端服务已启动'
  } finally {
    loading.value = false
  }
}

async function submit(status: string) {
  errorMsg.value = ''
  if (form.title.trim() === '') {
    errorMsg.value = '请填写文章标题'
    return
  }
  if (form.content.trim() === '') {
    errorMsg.value = '请填写文章正文'
    return
  }
  saving.value = true
  const payload = {
    title: form.title.trim(),
    summary: form.summary.trim(),
    content: form.content,
    tags: form.tags,
    status: status
  }
  try {
    if (isEdit.value) {
      await axios.put('/api/posts/' + postId.value, payload)
    } else {
      await axios.post('/api/posts', payload)
    }
    localStorage.removeItem(DRAFT_KEY)
    router.push('/posts')
  } catch (e) {
    errorMsg.value = '保存失败，请检查后端服务是否已启动'
  } finally {
    saving.value = false
  }
}

let draftTimer: number | undefined

watch(
  form,
  () => {
    if (draftTimer !== undefined) window.clearTimeout(draftTimer)
    draftTimer = window.setTimeout(saveDraft, 800)
  },
  { deep: true }
)

onMounted(() => {
  if (isEdit.value) {
    loadPost(postId.value)
  } else {
    restoreDraft()
  }
})

onBeforeUnmount(() => {
  if (draftTimer !== undefined) window.clearTimeout(draftTimer)
})
</script>

<template>
  <div class="post-editor">
    <header class="editor-header">
      <div class="title-block">
        <span class="badge">{{ isEdit ? '编辑文章' : '新建文章' }}</span>
        <input
          v-model="form.title"
          class="title-input"
          type="text"
          maxlength="120"
          placeholder="请输入文章标题…"
        />
      </div>
      <div class="header-actions">
        <button class="btn ghost" type="button" @click="saveDraft">保存草稿</button>
        <button class="btn ghost" type="button" :disabled="saving" @click="submit('draft')">
          存为草稿
        </button>
        <button class="btn primary" type="button" :disabled="saving" @click="submit('published')">
          {{ saving ? '提交中…' : (isEdit ? '保存并发布' : '发布文章') }}
        </button>
      </div>
    </header>

    <p v-if="errorMsg" class="alert error">{{ errorMsg }}</p>
    <p v-else-if="savedAt" class="alert info">{{ savedAt }}</p>

    <section class="toolbar">
      <button
        v-for="item in toolbar"
        :key="item.label"
        type="button"
        class="tool-btn"
        @click="insertSnippet(item.before, item.after, item.placeholder)"
      >
        {{ item.label }}
      </button>
      <div class="toolbar-right">
        <span class="word-count">{{ wordCount }} 字</span>
        <select v-model="viewMode" class="mode-select">
          <option value="edit">仅编辑</option>
          <option value="split">分栏预览</option>
          <option value="preview">仅预览</option>
        </select>
      </div>
    </section>

    <div class="editor-body" :class="'mode-' + viewMode">
      <div class="editor-pane">
        <textarea
          ref="editorRef"
          v-model="form.content"
          class="md-input"
          spellcheck="false"
          placeholder="使用 Markdown 书写你的想法，支持标题、列表、代码块、图片、链接…"
          @keydown.tab.prevent="handleTab"
        ></textarea>
      </div>
      <div v-if="viewMode !== 'edit'" class="preview-pane">
        <div v-if="form.content.trim()" class="markdown-body" v-html="html"></div>
        <p v-else class="preview-empty">这里会实时显示 Markdown 渲染效果</p>
      </div>
    </div>

    <aside class="editor-meta">
      <div class="meta-item">
        <label for="post-summary">文章摘要</label>
        <textarea
          id="post-summary"
          v-model="form.summary"
          rows="3"
          maxlength="200"
          placeholder="一句话介绍这篇文章（选填，最多 200 字）"
        ></textarea>
      </div>

      <div class="meta-item">
        <label for="post-tag">标签</label>
        <div class="tag-list">
          <span v-for="(tag, index) in form.tags" :key="tag" class="tag">
            {{ tag }}
            <button type="button" class="tag-remove" title="移除标签" @click="removeTag(index)">
              ×
            </button>
          </span>
          <input
            id="post-tag"
            v-model="tagInput"
            class="tag-input"
            type="text"
            placeholder="输入标签后回车添加"
            @keyup="onTagKeyup"
            @blur="addTag"
          />
        </div>
      </div>

      <div class="meta-item">
        <label for="post-status">发布状态</label>
        <select id="post-status" v-model="form.status">
          <option value="published">发布</option>
          <option value="draft">草稿</option>
        </select>
        <p class="meta-tip">草稿不会出现在前台文章列表中。</p>
      </div>
    </aside>

    <div v-if="loading" class="loading-mask">文章加载中…</div>
  </div>
</template>

<style scoped>
.post-editor {
  position: relative;
  max-width: 1200px;
  margin: 0 auto;
  padding: 24px 16px 48px;
  color: #303133;
}

.editor-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 12px;
}

.title-block {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: 1;
  min-width: 260px;
}

.badge {
  flex: none;
  padding: 4px 10px;
  font-size: 12px;
  border-radius: 12px;
  background: #ecf5ff;
  color: #409eff;
}

.title-input {
  flex: 1;
  min-width: 0;
  padding: 10px 12px;
  font-size: 22px;
  font-weight: 600;
  border: 1px solid #dcdfe6;
  border-radius: 8px;
  outline: none;
}

.title-input:focus {
  border-color: #409eff;
}

.header-actions {
  display: flex;
  gap: 8px;
}

.btn {
  padding: 8px 16px;
  font-size: 14px;
  border-radius: 8px;
  border: 1px solid transparent;
  cursor: pointer;
  transition: all 0.2s;
}

.btn.primary {
  background: #409eff;
  color: #ffffff;
}

.btn.primary:hover {
  background: #66b1ff;
}

.btn.primary:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.btn.ghost {
  background: #ffffff;
  border-color: #dcdfe6;
  color: #606266;
}

.btn.ghost:hover {
  border-color: #409eff;
  color: #409eff;
}

.alert {
  margin: 8px 0;
  padding: 8px 12px;
  font-size: 13px;
  border-radius: 6px;
}

.alert.error {
  background: #fef0f0;
  color: #f56c6c;
  border: 1px solid #fbc4c4;
}

.alert.info {
  background: #f0f9eb;
  color: #67c23a;
  border: 1px solid #e1f3d8;
}

.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 8px 10px;
  background: #f5f7fa;
  border: 1px solid #e4e7ed;
  border-radius: 8px 8px 0 0;
}

.tool-btn {
  min-width: 34px;
  padding: 4px 8px;
  font-size: 13px;
  color: #606266;
  background: #ffffff;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  cursor: pointer;
}

.tool-btn:hover {
  color: #409eff;
  border-color: #409eff;
}

.toolbar-right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 10px;
}

.word-count {
  font-size: 12px;
  color: #909399;
}

.mode-select {
  padding: 4px 8px;
  font-size: 13px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  outline: none;
}

.editor-body {
  display: flex;
  min-height: 460px;
  border: 1px solid #e4e7ed;
  border-top: none;
  background: #ffffff;
}

.editor-pane,
.preview-pane {
  flex: 1;
  min-width: 0;
}

.editor-pane {
  display: flex;
  border-right: 1px solid #e4e7ed;
}

.mode-edit .editor-pane {
  border-right: none;
}

.mode-preview .editor-pane {
  display: none;
}

.md-input {
  width: 100%;
  min-height: 460px;
  padding: 16px;
  font-family: 'SFMono-Regular', Consolas, 'Liberation Mono', monospace;
  font-size: 14px;
  line-height: 1.75;
  color: #303133;
  border: none;
  outline: none;
  resize: vertical;
}

.preview-pane {
  position: relative;
  padding: 16px 20px;
  overflow: auto;
  background: #ffffff;
}

.preview-empty {
  margin-top: 48px;
  text-align: center;
  color: #c0c4cc;
  font-size: 14px;
}

.markdown-body :deep(h1) {
  font-size: 26px;
  margin: 0.8em 0 0.5em;
}

.markdown-body :deep(h2) {
  font-size: 22px;
  margin: 0.8em 0 0.5em;
  padding-bottom: 6px;
  border-bottom: 1px solid #ebeef5;
}

.markdown-body :deep(h3) {
  font-size: 18px;
  margin: 0.8em 0 0.4em;
}

.markdown-body :deep(h4),
.markdown-body :deep(h5),
.markdown-body :deep(h6) {
  font-size: 16px;
  margin: 0.6em 0 0.3em;
}

.markdown-body :deep(p) {
  line-height: 1.8;
  margin: 0.6em 0;
}

.markdown-body :deep(code) {
  padding: 2px 5px;
  font-size: 0.9em;
  background: #f5f7fa;
  border-radius: 4px;
  color: #c7254e;
}

.markdown-body :deep(pre) {
  padding: 12px 16px;
  overflow: auto;
  background: #282c34;
  border-radius: 8px;
}

.markdown-body :deep(pre code) {
  padding: 0;
  background: transparent;
  color: #abb2bf;
}

.markdown-body :deep(blockquote) {
  margin: 0.8em 0;
  padding: 6px 14px;
  color: #606266;
  background: #f8f9fb;
  border-left: 4px solid #409eff;
}

.markdown-body :deep(ul),
.markdown-body :deep(ol) {
  padding-left: 1.5em;
  line-height: 1.8;
}

.markdown-body :deep(img) {
  max-width: 100%;
  border-radius: 6px;
}

.markdown-body :deep(a) {
  color: #409eff;
  text-decoration: none;
}

.markdown-body :deep(hr) {
  margin: 1.2em 0;
  border: none;
  border-top: 1px solid #e4e7ed;
}

.editor-meta {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 16px;
  margin-top: 16px;
  padding: 16px;
  background: #fafafa;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
}

.meta-item label {
  display: block;
  margin-bottom: 6px;
  font-size: 13px;
  color: #606266;
}

.meta-item textarea,
.meta-item select {
  width: 100%;
  padding: 8px 10px;
  font-size: 14px;
  color: #303133;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  outline: none;
  box-sizing: border-box;
}

.meta-item textarea:focus,
.meta-item select:focus {
  border-color: #409eff;
}

.meta-tip {
  margin: 6px 0 0;
  font-size: 12px;
  color: #909399;
}

.tag-list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 6px 8px;
  background: #ffffff;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
}

.tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  font-size: 12px;
  color: #409eff;
  background: #ecf5ff;
  border-radius: 12px;
}

.tag-remove {
  padding: 0;
  font-size: 14px;
  line-height: 1;
  color: #409eff;
  background: transparent;
  border: none;
  cursor: pointer;
}

.tag-input {
  flex: 1;
  min-width: 120px;
  padding: 4px;
  font-size: 13px;
  border: none;
  outline: none;
}

.loading-mask {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
  color: #606266;
  background: rgba(255, 255, 255, 0.75);
}
</style>
