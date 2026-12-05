<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { computed, onMounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NModal,
  NSpace,
  type DataTableColumns
} from 'naive-ui'
import { api } from '../api'
import TradeAudit from './TradeAudit.vue'
import { statusLabel, type Row } from '../shared/operations'
const feedback = useOperationMessages()
const props = defineProps<{ eventKey: string; canManage?: boolean; canQuery?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const item = ref<Row | null>(null),
  action = ref(''),
  reason = ref(''),
  request = ref(''),
  busy = ref(false),
  error = ref('')
const actions = computed(() => {
  switch (item.value?.state) {
    case 'OPEN':
      return [{ code: 'claim', name: '认领' }]
    case 'INVESTIGATING':
      return [
        { code: 'note', name: '调查记录' },
        { code: 'escalate', name: '提交复核' }
      ]
    case 'ESCALATED':
      return [
        { code: 'review', name: '独立复核' },
        { code: 'claim', name: '重新认领' }
      ]
    case 'REVIEWED':
      return [{ code: 'reopen', name: '重新打开' }]
    default:
      return []
  }
})
const columns: DataTableColumns<Row> = [
  { title: '操作人', key: 'actor_id' },
  { title: '动作', key: 'action' },
  { title: '说明', key: 'reason', minWidth: 160 },
  { title: '新状态', key: 'to_state',render:r=>statusLabel(r.to_state) },
  { title: '时间', key: 'created_at', minWidth: 180 }
]
async function load() {
  try {
    item.value = await api<Row>('exception.get', { event_key: props.eventKey })
  } catch (e) {
    error.value = (e as Error).message
  }
}
function begin(a: string) {
  action.value = a
  reason.value = ''
  request.value = crypto.randomUUID().replaceAll('-', '')
  error.value = ''
}
async function submit() {
  if (!item.value || busy.value || !reason.value.trim()) return
  busy.value = true
  error.value = ''
  try {
    await api('exception.process', {
      event_key: props.eventKey,
      version: item.value.version,
      request_key: request.value,
      action: action.value,
      reason: reason.value.trim()
    })
    action.value = ''
    await load()
    feedback.success('异常处理记录已保存')
    emit('changed')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
onMounted(load)
</script>
<template>
  <section class="detail-summary">
    <h3>异常调查与复核</h3>
    <n-alert type="info"
      >独立调查流程仅记录人员、状态与理由，不代表资金问题已解决。资金纠正须经可信退款、对账、调账或冲正流程；不得人工写入支付成功。</n-alert
    ><n-alert v-if="error" type="error">{{ error }}</n-alert
    ><template v-if="item"
      ><p>
        状态 {{ statusLabel(item.state) }} · 处理人 {{ item.assignee || '未认领' }} · 版本 {{ item.version }}
      </p>
      <n-space v-if="canManage"
        ><n-button v-for="a in actions" :key="a.code" @click="begin(a.code)">{{ a.name }}</n-button
        ><n-button @click="load">刷新</n-button></n-space
      ><n-data-table
        :data="item.events"
        :columns="columns"
        :pagination="{ pageSize: 10 }"
        size="small" /><TradeAudit
        :key="item.pay_no"
        kind="payment"
        :reference="item.pay_no"
        :payment-status="item.payment_status"
        :can-query="canQuery"
    /></template>
  </section>
  <n-modal class="secondary-dialog"
    :show="!!action"
    preset="card"
    title="确认异常处置"
    style="width: min(480px, 94vw)"
    :closable="false"
    :mask-closable="false"
    ><div class="secondary-summary"><dl><dt>异常事件</dt><dd>{{ eventKey }}</dd><dt>支付单号</dt><dd>{{ item?.pay_no }}</dd><dt>当前状态</dt><dd>{{ statusLabel(item?.state) }}</dd><dt>本次操作</dt><dd>{{ actions.find(a=>a.code===action)?.name }}</dd></dl></div><section class="secondary-section"><h3>实际情况与处理依据</h3><n-input
      v-model:value="reason"
      type="textarea"
      :maxlength="512"
      placeholder="调查依据、处理记录或后续责任"
      :disabled="busy"
    /></section><n-alert v-if="error" type="error">{{ error }}</n-alert
    ><template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="action = ''">取消</n-button
        ><n-button type="primary" :loading="busy" :disabled="!reason.trim()" @click="submit"
          >确认</n-button
        ></n-space
      ></template
    ></n-modal
  >
</template>
