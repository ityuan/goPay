<script setup lang="ts">
import { computed } from 'vue'
import { NEmpty, NTag } from 'naive-ui'
import { isStatusField } from './operations'
import { merchantDisplayRecord } from './merchantDisplay'
import { money, statusLabel, statusType } from './operations'
const props = withDefaults(
  defineProps<{
    value: unknown
    title?: string
    statusContext?:string
    depth?: number
    labels?: Record<string, string>
  }>(),
  { title: '', depth: 0 }
)
const names: Record<string, string> = {
  id: '记录 ID',
  merchant_id: '商户名称',
  merchant_code: '商户编号',
  merchant_name: '商户名称',
  channel_id: '支付通道',
  fixed_channel_name: '固定通道',
  channel_name: '通道名称',
  name: '名称',
  code: '编码',
  status: '状态',
  state: '处理状态',
  State:'处理状态',
  Status:'状态',
  decision:'审批结果',from_status:'原状态',to_status:'新状态',from_state:'原状态',to_state:'新状态',resulting_state:'处理后状态',case_state:'调查状态',source_state:'来源状态',scan_status:'安全检查状态',
  version: '版本',
  created_at: '创建时间',
  updated_at: '更新时间',
  completed_at: '完成时间',
  paid_at: '支付成功时间',
  expires_at: '有效期至',
  due_at: '计划时间',
  actor_id: '操作人 ID',
  actor_name: '操作人',
  reason: '原因',
  remark: '备注',
  description: '说明',
  amount: '金额',
  fee_amount: '手续费',
  currency: '币种',
  pay_no: '支付单号',
  order_no: '业务单号',
  merchant_order_no: '商户订单号',
  refund_no: '退款单号',
  transfer_no: '转账申请号',
  merchant_transfer_no: '商户申请号',
  provider_trade_no: '渠道交易号',
  provider_refund_no: '渠道退款号',
  provider_code: '支付服务商',
  provider_state: '渠道状态',
  beneficiary_ref: '收款账户引用',
  account_mask: '收款账号',
  account_name_mask: '收款人',
  verification_status: '账户核验',
  request: '申请信息',
  events: '处理记录',
  attempts: '尝试记录',
  last_result: '最近结果',
  event_id: '事件 ID',
  event_type: '事件类型',
  event_key: '事件编号',
  target_url: '通知地址',
  notify_url: '通知地址',
  last_http_code: '最近 HTTP 状态码',
  http_status: 'HTTP 状态码',
  duration_ms: '耗时（ms）',
  next_retry_at: '下次重试时间',
  batch_no: '账单批次',
  business_date: '业务日期',
  statement_date: '账单日期',
  source: '账单来源',
  freeze_no: '冻结单号',
  hold_no: '冻结单号',
  hold_type: '冻结类型',
  reference: '业务引用',
  release_records: '解冻记录',
  releases: '解冻记录',
  unfreeze_no: '解冻单号',
  release_amount: '解冻金额',
  available_minor: '可用余额',
  balance_minor: '账户余额',
  held_minor: '冻结余额',
  pending_minor: '在途余额',
  total_amount: '总金额',
  payment_amount: '支付金额',
  refund_amount: '退款金额',
  matched_amount: '匹配金额',
  platform_amount: '平台金额',
  provider_amount: '上游金额',
  difference_amount: '差异金额',
  external_ref: '上游引用',
  details: '明细',
  lines: '明细',
  items: '记录',
  resolution: '处理结论',
  workflow: '处理流程',
  callback: '回调信息',
  outcome: '结果',
  config_valid: '配置校验',
  can_execute: '可执行',
  network_request_performed: '已发送网络请求',
  provider_status: '渠道状态',
  config_version: '配置版本',
  plugin_code: '插件编码',
  method_code: '支付方式',
  method_name: '支付方式',
  group_name: '通道组',
  default_fee_bp: '默认费率（基点）',
  industry: '所属行业',
  merchant_type: '商户类型',
  contact_name: '联系人',
  contact_phone: '联系电话',
  contact_email: '业务邮箱',
  legal_name: '主体名称',
  display_name: '姓名',
  phone: '手机',
  email: '邮箱',
  username: '账号',
  role_name: '角色',
  permissions: 'API 权限',
  sort_order: '排序',
  weight: '权重',
  endpoint: '请求地址',
  error_code: '错误码',
  error_message: '错误信息',
  message: '说明',
  http_code: 'HTTP 状态码',
  request_key: '操作请求号',
  verified: '验签结果',
  success: '处理成功',
  operator_id: '操作人 ID'
}
const fields = computed(() => {
  if (!props.value || typeof props.value !== 'object' || Array.isArray(props.value)) return []
  const row: Record<string,unknown> = merchantDisplayRecord(props.value as Record<string,unknown>)
  for (const key of ['channel_id','ChannelID']) {
    if (!(key in row)) continue
    row.channel_name = row.channel_name || (row[key] ? '通道名称暂不可用' : '未指定通道')
    delete row[key]
  }
  if ('fixed_channel_id' in row) {
    row.fixed_channel_name = row.fixed_channel_name || (row.fixed_channel_id ? '通道名称暂不可用' : '未指定固定通道')
    delete row.fixed_channel_id
  }
  return Object.entries(row).filter(([k]) => !/(secret|private_key|password|provider_package)/i.test(k))
})

