<script setup lang="ts">
import { computed } from 'vue'
import { ArrowUpCircle } from 'lucide-vue-next'
import { iconUrl, type InstalledMod } from '@/api/mods'
import { useFormat } from '@/composables/format'
import BaseButton from './BaseButton.vue'

// One jar found in mods/ (or plugins/): what it says about itself, and for a
// jar copied by hand, which project Warden knows it as.
const props = defineProps<{ serverId: string; mod: InstalledMod; busy?: boolean }>()
defineEmits<{ link: []; unlink: []; adopt: [] }>()
const { relative } = useFormat()
// The project's title only when it says more than the jar's own name.
const sameName = computed(() => (props.mod.project?.title ?? '').toLowerCase() === title.value.toLowerCase())
const manual = computed(() => props.mod.origin === 'manual' && !props.mod.unreadable)

const title = computed(() => props.mod.name || props.mod.file.replace(/\.jar(\.disabled)?$/, ''))
const initial = computed(() => title.value.charAt(0).toUpperCase())
</script>

<template>
  <li class="mod-row" :class="{ off: !mod.enabled }" data-test="mod-row" :data-file="mod.file">
    <img v-if="mod.hasIcon" class="icon" :src="iconUrl(serverId, mod.file)" alt="" loading="lazy" width="40" height="40" />
    <span v-else class="icon placeholder" aria-hidden="true">{{ initial }}</span>
    <div class="body">
      <p class="name">
        <strong>{{ title }}</strong>
        <span v-if="mod.version" class="version">{{ mod.version }}</span>
        <span v-if="!mod.enabled" class="tag" data-test="mod-off">{{ $t('mods.off') }}</span>
      </p>
      <p v-if="mod.unreadable" class="meta" data-test="mod-unreadable">{{ $t('mods.unreadable', { file: mod.file }) }}</p>
      <p v-else-if="mod.authors?.length" class="meta">{{ $t('mods.by', { authors: mod.authors.join(', ') }) }}</p>
      <p v-if="mod.pinDiffers" class="meta" data-test="mod-installed" :title="$t('mods.installed_help')">
        {{ $t('mods.installed', { version: mod.version || mod.file }) }}
      </p>
      <template v-if="manual && mod.project">
        <p class="meta" data-test="mod-project">
          <template v-if="mod.project.linked">{{ $t('mods.linked_to', { title: mod.project.title }) }}</template>
          <template v-else-if="sameName">{{ $t('mods.recognized', { source: $t(`mods.source.${mod.project.source}`) }) }}</template>
          <template v-else>{{ $t('mods.recognized_as', { source: $t(`mods.source.${mod.project.source}`), title: mod.project.title }) }}</template>
          <button v-if="mod.project.linked" type="button" class="text-btn" data-test="mod-unlink" @click="$emit('unlink')">
            {{ $t('mods.unlink') }}
          </button>
        </p>
        <p v-if="mod.project.update" class="update">
          <span class="badge" data-test="mod-update">
            <ArrowUpCircle :size="16" aria-hidden="true" />
            {{ $t('mods.update_badge', { version: mod.project.update.label, when: relative(mod.project.update.date) }) }}
          </span>
          <BaseButton data-test="mod-adopt" :loading="busy" @click="$emit('adopt')">{{ $t('mods.update') }}</BaseButton>
        </p>
      </template>
      <p v-else-if="manual && mod.enabled" class="update">
        <span class="meta" data-test="mod-unchecked">{{ $t('mods.unchecked') }}</span>
        <button type="button" class="text-btn" data-test="mod-link" @click="$emit('link')">{{ $t('mods.link') }}</button>
      </p>
      <p v-if="mod.dependencyOf.length" class="meta" data-test="mod-dependency-of">
        {{ $t('mods.dependency_of', { list: mod.dependencyOf.join(', ') }) }}
      </p>
      <details v-if="mod.description" class="description">
        <summary>{{ $t('mods.description') }}</summary>
        <p>{{ mod.description }}</p>
      </details>
    </div>
    <div class="actions"><slot /></div>
  </li>
</template>

<style scoped>
.mod-row {
  display: grid;
  grid-template-columns: 40px 1fr auto;
  align-items: start;
  gap: var(--s-3);
  padding: var(--s-3) 0;
  border-top: 1px solid var(--line);
}
.off .body,
.off .icon {
  opacity: 0.55;
}
.icon {
  width: 40px;
  height: 40px;
  border-radius: var(--r-control);
  object-fit: cover;
  image-rendering: pixelated;
}
.placeholder {
  display: grid;
  place-items: center;
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-weight: 800;
}
.body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.name {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--s-2);
}
.version,
.meta {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.tag {
  padding: 0 var(--s-2);
  border-radius: var(--r-pill, 999px);
  background: var(--surface-sunk);
  color: var(--ink-2);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.description summary {
  width: fit-content;
  color: var(--ink-2);
  font-size: var(--fs-sm);
  cursor: pointer;
}
.description p {
  margin-top: var(--s-1);
  font-size: var(--fs-sm);
}
.update {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s-3);
  margin-top: var(--s-1);
}
.badge {
  display: inline-flex;
  align-items: center;
  gap: var(--s-1);
  color: var(--action);
  font-size: var(--fs-sm);
  font-weight: 700;
}
.text-btn {
  margin-left: var(--s-2);
  padding: 0;
  border: 0;
  background: none;
  color: var(--action);
  font: 700 var(--fs-sm) var(--font);
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;
}
.update .text-btn {
  margin-left: 0;
}
.text-btn:focus-visible {
  outline: 3px solid var(--action-ring);
  outline-offset: 2px;
}
.actions {
  display: flex;
  align-items: center;
  gap: var(--s-2);
}
</style>
