<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useErrorText } from '@/composables/errors'
import AuthCard from '@/components/AuthCard.vue'
import BaseButton from '@/components/BaseButton.vue'
import TextField from '@/components/TextField.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const errorText = useErrorText()

const username = ref('')
const password = ref('')
const formError = ref('')
const busy = ref(false)

/** Only follow same-app paths, never an absolute URL smuggled into ?next=. */
function nextPath(): string {
  const next = route.query.next
  return typeof next === 'string' && next.startsWith('/') && !next.startsWith('//') ? next : '/'
}

async function submit() {
  formError.value = ''
  busy.value = true
  try {
    await auth.login(username.value.trim(), password.value)
    await router.replace(nextPath())
  } catch (e) {
    formError.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AuthCard :title="$t('auth.login.title')" :lead="$t('auth.login.lead')">
    <form class="form" novalidate @submit.prevent="submit">
      <TextField v-model="username" name="username" :label="$t('auth.username')" autocomplete="username" />
      <TextField v-model="password" name="password" type="password" :label="$t('auth.password')" autocomplete="current-password" />
      <p v-if="formError" class="form-error" role="alert" data-test="form-error">{{ formError }}</p>
      <BaseButton type="submit" variant="primary" :loading="busy">{{ $t('auth.login.submit') }}</BaseButton>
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
