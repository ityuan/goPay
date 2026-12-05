<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NInput, NModal, NSpace } from 'naive-ui'
import { api, has, type Identity } from '../api'
const props = defineProps<{ identity: Identity }>()
const emit = defineEmits<{ changed: [] }>()
type Mode = 'import' | 'reconcile'
const mode = ref<Mode>('import'),
  batch = ref(''),
  source = ref(''),
  channel = ref(''),
  date = ref(''),
  content = ref(''),
  error = ref(''),
  result = ref<unknown>(null),
  busy = ref(false),
  show = ref(false),
  confirm = ref(false)
const prepared = ref<{ action: string; body: Record<string, unknown> } | null>(null)
let disposed = false,
  fileGeneration = 0
const canImport = computed(() => has(props.identity, 'ledger:settlement:write')),
  canReconcile = computed(() => has(props.identity, 'ledger:reconcile:run'))
const enabled = computed(() => (mode.value === 'import' ? canImport.value : canReconcile.value))
const code = /^[A-Za-z0-9_-]{1,64}$/
function open(value: Mode) {
  if (busy.value) return
  fileGeneration++
  mode.value = value
  content.value = ''
  error.value = ''
  result.value = null
  prepared.value = null
  batch.value = ''
  source.value = ''
  channel.value = ''
  date.value = ''
  confirm.value = false
  show.value = true
}
async function readFile(event: Event) {
  const el = event.target as HTMLInputElement
  const file = el.files?.[0]
  if (!file) return
  const id = ++fileGeneration
  try {
    if (file.size > 240 * 1024) throw Error('文件超过管理网关请求限制，请使用符合限制的完整账单。')
    const body = await file.text()
    if (!disposed && id === fileGeneration && show.value && !confirm.value) {
      content.value = body
      error.value = ''
    }
  } catch (e) {
    if (!disposed && id === fileGeneration && show.value) error.value = (e as Error).message
  } finally {
    el.value = ''
  }
}
function prepare() {
  if (!enabled.value || busy.value) return
  fileGeneration++
  error.value = ''
  try {
    if (!code.test(batch.value.trim())) throw Error('请输入有效批次编号')
    if (
      !/^\d+$/.test(channel.value) ||
      !Number.isSafeInteger(Number(channel.value)) ||
      Number(channel.value) < (mode.value === 'import' ? 1 : 0)
    )
      throw Error('请输入有效通道 ID')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(date.value) || !Number.isFinite(Date.parse(date.value)))
      throw Error('请选择账单日期')
    const statement_date = date.value + 'T00:00:00Z'
    let body: Record<string, unknown>, action: string
    if (mode.value === 'import') {
      if (!content.value.trim()) throw Error('请选择或粘贴标准 CSV')
      action = 'ledger.settlement.import-csv'
      body = {
        batch_no: batch.value.trim(),
        channel_id: Number(channel.value),
        currency: 'CNY',
        statement_date,
        csv_content: content.value
      }
    } else {
      if (!code.test(source.value.trim())) throw Error('请输入有效账单来源编码')
      const lines: unknown = JSON.parse(content.value)
      if (!Array.isArray(lines) || !lines.length) throw Error('请输入非空的标准化 JSON 明细数组')
      for (const line of lines) {
        if (
          !line ||
          typeof line !== 'object' ||
          !['PAYMENT', 'REFUND', 'PAYOUT'].includes(line.event_type) ||
          typeof line.external_ref !== 'string' ||
          !Number.isSafeInteger(line.amount) ||
          line.amount <= 0 ||
          line.currency !== 'CNY'
        )
          throw Error('明细格式、金额或币种无效')
      }
      action = 'ledger.reconcile.run'
      body = {
        run_no: batch.value.trim(),
        source: source.value.trim(),
        channel_id: Number(channel.value),
        statement_date,
        lines
      }
    }
    if (new TextEncoder().encode(JSON.stringify(body)).length > 250 * 1024)
      throw Error('请求超过管理网关安全限制（250 KiB）')
    prepared.value = { action, body }
    confirm.value = true
  } catch (e) {
    error.value = (e as Error).message
  }
}
async function submit() {
  if (!prepared.value || busy.value || !enabled.value) return
  busy.value = true
  error.value = ''
  try {
    const response = await api(prepared.value.action, prepared.value.body)
    if (!disposed) {
      result.value = response
      confirm.value = false
      show.value = false
      prepared.value = null
      content.value = ''
      emit('changed')
    }
  } catch (e) {
    if (!disposed) {
      error.value = (e as Error).message
      confirm.value = false
    }
  } finally {
    busy.value = false
  }
}
onUnmounted(() => {
  disposed = true
  content.value = ''
  prepared.value = null
})
</script>
<template>
  <section v-if="canImport || canReconcile" class="surface-card">
    <div class="section-head">
      <div>
        <h3>标准化账单管理</h3>
        <p class="muted">只接受 GoPay 标准格式；不发起银行转账或资金过账。</p>
      </div>
      <n-space
        ><n-button v-if="canImport" type="primary" @click="open('import')">导入账单</n-button
        ><n-button v-if="canReconcile" type="primary" @click="open('reconcile')"
          >运行对账</n-button
        ></n-space
      >
    </div>
    <template v-if="result !== null"
      ><h4>服务端处理结果</h4>
      <pre class="response-pre">{{ JSON.stringify(result, null, 2) }}</pre>
    </template>
  </section>
  <n-modal
    :show="show"
    preset="card"
    :title="mode === 'import' ? '导入标准 CSV 账单' : '运行标准化账单对账'"
    style="width: min(660px, 94vw)"
    :mask-closable="false"
    :closable="false"
    ><form @submit.prevent="prepare">
      <div class="filterbar">
        <div class="filter-field">
          <label for="statement-batch">批次编号 *</label
          ><input id="statement-batch" v-model="batch" required :disabled="busy || confirm" />
        </div>
        <div class="filter-field">
          <label for="statement-channel">通道 ID *</label
          ><input
            id="statement-channel"
            v-model="channel"
            type="number"
            :min="mode === 'import' ? 1 : 0"
            required
            :disabled="busy || confirm"
          />
        </div>
        <div class="filter-field">
          <label for="statement-date">账单日期（UTC） *</label
          ><input
            id="statement-date"
            v-model="date"
            type="date"
            required
            :disabled="busy || confirm"
          />
        </div>
        <div v-if="mode === 'reconcile'" class="filter-field">
          <label for="statement-source">账单来源 *</label
          ><input id="statement-source" v-model="source" required :disabled="busy || confirm" />
        </div>
      </div>
      <n-alert type="info" class="page-notice"
        ><template v-if="mode === 'import'"
          >CSV
          表头：transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency。</template
        ><template v-else
          >JSON 数组字段：event_type、external_ref、pay_no、amount、currency。</template
        >
        金额单位为分，币种 CNY。服务端最终校验。</n-alert
      ><label class="upload-zone"
        ><strong>点击选择标准账单文件</strong><span>也可以在下方粘贴内容</span
        ><input
          type="file"
          :accept="mode === 'import' ? '.csv,text/csv' : '.json,application/json'"
          :disabled="busy || confirm"
          @change="readFile" /></label
      ><n-input
        v-model:value="content"
        type="textarea"
        :autosize="{ minRows: 5, maxRows: 10 }"
        :disabled="busy || confirm"
        placeholder="标准账单内容"
        style="margin: 12px 0"
      /><n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert
      ><n-alert v-if="confirm" type="warning" class="page-notice"
        >请核对批次编号、来源及账单金额。重复提交须使用原批次编号及完全相同内容。</n-alert
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="confirm ? (confirm = false) : (show = false)"
          >取消</n-button
        ><n-button v-if="confirm" type="primary" :loading="busy" @click="submit">确认提交</n-button
        ><n-button v-else type="primary" attr-type="submit">校验并确认</n-button></n-space
      >
    </form></n-modal
  >
</template>
