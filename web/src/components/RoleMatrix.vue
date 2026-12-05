<script setup lang="ts">
import { useOperationError } from '../shared/operationMessages'
import { computed, h, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NDataTable, NTag, type DataTableColumns } from 'naive-ui'
import { api } from '../api'
import { permissions } from '../pages'
type Role = { id: number; name: string; permissions: string[] }
type Row = { permission: string; module: string }
const roles = ref<Role[]>([]),
  busy = ref(false),
  error = ref(''),
  search = ref('')
let disposed = false
const rows = computed(() =>
  Array.from(new Set([...permissions, ...roles.value.flatMap(r => r.permissions)]))
    .sort()
    .filter(p => p.includes(search.value.trim().toLowerCase()))
    .map(permission => ({ permission, module: permission.split(':')[0] }))
)
const columns = computed<DataTableColumns<Row>>(() => [
  { title: '模块', key: 'module', width: 100 },
  { title: '权限标识', key: 'permission', width: 270 },
  ...roles.value.map(role => ({
    title: role.name,
    key: 'role-' + role.id,
    width: 130,
    render: (row: Row) =>
      h(
        NTag,
        { size: 'small', type: role.permissions.includes(row.permission) ? 'success' : 'default' },
        () => (role.permissions.includes(row.permission) ? '已授权' : '未授权')
      )
  }))
])
async function load() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const result = await api<Role[]>('role.list')
    if (!disposed) roles.value = result
  } catch (e) {
    if (!disposed) {
      roles.value = []
      error.value = (e as Error).message
    }
  } finally {
    if (!disposed) busy.value = false
  }
}
onMounted(load)
onUnmounted(() => {
  disposed = true
})
useOperationError(error)
</script>
<template>
  <section class="surface-card">
    <n-alert type="info" class="page-notice"
      >权限来自服务端角色记录；根管理员单独受保护。矩阵只读，角色授权须在角色管理中保存。</n-alert
    >
    <div class="filterbar">
      <div class="filter-field">
        <label for="permission-filter">权限检索</label
        ><input id="permission-filter" v-model="search" placeholder="输入权限标识" />
      </div>
      <n-button :loading="busy" @click="load">刷新矩阵</n-button>
    </div>
    <n-data-table
      v-if="!error"
      :columns="columns"
      :data="rows"
      :loading="busy"
      :scroll-x="Math.max(400, 370 + roles.length * 130)"
      :pagination="{ pageSize: 20 }"
      size="small"
    />
    <p class="muted">已读取 {{ roles.length }} 个角色；未包含单独受保护的根管理员。</p>
  </section>
</template>
