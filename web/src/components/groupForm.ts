export interface GroupDraft {
  name: string
  method_id: number | null
  strategy: string
  status: number
  members: { channel_id: number | null; weight: number | null; sort_order: number | null }[]
  fixed_channel_id: number | null
}

export function validateGroup(draft: GroupDraft, channels: { id: number; method_id: number }[]) {
  if (!draft.name?.trim() || new TextEncoder().encode(draft.name.trim()).length > 128)
    throw new Error('请输入分组名称（最多 128 字节）')
  if (!Number.isSafeInteger(draft.method_id) || Number(draft.method_id) <= 0)
    throw new Error('请选择支付方式')
  if (!['FIXED', 'ROUND_ROBIN', 'WEIGHTED_RANDOM'].includes(draft.strategy))
    throw new Error('请选择有效的路由策略')
  if (draft.status !== 0 && draft.status !== 1) throw new Error('请选择有效的启用状态')
  if (!Array.isArray(draft.members) || draft.members.length < 1)
    throw new Error('请在“通道成员”中至少添加一个通道，停用分组也需要配置成员')
  if (draft.members.length > 100) throw new Error('通道成员不能超过 100 个')
  const seen = new Set<number>()
  for (const [i, member] of draft.members.entries()) {
    const channel = channels.find(c => c.id === member.channel_id)
    if (!channel || channel.method_id !== draft.method_id)
      throw new Error(`第 ${i + 1} 个成员请选择属于当前支付方式的通道`)
    if (seen.has(channel.id)) throw new Error('通道成员不能重复')
    seen.add(channel.id)
    if (!Number.isInteger(member.weight) || Number(member.weight) < 1 || Number(member.weight) > 1000000)
      throw new Error(`第 ${i + 1} 个成员的权重必须为 1–1000000 的整数`)
    if (!Number.isSafeInteger(member.sort_order)) throw new Error(`第 ${i + 1} 个成员的排序必须为整数`)
  }
  if (draft.strategy === 'FIXED' && !seen.has(draft.fixed_channel_id ?? 0))
    throw new Error('请选择成员列表中的一个通道作为固定通道')
}
