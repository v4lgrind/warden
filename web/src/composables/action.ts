import { ref } from 'vue'
import { useErrorText } from './errors'

/** Runs a server action and keeps a translated error to show next to its button. */
export function useAction() {
  const errorText = useErrorText()
  const error = ref('')
  const busy = ref(false)
  async function run(fn: () => Promise<unknown>) {
    error.value = ''
    busy.value = true
    try {
      await fn()
    } catch (e) {
      error.value = errorText(e)
    } finally {
      busy.value = false
    }
  }
  return { run, error, busy }
}
