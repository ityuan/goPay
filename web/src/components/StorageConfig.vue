<script setup lang="ts">
import { useOperationNotice } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NCheckbox,
  NFormItem,
  NInput,
  NInputNumber,
  NSelect,
  NSpace,
  NSwitch,
  NTag
} from 'naive-ui'
import { api, has, type Identity } from '../api'
import {
  buildStorageRequest,
  storageLocationChanged,
  targets,
  type Settings,
  type View
} from './storageForm'
type Health = { state: string; checked_at: string; interval_seconds: number }
const props = defineProps<{ identity: Identity; section: 'storage' | 'policy' | 'monitor' }>()
const view = ref<View | null>(null),
  draft = ref<Settings | null>(null),
  health = ref<Health | null>(null)
const busy = ref(false),
  loading = ref(false),
  error = ref(''),
  notice = ref(''),
  confirmLocation = ref(false)
const writable = computed(() => has(props.identity, 'system:config:storage:write'))
const testable = computed(() => has(props.identity, 'system:config:storage:test'))
const encryptionOptions = [
  { label: 'AES256 (SSE-S3)', value: 'AES256' },
  { label: 'aws:kms (SSE-KMS)', value: 'aws:kms' }
]
const states: Record<string, string> = {
  READY: '运行正常',
  DISABLED: '未启用',
  UNAVAILABLE: '不可用',
  PENDING: '待检测'
}
const locationChanged = computed(
  () => !!view.value && !!draft.value && storageLocationChanged(view.value.settings, draft.value)
)
const dirty = computed(
  () =>
    !!view.value &&
    !!draft.value &&
    JSON.stringify(view.value.settings) !== JSON.stringify(draft.value)
)
let disposed = false
function apply(v: View) {
  view.value = v
  draft.value = JSON.parse(JSON.stringify(v.settings)) as Settings
  confirmLocation.value = false
}
async function readHealth() {
  try {
    const h = await api<Health>('config.storage.status')
    if (!disposed) health.value = h
  } catch {
    if (!disposed) health.value = { state: 'UNAVAILABLE', checked_at: '', interval_seconds: 0 }
  }
}
async function load() {
  if (busy.value || loading.value) return
  loading.value = true
  error.value = ''
  notice.value = ''
  try {
    const v = await api<View>('config.storage.get')
    if (!disposed) apply(v)
    await readHealth()
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    if (!disposed) loading.value = false
  }
}
function request() {
  if (!view.value || !draft.value) throw Error('请先读取配置')
  return buildStorageRequest(view.value, draft.value, confirmLocation.value)
}
function configured(kind: 'primary' | 'backup', field: 'access' | 'secret') {
  if (!view.value) return false
  if (kind === 'primary')
    return field === 'access'
      ? view.value.primary_access_configured
      : view.value.primary_secret_configured
  return field === 'access'
    ? view.value.backup_access_configured
    : view.value.backup_secret_configured
}
async function save() {
  if (!writable.value || busy.value || loading.value || !dirty.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const v = await api<View>('config.storage.save', request())
    if (!disposed) {
      apply(v)
      notice.value = '配置已保存；后续文件操作使用新配置，监控将在下一轮检查时更新。'
    }
    await readHealth()
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    if (!disposed) busy.value = false
  }
}
async function test() {
  if (!testable.value || busy.value || loading.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    await api('config.storage.test', request())
    if (!disposed) notice.value = '连接及主备读写校验通过。本次测试没有保存配置。'
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    if (!disposed) busy.value = false
  }
}
onMounted(load)
onUnmounted(() => {
  disposed = true
  if (draft.value) {
    for (const k of targets) {
      draft.value[k].access_key = ''
      draft.value[k].secret_key = ''
    }
  }
})
useOperationNotice(notice)
</script>
<template>
  <n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert>

  <n-card
    v-if="draft && view"
    :title="
      section === 'storage'
        ? '对象存储（MinIO / S3）'
        : section === 'policy'
          ? '存储策略'
          : '服务监控'
    "
    class="management-card"
  >
    <div class="storage-toolbar">
      <n-space align="center"
        ><span>文件模块</span
        ><n-switch v-model:value="draft.enabled" :disabled="busy || loading || !writable" /><span>{{
          draft.enabled ? '启用' : '关闭'
        }}</span></n-space
      ><n-space align="center"
        ><n-tag
          :type="
            health?.state === 'READY'
              ? 'success'
              : health?.state === 'UNAVAILABLE'
                ? 'error'
                : 'default'
          "
          >{{ states[health?.state ?? 'PENDING'] ?? '待检测' }}</n-tag
        ><span class="muted"
          >最近检测：{{
            health?.checked_at && !health.checked_at.startsWith('0001-') ? health.checked_at : '—'
          }}</span
        ></n-space
      >
    </div>
    <template v-if="section === 'storage'">
      <n-alert type="info" class="page-notice"
        >未启用时核心系统仍可运行。启用前配置两个不同的
        Bucket。服务地址必须属于部署端允许的地址列表；HTTP 仅允许本机回环地址。</n-alert
      >
      <div class="storage-grid">
        <section class="storage-target">
          <h3>主存储</h3>
          <n-form-item label="服务地址 Endpoint"
            ><n-input
              v-model:value="draft!.primary.endpoint"
              placeholder="http://127.0.0.1:9000"
              :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item label="Bucket"
            ><n-input v-model:value="draft!.primary.bucket" :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item label="Region"
            ><n-input v-model:value="draft!.primary.region" :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item label="Access Key"
            ><n-input
              v-model:value="draft!.primary.access_key"
              type="password"
              :input-props="{ autocomplete: 'new-password' }"
              :placeholder="
                configured('primary', 'access') ? '已配置 · 留空不修改' : '输入新 Access Key'
              "
              :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item label="Secret Key"
            ><n-input
              v-model:value="draft!.primary.secret_key"
              type="password"
              :input-props="{ autocomplete: 'new-password' }"
              :placeholder="
                configured('primary', 'secret') ? '已配置 · 留空不修改' : '输入新 Secret Key'
              "
              :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item label="服务端加密"
            ><n-select
              v-model:value="draft!.primary.encryption"
              :options="encryptionOptions"
              :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item v-if="draft!.primary.encryption === 'aws:kms'" label="KMS Key ID"
            ><n-input v-model:value="draft!.primary.kms_key_id" :disabled="busy || !writable"
          /></n-form-item>
        </section>
        <section class="storage-target">
          <h3>备份存储</h3>
          <n-form-item label="服务地址 Endpoint"
            ><n-input
              v-model:value="draft!.backup.endpoint"
              placeholder="http://127.0.0.1:9000"
              :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item label="Bucket"
            ><n-input v-model:value="draft!.backup.bucket" :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item label="Region"
            ><n-input v-model:value="draft!.backup.region" :disabled="busy || !writable"
          /></n-form-item>
          <n-checkbox
            v-model:checked="draft!.inherit_credentials"
            :disabled="busy || !writable"
            class="page-notice"
            >使用主存储凭据</n-checkbox
          >
          <template v-if="!draft!.inherit_credentials">
            <n-form-item label="Access Key"
              ><n-input
                v-model:value="draft!.backup.access_key"
                type="password"
                :input-props="{ autocomplete: 'new-password' }"
                :placeholder="
                  configured('backup', 'access') ? '已配置 · 留空不修改' : '输入新 Access Key'
                "
                :disabled="busy || !writable"
            /></n-form-item>
            <n-form-item label="Secret Key"
              ><n-input
                v-model:value="draft!.backup.secret_key"
                type="password"
                :input-props="{ autocomplete: 'new-password' }"
                :placeholder="
                  configured('backup', 'secret') ? '已配置 · 留空不修改' : '输入新 Secret Key'
                "
                :disabled="busy || !writable"
            /></n-form-item>
          </template>
          <n-form-item label="服务端加密"
            ><n-select
              v-model:value="draft!.backup.encryption"
              :options="encryptionOptions"
              :disabled="busy || !writable"
          /></n-form-item>
          <n-form-item v-if="draft!.backup.encryption === 'aws:kms'" label="KMS Key ID"
            ><n-input v-model:value="draft!.backup.kms_key_id" :disabled="busy || !writable"
          /></n-form-item>
        </section>
      </div>
      <n-alert v-if="locationChanged" type="warning" class="page-notice"
        >更换已使用的 Endpoint 或 Bucket
        前，必须先关闭文件模块、等待在途请求结束，迁移并校验已有文件后再保存新地址。</n-alert
      >
      <n-checkbox
        v-if="locationChanged"
        v-model:checked="confirmLocation"
        :disabled="busy || !writable"
        >确认没有历史文件，或已完成文件迁移及完整性校验</n-checkbox
      >
      <p class="muted">
        凭据加密保存，不返回原始密钥。测试连接使用当前编辑值，要求目标 Bucket
        已存在，并写入、读取及清理临时测试对象。
      </p>
    </template>
    <template v-else-if="section === 'policy'">
      <n-form-item label="对账凭证保留期限（天）"
        ><n-input-number
          v-model:value="draft!.retention_days"
          :min="365"
          :max="36500"
          :precision="0"
          :disabled="busy || !writable"
      /></n-form-item>
      <dl class="detail-grid">
        <dt>Bucket 版本控制</dt>
        <dd>固定启用</dd>
        <dt>主备存储</dt>
        <dd>固定双副本</dd>
        <dt>完整性校验</dt>
        <dd>SHA-256</dd>
        <dt>通用文件大小上限</dt>
        <dd>10 MiB</dd>
        <dt>财务凭证大小上限</dt>
        <dd>50 MiB</dd>
        <dt>文件类型</dt>
        <dd>PDF、PNG、JPEG、文本（含 CSV）</dd>
      </dl>
      <n-alert type="warning"
        >此期限仅作用于 reconciliation/ 下的对账凭证对象。通用文件中心 files/
        暂无自动过期与目录清理流程，不会随此设置删除。缩短凭证保留期限可能导致旧对象到期删除，请先确认财务及合规要求。</n-alert
      >
    </template>
    <template v-else>
      <n-form-item label="存储健康检查周期（秒）"
        ><n-input-number
          v-model:value="draft!.monitor_interval_seconds"
          :min="30"
          :max="3600"
          :precision="0"
          :disabled="busy || !writable"
      /></n-form-item>
      <n-alert type="info"
        >监控进程在关闭文件模块时待机；启用后每轮读取最新配置并检查主备写入、独立读取及完整性。状态为最近检测结果，不代表刚保存的配置已通过测试。</n-alert
      >
      <n-button class="page-notice" :disabled="busy || loading" @click="readHealth"
        >刷新监控状态</n-button
      >
    </template>
    <n-space justify="end" class="storage-actions" wrap>
      <n-button :disabled="busy || loading" @click="load">重新读取</n-button>
      <n-button v-if="testable" :loading="busy" :disabled="loading" @click="test"
        >测试连接</n-button
      >
      <n-button
        v-if="writable"
        type="primary"
        :loading="busy"
        :disabled="!dirty || loading"
        @click="save"
        >保存存储配置</n-button
      >
    </n-space>
    <p v-if="dirty" class="muted">对象存储、存储策略及监控设置作为同一组配置一次保存。</p>
  </n-card>
  <n-card v-else
    ><p>{{ loading ? '正在读取配置…' : '配置暂不可用' }}</p>
    <n-button :loading="loading" @click="load">重新读取</n-button></n-card
  >
</template>
<style scoped>
.storage-toolbar {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 0 18px;
}
.storage-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}
.storage-target {
  border: 1px solid #e3e9e5;
  border-radius: 7px;
  padding: 16px;
  min-width: 0;
}
.storage-target h3 {
  margin: 0 0 16px;
  border-left: 3px solid #079447;
  padding-left: 8px;
}
.storage-actions {
  margin-top: 20px;
  border-top: 1px solid #e3e9e5;
  padding-top: 16px;
}
@media (max-width: 850px) {
  .storage-grid {
    grid-template-columns: 1fr;
  }
}
</style>
