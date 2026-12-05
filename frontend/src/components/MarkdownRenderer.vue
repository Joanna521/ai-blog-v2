<script setup lang="ts">
import { computed, ref, watch } from 'vue'

/**
 * MarkdownRenderer
 * 零依赖 Markdown 渲染组件：内置解析器，支持标题、段落、引用、有序/无序/任务列表、
 * 表格、围栏代码块（语言标签 + 一键复制）、图片、链接、粗体/斜体/删除线/高亮等语法。
 * 默认对原始 HTML 做转义，避免 XSS。
 */

defineOptions({ name: 'MarkdownRenderer' })

interface MarkdownRendererProps {
  /** Markdown 原文 */
  content?: string
  /** 是否允许渲染原始 HTML（默认 false，会做基础 XSS 过滤） */
  allowRawHtml?: boolean
  /** 代码块是否显示复制按钮 */
  copyable?: boolean
  /** 代码块是否显示语言标签 */
  showLangLabel?: boolean
  /** 内容为空时的占位文案（为空则不渲染占位） */
  emptyText?: string
}

const props = withDefaults(defineProps<MarkdownRendererProps>(), {
  content: '',
  allowRawHtml: false,
  copyable: true,
  showLangLabel: true,
  emptyText: '',
})

const emit = defineEmits<{
  (e: 'link', href: string): void
  (e: 'copy', code: string): void
  (e: 'rendered', html: string): void
}>()

const rootRef = ref<HTMLElement | null>(null)

interface RenderContext {
  codeBlocks: string[]
  codeLangs: string[]
  copyable: boolean
  showLangLabel: boolean
  allowRawHtml: boolean
}

interface ListItemNode {
  indent: number
  ordered: boolean
  number: number
  task: boolean | null
  lines: string[]
  children: ListItemNode[]
}

interface FlatItem {
  indent: number
  ordered: boolean
  number: number
  content: string
}

const COPY_ICON =
  '<svg class="md-copy-icon" viewBox="0 0 24 24" width="13" height="13" fill="none" ' +
  'stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' +
  '<rect x="9" y="9" width="12" height="12" rx="2"></rect>' +
  '<path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path></svg>'

