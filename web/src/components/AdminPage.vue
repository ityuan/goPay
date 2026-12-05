<script setup lang="ts">
import { useOperationMessages, useOperationError } from '../shared/operationMessages'
import { computed, h, onMounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NEmpty,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
  NText,
  NTabs,
  NTabPane,
  type DataTableColumns
} from 'naive-ui'
import { api, has, type Identity } from '../api'
import { pages, permissions, mutableConfigs, type Row, type Field } from '../pages'
import TradeLimitForm from './TradeLimitForm.vue'
import ChannelStatsDrawer from './ChannelStatsDrawer.vue'
import RoutePreview from './RoutePreview.vue'
import PluginConnection from './PluginConnection.vue'
import { validateGroup, type GroupDraft } from './groupForm'
const feedback = useOperationMessages()
const props = defineProps<{ pageKey: string; identity: Identity; initialMerchantId?: number }>()
const emit = defineEmits<{ navigate: [page: string] }>()
const page = computed(() => pages[props.pageKey])
const viewportWidth = () => window.innerWidth
const groupPreview = computed<Row[]>(() => {
  const members = Array.isArray(detailRow.value.members) ? (detailRow.value.members as Row[]) : []
  const sorted = [...members].sort(
    (a, b) =>
      Number(a.sort_order) - Number(b.sort_order) || Number(a.channel_id) - Number(b.channel_id)
  )
  const total = sorted.reduce((sum, m) => sum + Number(m.weight), 0)
  return sorted.map(m => ({
    ...m,
    channelName:
      options.value.channels?.find(x => x.id === m.channel_id)?.name ?? '通道 ' + m.channel_id,
    share: total > 0 ? ((100 * Number(m.weight)) / total).toFixed(2) + '%' : '—'
  }))
})
const rows = ref<Row[]>([]),
  options = ref<Record<string, Row[]>>({})
const merchantId = ref<number | null>(props.initialMerchantId ?? null),
  search = ref(''),
  loading = ref(false),
  busy = ref(false),
  error = ref(''),
  formError = ref('')
const editing = ref(false),
  drawer = ref(false),
  detail = ref(false),
  detailRow = ref<Row>({}),
  confirmation = ref(false),
  confirmText = ref(''),
  secretModal = ref(false),
  issued = ref<Row>({}),
  quotaModal = ref(false),
  quota = ref<Row>({})
const statsSelection = ref<{ channelId: number; merchantId: number } | null>(null)
const form = ref<Row>({}),
  original = ref<Row>({}),
  formKey = ref(0),
  limitValue = ref<Row | null>(null),
  replaceConfig = ref(false),
  pluginConfig = ref<Record<string, string>>({}),
  configText = ref('')
