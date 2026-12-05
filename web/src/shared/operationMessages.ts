import { watch, type Ref } from 'vue'
import { useMessage } from 'naive-ui'

// Keep feedback within the application's provider so it survives editor closure
// and navigation. Form validation stays inline at the call site.
export function useOperationMessages() {
  const message = useMessage()
  return {
    success: (text: string) => message.success(text, { duration: 3500, closable: false }),
    info: (text: string) => message.info(text, { duration: 5000, closable: false }),
    error: (text: string) => message.error(text, { duration: 7000, closable: false })
  }
}

export function useOperationNotice(value: Ref<string>) {
  const message = useOperationMessages()
  watch(value, text => { if (text) message.success(text) }, { flush: 'sync' })
}

export function useOperationError(value: Ref<string>) {
  const message = useOperationMessages()
  watch(value, text => { if (text) message.error(text) }, { flush: 'sync' })
}
