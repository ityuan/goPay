<script setup lang="ts">
import { merchantLabel } from './merchantDisplay'
import { computed } from 'vue'
import { NAlert, NButton, NEmpty, NTabPane, NTabs, NTag } from 'naive-ui'
import { cell, money, statusLabel, statusType, type Row } from './operations'
import { useOperationMessages } from './operationMessages'
import OrderRefund from './OrderRefund.vue'
import type { RefundRequest } from '../merchant/hmac'
import TradeAudit from '../components/TradeAudit.vue'
const props = defineProps<{ value: Row; admin?: boolean; canQuery?: boolean; canRefund?: boolean; portalMode?: boolean; submitRefund?: (payload: RefundRequest, reauth?: { password: string; factor: string }) => Promise<unknown> }>()
const emit = defineEmits<{ changed: [] }>()
const order = computed(() => props.value.order ?? {})
const business = computed(() => props.value.business ?? {})
const paidAt = computed(() =>
  (props.value.attempts ?? []).find((attempt: Row) =>
    attempt.pay_no === order.value.pay_no && attempt.status === 'SUCCESS'
  )?.paid_at
)
const message = useOperationMessages()
const formatTime = (value: unknown) => value ? new Date(String(value)).toLocaleString('zh-CN', { hour12: false }) : '—'
const method = (v: string) => ({ alipay: '支付宝', wechat: '微信支付', cashier: '收银台待选择' })[v] ?? v
const fields = computed(() => [
  ['支付单号', order.value.pay_no], ['商户订单号', order.value.merchant_order_no],
  ['业务单号', order.value.biz_no], ['渠道交易号', order.value.channel_trade_no],
  ['订单金额', money(order.value.amount)], ['手续费（订单费率）', order.value.fee_amount == null ? '待支付尝试确定' : money(order.value.fee_amount)],
  ['支付渠道', order.value.channel_name || (order.value.channel_id ? '通道名称暂不可用' : '待路由')],
  ['支付方式', method(order.value.payment_method) + ' / ' + (order.value.payment_scene ?? '')],
  ['商户', merchantLabel(order.value)], ['商品说明', business.value.subject],
  ['创建时间', formatTime(order.value.created_at)], ['过期时间', formatTime(business.value.expires_at)]
])
const timeline = computed(() => [
  { event_type: '订单创建', created_at: order.value.created_at }, ...(props.value.events ?? [])
])
async function copy(value: unknown) {
  try { await navigator.clipboard.writeText(String(value)); message.success('已复制') }
  catch { message.error('复制失败，请选中文本手动复制') }
}
</script>
<template>
  <div class="payment-detail">
    <header class="order-banner" :class="{ succeeded: order.status === 'SUCCESS' }">
      <n-tag :type="statusType(order.status)" :bordered="false">
        <svg v-if="order.status === 'SUCCESS'" width="14" height="14" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true" style="vertical-align:-2px;margin-right:4px"><path fill-rule="evenodd" d="M10 1a9 9 0 1 0 0 18 9 9 0 0 0 0-18Zm4.2 6.1a.8.8 0 0 1 0 1.1l-4.7 4.7a.8.8 0 0 1-1.1 0l-2.6-2.6A.8.8 0 0 1 7 9.2l2 2 4.1-4.1a.8.8 0 0 1 1.1 0Z" clip-rule="evenodd" /></svg>{{ order.status === 'SUCCESS' ? '支付成功' : statusLabel(order.status) }}
      </n-tag>
      <div class="banner-order"><span class="banner-label">支付订单</span><span>{{ order.pay_no || order.biz_no }}</span>
        <n-button quaternary size="tiny" class="copy-button" aria-label="复制支付订单号" title="复制支付订单号" @click="copy(order.pay_no || order.biz_no)">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2" /><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3" /></svg>
        </n-button>
      </div>
      <div class="banner-time"><span class="banner-label">创建时间</span><time>{{ formatTime(order.created_at) }}</time></div>
      <div v-if="order.status === 'SUCCESS'" class="banner-time"><span class="banner-label">支付成功时间</span><time>{{ paidAt ? formatTime(paidAt) : '待确认' }}</time></div>
    </header>
    <n-tabs type="line" animated>
      <n-tab-pane name="info" tab="基本信息">
        <div class="order-layout">
          <section class="order-panel"><h3>订单信息</h3>
            <dl class="order-fields"><template v-for="[name, value] in fields" :key="String(name)">
              <dt>{{ name }}</dt><dd>{{ cell(value) }}
                <n-button v-if="String(name).includes('单号') || name === '渠道交易号'"
                  class="copy-button" quaternary size="tiny" :disabled="!value"
                  :aria-label="'复制' + name" :title="'复制' + name" @click="copy(value)">
                  <svg width="15" height="15" viewBox="0 0 24 24" fill="none"
                    stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <rect x="8" y="8" width="12" height="12" rx="2" />
                    <path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3" />
                  </svg>
                </n-button>
              </dd>
            </template></dl>
          </section>
          <aside>
            <section class="order-panel"><h3>交易时间线</h3>
              <ol class="order-timeline"><li v-for="(event, i) in timeline" :key="i">
                <span class="timeline-label">{{ event.to_state ? statusLabel(event.to_state) : event.event_type }}</span>
                <time>{{ formatTime(event.created_at) }}</time>
              </li></ol>
            </section>
            <section class="order-panel"><h3>商户通知状态</h3>
              <n-empty v-if="!value.notifications?.length" description="尚无商户通知" />
              <div v-for="record in value.notifications" :key="record.event_id" class="notification">
                <n-tag :type="statusType(record.state)">{{ statusLabel(record.state,'notify') }}</n-tag>
                <p>投递次数：{{ record.attempts }} · HTTP {{ record.last_http_status || '—' }}</p>
              </div>
            </section>
          </aside>
        </div>
      </n-tab-pane>
      <n-tab-pane name="attempts" tab="处理记录">
        <n-empty v-if="!value.attempts?.length" description="尚未发起支付" />
        <section v-for="attempt in value.attempts" :key="attempt.pay_no" class="order-panel">
          <h3>第 {{ attempt.attempt_no }} 次支付尝试 <n-tag :type="statusType(attempt.status)">{{ statusLabel(attempt.status) }}</n-tag></h3>
          <dl class="order-fields"><dt>支付单号</dt><dd>{{ attempt.pay_no }}</dd><dt>渠道交易号</dt><dd>{{ cell(attempt.channel_trade_no) }}</dd><dt>发起时间</dt><dd>{{ formatTime(attempt.created_at) }}</dd><dt>支付成功时间</dt><dd>{{ formatTime(attempt.paid_at) }}</dd></dl>
        </section>
        <TradeAudit v-if="admin && order.pay_no" kind="payment" :reference="order.pay_no" :can-query="canQuery" :payment-status="order.status" />
      </n-tab-pane>
      <n-tab-pane name="callbacks" tab="回调记录">
        <h3>支付机构回调</h3>
        <n-empty v-if="!value.callbacks?.length" description="暂无支付机构回调记录" />
        <section v-for="(record, i) in value.callbacks" :key="i" class="order-panel">
          <n-tag :type="statusType(record.outcome)">{{ statusLabel(record.outcome) }}</n-tag>
          <p>{{ record.pay_no }} · {{ cell(record.result_code) }}</p><time>{{ formatTime(record.received_at) }}</time>
        </section>
        <h3>商户通知投递记录</h3>
        <n-empty v-if="!value.notification_attempts?.length" description="暂无投递记录" />
        <section v-for="(record, i) in value.notification_attempts" :key="i" class="order-panel">
          <p>第 {{ record.attempt_no }} 次 · HTTP {{ record.http_status || '—' }} · {{ record.duration_ms }} ms</p>
          <p>{{ statusLabel(record.resulting_state) }} · {{ cell(record.result_code) }}</p><time>{{ formatTime(record.created_at) }}</time>
        </section>
      </n-tab-pane>
    </n-tabs>
    <footer class="order-actions" v-if="order.status === 'SUCCESS' && canRefund && (admin || submitRefund)">
      <OrderRefund :key="order.biz_no" :order="order" :available="value.refundable_amount ?? 0" :admin="admin" :portal-mode="portalMode" :submit="submitRefund" @changed="emit('changed')" />
    </footer>
  </div>
