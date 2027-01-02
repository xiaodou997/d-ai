<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { Activity } from 'lucide-vue-next'
import { DsButton, DsDrawer, DsEmpty, DsPagination, DsSelect } from '@/shared/ui'
import { stabilityApi, type ResourceKind, type Stability } from './api'

const props = defineProps<{ kind: ResourceKind; resources: ReadonlyArray<{ id: string; name: string }> }>()
const windows = [{ key: '24h', label: '近 24 小时' }, { key: '7d', label: '近 7 天' }] as const
type WindowKey = typeof windows[number]['key']
type Metric = Pick<Stability, 'samples' | 'success_rate' | 'last_success_at'>
type Batch = Map<string, Metric>
const sortOptions = [
  { value: '24h', label: '24 小时成功率从低到高' },
  { value: '7d', label: '7 天成功率从低到高' },
  { value: 'recent', label: '最近成功优先' },
  { value: 'name', label: '按名称排序' }
]
const auth = useAuthStore()
const preferenceKey = computed(() => auth.userInfo?.sub ? 'dai:admin:line-status:sort:' + encodeURIComponent(auth.userInfo.sub) : '')
function readSort() {
  if (!preferenceKey.value) return '24h'
  try {
    const value = localStorage.getItem(preferenceKey.value)
    if (value && sortOptions.some(option => option.value === value)) return value
  } catch { /* Storage is optional in restricted browsers. */ }
  return '24h'
}
const sort = shallowRef(readSort())
function changeSort(value: string | number) {
  if (typeof value !== 'string' || !sortOptions.some(option => option.value === value)) return
  sort.value = value
  page.value = 1
  if (!preferenceKey.value) return
  try { localStorage.setItem(preferenceKey.value, value) } catch { /* Keep this session's choice. */ }
}

const open = shallowRef(false)
const loading = shallowRef(false)
const snapshot = shallowRef<Record<WindowKey, Batch | null> | null>(null)
let request: AbortController | undefined
async function refresh() {
  request?.abort()
  const current = new AbortController()
  request = current
  loading.value = true
  async function readWindow(key: WindowKey): Promise<Batch | null> {
    try {
      const { items } = await stabilityApi.list(props.kind, key, current.signal)
      const metrics: Batch = new Map()
      for (const item of items ?? []) {
        if (item.resource_kind !== props.kind || item.window !== key) continue
        const { samples, success_rate, last_success_at } = item
        metrics.set(item.resource_id, { samples, success_rate, last_success_at })
      }
      return metrics
    } catch { return null }
  }
  const [day, week] = await Promise.all([readWindow('24h'), readWindow('7d')])
  if (!current.signal.aborted) {
    snapshot.value = { '24h': day, '7d': week }
    loading.value = false
  }
}
function show() {
  open.value = true
  page.value = 1
  snapshot.value = null
  void refresh()
}
function close() {
  open.value = false
  request?.abort()
  snapshot.value = null
}
watch(preferenceKey, () => { close(); sort.value = readSort() }, { flush: 'sync' })
onBeforeUnmount(() => request?.abort())

function rate(item?: Metric) {
  return item && item.samples > 0 ? item.success_rate : null
}
function rateLabel(item: Metric | undefined, batch: Batch | null | undefined) {
  if (!item) return batch ? '未返回统计' : '读取失败'
  const value = rate(item)
  return value == null ? '暂无数据' : `${value.toFixed(1)}%`
}
const rows = computed(() => {
  const data = snapshot.value
  if (!data || (!data['24h'] && !data['7d'])) return []
  const names = new Map(props.resources.map(r => [r.id, r.name]))
  // A resource can be added or removed between the two reads. A missing
  // row is not evidence of zero traffic; only the server's samples = 0 is.
  const ids = new Set([...names.keys(), ...(data['24h']?.keys() ?? []), ...(data['7d']?.keys() ?? [])])
  const cards = Array.from(ids, id => {
    const metrics = { '24h': data['24h']?.get(id), '7d': data['7d']?.get(id) }
    // Both server windows look up the most recent success within seven days.
    const last = Math.max(metrics['24h']?.last_success_at ?? 0, metrics['7d']?.last_success_at ?? 0)
    return { id, name: names.get(id) || id, metrics, last }
  })
  return cards.sort((a, b) => {
    let order = 0
    if (sort.value === 'recent') order = b.last - a.last
    else if (sort.value === '24h' || sort.value === '7d') {
      const left = rate(a.metrics[sort.value]), right = rate(b.metrics[sort.value])
      order = left == null ? (right == null ? 0 : 1) : right == null ? -1 : left - right
    }
    return order || a.name.localeCompare(b.name, 'zh-CN') || a.id.localeCompare(b.id)
  })
})
const page = shallowRef(1), pageSize = shallowRef(12)
const pageCount = computed(() => Math.max(1, Math.ceil(rows.value.length / pageSize.value)))
watch(pageCount, max => { page.value = Math.min(page.value, max) })
const visibleRows = computed(() => rows.value.slice((page.value - 1) * pageSize.value, page.value * pageSize.value))
const failedWindows = computed(() => windows.filter(w => snapshot.value && !snapshot.value[w.key]).map(w => w.label).join('、'))
const kindLabel = computed(() => props.kind === 'direct_upstream' ? '上游账号' : '账号池')
</script>