const list = computed(() => (Array.isArray(props.value) ? props.value : null))
const label = (k: string) => props.labels?.[k] ?? names[k] ?? k
const nested = (v: unknown) => v !== null && typeof v === 'object'
const monetary = (k: string) => /(^amount$|_amount$|_minor$)/.test(k)
const text = (v: unknown) =>
  v === null || v === undefined || v === ''
    ? '—'
    : typeof v === 'boolean'
      ? v
        ? '是'
        : '否'
      : String(v)
</script>
<template>
  <section class="record-section" :class="{ 'record-top': depth === 0 }">
    <h3 v-if="title">{{ title }}</h3>
    <template v-if="list">
      <n-empty v-if="!list.length" description="暂无记录" size="small" />
      <div v-for="(item, index) in list" :key="index" class="record-item">
        <RecordDetails v-if="nested(item)" :value="item" :depth="depth + 1" :status-context="statusContext" :labels="labels" />
        <span v-else>{{ text(item) }}</span>
      </div>
    </template>
    <template v-else-if="fields.length">
      <dl class="record-fields">
        <template v-for="[key, value] in fields.filter(([, v]) => !nested(v))" :key="key">
          <dt>{{ label(key) }}</dt>
          <dd>
            <n-tag
              v-if="isStatusField(key)"
              :type="statusType(value)"
              size="small"
              round
              >{{ statusLabel(value,key === 'scan_status' ? 'scan' : key === 'verification_status' ? 'verification' : key === 'provider_state' && statusContext === 'transfer' ? 'transfer-provider' : statusContext) }}</n-tag
            >
            <span v-else :class="{ 'record-amount': monetary(key) }">{{
              monetary(key) && typeof value === 'number' ? money(value) : text(value)
            }}</span>
          </dd>
        </template>
      </dl>
      <RecordDetails
        v-for="[key, value] in fields.filter(([, v]) => nested(v))"
        :key="key"
        :title="label(key)"
        :value="value"
        :depth="depth + 1" :status-context="statusContext"
        :labels="labels"
      />
    </template>
    <span v-else>{{ text(value) }}</span>
  </section>
</template>
<style scoped>
.record-section {
  min-width: 0;
  margin: 16px 0;
}
.record-section h3 {
  font-size: 14px;
  margin: 0 0 16px;
  padding-left: 10px;
  border-left: 3px solid #0c9951;
  line-height: 1.2;
}
.record-fields {
  display: grid;
  grid-template-columns: 130px minmax(0, 1fr);
  gap: 12px 16px;
  font-size: 13px;
  margin: 0;
}
.record-fields dt {
  color: #6b776f;
}
.record-fields dd {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.record-item {
  padding: 12px 14px;
  border: 1px solid #e6ece8;
  border-radius: 5px;
  margin: 8px 0;
  background: #fcfdfc;
}
.record-item > .record-section {
  margin: 0;
}
.record-amount {
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.record-top {
  padding: 18px;
  border: 1px solid #e4e9e6;
  border-radius: 6px;
}
@media (max-width: 600px) {
  .record-fields {
    grid-template-columns: 100px minmax(0, 1fr);
    gap: 10px;
  }
  .record-top {
    padding: 12px;
  }
}
</style>
