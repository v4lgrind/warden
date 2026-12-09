<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useErrorText } from '@/composables/errors'
import { authMethods } from '@/api/wardenSettings'
import { ApiError } from '@/api/client'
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
const sso = ref<{ enabled: boolean; name: string } | null>(null)

onMounted(async () => {
  // Back from the provider with ?sso_error=<code>.
  const code = route.query.sso_error
  if (typeof code === 'string') formError.value = errorText(new ApiError(0, code))
  sso.value = await authMethods().then((m) => m.sso, () => null)
})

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
    <template v-if="sso?.enabled">
      <a class="sso" href="/api/auth/oidc/start" data-test="sso-login">{{ $t('auth.login.sso', { name: sso.name }) }}</a>
      <p class="or"><span>{{ $t('auth.login.or_password') }}</span></p>
    </template>
    <form class="form" novalidate @submit.prevent="submit">
      <TextField v-model="username" name="username" :label="$t('auth.username')" autocomplete="username" />
      <TextField v-model="password" name="password" type="password" :label="$t('auth.password')" autocomplete="current-password" />
      <p v-if="formError" class="form-error" role="alert" data-test="form-error">{{ formError }}</p>
      <BaseButton type="submit" :variant="sso?.enabled ? 'secondary' : 'primary'" :loading="busy">{{ $t('auth.login.submit') }}</BaseButton>
    </form>
  </AuthCard>
</template>

<style scoped>
.sso {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 48px;
  padding: 0 var(--s-5);
  border-radius: var(--r-pill);
  background: var(--action);
  color: var(--on-action);
  font-weight: 800;
  text-decoration: none;
}
.sso:focus-visible {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
}
.or {
  display: flex;
  align-items: center;
  gap: var(--s-3);
  margin: var(--s-5) 0 var(--s-4);
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.or::before,
.or::after {
  flex: 1;
  height: 1px;
  background: var(--line);
  content: '';
}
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
