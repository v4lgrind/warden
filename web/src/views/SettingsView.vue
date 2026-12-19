<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getSettings, getVersion, type WardenSettings } from '@/api/wardenSettings'
import { useSettingsError } from '@/composables/settingsError'
import AccountSettings from '@/components/settings/AccountSettings.vue'
import GeneralSettings from '@/components/settings/GeneralSettings.vue'
import NotificationSettings from '@/components/settings/NotificationSettings.vue'
import SsoSettings from '@/components/settings/SsoSettings.vue'

// Warden's own settings, written to warden.yaml: sign-in, notifications and
// the rest. Values forced by the environment are read-only.
const route = useRoute()
const { t } = useI18n()
const errors = useSettingsError()

const settings = ref<WardenSettings | null>(null)
const error = ref('')
const version = ref('')

onMounted(async () => {
  // Informative only: without an answer the line stays hidden.
  getVersion().then((h) => (version.value = h.version), () => {})
  try {
    settings.value = await getSettings()
  } catch (e) {
    error.value = errors.fromError(e)
  }
})

// Back from the provider: ?sso=linked or ?sso_error=<code>.
const ssoMessage = computed(() => {
  if (route.query.sso === 'linked') return t('settings.sso.linked_now')
  const code = route.query.sso_error
  return typeof code === 'string' ? errors.text(code) : ''
})

const configError = computed(() => {
  const ce = settings.value?.configError
  if (!ce) return ''
  const reason = errors.text(ce.code)
  return ce.line ? t('settings.config_error_line', { line: ce.line, reason }) : t('settings.config_error', { reason })
})
</script>

<template>
  <main class="page">
    <h1>{{ $t('nav.settings') }}</h1>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <template v-if="settings">
      <p v-if="settings.restartRequired" class="banner" role="status" data-test="restart-required">{{ $t('settings.restart_required') }}</p>
      <p v-if="configError" class="banner bad" role="alert" data-test="config-error">{{ configError }}</p>
      <AccountSettings />
      <SsoSettings :settings="settings" :message="ssoMessage" @saved="settings = $event" />
      <NotificationSettings :settings="settings" @saved="settings = $event" />
      <GeneralSettings :settings="settings" @saved="settings = $event" />
    </template>
    <p v-if="version" class="version" data-test="version">Warden {{ version }}</p>
  </main>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
  max-width: var(--content-max);
  margin: 0 auto;
  padding: 0 var(--s-12) var(--s-12);
}
h1 {
  font-size: var(--fs-3xl);
  font-weight: 800;
  letter-spacing: -0.015em;
}
@media (max-width: 719px) {
  .page {
    padding: 0 var(--s-5) calc(var(--rail-h) + var(--s-8) + env(safe-area-inset-bottom));
  }
}
.banner {
  padding: var(--s-3) var(--s-4);
  border-radius: var(--r-control);
  background: var(--warn-tint);
  font-weight: 700;
}
.banner.bad,
.error {
  color: var(--bad);
}
.banner.bad {
  background: var(--bad-tint);
}
.version {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
</style>
