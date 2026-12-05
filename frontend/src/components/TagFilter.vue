<script lang="ts">
/**
 * TagFilter 组件对外暴露的标签数据结构。
 * 放在普通 <script> 块中，方便父组件通过 import type { TagItem } 复用。
 */
export interface TagItem {
  id?: number
  name: string
  slug?: string
  count?: number
}
</script>

<script setup lang="ts">
/**
 * TagFilter —— 博客标签筛选组件
 *
 * 用法示例：
 *   const tags = ref<TagItem[]>([])
 *   const active = ref<string | null>(null)
 *   <TagFilter :tags="tags" v-model="active" @change="reload" />
 *
 * 设计要点：
 * 1. 组件不发请求，标签数据由父组件传入，便于复用与单元测试；
 * 2. 通过 v-model 双向绑定当前选中标签，null / 空串表示「全部」；
 * 3. 纯 button 实现，支持键盘 Tab / Enter 操作，带 aria 属性。
 */
import { computed } from 'vue'

interface Props {
  /** 标签列表，通常来自 GET /api/tags */
  tags: TagItem[]
  /** 当前选中的标签名，null 或空字符串表示「全部」 */
  modelValue?: string | null
  /** 是否显示「全部」选项 */
  showAll?: boolean
  /** 「全部」选项文案 */
  allLabel?: string
  /** 加载中状态，展示骨架占位 */
  loading?: boolean
  /** 尺寸 */
  size?: 'small' | 'medium' | 'large'
  /** 是否按文章数量倒序排列 */
  sortDesc?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  modelValue: null,
  showAll: true,
  allLabel: '全部',
  loading: false,
  size: 'medium',
  sortDesc: true
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: string | null): void
  (e: 'change', value: string | null): void
}>()

/** 归一化后的当前选中标签，空串统一视为未选中 */
const activeTag = computed<string | null>(() => {
  const v = props.modelValue
  return v && v.trim() !== '' ? v : null
})

/** 排序后的标签列表（不修改父组件传入的数组） */
const sortedTags = computed<TagItem[]>(() => {
  const list = Array.isArray(props.tags) ? props.tags.slice() : []
  if (!props.sortDesc) {
    return list
  }
  return list.sort((a: TagItem, b: TagItem) => {
    const ca = typeof a.count === 'number' ? a.count : 0
    const cb = typeof b.count === 'number' ? b.count : 0
    if (cb !== ca) {
      return cb - ca
    }
    return a.name.localeCompare(b.name)
  })
})

/** 「全部」后面的汇总数量 */
const allCount = computed<number | null>(() => {
  if (!Array.isArray(props.tags) || props.tags.length === 0) {
    return null
  }
  let total = 0
  for (const t of props.tags) {
    total += typeof t.count === 'number' ? t.count : 0
  }
  return total
})

function tagKey(tag: TagItem, index: number): string {
  return tag.slug || tag.name || 'tag-' + index
}

function select(value: string | null): void {
  if (value === activeTag.value) {
    return
  }
  emit('update:modelValue', value)
  emit('change', value)
}
</script>

<template>
  <div class="tag-filter" :class="'tag-filter--' + size">
    <span class="tag-filter__label">标签</span>

    <div class="tag-filter__list" role="tablist" aria-label="按标签筛选文章">
      <div v-if="loading" class="tag-filter__skeleton">
        <span v-for="i in 5" :key="i" class="tag-filter__skeleton-item"></span>
      </div>

      <template v-else>
        <button
          v-if="showAll"
          type="button"
          class="tag-filter__item"
          :class="{ 'is-active': activeTag === null }"
          role="tab"
          :aria-selected="activeTag === null"
          @click="select(null)"
        >
          <span class="tag-filter__name">{{ allLabel }}</span>
          <span v-if="allCount !== null" class="tag-filter__count">{{ allCount }}</span>
        </button>

        <button
          v-for="(tag, index) in sortedTags"
          :key="tagKey(tag, index)"
          type="button"
          class="tag-filter__item"
          :class="{ 'is-active': activeTag === tag.name }"
          role="tab"
          :aria-selected="activeTag === tag.name"
          @click="select(tag.name)"
        >
          <span class="tag-filter__name">{{ tag.name }}</span>
          <span v-if="typeof tag.count === 'number'" class="tag-filter__count">{{ tag.count }}</span>
        </button>

        <p v-if="sortedTags.length === 0" class="tag-filter__empty">暂无标签</p>
      </template>
    </div>
  </div>
</template>

<style scoped>
.tag-filter {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  background: #ffffff;
  border: 1px solid #eceff3;
  border-radius: 10px;
}

.tag-filter__label {
  flex: none;
  font-size: 13px;
  font-weight: 600;
  color: #8a94a6;
  letter-spacing: 0.5px;
}

.tag-filter__list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-height: 28px;
}

.tag-filter__item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 12px;
  font-size: 13px;
  line-height: 1.4;
  color: #4a5568;
  background: #f4f6f9;
  border: 1px solid transparent;
  border-radius: 999px;
  cursor: pointer;
  transition: background-color 0.18s ease, color 0.18s ease, border-color 0.18s ease;
}

.tag-filter__item:hover {
  background: #e8eefc;
  color: #2f6bff;
}

.tag-filter__item:focus-visible {
  outline: 2px solid #2f6bff;
  outline-offset: 2px;
}

.tag-filter__item.is-active {
  color: #ffffff;
  background: #2f6bff;
  border-color: #2f6bff;
}

.tag-filter__item.is-active .tag-filter__count {
  color: #ffffff;
  background: rgba(255, 255, 255, 0.24);
}

.tag-filter__count {
  min-width: 18px;
  padding: 0 5px;
  font-size: 11px;
  text-align: center;
  color: #7a8699;
  background: #e6eaf0;
  border-radius: 999px;
}

.tag-filter__empty {
  margin: 0;
  font-size: 13px;
  color: #a0a8b8;
}

.tag-filter__skeleton {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.tag-filter__skeleton-item {
  display: block;
  width: 68px;
  height: 26px;
  border-radius: 999px;
  background: linear-gradient(90deg, #f0f2f5 25%, #e6e9ee 37%, #f0f2f5 63%);
  background-size: 400% 100%;
  animation: tag-filter-shimmer 1.4s ease infinite;
}

@keyframes tag-filter-shimmer {
  0% {
    background-position: 100% 50%;
  }
  100% {
    background-position: 0 50%;
  }
}

/* 尺寸变体 */
.tag-filter--small .tag-filter__item {
  padding: 3px 9px;
  font-size: 12px;
}

.tag-filter--large .tag-filter__item {
  padding: 7px 16px;
  font-size: 14px;
}

@media (max-width: 600px) {
  .tag-filter {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
