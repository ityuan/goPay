<script setup lang="ts">
import { useOperationNotice } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NCard, NInput, NModal, NSpace, NTag } from 'naive-ui'
import { api, has, type Identity } from '../api'
import { mutableConfigs } from '../pages'
type Config = { key: string; group: string; value: unknown; version: number }
const props = defineProps<{ identity: Identity; group: string }>()
const rows = ref<Config[]>([]),
  draft = ref<Record<string, string>>({}),
  loading = ref(false),
  busy = ref(false),
  error = ref(''),
  notice = ref(''),
  review = ref(false),
  prepared = ref<{ key: string; value: unknown; version: number }[]>([])
const writable = computed(() => has(props.identity, 'system:config:write'))
const isEditable = (key: string) => mutableConfigs.includes(key)
const changed = computed(() =>
  rows.value.filter(
    r => isEditable(r.key) && draft.value[r.key] !== (JSON.stringify(r.value, null, 2) ?? 'null')
  )
)
const names: Record<string, string> = {
  base: '基础配置',
  payment: '支付配置',
  security: '安全配置',
  notify: '通知配置'
}
const labels: Record<string, string> = {
  'site.name': '平台名称',
  'business.timezone': '业务时区',
  'transfer.enabled': '转账开关',
  'payment.callback_base': '回调地址',
  'payment.expire_seconds': '支付有效期（秒）',
  'security.session_minutes': '登录会话有效期（分钟）',
  'notify.retry_seconds': '通知重试间隔（秒）'
}
let disposed = false
async function load() {
  if (loading.value || busy.value) return
  loading.value = true
  error.value = ''
  notice.value = ''
  try {
    const data = await api<Config[]>('config.list')
    if (!disposed) {
      rows.value = data.filter(r => r.group === props.group && r.key !== 'payment.enabled')
      draft.value = Object.fromEntries(
        rows.value.map(r => [r.key, JSON.stringify(r.value, null, 2) ?? 'null'])
      )
    }
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    if (!disposed) loading.value = false
  }
}
function requestSave() {
  if (busy.value || loading.value || !writable.value || !changed.value.length) return
  error.value = ''
  try {
    prepared.value = changed.value.map(r => ({
      key: r.key,
      value: JSON.parse(draft.value[r.key]),
      version: r.version
    }))
    review.value = true
  } catch {
    error.value = '存在无效 JSON，请修正后保存'
  }
}
async function save() {
  if (busy.value || loading.value || !writable.value || !changed.value.length) return
  error.value = ''
  notice.value = ''
  if (!review.value || !prepared.value.length) return
  const changes = prepared.value
  busy.value = true
  try {
    const result = await api<{ updated: number }>('config.update-batch', { changes })
    if (disposed) return
    review.value = false
    prepared.value = []
    busy.value = false
    await load()
    if (!disposed && !error.value) notice.value = '已保存 ' + result.updated + ' 项配置'
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    if (!disposed) busy.value = false
  }
}
onMounted(load)
onUnmounted(() => {
  disposed = true
})
useOperationNotice(notice)
</script>
<template>
  <n-card :title="names[group] ?? '系统配置'" class="management-card">
    <n-alert type="info" class="page-notice"
      >仅可修改服务端允许的配置；转账开关及业务时区保持只读。直接保存当前分类，无需发布。</n-alert
    >
    <n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert>
    <div class="config-table">
      <table class="preview-table">
        <thead>
          <tr>
            <th>配置项</th>
            <th>配置值（JSON）</th>
            <th>权限</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.key">
            <td>
              {{ labels[r.key] ?? r.key }}<br /><span class="muted">{{ r.key }}</span>
            </td>
            <td>
              <n-input
                v-if="writable && isEditable(r.key)"
                v-model:value="draft[r.key]"
                type="textarea"
                :autosize="{ minRows: 1, maxRows: 5 }"
                :disabled="busy || loading || review"
              />
              <pre v-else class="response-pre">{{ JSON.stringify(r.value, null, 2) }}</pre>
            </td>
            <td>
              <n-tag size="small" :type="writable && isEditable(r.key) ? 'success' : 'default'">{{
                writable && isEditable(r.key) ? '可编辑' : '只读'
              }}</n-tag>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-if="loading" class="muted">正在读取配置…</p>
    <p v-else-if="!rows.length" class="muted">暂无配置</p>
    <n-space justify="end" style="margin-top: 16px"
      ><n-button :loading="loading" :disabled="busy" @click="load">重新读取</n-button
      ><n-button
        v-if="writable"
        type="primary"
        :disabled="!changed.length || loading"
        :loading="busy"
        @click="requestSave"
        >保存配置</n-button
      ></n-space
    >
  </n-card>
  <n-modal
    class="secondary-dialog"
    :show="review"
    preset="card"
    title="系统配置保存确认"
    style="width: min(720px, 94vw)"
    :mask-closable="false"
    :closable="false"
  >
    <n-alert type="warning"
      >即将保存 {{ prepared.length }} 项配置。保存后按各服务读取时机生效，请核对变更内容。</n-alert
    >
    <section class="secondary-section">
      <h3>变更配置清单</h3>
      <div style="overflow: auto">
        <table class="preview-table">
          <thead>
            <tr>
              <th>配置项</th>
              <th>当前值</th>
              <th>变更后值</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in prepared" :key="r.key">
              <td>{{ labels[r.key] ?? r.key }}</td>
              <td>
                <pre class="response-pre">{{
                  JSON.stringify(rows.find(x => x.key === r.key)?.value, null, 2)
                }}</pre>
              </td>
              <td>
                <pre class="response-pre">{{ JSON.stringify(r.value, null, 2) }}</pre>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <p class="secondary-hint">版本冲突时请重新读取。</p>
    <n-alert v-if="error" type="error">{{ error }}</n-alert>
    <template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="review = false">取消</n-button
        ><n-button type="primary" :loading="busy" @click="save">确认保存</n-button></n-space
      ></template
    >
  </n-modal>
</template>
<style scoped>
.config-table {
  overflow: auto;
}
.config-table table {
  min-width: 460px;
}
.config-table td {
  white-space: normal;
  vertical-align: top;
}
.config-table td:nth-child(2) {
  min-width: 220px;
}
.config-table pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  margin: 0;
}
</style>