<template>
  <DsButton aria-haspopup="dialog" @click="show"><template #icon><Activity :size="15" aria-hidden="true" /></template>线路状态</DsButton>
  <DsDrawer v-if="open" :open="open" :title="kindLabel + '线路状态'" width="720px" @close="close"
    :subtitle="'每张卡汇总一个' + kindLabel + '的真实上游尝试，不是网关最终请求成功率。取消、参数错误和本地跳过不计入有效样本；不发送探测请求。'">
    <div class="line-toolbar">
      <label>排序<DsSelect size="sm" aria-label="线路状态排序" :model-value="sort" :options="sortOptions" @update:model-value="changeSort" /></label>
      <DsButton size="sm" :loading="loading" @click="refresh">刷新统计</DsButton>
    </div>
    <p v-if="loading" role="status">正在读取线路统计…</p>
    <template v-else>
      <p v-if="failedWindows" class="line-warning" role="alert">{{ failedWindows }}统计读取失败，请刷新重试。</p>
      <DsEmpty v-if="!failedWindows && !rows.length" :title="'暂无' + kindLabel" />
      <div v-else class="line-grid">
        <article v-for="row in visibleRows" :key="row.id" class="line-card">
          <h3>{{ row.name }}</h3>
          <dl>
            <div v-for="w in windows" :key="w.key">
              <dt>{{ w.label }}成功率</dt>
              <dd>{{ rateLabel(row.metrics[w.key], snapshot?.[w.key]) }}</dd>
              <dd v-if="row.metrics[w.key]" class="line-meta">{{ row.metrics[w.key]?.samples }} 个有效样本<span v-if="(row.metrics[w.key]?.samples ?? 0) > 0 && (row.metrics[w.key]?.samples ?? 0) < 20"> · 样本较少</span></dd>
            </div>
          </dl>
          <p>最近成功（近 7 天）：<time v-if="row.last" :datetime="new Date(row.last).toISOString()">{{ new Date(row.last).toLocaleString('zh-CN', { hour12: false }) }}</time><span v-else>{{ row.metrics['24h'] || row.metrics['7d'] ? '无成功记录' : '未知' }}</span></p>
        </article>
      </div>
    </template>
    <template v-if="rows.length > 12" #footer><DsPagination v-model:page="page" v-model:page-size="pageSize" :page-sizes="[12, 24, 48]" :total="rows.length" /></template>
  </DsDrawer>
</template>

<style scoped>
.line-toolbar, .line-toolbar label { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.line-toolbar { justify-content: space-between; margin-bottom: 14px; }
.line-toolbar label, .line-card dt, .line-card .line-meta, .line-card p { color: var(--ds-muted); font-size: 12px; }
.line-warning { color: var(--ds-warning); }
.line-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 270px), 1fr)); gap: 12px; }
.line-card { min-width: 0; padding: 14px; background: var(--ds-panel); border: 1px solid var(--ds-line); border-radius: var(--ds-radius-panel); }
.line-card h3 { margin: 0; color: var(--ds-ink); font-size: 15px; overflow-wrap: anywhere; }
.line-card dl { display: grid; grid-template-columns: repeat(2, 1fr); gap: 8px; margin: 12px 0; }
.line-card dd { margin: 3px 0 0; color: var(--ds-ink); font-size: 18px; font-variant-numeric: tabular-nums; }
.line-card p { margin: 0; border-top: 1px solid var(--ds-line); padding-top: 8px; }
</style>
