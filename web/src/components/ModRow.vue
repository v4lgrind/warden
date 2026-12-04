<script setup lang="ts">
import { computed } from 'vue'
import { iconUrl, type InstalledMod } from '@/api/mods'

// One jar found in mods/ (or plugins/): what it says about itself.
const props = defineProps<{ serverId: string; mod: InstalledMod }>()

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
.actions {
  display: flex;
  align-items: center;
  gap: var(--s-2);
}
</style>
