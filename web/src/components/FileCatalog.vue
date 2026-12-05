<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { useOperationNotice } from '../shared/operationMessages'
import { computed, h, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NModal,
  NSpin,
  NSpace,
  type DataTableColumns
} from 'naive-ui'
import { api, downloadCatalogFile, uploadCatalogFile, has, type Identity } from '../api'
import type { Row } from '../shared/operations'
const feedback = useOperationMessages()
const props = defineProps<{ identity: Identity }>()
const rows = ref<Row[]>([]),
  filename = ref(''),
  loading = ref(false),
  error = ref(''),
  notice = ref(''),
  next = ref(''),
  cursor = ref(''),
  history = ref<string[]>([]),
  show = ref(false),
  file = ref<File | null>(null),
  busy = ref(false),
  downloading = ref('')
const writable = computed(() => has(props.identity, 'system:file:write'))
let generation = 0
async function load(reset = false) {
  if (reset) {
    cursor.value = ''
    history.value = []
  }
  const id = ++generation
  loading.value = true
  error.value = ''
  rows.value = []
  next.value = ''
  try {
    const r = await api<{ items: Row[]; next_id: string }>('file.list', {
      filename: filename.value.trim(),
      before_id: cursor.value
    })
    if (id === generation) {
      rows.value = r.items
      next.value = r.next_id
    }
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) loading.value = false
  }
}
function page(forward: boolean) {
  if (loading.value) return
  if (forward && next.value) {
    history.value.push(cursor.value)
    cursor.value = next.value
  } else if (!forward && history.value.length) {
    cursor.value = history.value.pop() ?? ''
  } else return
  void load()
}
function choose(e: Event) {
  const selected = (e.target as HTMLInputElement).files?.[0]
  selectFile(selected)
}
function dropFile(e: DragEvent) {
  if (!busy.value) selectFile(e.dataTransfer?.files?.[0])
}
function selectFile(selected?: File) {
  file.value = selected ?? null
  error.value = ''
  if (selected && (selected.size < 1 || selected.size > 10 * 1024 * 1024)) {
    file.value = null
    error.value = '文件须为 1 字节至 10 MiB'
  }
}
async function upload() {
  if (!file.value || busy.value || !writable.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    await uploadCatalogFile(file.value)
    show.value = false
    file.value = null
    await load(true)
    notice.value = '已上传并登记'
  } catch (e) {
    error.value = (e as Error).message + '；若结果未确认，请先刷新目录。'
  } finally {
    busy.value = false
  }
}
async function download(r: Row) {
  if (downloading.value) return
  downloading.value = r.file_id
  error.value = ''
  try {
    await downloadCatalogFile(r.file_id, r.filename)
  } catch (e) {
    feedback.error((e as Error).message)
  } finally {
    downloading.value = ''
  }
}
const columns: DataTableColumns<Row> = [
  { title: '文件名', key: 'filename', minWidth: 180 },
  { title: '类型', key: 'mime_type', width: 130 },
  { title: '字节数', key: 'byte_size', width: 110 },
  { title: 'SHA-256', key: 'sha256', minWidth: 200, ellipsis: { tooltip: true } },
  { title: '上传人 ID', key: 'actor_id', width: 100 },
  { title: '创建时间', key: 'created_at', minWidth: 180 },
  {
    title: '操作',
    key: 'download',
    width: 100,
    render: r =>
      h(
        NButton,
        {
          text: true,
          type: 'primary',
          loading: downloading.value === r.file_id,
          disabled: !!downloading.value,
          onClick: () => download(r)
        },
        () => '下载'
      )
  }
]
onMounted(() => load(true))
onUnmounted(() => {
  generation++
  file.value = null
})
useOperationNotice(notice)
</script>
<template>
  <section class="surface-card">
    <n-alert type="info" class="page-notice"
      >支持 PDF、PNG、JPEG、纯文本/标准 CSV，最大 10
      MiB。上传必须通过内容类型检查和主备存储；下载前校验
      SHA-256。系统不提供恶意文件检测。案件附件仍在原有案件权限范围内独立管理。</n-alert
    ><n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert
    ><n-space class="page-notice"
      ><n-input
        v-model:value="filename"
        placeholder="文件名筛选"
        @keyup.enter="load(true)"
      /><n-button :loading="loading" @click="load(true)">查询</n-button
      ><n-button
        v-if="writable"
        type="primary"
        @click="
          show = true;
          file = null;
          error = '';
        "
        >上传文件</n-button
      ></n-space
    ><n-data-table
      :data="rows"
      :columns="columns"
      :loading="loading"
      :pagination="false"
      :scroll-x="1050"
      size="small"
    /><n-space justify="end" style="margin-top: 12px"
      ><n-button :disabled="loading || !history.length" @click="page(false)">上一页</n-button
      ><n-button :disabled="loading || !next" @click="page(true)">下一页</n-button></n-space
    >
  </section>
  <n-modal class="secondary-dialog"
    :show="show"
    preset="card"
    title="安全上传文件"
    style="width: min(480px, 94vw)"
    :mask-closable="false"
    :closable="false"
    ><label class="secondary-upload" @dragover.prevent @drop.prevent="dropFile">
      <svg width="36" height="36" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M7 18H6a4 4 0 0 1-.5-8A6.5 6.5 0 0 1 18 8a5 5 0 0 1 0 10h-1M12 21V9m-4 4 4-4 4 4" /></svg>
      <strong>将文件拖到此处，或点击选择文件</strong><small>PDF、PNG、JPEG、TXT、CSV · 最大 10 MiB</small>
      <input type="file" accept=".pdf,.png,.jpg,.jpeg,.txt,.csv" :disabled="busy" @change="choose" />
    </label>
    <div v-if="file" class="secondary-summary"><n-spin :show="busy"><strong>{{ file.name }}</strong><p class="secondary-hint">{{ (file.size / 1024).toFixed(1) }} KiB · {{ busy ? '正在上传并校验主备存储…' : '待上传' }}</p></n-spin></div>
    <n-alert v-if="error" type="error">{{ error }}</n-alert
    ><template #footer
      ><n-space justify="end"
        ><n-button
          :disabled="busy"
          @click="
            show = false;
            file = null;
          "
          >取消</n-button
        ><n-button type="primary" :disabled="!file" :loading="busy" @click="upload"
          >确认上传</n-button
        ></n-space
      ></template
    ></n-modal
  >
</template>