const canWrite = computed(
  () => !!page.value.write && has(props.identity, page.value.write, page.value.root)
)
const isLimit = computed(() => ['channels', 'authorizations'].includes(props.pageKey))
const isEdit = computed(() =>
  Boolean(
    original.value.id ||
    original.value.version ||
    (props.pageKey === 'paymentconfigs' && original.value.method_id)
  )
)
const plugin = computed(() => options.value.plugins?.find(x => x.code === form.value.plugin_code))
const scopedBody = () => (page.value.scoped ? { merchant_id: merchantId.value } : {})
const filtered = computed(() =>
  rows.value.filter(r => JSON.stringify(r).toLowerCase().includes(search.value.toLowerCase()))
)
const allowed = (key: string) => has(props.identity, pages[key].permission)
let loadGeneration = 0
async function load() {
  const generation = ++loadGeneration
  if (page.value.scoped && !merchantId.value) {
    rows.value = []
    loading.value = false
    return
  }
  loading.value = true
  error.value = ''
  rows.value = []
  try {
    const result = await api<Row[]>(page.value.list, scopedBody())
    if (generation === loadGeneration) rows.value = result
  } catch (e) {
    if (generation === loadGeneration) {
      error.value = String((e as Error).message)
      rows.value = []
    }
  } finally {
    if (generation === loadGeneration) loading.value = false
  }
}
async function loadOptions() {
  const needed = new Set<string>(page.value.fields.map(f => f.source ?? '').filter(Boolean))
  if (['channels', 'groups', 'authorizations'].includes(props.pageKey)) {
    needed.add('channels')
    needed.add('plugins')
  }
  if (page.value.scoped) needed.add('merchants')
  for (const k of needed) {
    if (k === 'permissions' || !pages[k] || !allowed(k)) continue
    try {
      options.value[k] = k === props.pageKey ? rows.value : await api<Row[]>(pages[k].list)
    } catch (e) {
      error.value = String((e as Error).message)
    }
  }
}
async function refresh() {
  await load()
  await loadOptions()
}
onMounted(refresh)
function opts(f: Field) {
  if (f.options) return f.options
  if (f.source === 'permissions') return permissions.map(p => ({ label: p, value: p }))
  let list = options.value[f.source ?? ''] ?? []
  if (f.source === 'plugins')
    list = list.filter(p => {
      const m = options.value.methods?.find(x => x.id === form.value.method_id)
      return !m || m.code === p.method
    })
  if (f.source === 'groups') list = list.filter(g => g.method_id === form.value.method_id)
  return list.map(x => ({
    label: String(x.name ?? x.username ?? x.code ?? x.id),
    value: f.source === 'plugins' ? x.code : x.id
  }))
}
const channelOpts = computed(() =>
  (options.value.channels ?? [])
    .filter(c => c.method_id === form.value.method_id)
    .map(c => ({ label: c.name, value: c.id }))
)
const clone = (r: Row): Row => JSON.parse(JSON.stringify(r))
function maskKey(value: unknown) {
  const s = String(value ?? '')
  return s.length > 12 ? s.slice(0, 7) + '••••' + s.slice(-4) : '••••'
}
function showDetail(row: Row) {
  detailRow.value = clone(row)
  if (props.pageKey === 'credentials') {
    detailRow.value.api_key = maskKey(row.api_key)
    delete detailRow.value.secret
    delete detailRow.value.api_secret
  }
  detail.value = true
}
function edit(row?: Row) {
  if (busy.value) return
  if (props.pageKey === 'merchants' && row?.id) {
    emit('navigate', 'merchant-edit-' + row.id)
    return
  }
  if (props.pageKey === 'channels' && !row) {
    emit('navigate', 'channel-new')
    return
  }
  original.value = clone(row ?? {})
  form.value = clone(row ?? page.value.defaults)
  if (page.value.scoped) form.value.merchant_id = merchantId.value
  if (props.pageKey === 'admins') form.value.password = ''
  if (props.pageKey === 'configs') configText.value = JSON.stringify(row?.value, null, 2)
  formError.value = ''
  replaceConfig.value = false
  pluginConfig.value = {}
  limitValue.value = null
  formKey.value++
  if (page.value.drawer) drawer.value = true
  else editing.value = true
}
function closeEdit() {
  editing.value = false
  drawer.value = false
  pluginConfig.value = {}
  form.value = {}
  original.value = {}
}
function addMember() {
  form.value.members ??= []
  form.value.members.push({
    channel_id: null,
    weight: 1,
    sort_order: form.value.members.length + 1
  })
}
function payload(): Row {
  if (props.pageKey === 'configs') {
    return { key: form.value.key, value: JSON.parse(configText.value), version: form.value.version }
  }
  const out: Row = {}
  if ('id' in page.value.defaults) out.id = form.value.id ?? 0
  for (const f of page.value.fields) {
    out[f.key] = form.value[f.key]
  }
  if (page.value.scoped) out.merchant_id = merchantId.value
  if (isLimit.value) {
    if (!limitValue.value) throw new Error('请检查交易限制')
    out.trade_limit = limitValue.value
    out.version = form.value.version ?? 0
  }
  if (props.pageKey === 'channels') {
    out.configured = form.value.configured ?? false
    if (replaceConfig.value) out.plugin_config = pluginConfig.value
  }
  if (props.pageKey === 'groups') {
    validateGroup(form.value as GroupDraft, (options.value.channels ?? []) as { id: number; method_id: number }[])
    out.name = form.value.name.trim()
    out.members = form.value.members
    out.fixed_channel_id = form.value.strategy === 'FIXED' ? form.value.fixed_channel_id : null
  }
  return out
}
async function save() {
  if (busy.value || !page.value.save || !canWrite.value) return
  busy.value = true
  formError.value = ''
  try {
    await api(page.value.save, payload())
    feedback.success('已保存')
    closeEdit()
    confirmation.value = false
    await refresh()
  } catch (e) {
    formError.value = (e as Error).message
    confirmation.value = false
  } finally {
    busy.value = false
  }
}
let pendingConfirm: (() => Promise<void>) | null = null
function confirm(msg: string, fn: () => Promise<void>) {
  confirmText.value = msg
  pendingConfirm = fn
  confirmation.value = true
}
function requestSave() {
  if (isEdit.value && original.value.status === 1 && form.value.status === 0) {
    confirm('确认停用？现有记录将保留。', save)
    return
  }
  if (props.pageKey === 'configs') {
    try {
      JSON.parse(configText.value)
      confirm('确认保存系统配置？后端将校验版本与配置内容。', save)
    } catch {
      formError.value = '配置值必须是合法 JSON'
    }
    return
  }
  void save()
}
async function credentialCreate() {
  if (!merchantId.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    issued.value = await api<Row>('credential.create', { merchant_id: merchantId.value })
    secretModal.value = true
    await load()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function revoke(row: Row) {
  busy.value = true
  try {
    await api('credential.revoke', { merchant_id: merchantId.value, id: row.id })
    feedback.success('凭证已停用')
    await load()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
    confirmation.value = false
  }
}
async function showQuota(row: Row) {
  try {
    quota.value = await api<Row>('quota.get', {
      channel_id: row.channel_id ?? row.id,
      merchant_id: props.pageKey === 'authorizations' ? merchantId.value : 0
    })
    quotaModal.value = true
  } catch (e) {
    error.value = (e as Error).message
  }
}
const canEditRow = (r: Row) =>
  canWrite.value &&
  !!page.value.save &&
  !r.root &&
  (props.pageKey !== 'configs' || mutableConfigs.includes(r.key))
function cell(r: Row, k: string) {
  if (k === 'api_key') return maskKey(r[k])
  if (k === 'status')
    return typeof r[k] === 'string'
      ? h(
          NTag,
          {
            type:
              r[k] === 'SUCCESS'
                ? 'success'
                : r[k] === 'UNKNOWN'
                  ? 'warning'
                  : r[k] === 'FAILED'
                    ? 'error'
                    : 'default',
            size: 'small'
          },
          () => r[k]
        )
      : h(NTag, { type: r[k] === 1 ? 'success' : 'default', size: 'small' }, () =>
          r[k] === 1 ? '启用' : '停用'
        )
  if (k === 'implemented')
    return h(NTag, { type: r[k] ? 'success' : 'warning', size: 'small' }, () =>
      r[k] ? '可用' : '待开发'
    )
  if (k === 'configured' || k === 'root') return r[k] ? '是' : '否'
  const v = r[k]
  return v == null ? '—' : typeof v === 'object' ? JSON.stringify(v) : String(v)
}
const columns = computed<DataTableColumns<Row>>(() => [
  ...page.value.columns.map(c => ({
    title: c.label,
    key: c.key,
    ellipsis: { tooltip: true },
    render: (r: Row) => cell(r, c.key)
  })),
  {
    title: '操作',
    key: 'actions',
    width: 220,
    render: (r: Row) =>
      h(NSpace, { size: 6 }, () => [
        h(
          NButton,
          {
            text: true,
            type: 'primary',
            size: 'small',
            onClick: () =>
              props.pageKey === 'merchants'
                ? emit('navigate', 'merchant-edit-' + r.id)
                : showDetail(r)
          },
          () => '详情'
        ),
        ...(canEditRow(r)
          ? [
              h(
                NButton,
                { text: true, type: 'primary', size: 'small', onClick: () => edit(r) },
                () => '编辑'
              )
            ]
          : []),
        ...(isLimit.value
          ? [
              h(NButton, { text: true, size: 'small', onClick: () => showQuota(r) }, () => '额度'),
              h(
                NButton,
                {
                  text: true,
                  size: 'small',
                  onClick: () => {
                    const id = Number(r.channel_id ?? r.id),
                      mid = props.pageKey === 'authorizations' ? Number(merchantId.value) : 0
                    if (id > 0 && (props.pageKey !== 'authorizations' || mid > 0))
                      statsSelection.value = { channelId: id, merchantId: mid }
                  }
                },
                () => '统计'
              )
            ]
          : []),
        ...(props.pageKey === 'credentials' && r.status === 1 && canWrite.value
          ? [
              h(
                NButton,
                {
                  text: true,
                  type: 'error',
                  size: 'small',
                  onClick: () =>
                    confirm('确认停用 API Key？此操作会阻止该凭证后续使用。', () => revoke(r))
                },
                () => '停用'
              )
            ]
          : [])
      ])
  }
])
function fieldDisabled(f: Field) {
  return !!f.immutable && isEdit.value
}
function changeMerchant(v: number | null) {
  merchantId.value = v
  void load()
}
function clearSecret() {
  secretModal.value = false
  issued.value = {}
}
useOperationError(error)
</script>
<template>
  <n-card :title="page.title" class="management-card">
    <p class="muted">{{ page.desc }}</p>

    <n-space align="center" style="margin: 16px 0">
      <template v-if="page.scoped && !initialMerchantId">
        <n-select
          :value="merchantId"
          :options="(options.merchants ?? []).map(m => ({ label: m.name + ' · ' + m.code + ' · #' + m.id, value: m.id }))"
          placeholder="选择商户"
          filterable
          clearable
          style="width: 240px"
          @update:value="changeMerchant"
        />
      </template>
      <n-input v-model:value="search" clearable placeholder="搜索当前列表" style="width: 220px" />
      <n-button @click="refresh" :loading="loading">刷新</n-button>
      <n-button
        v-if="canWrite && page.save && pageKey !== 'configs'"
        type="primary"
        :disabled="page.scoped && !merchantId"
        @click="edit()"
        >新增</n-button
      >
      <n-button
        v-if="pageKey === 'credentials' && canWrite"
        type="primary"
        :disabled="!merchantId"
        :loading="busy"
        @click="credentialCreate"
        >创建 API Key</n-button
      >
    </n-space>
    <n-data-table
      :columns="columns"
      :data="filtered"
      :loading="loading"
      :pagination="{ pageSize: 15 }"
      :scroll-x="760"
    />
    <n-text depth="3" style="font-size: 12px"
      >当前列表最多加载 500 条；搜索和分页为本地操作。</n-text
    >
  </n-card>
  <!-- Reuse one editor body through the dedicated drawer/modal below. -->
  <n-modal
    v-model:show="editing"
    preset="card"
    :title="isEdit ? '编辑 · ' + page.title : '新增 · ' + page.title"
    style="width: min(600px, 94vw)"
    :mask-closable="false"
    @after-leave="closeEdit"
  >
    <n-alert v-if="formError" type="error">{{ formError }}</n-alert>
    <n-form label-placement="top">
      <n-form-item v-if="pageKey === 'configs'" label="配置值（JSON）"
        ><n-input v-model:value="configText" type="textarea"
      /></n-form-item>
      <n-form-item v-for="f in page.fields" :key="f.key" :label="f.label">
        <n-switch
          v-if="f.type === 'status'"
          :value="form[f.key] === 1"
          @update:value="v => (form[f.key] = v ? 1 : 0)"
        />
        <n-select
          v-else-if="f.type === 'select' || f.type === 'multi'"
          v-model:value="form[f.key]"
          :options="opts(f)"
          :multiple="f.type === 'multi'"
          :disabled="fieldDisabled(f)"
          filterable
        />
        <n-input-number
          v-else-if="f.type === 'number'"
          v-model:value="form[f.key]"
          :min="f.min"
          :max="f.max"
          :precision="0"
          style="width: 100%"
        />
        <n-input
          v-else
          v-model:value="form[f.key]"
          :type="f.type === 'password' ? 'password' : 'text'"
          :disabled="fieldDisabled(f)"
        />
      </n-form-item>
    </n-form>
    <template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="closeEdit">取消</n-button
        ><n-button type="primary" :loading="busy" @click="requestSave">保存</n-button></n-space
      ></template
    >
  </n-modal>
  <n-drawer
    v-model:show="drawer"
    :width="Math.min(780, viewportWidth())"
    :mask-closable="false"
    @after-leave="closeEdit"
  >
    <n-drawer-content :title="(isEdit ? '编辑' : '新增') + ' · ' + page.title" closable>
      <n-alert v-if="formError" type="error">{{ formError }}</n-alert>
      <n-tabs type="line" animated>
        <n-tab-pane name="base" tab="基本信息" display-directive="show">
          <n-form label-placement="top">
            <n-form-item v-for="f in page.fields" :key="f.key" :label="f.label">
              <n-switch
                v-if="f.type === 'status'"
                :value="form[f.key] === 1"
                @update:value="v => (form[f.key] = v ? 1 : 0)"
              />
              <n-select
                v-else-if="f.type === 'select'"
                v-model:value="form[f.key]"
                :options="opts(f)"
                :disabled="fieldDisabled(f)"
                filterable
              />
              <n-input v-else v-model:value="form[f.key]" :disabled="fieldDisabled(f)" />
            </n-form-item>
          </n-form>
        </n-tab-pane>
        <n-tab-pane
          v-if="pageKey === 'channels'"
          name="plugin"
          tab="插件配置"
          display-directive="show"
        >
          <n-alert type="info"
            >插件参数加密存储；不回显旧参数。替换时完整录入。适配器未实现时通道不可启用。</n-alert
          >
          <n-space align="center" style="margin: 16px 0"
            ><n-switch v-model:value="replaceConfig" />替换插件参数</n-space
          >
          <n-form v-if="replaceConfig" label-placement="top"
            ><n-form-item v-for="f in plugin?.fields ?? []" :key="f.key" :label="f.label"
              ><n-input
                v-model:value="pluginConfig[f.key]"
                :type="f.secret ? 'password' : 'text'" /></n-form-item
          ></n-form>
        </n-tab-pane>
        <n-tab-pane v-if="isLimit" name="limit" tab="交易限制" display-directive="show">
          <TradeLimitForm
            :key="formKey"
            :merchant="pageKey === 'authorizations'"
            :initial="form.trade_limit"
            @change="v => (limitValue = v)"
          />
        </n-tab-pane>
        <n-tab-pane
          v-if="pageKey === 'groups'"
          name="members"
          tab="通道成员"
          display-directive="show"
        >
          <n-alert type="info" style="margin-bottom: 16px">
            分组至少需要一个通道成员，停用状态也需配置。成员必须属于所选支付方式；权重随机按成员权重分配。
          </n-alert>
          <n-space
            v-for="(m, i) in form.members ?? []"
            :key="i"
            align="center"
            style="margin-bottom: 12px"
          >
            <n-select
              v-model:value="m.channel_id"
              :options="channelOpts"
              placeholder="选择通道"
              style="width: 220px"
            />
            <n-input-number
              v-model:value="m.weight"
              :min="1"
              :max="1000000"
              :precision="0"
              placeholder="权重"
              style="width: 105px"
            />
            <n-input-number
              v-model:value="m.sort_order"
              :precision="0"
              placeholder="排序"
              style="width: 105px"
            />
            <n-button quaternary type="error" @click="form.members.splice(i, 1)">移除</n-button>
          </n-space>
          <n-button dashed @click="addMember">添加通道</n-button>
          <n-form-item
            v-if="form.strategy === 'FIXED'"
            label="指定固定通道"
            style="margin-top: 16px"
            ><n-select
              v-model:value="form.fixed_channel_id"
              :options="
                channelOpts.filter(c => form.members?.some((m: Row) => m.channel_id === c.value))
              "
          /></n-form-item>
        </n-tab-pane>
      </n-tabs>
      <template #footer
        ><n-space justify="end"
          ><n-button :disabled="busy" @click="closeEdit">取消</n-button
          ><n-button
            type="primary"
            :disabled="isLimit && !limitValue"
            :loading="busy"
            @click="requestSave"
            >保存配置</n-button
          ></n-space
        ></template
      >
    </n-drawer-content>
  </n-drawer>
  <n-drawer v-model:show="detail" :width="Math.min(600, viewportWidth())"
    ><n-drawer-content
      :title="pageKey === 'groups' ? '通道组配置预览' : page.title + ' · 详情'"
      closable
      ><section class="detail-summary">
        <h3>基本信息</h3>
        <dl class="detail-grid">
          <template v-for="col in page.columns" :key="col.key"
            ><dt>{{ col.label }}</dt>
            <dd>
              {{
                col.key === 'status'
                  ? detailRow[col.key] === 1
                    ? '启用'
                    : '停用'
                  : col.key === 'api_key'
                    ? detailRow.api_key
                    : typeof detailRow[col.key] === 'object'
                      ? JSON.stringify(detailRow[col.key])
                      : (detailRow[col.key] ?? '—')
              }}
            </dd></template
          >
        </dl>
      </section>
      <template v-if="pageKey === 'groups'"
        ><n-alert type="info" class="page-notice"
          >仅预览已保存配置，未评估商户授权、额度、时间窗或频率，不调用路由选择、不推进轮询游标、不预占额度。权重比例仅为静态配置比例。</n-alert
        >
        <section class="detail-summary">
          <h3>成员排序与权重</h3>
          <div class="preview-table-wrap">
            <table class="preview-table">
              <thead>
                <tr>
                  <th>排序</th>
                  <th>通道</th>
                  <th>权重</th>
                  <th>配置占比</th>
                  <th>固定</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="m in groupPreview" :key="m.channel_id">
                  <td>{{ m.sort_order }}</td>
                  <td>{{ m.channelName }}</td>
                  <td>{{ m.weight }}</td>
                  <td>{{ detailRow.strategy === 'WEIGHTED_RANDOM' ? m.share : '—' }}</td>
                  <td>{{ detailRow.fixed_channel_id === m.channel_id ? '是' : '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <n-empty v-if="!groupPreview.length" description="无成员" />
        </section>
        <RoutePreview
          v-if="detail"
          :key="detailRow.id"
          :group="detailRow"
          :method-code="
            options.methods?.find(m => m.id === detailRow.method_id)?.code ?? ''
          " /></template
      ><template v-else
        ><template v-if="pageKey === 'plugins'"
          ><section class="detail-summary">
            <h3>编译内置 Schema</h3>
            <div class="preview-table-wrap">
              <table class="preview-table">
                <thead>
                  <tr>
                    <th>字段标识</th>
                    <th>名称</th>
                    <th>敏感参数</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="f in detailRow.fields ?? []" :key="f.key">
                    <td>{{ f.key }}</td>
                    <td>{{ f.label }}</td>
                    <td>{{ f.secret ? '是' : '否' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <n-empty v-if="!(detailRow.fields ?? []).length" description="暂无字段" />
          </section>
          <section class="detail-summary">
            <h3>动态表单预览</h3>
            <n-alert type="info" class="page-notice"
              >根据已编译字段生成，仅预览；不保存参数、不调用通道。</n-alert
            ><n-form label-placement="top"
              ><n-form-item
                v-for="f in detailRow.fields ?? []"
                :key="f.key"
                :label="f.label"
                required
                ><n-input
                  :type="f.secret ? 'password' : 'text'"
                  :placeholder="f.secret ? '敏感参数（仅示意）' : '请输入 ' + f.label"
                  disabled /></n-form-item
            ></n-form>
          </section>
          <PluginConnection
            v-if="detail && has(identity, 'channel:write')"
            :plugin-code="detailRow.code"
        /></template>
        <h3 v-else>服务端返回字段</h3>
        <pre v-if="pageKey !== 'plugins'" class="detail">{{
          JSON.stringify(detailRow, null, 2)
        }}</pre>
      </template></n-drawer-content
    ></n-drawer
  >
  <n-modal
    v-model:show="confirmation"
    preset="card"
    title="操作确认"
    style="width: min(420px, 94vw)"
    :mask-closable="false"
  >
    <n-alert type="warning" class="page-notice">{{ confirmText }}</n-alert
    ><template v-if="pageKey === 'configs'"
      ><dl class="detail-grid">
        <dt>配置键</dt>
        <dd>{{ form.key }}</dd>
        <dt>当前版本</dt>
        <dd>{{ original.version }}</dd>
        <dt>原值</dt>
        <dd>
          <pre class="detail">{{ JSON.stringify(original.value, null, 2) }}</pre>
        </dd>
        <dt>拟保存值</dt>
        <dd>
          <pre class="detail">{{ configText }}</pre>
        </dd>
      </dl></template
    >
    <template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="confirmation = false">取消</n-button
        ><n-button type="primary" :loading="busy" @click="pendingConfirm?.()"
          >确认</n-button
        ></n-space
      ></template
    >
  </n-modal>
  <n-modal
    :show="secretModal"
    preset="card"
    title="API 凭证已生成"
    style="width: min(620px, 94vw)"
    :mask-closable="false"
    :closable="false"
  >
    <n-alert type="warning"
      >Secret 仅显示一次，请安全保存。不要发送到群聊、日志或代码仓库。</n-alert
    >
    <n-form-item label="API Key"><n-input :value="issued.api_key" readonly /></n-form-item
    ><n-form-item label="API Secret"><n-input :value="issued.api_secret" readonly /></n-form-item>
    <template #footer
      ><n-button type="primary" @click="clearSecret">已安全保存，关闭</n-button></template
    >
  </n-modal>
  <ChannelStatsDrawer
    v-if="statsSelection"
    :channel-id="statsSelection.channelId"
    :merchant-id="statsSelection.merchantId"
    @close="statsSelection = null"
  />
  <n-modal
    v-model:show="quotaModal"
    preset="card"
    title="实时双层日额度"
    style="width: min(620px, 94vw)"
  >
    <p>业务日期：{{ quota.business_date }}</p>
    <n-card
      v-for="(scope, index) in [quota.platform, quota.merchant].filter(Boolean)"
      :key="index"
      :title="index === 0 ? '平台通道' : '商户通道'"
      style="margin-bottom: 12px"
    >
      <p>日限额：{{ scope.daily_enabled ? '¥' + (scope.limit / 100).toFixed(2) : '不限额' }}</p>
      <p>成功金额：¥{{ (scope.success_amount / 100).toFixed(2) }}</p>
      <p>在途预占：¥{{ (scope.pending_amount / 100).toFixed(2) }}</p>
      <p>
        剩余额度：{{
          scope.remaining === null ? '不限额' : '¥' + (scope.remaining / 100).toFixed(2)
        }}
      </p>
    </n-card>
  </n-modal>
</template>
<style scoped>
.muted {
  color: #71817a;
}
.detail {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  background: #f4f7f5;
  padding: 16px;
  border-radius: 8px;
}
.management-card {
  margin-top: 16px;
}
</style>
