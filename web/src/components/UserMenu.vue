<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { CircleUserRound, LogOut } from 'lucide-vue-next'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()
const open = ref(false)
const root = ref<HTMLElement>()

async function logout() {
  open.value = false
  await auth.logout()
  await router.push('/login')
}

function onDocClick(e: MouseEvent) {
  if (open.value && root.value && !root.value.contains(e.target as Node)) open.value = false
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') open.value = false
}
onMounted(() => {
  document.addEventListener('click', onDocClick)
  document.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  document.removeEventListener('click', onDocClick)
  document.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div ref="root" class="menu">
    <button
      type="button"
      class="trigger"
      data-test="user-menu"
      :aria-expanded="open"
      aria-haspopup="true"
      :aria-label="$t('auth.menu_label', { name: auth.username })"
      @click="open = !open"
    >
      <CircleUserRound :size="20" aria-hidden="true" />
      <span class="name">{{ auth.username }}</span>
    </button>
    <div v-if="open" class="pop">
      <button type="button" class="item" data-test="logout" @click="logout">
        <LogOut :size="18" aria-hidden="true" />
        {{ $t('auth.logout') }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.menu {
  position: relative;
}
.trigger {
  display: inline-flex;
  align-items: center;
  gap: var(--s-2);
  min-height: 38px;
  padding: 0 var(--s-3);
  border: 0;
  border-radius: var(--r-pill);
  background: var(--surface);
  box-shadow: var(--shadow-card);
  color: var(--ink);
  font: 700 var(--fs-sm) var(--font);
  cursor: pointer;
}
.trigger:hover {
  background: var(--surface-sunk);
}
.name {
  max-width: 12ch;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pop {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  z-index: 20;
  min-width: 200px;
  padding: 6px;
  border: 1px solid var(--line);
  border-radius: var(--r-control);
  background: var(--surface);
}
.item {
  display: flex;
  align-items: center;
  gap: var(--s-2);
  width: 100%;
  min-height: 40px;
  padding: 0 var(--s-3);
  border: 0;
  border-radius: 10px;
  background: transparent;
  color: var(--ink);
  font: 700 var(--fs-md) var(--font);
  text-align: left;
  cursor: pointer;
}
.item:hover {
  background: var(--surface-sunk);
}
@media (max-width: 719px) {
  .name {
    display: none;
  }
}
</style>
