<script setup lang="ts">
import { computed } from 'vue'
import { NCheckbox, NCheckboxGroup, NInput, NTabPane, NTabs } from 'naive-ui'
import { ref } from 'vue'
const props = defineProps<{ value: string[]; permissions: string[]; disabled?: boolean }>()
const emit = defineEmits<{ 'update:value': [value: string[]] }>()
const search = ref('')
const names: Record<string, string> = {
  system: '系统管理',
  merchant: '商户管理',
  channel: '支付中心',
  trade: '交易管理',
  ledger: '资金与对账'
}
const groups = computed(() =>
  Object.entries(names)
    .map(([prefix, name]) => ({
      name,
      permissions: props.permissions.filter(
        p => p.startsWith(prefix + ':') && p.includes(search.value.trim())
      )
    }))
    .filter(g => g.permissions.length)
)
</script>
<template>
  <n-tabs type="line">
    <n-tab-pane name="api" tab="API 权限">
      <n-input
        v-model:value="search"
        clearable
        placeholder="搜索权限标识"
        style="margin-bottom: 14px"
      />
      <n-checkbox-group
        :value="value"
        :disabled="disabled"
        @update:value="v => emit('update:value', v.map(String))"
      >
        <section v-for="group in groups" :key="group.name" class="permission-group">
          <h4>{{ group.name }}</h4>
          <n-checkbox
            v-for="permission in group.permissions"
            :key="permission"
            :value="permission"
            style="display: flex; margin: 10px 0"
            >{{ permission }}</n-checkbox
          >
        </section>
      </n-checkbox-group>
    </n-tab-pane>
    <n-tab-pane name="scope" tab="数据范围"
      ><div class="secondary-summary">
        <strong>按接口权限授权</strong>
        <p class="secondary-hint">
          当前管理员数据范围由服务端 API
          权限控制。商户账号始终限制在所属商户；不提供尚未实现的团队数据范围配置。
        </p>
      </div></n-tab-pane
    >
  </n-tabs>
</template>
<style scoped>
.permission-group {
  padding: 10px 14px;
  border: 1px solid #e4e9e6;
  border-radius: 5px;
  margin-bottom: 12px;
}
.permission-group h4 {
  margin: 0 0 12px;
  font-size: 14px;
}
.permission-group :deep(.n-checkbox__label) {
  overflow-wrap: anywhere;
  font-size: 12px;
}
</style>
