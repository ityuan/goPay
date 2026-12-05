<script setup lang="ts">
import { computed, ref } from 'vue'
import { NAlert, NButton, NCheckbox, NDrawer, NDrawerContent, NInput, NSpace, NTag } from 'naive-ui'
import { api } from '../api'
import { useOperationMessages } from '../shared/operationMessages'
import type { Row } from '../shared/operations'
const props = defineProps<{
  merchantId: number
  merchantName?: string
  channels: Row[]
  grants: Row[]
}>()
const emit = defineEmits<{ close: []; changed: [] }>()
const feedback = useOperationMessages(),
  search = ref(''),
  selected = ref<number[]>([]),
  busy = ref(false),
  error = ref('')
const width = () => Math.min(720, window.innerWidth)
const existing = computed(() => new Set(props.grants.map(g => g.channel_id)))
const pool = computed(() =>
  props.channels.filter(c =>
    (c.name + ' ' + c.code + ' ' + c.plugin_code).toLowerCase().includes(search.value.toLowerCase())
  )
)
const available = computed(
  () => props.channels.filter(c => c.status === 1 && !existing.value.has(c.id)).length
)
function select(id: number, value: boolean) {
  selected.value = value ? [...selected.value, id] : selected.value.filter(v => v !== id)
}
async function save() {
  if (busy.value || !selected.value.length) return
  busy.value = true
  error.value = ''
  try {
    const result = await api<{ added: number }>('authorization.allocate', {
      merchant_id: props.merchantId,
      channel_ids: selected.value
    })
    feedback.success('已分配 ' + result.added + ' 个通道')
    emit('changed')
    emit('close')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <n-drawer
    class="secondary-drawer"
    :show="true"
    :width="width()"
    :mask-closable="!busy"
    :close-on-esc="!busy"
    @update:show="
      v => {
        if (!v && !busy) emit('close')
      }
    "
    ><n-drawer-content title="分配通道" :closable="!busy">
      <p class="secondary-hint">为商户分配可使用的支付通道，分配后可独立配置限额与交易时段。</p>
      <div class="secondary-context">
        <strong>当前商户：{{ merchantName || '#' + merchantId }}</strong
        ><span>已分配 {{ grants.length }} 个 · 可分配 {{ available }} 个</span>
      </div>
      <n-input
        v-model:value="search"
        placeholder="搜索通道编码 / 名称 / 插件"
        clearable
        :disabled="busy"
      />
      <div class="preview-table-wrap" style="margin-top: 16px">
        <table class="preview-table">
          <thead>
            <tr>
              <th>选择</th>
              <th>通道编码</th>
              <th>通道名称</th>
              <th>状态</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in pool" :key="c.id">
              <td>
                <n-checkbox
                  :checked="selected.includes(c.id)"
                  :disabled="busy || c.status !== 1 || existing.has(c.id)"
                  :aria-label="'选择' + c.name"
                  @update:checked="v => select(c.id, v)"
                />
              </td>
              <td>{{ c.code }}</td>
              <td>{{ c.name }}</td>
              <td>
                <n-tag
                  size="small"
                  round
                  :type="existing.has(c.id) ? 'info' : c.status === 1 ? 'success' : 'warning'"
                  >{{ existing.has(c.id) ? '已分配' : c.status === 1 ? '可分配' : '已停用' }}</n-tag
                >
              </td>
            </tr>
            <tr v-if="!pool.length">
              <td colspan="4">暂无匹配通道</td>
            </tr>
          </tbody>
        </table>
      </div>
      <n-alert v-if="error" type="error">{{ error }}</n-alert>
      <template #footer
        ><n-space justify="space-between" style="width: 100%"
          ><span class="secondary-hint">已选择 {{ selected.length }} 个通道</span
          ><n-space
            ><n-button :disabled="busy" @click="emit('close')">取消</n-button
            ><n-button type="primary" :loading="busy" :disabled="!selected.length" @click="save"
              >确认分配</n-button
            ></n-space
          ></n-space
        ></template
      >
    </n-drawer-content></n-drawer
  >
</template>
