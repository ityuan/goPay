<script setup lang="ts">
import { computed, ref } from 'vue'
import { NEmpty, NSkeleton } from 'naive-ui'
import { exactMoney, trendPoints } from './dashboardModel'
import type { Row } from './operations'
const props = defineProps<{ data: Row | null; loading: boolean; title: string }>()
const mode = ref<'amount' | 'count'>('amount'),
  active = ref(-1)
const points = computed(() => trendPoints(props.data))
const values = computed(() =>
  points.value.map(p => ({
    current: mode.value === 'amount' ? Number(p.currentAmount) : p.currentCount,
    previous: mode.value === 'amount' ? Number(p.previousAmount) : p.previousCount
  }))
)
const maximum = computed(() => Math.max(1, ...values.value.flatMap(p => [p.current, p.previous])))
const nonempty = computed(() => values.value.some(p => p.current > 0 || p.previous > 0))
const x = (i: number) => 58 + (i / Math.max(1, points.value.length - 1)) * 806
const y = (v: number) => 220 - (v / maximum.value) * 170
const line = (kind: 'current' | 'previous') =>
  values.value.map((v, i) => `${i ? 'L' : 'M'}${x(i)},${y(v[kind])}`).join(' ')
const area = computed(() =>
  values.value.length ? line('current') + ` L${x(values.value.length - 1)},220 L58,220 Z` : ''
)
const selected = computed(() => points.value[active.value])
function point(event: PointerEvent) {
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  const position = ((event.clientX - rect.left) / rect.width) * 900
  active.value = Math.max(
    0,
    Math.min(
      points.value.length - 1,
      Math.round(((position - 58) / 806) * Math.max(1, points.value.length - 1))
    )
  )
}
function move(delta: number) {
  active.value = Math.max(
    0,
    Math.min(points.value.length - 1, (active.value < 0 ? 0 : active.value) + delta)
  )
}
const axis = (value: number) => {
  const n = mode.value === 'amount' ? value / 100 : value
  return (
    (mode.value === 'amount' ? '¥' : '') +
    (n >= 1e8
      ? (n / 1e8).toFixed(1) + '亿'
      : n >= 1e4
        ? (n / 1e4).toFixed(1) + '万'
        : Math.round(n).toLocaleString('zh-CN'))
  )
}
</script>
<template>
  <section class="dash-panel dashboard-trend">
    <div class="dash-panel-head">
      <h2>{{ title }}</h2>
      <div class="chart-switch" role="group" aria-label="趋势指标">
        <button :aria-pressed="mode === 'amount'" @click="mode = 'amount'">成功金额</button
        ><button :aria-pressed="mode === 'count'" @click="mode = 'count'">支付笔数</button>
      </div>
    </div>
    <div class="chart-legend">
      <span><i class="legend-current" />本期</span
      ><span><i class="legend-previous" />上期同期</span>
    </div>
    <n-skeleton v-if="loading && !data" height="228px" />
    <n-empty
      v-else-if="!nonempty"
      :description="data ? '所选时段暂无成功交易' : '趋势暂不可用'"
      class="dash-empty"
    />
    <div
      v-else
      class="trend-canvas"
      tabindex="0"
      role="group"
      aria-label="交易趋势，使用左右方向键查看各时段数据"
      @pointermove="point"
      @pointerleave="active = -1"
      @focus="active = points.length - 1"
      @blur="active = -1"
      @keydown.left.prevent="move(-1)"
      @keydown.right.prevent="move(1)"
    >
      <svg viewBox="0 0 900 260" role="img" :aria-label="title + '，本期与上期同期对比'">
        <g v-for="level in [0, 0.5, 1]" :key="level">
          <line
            x1="58"
            :y1="y(level * maximum)"
            x2="864"
            :y2="y(level * maximum)"
            stroke="#e7ede9"
          />
          <text x="49" :y="y(level * maximum) + 4" text-anchor="end" class="chart-label">
            {{ axis(level * maximum) }}
          </text>
        </g>
        <path :d="area" fill="#edf8f1" />
        <path
          :d="line('previous')"
          stroke="#98a6a0"
          stroke-width="2"
          stroke-dasharray="5 5"
          fill="none"
        />
        <path
          :d="line('current')"
          stroke="#079447"
          stroke-width="2.5"
          fill="none"
          stroke-linejoin="round"
        />
        <template v-for="(p, i) in points" :key="i">
          <text
            v-if="i % Math.max(1, Math.ceil(points.length / 7)) === 0 || i === points.length - 1"
            :x="x(i)"
            y="245"
            text-anchor="middle"
            class="chart-label"
          >
            {{ p.label }}
          </text>
        </template>
        <g v-if="active >= 0 && values[active]">
          <line
            :x1="x(active)"
            :x2="x(active)"
            y1="40"
            y2="220"
            stroke="#abc7b6"
            stroke-dasharray="3 3"
          />
          <circle :cx="x(active)" :cy="y(values[active].current)" r="4" fill="#079447" />
        </g>
      </svg>
      <div v-if="selected" class="chart-tooltip" aria-live="polite">
        <strong>{{ selected.label }}（北京时间）</strong
        ><span
          >本期
          {{
            mode === 'amount' ? exactMoney(selected.currentAmount) : selected.currentCount + ' 笔'
          }}</span
        ><span
          >上期
          {{
            mode === 'amount' ? exactMoney(selected.previousAmount) : selected.previousCount + ' 笔'
          }}</span
        >
      </div>
    </div>
    <p class="dash-note">按支付成功时间统计；上期取相同长度、相同截止进度的时间段。</p>
  </section>
