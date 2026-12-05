export type Row=Record<string,any>
export type Loader=(action:string,body:Record<string,unknown>)=>Promise<unknown>
export type Col={key:string;label:string;money?:boolean;status?:boolean}
export type Filter={key:string;label:string;type?:'number'|'date'|'status';required?:boolean;options?:string[];initial?:string}
export type View={title:string;description:string;action:string;permission?:string;columns:Col[];filters?:Filter[];detail?:{action:string;rowKey:string;param:string};paged?:boolean;shape?:'daily'|'pending'|'accounts';write?:'notify'|'statement'|'payout'}
const col=(key:string,label:string,money=false,status=false):Col=>({key,label,money,status})
const num=(key:string,label:string,required=false):Filter=>({key,label,type:'number',required})
const txt=(key:string,label:string,required=false):Filter=>({key,label,required})
const dates:Filter[]=[{key:'from_date',label:'开始日期',type:'date'},{key:'to_date',label:'结束日期',type:'date'}]
const state:Filter={key:'status',label:'状态',type:'status',options:['CREATED','RESERVED','DISPATCHING','PAYING','UNKNOWN','SUCCESS','FAILED','CLOSED']}
const refund:Filter={key:'status',label:'退款状态',type:'status',options:['CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS','SUCCESS','FAILED']}
const notify:Filter={key:'state',label:'投递状态',type:'status',options:['PENDING','SUCCESS','EXHAUSTED']}
const paymentOrders: View = {
 title:'支付订单',description:'按商户订单汇总当前支付状态；详情保留全部支付尝试与回调记录。',action:'payment-order.list',permission:'trade:read',paged:true,
 columns:[col('amount','支付金额',true),col('fee_amount','手续费',true),col('merchant_name','商户名'),col('order_numbers','订单号'),col('payment_channel','支付渠道 / 方式'),col('status','支付状态',false,true),col('created_at','创建时间')],
 filters:[num('merchant_id','商户'),num('channel_id','通道'),state,...dates],detail:{action:'payment-order.get',rowKey:'biz_no',param:'biz_no'}
}
export const adminViews:Record<string,View>={
 bizorders:paymentOrders,
 payorders:paymentOrders,
 refunds:{title:'退款订单',description:'查询真实退款状态；未知状态不得重复申请。',action:'refund.list',permission:'trade:read',columns:[col('merchant_name','商户名'),col('refund_no','退款单号'),col('merchant_refund_no','商户退款号'),col('biz_no','业务单号'),col('amount','金额',true),col('status','状态',false,true),col('created_at','创建时间')],filters:[num('merchant_id','商户'),txt('biz_no','业务单号'),refund,...dates,num('channel_id','通道')],detail:{action:'refund.get',rowKey:'refund_no',param:'refund_no'}},
 callbacks:{title:'上游回调审计',description:'接收及处理结果审计。仅保留摘要、长度、结果码，不回显原始报文与签名。',action:'callback.list',permission:'trade:read',columns:[col('pay_no','支付单号'),col('outcome','处理状态',false,true),col('result_code','结果码'),col('body_size','报文长度'),col('received_at','接收时间'),col('completed_at','处理时间')],filters:[txt('pay_no','支付单号'),{key:'outcome',label:'处理状态',type:'status',options:['RECEIVED','ACCEPTED','REJECTED']}]},
 exceptions:{title:'异常订单',description:'真实异常调查、升级和独立复核；复核不代表资金已纠正，禁止直接补写支付或余额。',action:'exception.list',permission:'trade:read',columns:[col('event_key','异常事件'),col('pay_no','支付单号'),col('biz_no','业务单号'),col('merchant_id','商户名'),col('reason','原因'),col('case_state','调查状态',false,true),col('assignee','处理人'),col('status','支付状态',false,true),col('created_at','记录时间')],filters:[txt('pay_no','支付单号')]},
 notifications:{title:'商户通知',description:'查询投递记录；授权管理员可审计重试耗尽的通知。',action:'notify.list',permission:'trade:read',columns:[col('event_id','事件编号'),col('biz_no','业务单号'),col('state','投递状态',false,true),col('attempts','尝试次数'),col('last_http_status','HTTP 状态'),col('next_at','下次处理时间')],filters:[num('merchant_id','商户'),notify],detail:{action:'notify.retry.history',rowKey:'event_id',param:'event_id'},write:'notify'},
 'channel-stats':{title:'通道统计',description:'按业务日查询成功金额、成功笔数及准入次数；默认显示平台汇总，选择商户后查看该商户明细。',action:'channel.stats',permission:'channel:read',columns:[col('stat_date','业务日期'),col('channel_id','支付通道'),col('merchant_name','统计范围 / 商户'),col('success_amount','成功金额',true),col('success_count','成功笔数'),col('order_count','准入笔数')],filters:[num('channel_id','支付通道'),num('merchant_id','商户'),...dates],shape:'daily'},
 'channel-pending':{title:'当前额度预占',description:'当前预占独立于历史每日统计；默认显示平台汇总，选择商户后查看商户预占。',action:'channel.stats',permission:'channel:read',columns:[col('channel_id','支付通道'),col('merchant_name','统计范围 / 商户'),col('pending_amount','预占金额',true),col('pending_count','预占笔数')],filters:[num('channel_id','支付通道'),num('merchant_id','商户')],shape:'pending'},
 accounts:{title:'资金账户',description:'复式记账账户；余额为借方累计减贷方累计，负值不等于异常。',action:'ledger.balance',permission:'ledger:account:read',columns:[col('account_key','账户科目'),col('account_type','科目类型'),col('currency','币种'),col('merchant_id','商户名'),col('debit_total','借方累计',true),col('credit_total','贷方累计',true),col('balance_minor','借减贷余额',true)],filters:[num('merchant_id','商户'),num('channel_id','支付通道')],detail:{action:'ledger.account.activity',rowKey:'account_key',param:'account_key'}},
 journals:{title:'资金流水',description:'Journal 与借贷分录，不允许直接改写账务事实。',action:'ledger.journal.list',permission:'ledger:journal:read',columns:[col('No','Journal 编号'),col('Type','事件类型'),col('Biz','业务单号'),col('Pay','支付单号'),col('Amount','金额',true),col('Fee','手续费',true),col('State','状态',false,true),col('Occurred','发生时间')],filters:[num('merchant_id','商户'),txt('biz_no','业务单号'),txt('pay_no','支付单号'),num('channel_id','通道'),...dates],detail:{action:'ledger.journal.detail',rowKey:'No',param:'journal_no'}},
 settlements:{title:'通道清算批次',description:'查询 GoPay 标准账单批次及匹配明细；不执行银行出款。',action:'ledger.settlement.list',permission:'ledger:settlement:read',columns:[col('batch_no','清算批次'),col('channel_id','支付通道'),col('statement_date','账单日期'),col('payment_amount','支付金额',true),col('refund_amount','退款金额',true),col('matched_amount','匹配净额',true),col('matched_lines','匹配笔数'),col('total_lines','总笔数'),col('state','状态',false,true)],filters:[num('channel_id','支付通道'),{key:'statement_date',label:'账单日期',type:'date'},{key:'state',label:'状态',type:'status',options:['IMPORTED','MATCHED','MISMATCH','SETTLED']}],detail:{action:'ledger.settlement.get',rowKey:'batch_no',param:'batch_no'}},
 reconciliations:{title:'账单对账',description:'GoPay 标准化账单的对账运行与差异快照。',action:'ledger.reconcile.list',permission:'ledger:settlement:read',columns:[col('run_no','对账批次'),col('source','来源'),col('channel_id','支付通道'),col('statement_date','账单日期'),col('total_lines','总笔数'),col('matched_lines','匹配'),col('mismatch_lines','差异'),col('state','状态',false,true)],filters:[txt('source','来源')],detail:{action:'ledger.reconcile.items',rowKey:'run_no',param:'run_no'},write:'statement'},
 holds:{title:'商户资金预占',description:'出款准备产生的真实应付余额预占。不是银行冻结，也不提供手工解冻。历史记录可能没有事件明细。',action:'ledger.hold.list',permission:'ledger:payout:read',columns:[col('batch_no','预占批次'),col('merchant_id','商户名'),col('amount','原始预占',true),col('frozen_minor','当前预占',true),col('state','出款状态',false,true),col('created_at','创建时间')],filters:[num('merchant_id','商户'),{key:'state',label:'状态',type:'status',options:['PREPARED','PAID','FAILED']}],detail:{action:'ledger.hold.get',rowKey:'batch_no',param:'batch_no'}},
 'quota-reservations':{title:'交易额度预占记录',description:'独立通道额度记录，不等同于资金冻结。确认及释放仅由可信支付状态机触发。',action:'quota.reservations',permission:'channel:read',columns:[col('pay_no','支付单号'),col('merchant_id','商户名'),col('channel_id','支付通道'),col('amount','预占额度',true),col('state','状态',false,true),col('reserved_at','预占时间'),col('confirmed_at','确认时间'),col('released_at','释放时间')],filters:[num('merchant_id','商户'),num('channel_id','支付通道'),txt('pay_no','支付单号'),{key:'state',label:'状态',type:'status',options:['RESERVED','CONFIRMED','RELEASED']}]},
 payouts:{title:'商户出款批次',description:'查询账务批次状态；实际银行出款执行暂缓。',action:'ledger.merchant-payout.list',permission:'ledger:payout:read',columns:[col('BatchNo','批次号'),col('MerchantID','商户名'),col('Amount','金额',true),col('Currency','币种'),col('State','状态',false,true),col('BankReference','银行参考号'),col('CreatedAt','创建时间')],filters:[num('merchant_id','商户',true)],write:'payout'},
 'trial-balance':{title:'日终试算平衡',description:'读取已生成的快照，不虚构缺失的财务数据。',action:'ledger.trial-balance.report',permission:'ledger:trial-balance:read',columns:[col('account_key','会计科目'),col('account_type','科目类型'),col('debit_total','借方累计',true),col('credit_total','贷方累计',true),col('net_debit','借方净额',true),col('net_credit','贷方净额',true)],filters:[{key:'snapshot_date',label:'快照日期',type:'date'},{key:'currency',label:'币种',initial:'CNY',required:true}],shape:'accounts'}
}
const merchant=(name:string,source:string):View=>({...adminViews[source],action:'/open/v1/'+name,permission:undefined,detail:undefined,write:undefined,columns:adminViews[source].columns.filter(x=>x.key!=='merchant_id'&&x.key!=='MerchantID'),filters:source==='accounts'?[{key:'currency',label:'币种',initial:'CNY'}]:adminViews[source].filters?.filter(x=>x.key!=='merchant_id')})
export const merchantViews:Record<string,View>={orders:{...merchant('payment-orders','payorders'),detail:{action:'/open/v1/payment-order',rowKey:'biz_no',param:'biz_no'}},payments:{...merchant('payment-orders','payorders'),detail:{action:'/open/v1/payment-order',rowKey:'biz_no',param:'biz_no'}},refunds:{...merchant('refunds','refunds'),detail:{action:'/open/v1/refunds/',rowKey:'merchant_refund_no',param:'merchant_refund_no'}},notifications:merchant('notifications','notifications'),balance:merchant('balance','accounts'),journals:merchant('journals','journals'),payouts:merchant('payouts','payouts')}
export function money(value:unknown){const n=typeof value==='number'?value:typeof value==='string'&&/^-?\d+$/.test(value)?Number(value):NaN;return Number.isSafeInteger(n)?(n<0?'-':'')+'¥'+Math.floor(Math.abs(n)/100).toLocaleString('zh-CN')+'.'+String(Math.abs(n)%100).padStart(2,'0'):'—（金额精度不可确认）'}
export function cell(v:unknown):string{return v==null||v===''?'—':typeof v==='object'?JSON.stringify(v,null,2):String(v)}
// Presentation only: API values and state transition checks keep the original codes.
const labels: Record<string,string> = {
 RECEIVED:'已接收待确认',ACCEPTED:'已接受',REJECTED:'已拒绝',SUCCESS:'成功',
 CREATED:'已创建',RESERVED:'已预占',CONFIRMED:'已确认',RELEASED:'已释放',CONSUMED:'已使用',
 DISPATCHING:'派发中',PAYING:'支付中',UNKNOWN:'待确认',FAILED:'失败',CLOSED:'已关闭',
 PENDING:'待处理',EXHAUSTED:'重试耗尽',PROCESSING:'处理中',PROVIDER_SUCCESS:'上游成功待入账',
 PREPARING:'准备中',PREPARED:'已准备',PAID:'已确认出款',POSTED:'已入账',REVERSED:'已冲正',
 MATCHED:'已匹配',IMPORTED:'已导入',SETTLED:'已过账',MISSING:'缺少记录',
 AMOUNT_MISMATCH:'金额或引用不符',DUPLICATE:'重复明细',MISMATCH:'存在差异',COMPLETED:'已完成',
 PREPARE:'准备出款',REJECT:'驳回',APPROVE:'批准',DRAFT:'草稿',PENDING_APPROVAL:'待审批',APPROVED:'已批准',CANCELLED:'已取消',
 OPEN:'待处理',INVESTIGATING:'调查中',ESCALATED:'已升级',REVIEWED:'已复核',RESOLVED:'已解决',REOPENED:'已重新开启',UNRESOLVED:'未解决',
 REQUESTED:'待复核',REVIEWED_WAITING_EXECUTOR:'已复核待执行',EXECUTING:'执行中',WAIT_USER_CONFIRM:'待收款人确认',
 QUEUED:'排队中',RUNNING:'运行中',RETRY:'待重试',REVIEW_REQUIRED:'待人工复核',BELOW_MINIMUM:'未达最低金额',
 TRANSFERING:'转账中',CANCELING:'撤销中',FAIL:'失败',DEALING:'处理中',INIT:'初始化',
 ACTIVE:'有效',REVOKED:'已撤销',UNVERIFIED:'未验证',VERIFIED:'已验证',
 CLEAN:'安全检查通过',INFECTED:'检测到风险',ERROR:'处理异常',SENDING:'发送中',DELIVERED:'已送达',DEAD:'投递终止',
 READY:'就绪',DISABLED:'未启用',ENABLED:'已启用',UNAVAILABLE:'暂不可用',
 RECORDED:'已记录',NO_TERMINAL_FACT:'尚无最终结果',UNCONFIRMED:'结果未确认',
 WAIT_BUYER_PAY:'等待买家付款',TRADE_SUCCESS:'交易成功',TRADE_FINISHED:'交易已完成',TRADE_CLOSED:'交易已关闭',
 REFUND_SUCCESS:'退款成功',REFUND_PROCESSING:'退款处理中',REFUND_FAILED:'退款失败',REFUND_CLOSED:'退款已关闭',
 USERPAYING:'用户支付中',NOTPAY:'未支付',PAYERROR:'支付异常',REVOKING:'撤销中',REFUND:'进入退款流程'
}
export function isStatusField(key:string):boolean {
 const normalized=key.replace(/([a-z])([A-Z])/g,'$1_$2').toLowerCase()
 return !normalized.includes('http') && (/(^|_)(status|state)$/.test(normalized) || ['outcome','decision'].includes(normalized))
}
export function statusLabel(value:unknown,context=''):string {
 if(value==null||value==='')return '—'
 if(value===true||value===1||value==='1')return '启用'
 if(value===false||value===0||value==='0')return '停用'
 const code=String(value)
 if(context==='transfer-provider'&&code==='REFUND')return '已退回'
 if(context==='notify'&&code==='PENDING')return '待投递'
 if(context==='scan'&&code==='PENDING')return '待安全检查'
 if(context==='verification'&&code==='PENDING')return '验证中'
 if(context==='quota')return ({RESERVED:'已预占',CONFIRMED:'已确认占用',RELEASED:'已释放'} as Record<string,string>)[code]??labels[code]??`未知状态（${code}）`
 return labels[code]??(/^[A-Z][A-Z0-9_]*$/.test(code)?`未知状态（${code}）`:code)
}
export function statusType(value:unknown):'success'|'warning'|'error'|'default'{
 const code=String(value)
 if(['SUCCESS','CONFIRMED','PAID','POSTED','MATCHED','SETTLED','COMPLETED','READY','VERIFIED','CLEAN','DELIVERED','ACTIVE','APPROVED','TRADE_SUCCESS','TRADE_FINISHED','REFUND_SUCCESS','1','true'].includes(code))return 'success'
 if(['FAILED','FAIL','ERROR','INFECTED','DEAD','EXHAUSTED','PAYERROR','REFUND_FAILED'].includes(code))return 'error'
 if(['RESERVED','UNKNOWN','PENDING','PROCESSING','PROVIDER_SUCCESS','PREPARING','PREPARED','MISMATCH','PAYING','PENDING_APPROVAL','REQUESTED','REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','QUEUED','RUNNING','RETRY','REVIEW_REQUIRED','INVESTIGATING','ESCALATED','TRANSFERING','CANCELING','DEALING','INIT','UNCONFIRMED','WAIT_BUYER_PAY','USERPAYING','REFUND_PROCESSING'].includes(code))return 'warning'
 return 'default'
}
