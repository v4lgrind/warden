<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpCircle } from 'lucide-vue-next'
import type { ModEntry } from '@/api/mods'
import { useFormat } from '@/composables/format'
import BaseButton from './BaseButton.vue'

// One mod the admin asked for: its pinned version and what the last check found.
const props = defineProps<{ entry: ModEntry; soon: boolean; busy?: boolean }>()
defineEmits<{ update: []; reenable: [] }>()
const { relative } = useFormat()
const { t } = useI18n()

const name = computed(() => props.entry.label || props.entry.ref.split('/').pop()!.split(':')[0])
const version = computed(() =>
  props.entry.versionType === 'beta' ? `${props.entry.versionLabel} ${t('mods.beta')}` : props.entry.versionLabel,
)
const incompatible = computed(() => !props.entry.enabled && props.entry.incompatibleFor !== '')
// The update a click installs: not for a locked mod, not for one switched off for lack of a version.
const offered = computed(() => (props.entry.fixed || incompatible.value ? null : props.entry.update))
</script>

<template>
  <div class="entry-row" :class="{ off: !entry.enabled }">
    <div class="main">
      <p class="name">
        <a v-if="entry.pageUrl" :href="entry.pageUrl" target="_blank" rel="noopener noreferrer"><strong>{{ name }}</strong></a>
        <strong v-else>{{ name }}</strong>
        <span v-if="entry.versionLabel" class="version" data-test="entry-version">{{ version }}</span>
        <span class="tag">{{ $t(`mods.source.${entry.source}`) }}</span>
        <span v-if="entry.fixed" class="tag" :title="$t('mods.fixed_help')">{{ $t('mods.fixed') }}</span>
        <span v-if="soon" class="tag soon">{{ $t('mods.next_start') }}</span>
      </p>
      <div class="actions"><slot /></div>
    </div>
    <p v-if="offered" class="update">
      <span class="badge" data-test="entry-update">
        <ArrowUpCircle :size="16" aria-hidden="true" />
        {{ $t('mods.update_badge', { version: offered.label, when: relative(offered.date) }) }}
      </span>
      <BaseButton data-test="entry-update-btn" :loading="busy" :aria-label="$t('mods.update_one', { name })" @click="$emit('update')">
        {{ $t('mods.update') }}
      </BaseButton>
    </p>
    <p v-else-if="entry.fixed && entry.update" class="meta" data-test="entry-update-quiet">
      {{ $t('mods.update_quiet', { version: entry.update.label }) }}
    </p>
    <template v-if="incompatible">
      <p class="meta strong" data-test="entry-incompatible">{{ $t('mods.incompatible', { mc: entry.incompatibleFor }) }}</p>
      <p v-if="entry.update" class="update">
        <span class="meta">{{ $t('mods.compatible_again') }}</span>
        <BaseButton data-test="entry-reenable" :loading="busy" @click="$emit('reenable')">{{ $t('mods.reenable') }}</BaseButton>
      </p>
    </template>
  </div>
</template>

<style scoped>
.entry-row {
  display: flex;
  flex-direction: column;
  gap: var(--s-2);
}
.off .name {
  opacity: 0.55;
}
.main {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
}
.name {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--s-2);
  min-width: 0;
  overflow-wrap: anywhere;
}
.name a {
  color: inherit;
}
.version,
.meta {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.strong {
  font-weight: 700;
}
.actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: var(--s-2);
}
.tag {
  padding: 0 var(--s-2);
  border-radius: 999px;
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.tag.soon {
  color: var(--ink);
}
.update {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-3);
}
.badge {
  display: inline-flex;
  align-items: center;
  gap: var(--s-1);
  color: var(--action);
  font-size: var(--fs-sm);
  font-weight: 700;
}
</style>