</template>
<style scoped>
.order-banner{display:flex;align-items:center;gap:14px 24px;padding:14px 0;flex-wrap:wrap;border-bottom:1px solid #edf1ee}
.banner-order,.banner-time{display:flex;align-items:center;gap:10px;font-size:12px;min-width:0}
.banner-order{flex:1;overflow-wrap:anywhere}.banner-label{color:#727b76;white-space:nowrap}.banner-time time{color:#34443b;margin:0;font-size:12px}
.copy-button{flex-shrink:0;min-width:28px;min-height:28px}
.order-layout{display:grid;grid-template-columns:1.35fr 1fr;gap:16px}.order-panel{border:1px solid #e4e9e6;border-radius:6px;padding:18px;margin:12px 0}.order-panel h3{margin:0 0 18px;font-size:15px}
.order-fields{display:grid;grid-template-columns:125px minmax(0,1fr);gap:16px 12px;font-size:13px}.order-fields dt{color:#727b76}.order-fields dd{margin:0;overflow-wrap:anywhere;display:flex;gap:8px;align-items:baseline}
.order-timeline{list-style:none;padding:0 0 0 12px;margin:0}.order-timeline li{border-left:2px solid #b8dec8;padding:0 0 20px 16px;position:relative;font-size:13px;display:flex;align-items:baseline;justify-content:space-between;gap:10px}.order-timeline li:before{content:'';width:8px;height:8px;background:#079447;border-radius:50%;position:absolute;left:-5px;top:4px}.timeline-label{font-weight:500}.order-timeline time{margin:0;white-space:nowrap;font-size:11px}
time{display:block;color:#727b76;font-size:12px;margin-top:6px}.order-actions{border-top:1px solid #e4e9e6;padding-top:16px;display:flex;justify-content:flex-end;position:sticky;bottom:0;background:white;padding-bottom:8px}
@media(max-width:800px){.order-layout{grid-template-columns:1fr}.order-fields{grid-template-columns:100px minmax(0,1fr)}.banner-order{flex-basis:70%}.order-timeline li{flex-wrap:wrap}}
</style>