const FENCE_RE = /^ {0,3}(`{3,}|~{3,})[ \t]*([^\s`]*)[ \t]*$/
const LIST_RE = /^( {0,8})([-*+]|\d{1,9}[.)])[ \t]+(.*)$/
const HR_RE = /^ {0,3}([-*_])(?:[ \t]*\1){2,}[ \t]*$/
const HEADING_RE = /^ {0,3}(#{1,6})[ \t]+(.*?)[ \t]*#*[ \t]*$/
const CODE_MARK_RE = /^@@CODE(\d+)@@$/
const TABLE_SEP_RE = /^ {0,3}\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$/
const QUOTE_RE = /^ {0,3}(?:&gt;|>)[ ]?/

/* ------------------------------ 基础工具 ------------------------------ */

function escapeHtml(input: string): string {
  return input
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/"/g, '&quot;')
}

function sanitizeRawHtml(input: string): string {
  return input
    .replace(/<\s*(script|style|iframe|object|embed|form)[\s\S]*?<\s*\/\s*\1\s*>/gi, '')
    .replace(/<\s*(script|style|iframe|object|embed|form)[^>]*>/gi, '')
    .replace(/\son\w+\s*=\s*"[^"]*"/gi, '')
    .replace(/\son\w+\s*=\s*'[^']*'/gi, '')
    .replace(/\son\w+\s*=[^\s>]+/gi, '')
    .replace(/javascript\s*:/gi, 'about:invalid#')
}

function isSafeUrl(url: string): boolean {
  const value = (url || '').trim().toLowerCase()
  if (!value) return false
  if (/^(javascript|vbscript):/.test(value)) return false
  if (/^data:/.test(value) && !/^data:image\//.test(value)) return false
  return true
}

function slugify(text: string): string {
  return text
    .replace(/<[^>]+>/g, '')
    .replace(/&lt;[^&]*?&gt;/g, '')
    .trim()
    .toLowerCase()
    .replace(/[^\w\u4e00-\u9fa5\- ]+/g, '')
    .replace(/\s+/g, '-')
}

function buildAnchor(href: string, text: string, title: string): string {
  if (!isSafeUrl(href)) return text
  const external = /^https?:\/\//i.test(href)
  const extra = external ? ' target="_blank" rel="noopener noreferrer"' : ''
  const titleAttr = title ? ' title="' + title + '"' : ''
  return '<a class="md-link" href="' + href + '"' + titleAttr + extra + ' data-href="' + href + '">' + text + '</a>'
}

/* ------------------------------ 行内解析 ------------------------------ */

function parseInline(input: string, ctx: RenderContext): string {
  const store: string[] = []
  const put = (html: string): string => {
    store.push(html)
    return '\u0000' + (store.length - 1) + '\u0000'
  }

  let s = input

  // 行内代码（优先保护，内部不再做其它替换）
  s = s.replace(/`([^`\n]+)`/g, (_m: string, code: string) => put('<code class="md-inline-code">' + code + '</code>'))

  // 图片
  s = s.replace(
    /!\[([^\]]*)\]\(\s*([^)\s]+)(?:\s+["']([^"']*)["'])?\s*\)/g,
    (_m: string, alt: string, src: string, title: string) => {
      if (!isSafeUrl(src)) return alt
      const titleAttr = title ? ' title="' + title + '"' : ''
      return put('<img class="md-image" src="' + src + '" alt="' + alt + '"' + titleAttr + ' loading="lazy" />')
    },
  )

  // 链接
  s = s.replace(
    /\[([^\]]*)\]\(\s*([^)\s]*)(?:\s+["']([^"']*)["'])?\s*\)/g,
    (_m: string, text: string, href: string, title: string) => put(buildAnchor(href, text, title || '')),
  )

  // 裸链接自动识别
  s = s.replace(/(^|[\s(])((?:https?:\/\/|www\.)[^\s<]+)/g, (_m: string, pre: string, url: string) => {
    const clean = url.replace(/[.,;:!?]+$/, '')
    if (!clean) return pre + url
    const href = clean.indexOf('www.') === 0 ? 'https://' + clean : clean
    return pre + put(buildAnchor(href, clean, ''))
  })

  // 粗斜体 / 粗体 / 斜体 / 删除线 / 高亮
  s = s.replace(/\*\*\*([^*\n]+?)\*\*\*/g, (_m: string, t: string) => put('<strong><em>' + t + '</em></strong>'))
  s = s.replace(/\*\*([^*\n]+?)\*\*/g, (_m: string, t: string) => put('<strong>' + t + '</strong>'))
  s = s.replace(/__([^_\n]+?)__/g, (_m: string, t: string) => put('<strong>' + t + '</strong>'))
  s = s.replace(/(^|[^\w*])\*([^*\n]+?)\*(?!\*)/g, (_m: string, pre: string, t: string) => pre + put('<em>' + t + '</em>'))
  s = s.replace(/(^|[^\w_])_([^_\n]+?)_(?!\w)/g, (_m: string, pre: string, t: string) => pre + put('<em>' + t + '</em>'))
  s = s.replace(/~~([^~\n]+?)~~/g, (_m: string, t: string) => put('<del>' + t + '</del>'))
  s = s.replace(/==([^=\n]+?)==/g, (_m: string, t: string) => put('<mark>' + t + '</mark>'))

  // 硬换行：行尾两个空格或反斜杠
  s = s.replace(/( {2,}|\\)\n/g, '<br />')

  // 还原占位符
  let guard = 0
  while (s.indexOf('\u0000') !== -1 && guard < 20) {
    s = s.replace(/\u0000(\d+)\u0000/g, (_m: string, idx: string) => store[Number(idx)] || '')
    guard += 1
  }

  void ctx
  return s
}

/* ------------------------------ 代码块 ------------------------------ */

function extractCodeBlocks(source: string, ctx: RenderContext): string {
  const lines = source.split('\n')
  const out: string[] = []
  let inFence = false
  let buffer: string[] = []

  for (const line of lines) {
    const m = FENCE_RE.exec(line)
    if (m) {
      if (!inFence) {
        inFence = true
        ctx.codeLangs.push((m[2] || '').toLowerCase())
        buffer = []
        continue
      }
      ctx.codeBlocks.push(buffer.join('\n'))
      out.push('@@CODE' + (ctx.codeBlocks.length - 1) + '@@')
      inFence = false
      continue
    }
    if (inFence) buffer.push(line)
    else out.push(line)
  }

  if (inFence) {
    ctx.codeBlocks.push(buffer.join('\n'))
    out.push('@@CODE' + (ctx.codeBlocks.length - 1) + '@@')
  }

  return out.join('\n')
}

function renderCodeBlock(index: number, ctx: RenderContext): string {
  const code = ctx.codeBlocks[index] || ''
  const lang = ctx.codeLangs[index] || ''
  const label = lang || 'text'

  let bar = ''
  if (ctx.copyable || ctx.showLangLabel) {
    bar =
      '<div class="md-code-bar">' +
      (ctx.showLangLabel ? '<span class="md-code-lang">' + escapeHtml(label) + '</span>' : '<span class="md-code-lang"></span>') +
      (ctx.copyable
        ? '<button type="button" class="md-copy-btn" data-copy-index="' + index + '">' + COPY_ICON + '<span>复制</span></button>'
        : '') +
      '</div>'
  }

  return (
    '<div class="md-code-block">' +
    bar +
    '<pre class="md-pre"><code class="md-code language-' +
    escapeHtml(label) +
    '">' +
    escapeHtml(code) +
    '</code></pre></div>'
  )
}

/* ------------------------------ 列表 ------------------------------ */

function parseListBlock(lines: string[], start: number, ctx: RenderContext): { html: string; next: number } {
  const flat: FlatItem[] = []
  let i = start

  while (i < lines.length) {
    const line = lines[i]
    const m = LIST_RE.exec(line)
    if (m && line.trim() !== '') {
      const ordered = /\d/.test(m[2].charAt(0))
      flat.push({
        indent: m[1].length,
        ordered: ordered,
        number: ordered ? parseInt(m[2].replace(/[).]/g, ''), 10) : 0,
        content: m[3],
      })
      i += 1
      continue
    }
    if (line.trim() !== '' && /^\s/.test(line) && flat.length > 0) {
      flat[flat.length - 1].content += '\n' + line.trim()
      i += 1
      continue
    }
    if (line.trim() === '') {
      let j = i
      while (j < lines.length && lines[j].trim() === '') j += 1
      if (j < lines.length && (LIST_RE.test(lines[j]) || /^\s/.test(lines[j]))) {
        i = j
        continue
      }
      break
    }
    break
  }

  const root: ListItemNode[] = []
  const stack: ListItemNode[] = []

  for (const item of flat) {
    let task: boolean | null = null
    let content = item.content
    const taskMatch = /^\[( |x|X)\][ \t]*/.exec(content)
    if (taskMatch) {
      task = taskMatch[1] !== ' '
      content = content.slice(taskMatch[0].length)
    }

    const node: ListItemNode = {
      indent: item.indent,
      ordered: item.ordered,
      number: item.number,
      task: task,
      lines: [content],
      children: [],
    }

    while (stack.length > 0 && stack[stack.length - 1].indent > node.indent) stack.pop()

    if (stack.length === 0) {
      root.push(node)
      stack.push(node)
      continue
    }

    const top = stack[stack.length - 1]
    if (top.indent < node.indent) {
      top.children.push(node)
      stack.push(node)
    } else {
      stack.pop()
      const parent = stack[stack.length - 1]
      if (parent) parent.children.push(node)
      else root.push(node)
      stack.push(node)
    }
  }

  return { html: renderList(root, ctx), next: i }
}

function renderList(items: ListItemNode[], ctx: RenderContext): string {
  if (items.length === 0) return ''
  const ordered = items[0].ordered
  const tag = ordered ? 'ol' : 'ul'
  const startAttr = ordered && items[0].number > 1 ? ' start="' + items[0].number + '"' : ''
  const hasTask = items.some((item) => item.task !== null)
  const cls = 'md-list' + (hasTask ? ' md-task-list' : '')

  let html = '<' + tag + ' class="' + cls + '"' + startAttr + '>'
  for (const item of items) {
    let inner = ''
    if (item.task !== null) {
      inner +=
        '<span class="md-task"><input type="checkbox" disabled' +
        (item.task ? ' checked' : '') +
        ' /></span>'
    }
    inner += parseInline(item.lines.join('\n'), ctx)
    if (item.children.length > 0) inner += renderList(item.children, ctx)
    html += '<li class="md-list-item' + (item.task !== null ? ' md-task-item' : '') + '">' + inner + '</li>'
  }
  html += '</' + tag + '>'
  return html
}

/* ------------------------------ 表格 ------------------------------ */

function splitTableRow(line: string): string[] {
  let value = line.trim().replace(/\\\|/g, '\u0001')
  if (value.charAt(0) === '|') value = value.slice(1)
  if (value.length > 1 && value.charAt(value.length - 1) === '|') value = value.slice(0, -1)
  return value.split('|').map((cell) => cell.replace(/\u0001/g, '|').trim())
}

function parseTableBlock(lines: string[], start: number, ctx: RenderContext): { html: string; next: number } {
  const headers = splitTableRow(lines[start])
  const aligns = splitTableRow(lines[start + 1]).map((cell) => {
    const left = cell.charAt(0) === ':'
    const right = cell.charAt(cell.length - 1) === ':'
    if (left && right) return 'center'
    if (left) return 'left'
    if (right) return 'right'
    return ''
  })

  let i = start + 2
  const rows: string[][] = []
  while (i < lines.length && lines[i].trim() !== '' && lines[i].indexOf('|') !== -1) {
    rows.push(splitTableRow(lines[i]))
    i += 1
  }

  let html = '<div class="md-table-wrapper"><table class="md-table"><thead><tr>'
  headers.forEach((cell, index) => {
    const align = aligns[index] ? ' style="text-align:' + aligns[index] + '"' : ''
    html += '<th' + align + '>' + parseInline(cell, ctx) + '</th>'
  })
  html += '</tr></thead><tbody>'
  rows.forEach((row) => {
    html += '<tr>'
    for (let c = 0; c < headers.length; c += 1) {
      const align = aligns[c] ? ' style="text-align:' + aligns[c] + '"' : ''
      html += '<td' + align + '>' + parseInline(row[c] || '', ctx) + '</td>'
    }
    html += '</tr>'
  })
  html += '</tbody></table></div>'

  return { html: html, next: i }
}

/* ------------------------------ 块级解析 ------------------------------ */

function isBlockStart(lines: string[], index: number): boolean {
  const line = lines[index]
  if (/^ {0,3}#{1,6}[ \t]/.test(line)) return true
  if (HR_RE.test(line)) return true
  if (/^ {0,3}(?:&gt;|>)/.test(line)) return true
  if (LIST_RE.test(line)) return true
  if (CODE_MARK_RE.test(line.trim())) return true
  if (line.indexOf('|') !== -1 && index + 1 < lines.length && TABLE_SEP_RE.test(lines[index + 1])) return true
  return false
}

function parseBlocks(lines: string[], ctx: RenderContext): string {
  const html: string[] = []
  let i = 0

  while (i < lines.length) {
    const line = lines[i]
    if (line.trim() === '') {
      i += 1
      continue
    }

    const codeMatch = CODE_MARK_RE.exec(line.trim())
    if (codeMatch) {
      html.push(renderCodeBlock(Number(codeMatch[1]), ctx))
      i += 1
      continue
    }

    const heading = HEADING_RE.exec(line)
    if (heading) {
      const level = heading[1].length
      const text = heading[2]
      const id = slugify(text)
      html.push(
        '<h' + level + ' class="md-heading"' + (id ? ' id="' + id + '"' : '') + '>' + parseInline(text, ctx) + '</h' + level + '>',
      )
      i += 1
      continue
    }

    if (HR_RE.test(line)) {
      html.push('<hr class="md-hr" />')
      i += 1
      continue
    }

    if (/^ {0,3}(?:&gt;|>)/.test(line)) {
      const quote: string[] = []
      while (i < lines.length && /^ {0,3}(?:&gt;|>)/.test(lines[i])) {
        quote.push(lines[i].replace(QUOTE_RE, ''))
        i += 1
      }
      html.push('<blockquote class="md-blockquote">' + parseBlocks(quote, ctx) + '</blockquote>')
      continue
    }

    if (LIST_RE.test(line)) {
      const result = parseListBlock(lines, i, ctx)
      html.push(result.html)
      i = result.next
      continue
    }

    if (line.indexOf('|') !== -1 && i + 1 < lines.length && TABLE_SEP_RE.test(lines[i + 1])) {
      const result = parseTableBlock(lines, i, ctx)
      html.push(result.html)
      i = result.next
      continue
    }

    const paragraph: string[] = []
    while (i < lines.length) {
      const current = lines[i]
      if (current.trim() === '') break
      if (paragraph.length > 0 && isBlockStart(lines, i)) break
      paragraph.push(current.trim())
      i += 1
    }

    if (paragraph.length > 0) {
      html.push('<p class="md-p">' + parseInline(paragraph.join('\n'), ctx) + '</p>')
    } else {
      i += 1
    }
  }

  return html.join('\n')
}

/* ------------------------------ 渲染入口 ------------------------------ */

const rendered = computed(() => {
  const ctx: RenderContext = {
    codeBlocks: [],
    codeLangs: [],
    copyable: props.copyable,
    showLangLabel: props.showLangLabel,
    allowRawHtml: props.allowRawHtml,
  }

  const source = (props.content || '').replace(/\r\n?/g, '\n').replace(/\t/g, '    ')
  const withoutFences = extractCodeBlocks(source, ctx)
  const safe = props.allowRawHtml ? sanitizeRawHtml(withoutFences) : escapeHtml(withoutFences)
  const html = parseBlocks(safe.split('\n'), ctx)

  return { html: html, codeBlocks: ctx.codeBlocks }
})

const html = computed(() => rendered.value.html)
const codeBlocks = computed(() => rendered.value.codeBlocks)

watch(html, (value: string) => emit('rendered', value))

/* ------------------------------ 交互 ------------------------------ */

async function copyText(text: string): Promise<boolean> {
  if (!text) return false
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // 降级到 execCommand
  }
  try {
    const textarea = document.createElement('textarea')
    textarea.value = text
    textarea.setAttribute('readonly', 'readonly')
    textarea.style.position = 'fixed'
    textarea.style.top = '-1000px'
    textarea.style.opacity = '0'
    document.body.appendChild(textarea)
    textarea.select()
    document.execCommand('copy')
    document.body.removeChild(textarea)
    return true
  } catch {
    return false
  }
}

function handleClick(event: MouseEvent): void {
  const target = event.target as HTMLElement | null
  if (!target) return

  const button = target.closest('.md-copy-btn') as HTMLButtonElement | null
  if (button) {
    event.preventDefault()
    const index = Number(button.dataset.copyIndex || '-1')
    const code = codeBlocks.value[index] || ''
    void copyText(code)

    button.classList.add('is-copied')
    const label = button.querySelector('span')
    const original = label ? label.textContent : ''
    if (label) label.textContent = '已复制'
    window.setTimeout(() => {
      button.classList.remove('is-copied')
      if (label) label.textContent = original
    }, 1600)

    emit('copy', code)
    return
  }

  const anchor = target.closest('a') as HTMLAnchorElement | null
  if (anchor) {
    const href = anchor.getAttribute('href') || ''
    if (href && href.charAt(0) !== '#' && !/^https?:\/\//i.test(href) && !/^(mailto|tel):/i.test(href)) {
      event.preventDefault()
      emit('link', href)
    }
  }
}

defineExpose({
  rootRef,
  html,
})
</script>

<template>
  <div class="markdown-renderer">
    <div v-if="!html && emptyText" class="markdown-empty">{{ emptyText }}</div>
    <div
      v-else
      ref="rootRef"
      class="markdown-body"
      v-html="html"
      @click="handleClick"
    ></div>
  </div>
</template>

<style scoped>
.markdown-renderer {
  width: 100%;
  font-size: 1rem;
  color: #24292f;
}

.markdown-empty {
  padding: 0.75rem 1rem;
  color: #9ca3af;
  font-size: 0.9rem;
  font-style: italic;
  background: #f9fafb;
  border: 1px dashed #e5e7eb;
  border-radius: 8px;
}
</style>

<!-- v-html 渲染出的节点不带 scope 属性，这里用 .markdown-body 前缀统一限定作用范围 -->
<style>
.markdown-body {
  --md-text: #24292f;
  --md-muted: #6a737d;
  --md-border: #e5e7eb;
  --md-soft: #f6f8fa;
  --md-link: #2563eb;
  --md-code-bg: #1e2430;
  --md-code-text: #e6edf3;
  color: var(--md-text);
  font-size: 1rem;
  line-height: 1.85;
  word-break: break-word;
}

.markdown-body > :first-child {
  margin-top: 0;
}

.markdown-body > :last-child {
  margin-bottom: 0;
}

.markdown-body h1,
.markdown-body h2,
.markdown-body h3,
.markdown-body h4,
.markdown-body h5,
.markdown-body h6 {
  margin: 1.6em 0 0.8em;
  font-weight: 700;
  line-height: 1.35;
  scroll-margin-top: 80px;
}

.markdown-body h1 {
  font-size: 1.9em;
  padding-bottom: 0.3em;
  border-bottom: 1px solid var(--md-border);
}

.markdown-body h2 {
  font-size: 1.55em;
  padding-bottom: 0.3em;
  border-bottom: 1px solid var(--md-border);
}

.markdown-body h3 {
  font-size: 1.3em;
}

.markdown-body h4 {
  font-size: 1.12em;
}

.markdown-body h5,
.markdown-body h6 {
  font-size: 1em;
  color: var(--md-muted);
}

.markdown-body p {
  margin: 0 0 1rem;
}

.markdown-body a {
  color: var(--md-link);
  text-decoration: none;
  border-bottom: 1px solid transparent;
  transition: border-color 0.18s ease;
}

.markdown-body a:hover {
  border-bottom-color: currentColor;
}

.markdown-body strong {
  font-weight: 700;
}

.markdown-body del {
  color: var(--md-muted);
}

.markdown-body mark {
  padding: 0 0.2em;
  background: #fff3bf;
  border-radius: 3px;
}

.markdown-body ul,
.markdown-body ol {
  margin: 0 0 1rem;
  padding-left: 1.6em;
}

.markdown-body li {
  margin: 0.3em 0;
}

.markdown-body li > .md-list {
  margin: 0.3em 0 0;
}

.markdown-body .md-task-item {
  list-style: none;
  margin-left: -1.3em;
}

.markdown-body .md-task input {
  margin-right: 0.5em;
  vertical-align: middle;
}

.markdown-body blockquote {
  margin: 0 0 1rem;
  padding: 0.6rem 1rem;
  color: #4b5563;
  background: var(--md-soft);
  border-left: 4px solid #cbd5e1;
  border-radius: 0 6px 6px 0;
}

.markdown-body blockquote > :last-child {
  margin-bottom: 0;
}

.markdown-body .md-inline-code {
  padding: 0.15em 0.4em;
  font-family: 'JetBrains Mono', 'Fira Code', Consolas, Monaco, 'Courier New', monospace;
  font-size: 0.9em;
  color: #b4305a;
  background: rgba(175, 184, 193, 0.2);
  border-radius: 4px;
}

.markdown-body .md-code-block {
  margin: 0 0 1.2rem;
  overflow: hidden;
  background: var(--md-code-bg);
  border-radius: 10px;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.18);
}

.markdown-body .md-code-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0.45rem 0.75rem;
  color: #9aa4b2;
  font-size: 0.78rem;
  background: rgba(255, 255, 255, 0.06);
}

.markdown-body .md-code-lang {
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}

.markdown-body .md-copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 0.3rem;
  padding: 0.2rem 0.55rem;
  color: #cbd5e1;
  font-size: 0.75rem;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: 6px;
  cursor: pointer;
  transition: all 0.18s ease;
}

.markdown-body .md-copy-btn:hover {
  color: #ffffff;
  background: rgba(255, 255, 255, 0.16);
}

.markdown-body .md-copy-btn.is-copied {
  color: #4ade80;
  border-color: rgba(74, 222, 128, 0.4);
}

.markdown-body .md-pre {
  margin: 0;
  padding: 1rem;
  overflow-x: auto;
}

.markdown-body .md-code {
  display: block;
  color: var(--md-code-text);
  font-family: 'JetBrains Mono', 'Fira Code', Consolas, Monaco, 'Courier New', monospace;
  font-size: 0.875rem;
  line-height: 1.7;
  white-space: pre;
}

.markdown-body .md-table-wrapper {
  margin: 0 0 1.2rem;
  overflow-x: auto;
}

.markdown-body .md-table {
  width: 100%;
  font-size: 0.94em;
  border-collapse: collapse;
}

.markdown-body .md-table th,
.markdown-body .md-table td {
  padding: 0.55rem 0.75rem;
  border: 1px solid var(--md-border);
}

.markdown-body .md-table th {
  font-weight: 600;
  background: var(--md-soft);
}

.markdown-body .md-table tbody tr:nth-child(2n) {
  background: #fafbfc;
}

.markdown-body .md-image {
  display: block;
  max-width: 100%;
  margin: 0 auto 1rem;
  border-radius: 8px;
}

.markdown-body .md-hr {
  height: 1px;
  margin: 1.8rem 0;
  background: var(--md-border);
  border: none;
}

@media (max-width: 640px) {
  .markdown-body {
    font-size: 0.95rem;
    line-height: 1.8;
  }

  .markdown-body h1 {
    font-size: 1.6em;
  }

  .markdown-body h2 {
    font-size: 1.35em;
  }
}
</style>
