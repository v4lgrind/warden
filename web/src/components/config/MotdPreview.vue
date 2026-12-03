<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ text: string }>()

// Minecraft's § colour codes, as the server list renders them.
const COLORS: Record<string, string> = {
  '0': '#000000', '1': '#0000aa', '2': '#00aa00', '3': '#00aaaa', '4': '#aa0000', '5': '#aa00aa', '6': '#ffaa00', '7': '#aaaaaa',
  '8': '#555555', '9': '#5555ff', a: '#55ff55', b: '#55ffff', c: '#ff5555', d: '#ff55ff', e: '#ffff55', f: '#ffffff',
}

const parts = computed(() => {
  const out: { text: string; color?: string; bold: boolean; italic: boolean }[] = []
  let color: string | undefined
  let bold = false
  let italic = false
  const segments = props.text.split(/(§.)/)
  for (const s of segments) {
    if (/^§.$/.test(s)) {
      const c = s[1]!.toLowerCase()
      if (COLORS[c]) [color, bold, italic] = [COLORS[c], false, false]
      else if (c === 'l') bold = true
      else if (c === 'o') italic = true
      else if (c === 'r') [color, bold, italic] = [undefined, false, false]
      continue
    }
    if (s) out.push({ text: s, color, bold, italic })
  }
  return out
})
</script>

<template>
  <p class="motd" aria-hidden="true">
    <span v-for="(p, i) in parts" :key="i" :style="{ color: p.color, fontWeight: p.bold ? 800 : undefined, fontStyle: p.italic ? 'italic' : undefined }">{{ p.text }}</span>
  </p>
</template>

<style scoped>
/* The server list's own look: light text on a dark slab, whatever the theme. */
.motd {
  margin-top: 6px;
  padding: 8px 12px;
  border-radius: 10px;
  background: #1f1d1a;
  color: #aaaaaa;
  font: 600 var(--fs-sm) / 1.4 ui-monospace, 'SFMono-Regular', Menlo, monospace;
  overflow-wrap: anywhere;
}
</style>
