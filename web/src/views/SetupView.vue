<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ApiError } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { useErrorText } from '@/composables/errors'
import AuthCard from '@/components/AuthCard.vue'
import BaseButton from '@/components/BaseButton.vue'
import TextField from '@/components/TextField.vue'

const MIN_PASSWORD = 10
const { t } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const errorText = useErrorText()

const code = ref('')
const username = ref('')
const password = ref('')
const errors = ref<Record<string, string>>({})
const formError = ref('')
const busy = ref(false)

async function submit() {
  errors.value = {}
  formError.value = ''
  if (!code.value.trim()) errors.value.code = t('errors.setup_code_invalid')
  if (!username.value.trim()) errors.value.username = t('errors.username_required')
  if ([...password.value].length < MIN_PASSWORD) errors.value.password = t('errors.password_too_short')
  if (Object.keys(errors.value).length) return
  busy.value = true
  try {
    await auth.setup(code.value.trim(), username.value.trim(), password.value)
    await router.replace('/')
  } catch (e) {
    if (e instanceof ApiError && e.field) errors.value[e.field] = errorText(e)
    else formError.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AuthCard :title="$t('auth.setup.title')" :lead="$t('auth.setup.lead')">
    <form class="form" novalidate @submit.prevent="submit">
      <TextField v-model="code" name="code" :label="$t('auth.setup.code')" autocomplete="off" :hint="$t('auth.setup.code_hint')" :error="errors.code" />
      <TextField v-model="username" name="username" :label="$t('auth.username')" autocomplete="username" :error="errors.username" />
      <TextField
        v-model="password"
        name="password"
        type="password"
        :label="$t('auth.password')"
        autocomplete="new-password"
        :hint="$t('auth.password_hint')"
        :error="errors.password"
      />
      <p v-if="formError" class="form-error" role="alert" data-test="form-error">{{ formError }}</p>
      <BaseButton type="submit" variant="primary" :loading="busy">{{ $t('auth.setup.submit') }}</BaseButton>
    </form>
  </AuthCard>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: var(--s-4);
}
.form-error {
  color: var(--bad);
  font-weight: 700;
}
</style>
