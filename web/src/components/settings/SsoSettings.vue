<script setup lang="ts">
import { computed, ref, toRef } from 'vue'
import { Copy } from 'lucide-vue-next'
import { linkSso, patchSettings, unlinkSso, type WardenSettings } from '@/api/wardenSettings'
import { useSettingsDraft } from '@/composables/settingsDraft'
import { useSettingsError } from '@/composables/settingsError'
import { browser } from '@/lib/browser'
import BaseButton from '../BaseButton.vue'
import SettingInput from './SettingInput.vue'
import SettingsSection from './SettingsSection.vue'

// Sign-in with an OpenID Connect provider (Pocket ID): its settings, the
// callback address to give it, and linking the admin's account.
const props = defineProps<{ settings: WardenSettings; message?: string }>()
const emit = defineEmits<{ saved: [WardenSettings] }>()
const errors = useSettingsError()

const KEYS = ['oidc.enabled', 'oidc.issuer', 'oidc.client_id', 'oidc.client_secret', 'oidc.display_name']
const { draft, changes } = useSettingsDraft(toRef(props, 'settings'), KEYS, ['oidc.client_secret'])
const busy = ref(false)
const error = ref('')
const copied = ref(false)

const name = computed(() => String(props.settings.values['oidc.display_name'] || 'Pocket ID'))
const count = computed(() => Object.keys(changes.value).length)

async function save() {
  busy.value = true
  error.value = ''
  try {
    emit('saved', await patchSettings(changes.value))
  } catch (e) {
    error.value = errors.fromError(e)
  } finally {
    busy.value = false
  }
}

async function link() {
  busy.value = true
  error.value = ''
  try {
    const { url } = await linkSso()
    browser.go(url)
  } catch (e) {
    error.value = errors.fromError(e)
    busy.value = false
  }
}

async function unlink() {
  busy.value = true
  error.value = ''
  try {
    await unlinkSso()
    emit('saved', { ...props.settings, oidc: { ...props.settings.oidc, linked: null } })
  } catch (e) {
    error.value = errors.fromError(e)
  } finally {
    busy.value = false
  }
}

async function copy() {
  await navigator.clipboard?.writeText(props.settings.oidc.redirectUrl).catch(() => undefined)
  copied.value = true
  setTimeout(() => (copied.value = false), 2000)
}
</script>

<template>
  <SettingsSection id="sso" :title="$t('settings.sso.title')" :lead="$t('settings.sso.lead')" :error="error">
    <p v-if="message" class="message" role="status" data-test="sso-message">{{ message }}</p>

    <label class="check" :data-test="'setting-oidc.enabled'">
      <input v-model="draft['oidc.enabled']" type="checkbox" :disabled="!!settings.locked['oidc.enabled']" />
      <span>{{ $t('settings.sso.enabled') }}</span>
    </label>

    <div class="grid">
      <SettingInput v-model="draft['oidc.issuer'] as string" path="oidc.issuer" :settings="settings" :label="$t('settings.sso.issuer')" placeholder="https://id.example.org" />
      <SettingInput v-model="draft['oidc.display_name'] as string" path="oidc.display_name" :settings="settings" :label="$t('settings.sso.display_name')" />
      <SettingInput v-model="draft['oidc.client_id'] as string" path="oidc.client_id" :settings="settings" :label="$t('settings.sso.client_id')" />
      <SettingInput v-model="draft['oidc.client_secret'] as string | null" path="oidc.client_secret" :settings="settings" :label="$t('settings.sso.client_secret')" secret />
    </div>

    <div class="redirect">
      <span class="label">{{ $t('settings.sso.redirect') }}</span>
      <template v-if="settings.oidc.redirectUrl">
        <span class="copy-row">
          <code data-test="sso-redirect">{{ settings.oidc.redirectUrl }}</code>
          <BaseButton @click="copy">
            <Copy :size="16" aria-hidden="true" />
            {{ copied ? $t('settings.copied') : $t('settings.copy') }}
          </BaseButton>
        </span>
      </template>
      <p v-else class="note" data-test="sso-redirect">{{ $t('settings.sso.needs_public_url') }}</p>
    </div>

    <div class="account">
      <span class="label">{{ $t('settings.sso.account') }}</span>
      <p v-if="settings.oidc.subjectFromFile" class="note">{{ $t('settings.sso.subject_from_file') }}</p>
      <template v-else-if="settings.oidc.linked">
        <p data-test="sso-linked">{{ $t('settings.sso.linked', { name }) }}</p>
        <p class="subject">
          <span>{{ $t('settings.sso.subject') }}</span>
          <code data-test="sso-subject">{{ settings.oidc.linked.subject }}</code>
        </p>
        <BaseButton data-test="sso-unlink" :loading="busy" @click="unlink">{{ $t('settings.sso.unlink') }}</BaseButton>
      </template>
      <template v-else>
        <p class="note">{{ $t('settings.sso.not_linked') }}</p>
        <BaseButton data-test="sso-link" :loading="busy" :disabled="count > 0" @click="link">{{ $t('settings.sso.link', { name }) }}</BaseButton>
        <p v-if="count > 0" class="note">{{ $t('settings.sso.save_first') }}</p>
      </template>
    </div>

    <template #footer>
      <BaseButton data-test="sso-save" variant="primary" :loading="busy" :disabled="!count" @click="save">{{ $t('settings.save') }}</BaseButton>
    </template>
  </SettingsSection>
</template>

<style scoped>
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: var(--s-4);
}
.check {
  display: flex;
  align-items: center;
  gap: var(--s-2);
  font-weight: 700;
}
.check input {
  width: 20px;
  height: 20px;
  accent-color: var(--action);
}
.redirect,
.account {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--s-2);
}
.label {
  font-size: var(--fs-sm);
  font-weight: 700;
}
.copy-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-2);
}
code {
  padding: var(--s-2) var(--s-3);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
  font-family: var(--font-mono);
  font-size: var(--fs-sm);
  overflow-wrap: anywhere;
}
.subject {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--s-2);
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.subject code {
  padding: 2px var(--s-2);
  font-size: var(--fs-xs);
}
.note {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.message {
  padding: var(--s-3) var(--s-4);
  border-radius: var(--r-control);
  background: var(--surface-sunk);
  font-weight: 700;
}
</style>
