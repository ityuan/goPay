<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { NButton, NEmpty, NModal, NSpace, NTabPane, NTabs, NTag } from 'naive-ui'
import { cell, money, statusLabel, statusType, type Loader, type Row } from './operations'
import CopyButton from './CopyButton.vue'
import PaymentOrderDetail from './PaymentOrderDetail.vue'
import { useOperationMessages } from './operationMessages'
const props = defineProps<{ value: Row; load: Loader; admin?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const message = useOperationMessages()
const tab = ref('info'), linked = ref<Row | null>(null), loading = ref(false), loadError = ref(''), orderOpen = ref(false)
let generation = 0, disposed = false
const refund = computed(() => props.value)
const bizNo = computed(() => refund.value.biz_no || refund.value.order_no)
const formatTime = (value: unknown) => value ? new Date(String(value)).toLocaleString('zh-CN', { hour12: false }) : '未记录'
const methodName = computed(() => ({ alipay: '支付宝', wechat: '微信支付', cashier: '收银台' } as Record<string,string>)[refund.value.payment_method] ?? '未记录')
const stateLabel = computed(() => ({ SUCCESS:'退款成功', CREATED:'待退款', PROCESSING:'退款处理中', UNKNOWN:'退款结果待确认', PROVIDER_SUCCESS:'上游成功待入账', FAILED:'退款失败' } as Record<string,string>)[refund.value.status] ?? statusLabel(refund.value.status))
const fields = computed(() => [
  { label:'退款单号', value:refund.value.refund_no, copy:true },
  { label:'原支付订单号', value:refund.value.pay_no || refund.value.payment_no, copy:true },
  { label:'商户退款单号', value:refund.value.merchant_refund_no, copy:true },
  { label:'退款金额', value:money(refund.value.amount), amount:true },
  { label:'退款状态', value:stateLabel.value, status:true },
  { label:'退款原因', value:refund.value.reason },
  { label:'退款备注', value:'未记录' },
  { label:'操作人', value:'未记录' },
  { label:'申请时间', value:formatTime(refund.value.created_at) },
  { label:'退款完成时间', value:refund.value.status === 'SUCCESS' ? formatTime(refund.value.success_at) : '未完成' },
  { label:'渠道退款号', value:refund.value.provider_refund_no, copy:true }
])
// These are persisted facts, not inferred timestamps for unrecorded intermediate stages.
const flow = computed(() => [
  { text:'发起退款', at:refund.value.created_at, note:'退款申请已记录' },
  ...(refund.value.status === 'PROVIDER_SUCCESS' ? [{text:'上游退款成功',at:refund.value.success_at,note:'上游已确认，等待账务确认'}] : []),
  ...(refund.value.status === 'SUCCESS' ? [{text:'退款成功',at:refund.value.success_at,note:'已完成退款确认'}] : []),
  ...(refund.value.status === 'FAILED' ? [{text:'退款失败',at:null,note:'具体处理时间未记录'}] : [])
])
async function loadOrder() {
  if (loading.value || linked.value) return
  const id = ++generation
  loading.value = true
  loadError.value = ''
  try {
    const result = await props.load(props.admin ? 'payment-order.get' : '/open/v1/payment-order', { biz_no: bizNo.value })
    if (!disposed && id === generation) linked.value = result as Row
  } catch (e) {
    if (!disposed && id === generation) { loadError.value = (e as Error).message; message.error(loadError.value) }
  } finally { if (!disposed && id === generation) loading.value = false }
}
async function openOrder() { orderOpen.value = true; await loadOrder() }
watch(tab, value => { if (value === 'order') void loadOrder() })
onUnmounted(() => { disposed = true; generation++ })
</script>
<template>
  <section class="refund-detail">
    <header class="refund-banner">
      <n-tag :type="statusType(refund.status)" :bordered="false">
        <svg v-if="refund.status === 'SUCCESS'" width="14" height="14" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path fill-rule="evenodd" d="M10 1a9 9 0 1 0 0 18 9 9 0 0 0 0-18Zm4.2 6.1a.8.8 0 0 1 0 1.1l-4.7 4.7a.8.8 0 0 1-1.1 0l-2.6-2.6A.8.8 0 0 1 7 9.2l2 2 4.1-4.1a.8.8 0 0 1 1.1 0Z" /></svg>
        {{ stateLabel }}
      </n-tag>
      <div class="banner-reference"><span class="muted">退款单号</span><span>{{ refund.refund_no }}</span><CopyButton :value="refund.refund_no" label="复制退款单号" /></div>
      <div class="banner-date"><span class="muted">申请时间</span><time>{{ formatTime(refund.created_at) }}</time></div>
    </header>
    <n-tabs v-model:value="tab" type="line" animated>
      <n-tab-pane name="info" tab="基本信息">
        <div class="refund-layout">
          <section class="refund-panel"><h3>退款信息</h3>
            <dl class="refund-fields"><template v-for="field in fields" :key="field.label">
              <dt>{{ field.label }}</dt><dd :class="{ amount:field.amount }">
                <n-tag v-if="field.status" :type="statusType(refund.status)" size="small" :bordered="false">{{ field.value }}</n-tag>
                <template v-else>{{ cell(field.value) }}</template>
                <CopyButton v-if="field.copy" :value="field.value" :label="'复制' + field.label" />
              </dd>
            </template></dl>
          </section>
          <aside><section class="refund-panel"><h3>退款流程</h3>
            <ol class="refund-flow"><li v-for="(event,i) in flow" :key="i">
              <div class="event-heading"><strong>{{ event.text }}</strong><time>{{ formatTime(event.at) }}</time></div><p>{{ event.note }}</p>
            </li></ol>
            <p class="muted">当前状态：{{ stateLabel }}</p>
          </section>
          <section class="refund-panel"><h3>上游退款结果</h3>
            <div class="provider-result" :class="{ success: ['SUCCESS','PROVIDER_SUCCESS'].includes(refund.status) }">
              <strong>{{ ['SUCCESS','PROVIDER_SUCCESS'].includes(refund.status) ? 'SUCCESS' : refund.status === 'FAILED' ? 'FAILED' : '待确认' }}</strong>
              <p>{{ ['SUCCESS','PROVIDER_SUCCESS'].includes(refund.status) ? '已记录上游退款成功事实' : '以服务端查单及最终退款状态为准' }}</p>
            </div>
          </section></aside>
        </div>
      </n-tab-pane>
      <n-tab-pane name="flow" tab="处理流程">
        <section class="refund-panel"><h3>已记录的退款流程</h3>
          <ol class="refund-flow"><li v-for="(event,i) in flow" :key="i"><div class="event-heading"><strong>{{ event.text }}</strong><time>{{ formatTime(event.at) }}</time></div><p>{{ event.note }}</p></li></ol>
          <dl class="refund-fields"><dt>处理尝试次数</dt><dd>{{ refund.attempts ?? '未记录' }}</dd><dt>最后更新时间</dt><dd>{{ formatTime(refund.updated_at) }}</dd></dl>
          <p class="muted">当前未保存完整逐步处理日志，不推测提交上游、上游处理的具体时间。</p>
        </section>
      </n-tab-pane>
      <n-tab-pane name="provider" tab="上游结果">
        <section class="refund-panel"><h3>渠道退款信息</h3><dl class="refund-fields">
          <dt>支付方式</dt><dd>{{ methodName }}</dd><dt>渠道退款号</dt><dd>{{ cell(refund.provider_refund_no) }}<CopyButton :value="refund.provider_refund_no" /></dd>
          <dt>已确认结果</dt><dd>{{ stateLabel }}</dd><dt>退款完成时间</dt><dd>{{ formatTime(refund.success_at) }}</dd>
        </dl></section>
      </n-tab-pane>
      <n-tab-pane name="order" tab="关联订单">
        <section class="refund-panel"><h3>原支付订单</h3><dl class="refund-fields"><dt>支付单号</dt><dd>{{ refund.pay_no || refund.payment_no }}</dd><dt>商户订单号</dt><dd>{{ cell(refund.merchant_order_no) }}</dd><dt>订单金额</dt><dd>{{ refund.original_amount > 0 ? money(refund.original_amount) : '未记录' }}</dd></dl>
          <p v-if="loading" role="status">正在读取原订单…</p>
          <n-empty v-if="loadError" description="原订单加载失败"><template #extra><n-button @click="loadOrder">重试</n-button></template></n-empty>
          <PaymentOrderDetail v-if="linked" :value="linked" />
        </section>
      </n-tab-pane>
    </n-tabs>
    <footer class="refund-actions"><n-space justify="end"><n-button secondary type="primary" @click="openOrder">查看原订单</n-button><n-button type="primary" @click="emit('close')">关闭</n-button></n-space></footer>
    <n-modal v-model:show="orderOpen" preset="card" title="原支付订单详情" style="width:min(1080px,96vw)">
      <p v-if="loading" role="status">正在读取原订单…</p>
      <n-empty v-else-if="loadError" description="原订单加载失败"><template #extra><n-button @click="loadOrder">重试</n-button></template></n-empty>
      <PaymentOrderDetail v-else-if="linked" :value="linked" />
    </n-modal>
  </section>
</template>
<style scoped>
.refund-banner{display:flex;align-items:center;gap:16px;padding:14px 0;border-bottom:1px solid #edf1ee;flex-wrap:wrap}.refund-banner svg{vertical-align:-2px;margin-right:4px}.banner-reference,.banner-date{display:flex;align-items:center;gap:8px;font-size:12px;min-width:0}.banner-reference{flex:1;overflow-wrap:anywhere}.banner-date time{color:#34443b;white-space:nowrap}.refund-layout{display:grid;grid-template-columns:1.2fr 1fr;gap:16px}.refund-panel{border:1px solid #e4e9e6;border-radius:6px;padding:18px;margin:12px 0}.refund-panel h3{font-size:15px;margin:0 0 18px}.refund-fields{display:grid;grid-template-columns:110px minmax(0,1fr);gap:15px 12px;font-size:13px}.refund-fields dt{color:#727b76}.refund-fields dd{margin:0;display:flex;align-items:baseline;gap:6px;overflow-wrap:anywhere}.amount{color:#079447;font-size:19px;font-weight:600}.refund-flow{list-style:none;padding:0 0 0 10px;margin:0}.refund-flow li{border-left:2px solid #b8dec8;padding:0 0 22px 16px;position:relative;font-size:13px}.refund-flow li:before{content:'';position:absolute;width:8px;height:8px;border-radius:50%;background:#079447;top:4px;left:-5px}.event-heading{display:flex;justify-content:space-between;align-items:baseline;gap:12px}.event-heading time{font-size:11px;color:#727b76;white-space:nowrap}.refund-flow p{margin:6px 0 0;color:#727b76;font-size:12px}.provider-result{padding:16px;border-radius:6px;background:#f5f7f6}.provider-result.success{background:#edf9f2;color:#087a3c}.provider-result strong{font-size:18px}.provider-result p{font-size:12px;margin:8px 0 0}.refund-actions{position:sticky;bottom:0;background:white;padding:16px 0 8px;border-top:1px solid #e4e9e6}@media(max-width:800px){.refund-layout{grid-template-columns:1fr}.banner-reference{flex-basis:65%}.refund-fields{grid-template-columns:95px minmax(0,1fr)}.event-heading{flex-wrap:wrap}}
</style>
