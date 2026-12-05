<script setup lang="ts">
import { useOperationNotice } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NCard, NInput, NInputNumber, NModal, NSpace, NTag } from 'naive-ui'
import { api, has, type Identity } from '../api'
import { mutableConfigs } from '../pages'
import {configSpecs,initialConfigDraft,validateConfigDraft,readableConfigValue,type ConfigDraft} from './systemConfigForm'
type Config = { key: string; group: string; value: unknown; version: number }
const props = defineProps<{ identity: Identity; group: string }>()
const rows = ref<Config[]>([]),
  draft = ref<Record<string, ConfigDraft>>({}),
  loading = ref(false),
  busy = ref(false),
  error = ref(''),
  notice = ref(''),
  review = ref(false),
  prepared = ref<{ key: string; value: unknown; version: number }[]>([])
const writable = computed(() => has(props.identity, 'system:config:write'))
const isEditable = (key: string) => mutableConfigs.includes(key) && !!configSpecs[key]
const changed = computed(() =>
  rows.value.filter(
    r => isEditable(r.key) && JSON.stringify(draft.value[r.key]) !== JSON.stringify(r.value)
  )
)
const names: Record<string, string> = {
  base: '基础配置',
  payment: '支付配置',
  security: '安全配置',
  notify: '通知配置'
}
const label = (key:string) => configSpecs[key]?.label ?? key
const validationShown=ref(false)
const inputDisabled=computed(()=>busy.value||loading.value||review.value)
function fieldError(key:string){
 if(!validationShown.value||!changed.value.some(r=>r.key===key))return ''
 try{validateConfigDraft(key,draft.value[key]);return ''}catch(e){return (e as Error).message}
}
function textValue(key:string){return typeof draft.value[key]==='string'?draft.value[key] as string:''}
function numberValue(key:string){return typeof draft.value[key]==='number'?draft.value[key] as number:null}
function intervals(key:string){return Array.isArray(draft.value[key])?draft.value[key] as (number|null)[]:[]}
function addInterval(key:string){
 const values=intervals(key);if(values.length>=12)return
 const last=values[values.length-1];draft.value[key]=[...values,typeof last==='number'&&last<86400?Math.min(86400,last*2):null]
}
function removeInterval(key:string,index:number){draft.value[key]=intervals(key).filter((_,i)=>i!==index)}

let disposed = false
async function load() {
  if (loading.value || busy.value) return
  loading.value = true
  error.value = ''
  notice.value = ''
  try {
    const data = await api<Config[]>('config.list')
    if (!disposed) {
      validationShown.value=false
      rows.value = data.filter(r => r.group === props.group && r.key !== 'payment.enabled')
      draft.value = Object.fromEntries(
        rows.value.map(r => [r.key, initialConfigDraft(r.key,r.value)])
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
  validationShown.value=true
  try {
    prepared.value = changed.value.map(r => ({
      key: r.key,
      value: validateConfigDraft(r.key,draft.value[r.key]),
      version: r.version
    }))
    review.value = true
  } catch (e) {
    error.value = (e as Error).message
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
    <p v-if="group === 'payment'" class="muted">支付有效期是新订单的默认值及上限，保存后对新订单生效；已创建订单保留原到期时间。</p>
    <n-alert type="info" class="page-notice"
      >仅可修改服务端允许的配置；转账开关及业务时区保持只读。直接保存当前分类，无需发布。</n-alert
    >
    <n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert>
    <div class="config-table">
      <table class="preview-table">
        <thead>
          <tr>
            <th>配置项</th>
            <th>配置值</th>
            <th>权限</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.key">
            <td>
              {{ label(r.key) }}<br /><span class="muted">{{ r.key }}</span>
            </td>
            <td>
              <template v-if="writable && isEditable(r.key)">
                <n-input v-if="configSpecs[r.key]?.kind === 'text'" :value="textValue(r.key)"
                  :input-props="{ id: 'config-'+r.key, 'aria-label': label(r.key) }"
                  :maxlength="configSpecs[r.key].maxlength" :placeholder="configSpecs[r.key].placeholder"
                  :disabled="inputDisabled" :status="fieldError(r.key)?'error':undefined"
                  @update:value="value => draft[r.key]=value" />
                <n-input-number v-else-if="configSpecs[r.key]?.kind === 'number'" :value="numberValue(r.key)"
                  :input-props="{ id: 'config-'+r.key, 'aria-label': label(r.key) }"
                  :min="configSpecs[r.key].min" :max="configSpecs[r.key].max" :precision="0"
                  :disabled="inputDisabled" :status="fieldError(r.key)?'error':undefined"
                  class="config-number" @update:value="value => draft[r.key]=value">
                  <template #suffix>{{ configSpecs[r.key].unit }}</template>
                </n-input-number>
                <div v-else-if="configSpecs[r.key]?.kind === 'intervals'" class="retry-editor">
                  <div v-for="(interval,index) in intervals(r.key)" :key="index" class="retry-row">
                    <label :for="'retry-'+index">第 {{ index+1 }} 次</label>
                    <n-input-number :value="interval" :input-props="{ id: 'retry-'+index, 'aria-label': '第'+(index+1)+'次重试间隔' }"
                      :min="1" :max="86400" :precision="0" :disabled="inputDisabled"
                      @update:value="value => intervals(r.key)[index]=value"><template #suffix>秒</template></n-input-number>
                    <n-button quaternary size="small" :disabled="inputDisabled || intervals(r.key).length<=1"
                      :aria-label="'移除第'+(index+1)+'次重试间隔'" @click="removeInterval(r.key,index)">移除</n-button>
                  </div>
                  <n-button size="small" :disabled="inputDisabled || intervals(r.key).length>=12" @click="addInterval(r.key)">添加重试间隔</n-button>
                  <span class="muted">已配置 {{ intervals(r.key).length }} / 12 项</span>
                </div>
              </template>
              <n-tag v-else-if="typeof r.value === 'boolean'" :type="r.value?'success':'default'" size="small">{{ readableConfigValue(r.key,r.value) }}</n-tag>
              <span v-else class="config-readable">{{ readableConfigValue(r.key,r.value) }}</span>
              <p v-if="configSpecs[r.key]?.help" class="config-help">{{ configSpecs[r.key].help }}</p>
              <p v-if="fieldError(r.key)" class="config-validation" role="alert">{{ fieldError(r.key) }}</p>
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
      ><n-button :loading="loading" :disabled="busy || review" @click="load">重新读取</n-button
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
              <td>{{ label(r.key) }}</td>
              <td>
                <span class="config-readable">{{ readableConfigValue(r.key,rows.find(x=>x.key===r.key)?.value) }}</span>
              </td>
              <td>
                <span class="config-readable">{{ readableConfigValue(r.key,r.value) }}</span>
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
.config-number { max-width: 300px; }
.config-help { margin: 6px 0 0; color: #526a5c; font-size: 12px; line-height: 1.7; }
.config-validation { margin: 6px 0 0; color: #b42318; font-size: 12px; }
.config-readable { white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.8; }
.retry-editor { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; }
.retry-row { display: flex; align-items: center; gap: 8px; width: 100%; max-width: 410px; }
.retry-row label { flex: 0 0 56px; font-size: 12px; color: #526a5c; }
.retry-row .n-input-number { flex: 1; min-width: 0; }
.retry-editor > .muted { font-size: 12px; }
</style>
