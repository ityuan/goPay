<script setup lang="ts">
defineProps<{ kind: string }>()
const paths: Record<string, string> = {
  orders: 'M6 3h12v18H6z M9 8h6M9 12h6M9 16h4',
  refunds: 'M8 7H4V3M4 7a8 8 0 1 1-1 7',
  funds: 'M3 5h18v14H3zM3 9h18M7 14h3',
  docs: 'M12 5c-4-3-8-2-9-1v15c2-1 6-2 9 0 3-2 7-1 9 0V4c-2-1-6-2-9 1v14',
  notify: 'M18 8a6 6 0 0 0-12 0c0 8-3 7-3 9h18c0-2-3-1-3-9M10 21h4',
  transfer: 'M3 7h17l-4-4M21 17H4l4 4',
  check: 'M5 12l4 4L19 6',
  refresh: 'M20 7a8 8 0 1 0 1 7M20 3v5h-5',
  info: 'M12 11v6M12 7v1',
  arrow: 'M9 5l7 7-7 7'
}
</script>
<template>
  <svg
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.7"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <circle v-if="kind === 'info'" cx="12" cy="12" r="9" />
    <path :d="paths[kind] || paths.orders" />
  </svg>
</template>
