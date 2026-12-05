import type { Row } from './operations'
export function merchantLabel(row: Row): string {
 if (typeof row.merchant_name==='string' && row.merchant_name.trim()) return row.merchant_name
 const id=row.merchant_id??row.MerchantID
 return id!==null && id!==undefined && String(id)==='0' ? '平台' : '商户名称暂不可用'
}
export function merchantDisplayRecord(row: Row): Row {
 const result={...row}
 if ('merchant_id' in result || 'MerchantID' in result){result.merchant_name=merchantLabel(result);delete result.merchant_id;delete result.MerchantID}
 return result
}
// Names are response-only presentation metadata; strict mutation APIs still use IDs.
export function merchantWriteRecord(row: Row): Row {
 const {merchant_name: _display, ...request}=row
 return request
}
