<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'
import { changePassword, logoutOthers } from '@/api/wardenSettings'
import { useAuthStore } from '@/stores/auth'
import { useErrorText } from '@/composables/errors'
import BaseButton from '../BaseButton.vue'
import TextField from '../TextField.vue'
import SettingsSection from './SettingsSection.vue'

// The admin's own account: changing the password, which signs the other
// devices out, or only signing them out.
const MIN_PASSWORD = 10
const { t } = useI18n()
const auth = useAuthStore()
const errorText = useErrorText()

const current = ref('')
const password = ref('')
const errors = ref<Record<string, string>>({})
const error = ref('')
const message = ref('')
const busy = ref<'' | 'password' | 'others'>('')

async function run(what: 'password' | 'others', action: () => Promise<unknown>, done: string) {
  errors.value = {}
  error.value = ''
  message.value = ''
  busy.value = what
  try {
    await action()
    message.value = done
  } catch (e) {
    if (e instanceof ApiError && e.field) errors.value[e.field] = errorText(e)
    else error.value = errorText(e)
  } finally {
    busy.value = ''
  }
}

async function save() {
  if ([...password.value].length < MIN_PASSWORD) {
    errors.value = { password: t('errors.password_too_short') }
    return
  }
  await run('password', () => changePassword(current.value, password.value), t('settings.account.changed'))
  if (message.value) current.value = password.value = ''
}
</script>

<template>
  <SettingsSection id="account" :title="$t('settings.account.title')" :lead="$t('settings.account.lead')" :error="error">
    <p v-if="message" class="message" role="status" data-test="account-message">{{ message }}</p>
    <form id="account-form" class="grid" novalidate @submit.prevent="save">
      <!-- For password managers: whose password this is. -->
      <input class="username" type="text" autocomplete="username" :value="auth.username" readonly tabindex="-1" aria-hidden="true" />
      <TextField
        v-model="current"
        name="current"
        type="password"
        :label="$t('settings.account.current')"
        autocomplete="current-password"
        :error="errors.current"
      />
      <TextField
        v-model="password"
        name="password"
        type="password"
        :label="$t('settings.account.new')"
        autocomplete="new-password"
        :hint="$t('auth.password_hint')"
        :error="errors.password"
      />
    </form>
    <template #footer>
      <BaseButton data-test="account-logout-others" :loading="busy === 'others'" :disabled="!!busy" @click="run('others', logoutOthers, $t('settings.account.others_done'))">
        {{ $t('settings.account.logout_others') }}
      </BaseButton>
      <BaseButton
        data-test="account-save"
        type="submit"
        form="account-form"
        variant="primary"
        :loading="busy === 'password'"
        :disabled="!!busy || !current || !password"
      >
        {{ $t('settings.save') }}
      </BaseButton>
    </template>
  </SettingsSection>
</template>

<style scoped>
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: var(--s-4);
}
.username {
  display: none;
}
.message {
  padding: var(--s-3) var(--s-4);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
  font-weight: 700;
}
</style>