</template>
<style scoped>
.dashboard-trend {
  min-width: 0;
}
.chart-switch {
  display: flex;
  border: 1px solid #dce5df;
  border-radius: 5px;
  overflow: hidden;
}
.chart-switch button {
  border: 0;
  background: white;
  padding: 6px 12px;
  color: #40554a;
  font-size: 12px;
  cursor: pointer;
}
.chart-switch button[aria-pressed='true'] {
  background: #079447;
  color: white;
}
.chart-legend {
  display: flex;
  justify-content: flex-end;
  gap: 20px;
  color: #64756b;
  font-size: 12px;
  margin-bottom: 4px;
}
.chart-legend span {
  display: flex;
  align-items: center;
  gap: 7px;
}
.chart-legend i {
  width: 20px;
  height: 0;
  border-top: 2px solid #079447;
}
.chart-legend .legend-previous {
  border-top: 2px dashed #98a6a0;
}
.trend-canvas {
  position: relative;
  outline-offset: 3px;
  min-height: 205px;
}
.trend-canvas svg {
  width: 100%;
  height: auto;
  display: block;
  min-height: 205px;
}
.chart-label {
  font: 12px system-ui;
  fill: #5c6e63;
}
.chart-tooltip {
  position: absolute;
  right: 20px;
  top: 12px;
  display: grid;
  gap: 6px;
  padding: 10px 13px;
  border: 1px solid #dce5df;
  border-radius: 5px;
  background: #fffffff5;
  color: #355341;
  font-size: 12px;
  pointer-events: none;
  box-shadow: 0 4px 12px #182d2512;
}
.chart-tooltip strong {
  font-weight: 600;
}
.dash-note {
  margin-top: 2px;
}
.chart-switch button:focus-visible,
.trend-canvas:focus-visible {
  outline: 2px solid #079447;
  outline-offset: 2px;
}
@media (max-width: 700px) {
  .chart-switch button {
    padding: 6px 8px;
  }
  .chart-tooltip {
    right: 8px;
    top: 8px;
  }
  .trend-canvas svg {
    min-height: 175px;
  }
  .trend-canvas {
    min-height: 175px;
  }
}
</style>
