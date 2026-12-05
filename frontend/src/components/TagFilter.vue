<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import axios from 'axios'

interface TagItem {
  id: number
  name: string
  count?: number
}

const props = withDefaults(
  defineProps<{
    tags?: TagItem[]
    modelValue?: number | null
    autoFetch?: boolean
    apiUrl?: string
    placeholder?: string
    showAll?: boolean
    allLabel?: string
  }>(),
  {
    tags: () => [],
    modelValue: null,
    autoFetch: false,
    apiUrl: '/api/tags',
    placeholder: '暂无标签',
    showAll: true,
    allLabel: '全部'
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: number | null): void
  (e: 'change', value: number | null): void
}>()

const remoteTags = ref<TagItem[]>([])
const loading = ref(false)

function normalize(raw: unknown): TagItem {
  if (typeof raw === 'number' || typeof raw === 'string') {
    const num = Number(raw)
    return { id: Number.isNaN(num) ? 0 : num, name: String(raw) }
  }

  const item = (raw ?? {}) as Record<string, unknown>
  const rawId = item.id ?? item.tagId ?? item.value ?? 0
  const id = Number(rawId)
  const safeId = Number.isNaN(id) ? 0 : id

  const rawName = item.name ?? item.title ?? item.label ?? ''
  const name = String(rawName).trim()

  const rawCount = item.count ?? item.articleCount ?? item.postCount
  let count: number | undefined
  if (rawCount !== undefined && rawCount !== null) {
    const parsed = Number(rawCount)
    count = Number.isNaN(parsed) ? undefined : parsed
  }

  return { id: safeId, name: name || String(safeId), count }
}

const tagList = computed<TagItem[]>(() => {
  const source: unknown[] =
    props.tags && props.tags.length > 0 ? (props.tags as unknown[]) : remoteTags.value
  return source
    .map((item) => normalize(item))
    .filter((item) => item.name !== '')
})

const activeId = computed<number | null>(() => {
  const value = props.modelValue
  if (value === undefined || value === null) return null
  const num = Number(value)
  return Number.isNaN(num) ? null : num
})

function select(id: number | null) {
  if (activeId.value === id) return
  emit('update:modelValue', id)
  emit('change', id)
}

async function fetchTags() {
  loading.value = true
  try {
    const res = await axios.get(props.apiUrl)
    const payload = res.data
    let list: unknown[] = []
    if (Array.isArray(payload)) {
      list = payload
    } else if (payload && Array.isArray(payload.data)) {
      list = payload.data
    } else if (payload && Array.isArray(payload.tags)) {
      list = payload.tags
    }
    remoteTags.value = list.map((item) => normalize(item))
  } catch (error) {
    remoteTags.value = []
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  if (props.autoFetch && props.tags.length === 0) {
    fetchTags()
  }
})

defineExpose({ fetchTags })
</script>

<template>
  <div class="tag-filter">
    <div class="tag-filter__header">
      <span class="tag-filter__title">标签分类</span>
      <span v-if="loading" class="tag-filter__loading">加载中…</span>
    </div>

    <div v-if="tagList.length === 0" class="tag-filter__empty">
      {{ placeholder }}
    </div>

    <div v-else class="tag-filter__list">
      <button
        v-if="showAll"
        type="button"
        class="tag-chip"
        :class="{ 'tag-chip--active': activeId === null }"
        @click="select(null)"
      >
        <span class="tag-chip__name">{{ allLabel }}</span>
      </button>

      <button
        v-for="tag in tagList"
        :key="tag.id"
        type="button"
        class="tag-chip"
        :class="{ 'tag-chip--active': activeId === tag.id }"
        @click="select(tag.id)"
      >
        <span class="tag-chip__name">{{ tag.name }}</span>
        <span v-if="typeof tag.count === 'number'" class="tag-chip__count">{{ tag.count }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.tag-filter {
  width: 100%;
  padding: 14px 16px;
  background: #ffffff;
  border: 1px solid #ebeef5;
  border-radius: 10px;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04);
}

.tag-filter__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}

.tag-filter__title {
  font-size: 14px;
  font-weight: 600;
  color: #303133;
  letter-spacing: 0.5px;
}

.tag-filter__loading {
  font-size: 12px;
  color: #909399;
}

.tag-filter__empty {
  font-size: 13px;
  color: #909399;
  padding: 6px 0;
}

.tag-filter__list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.tag-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 12px;
  font-size: 13px;
  line-height: 18px;
  color: #606266;
  background: #f4f6f8;
  border: 1px solid transparent;
  border-radius: 999px;
  cursor: pointer;
  transition: all 0.2s ease;
  outline: none;
}

.tag-chip:hover {
  color: #409eff;
  background: #ecf5ff;
}

.tag-chip--active {
  color: #ffffff;
  background: #409eff;
  border-color: #409eff;
}

.tag-chip--active:hover {
  color: #ffffff;
  background: #66b1ff;
}

.tag-chip__name {
  white-space: nowrap;
}

.tag-chip__count {
  min-width: 18px;
  padding: 0 5px;
  font-size: 11px;
  text-align: center;
  color: inherit;
  background: rgba(0, 0, 0, 0.08);
  border-radius: 999px;
}

.tag-chip--active .tag-chip__count {
  background: rgba(255, 255, 255, 0.25);
}
</style>
