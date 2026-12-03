<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Download, HardDrive } from 'lucide-vue-next'
import { DISK_LOW, deleteArchive, downloadUrl, getOverview, type BackupOverview } from '@/api/backups'
import { useErrorText } from '@/composables/errors'
import { useFormat } from '@/composables/format'
import InlineConfirm from '@/components/InlineConfirm.vue'

// Every server's backups at a glance, and what deleted servers left behind.
const errorText = useErrorText()
const { bytes, dateTime, relative } = useFormat()
const data = ref<BackupOverview | null>(null)
const error = ref('')
const confirming = ref<number | null>(null)
const erasing = ref(false)

async function load() {
  try {
    data.value = await getOverview()
    error.value = ''
  } catch (e) {
    error.value = errorText(e)
  }
}
onMounted(load)

async function erase(id: number) {
  erasing.value = true
  try {
    await deleteArchive(id)
    confirming.value = null
    await load()
  } catch (e) {
    error.value = errorText(e)
  } finally {
    erasing.value = false
  }
}

const diskLow = computed(() => {
  const d = data.value?.disk
  return !!d && d.totalBytes > 0 && d.freeBytes / d.totalBytes < DISK_LOW
})
</script>

<template>
  <main class="page">
    <header class="head">
      <h1>{{ $t('nav.backups') }}</h1>
      <p v-if="data" class="disk" :class="{ low: diskLow }">
        <HardDrive :size="16" aria-hidden="true" />
        {{
          diskLow
            ? $t('backups.disk_low', { free: bytes(data.disk.freeBytes) })
            : $t('backups.disk', { free: bytes(data.disk.freeBytes), total: bytes(data.disk.totalBytes) })
        }}
      </p>
    </header>
    <p v-if="error" class="error" role="alert">{{ error }}</p>

    <section v-if="data" class="card">
      <p v-if="!data.servers.length" class="empty">{{ $t('backups.overview_empty') }}</p>
      <ul v-else class="rows">
        <li v-for="s in data.servers" :key="s.id" data-test="server-backups">
          <div>
            <RouterLink :to="`/servers/${s.id}/backups`" class="name">{{ s.name }}</RouterLink>
            <p class="meta">
              {{ $t('backups.count', { n: s.count, size: bytes(s.sizeBytes) }, s.count) }}
            </p>
          </div>
          <div class="times">
            <p>{{ s.lastOk ? $t('backups.last_ok', { when: relative(s.lastOk) }) : $t('backups.never') }}</p>
            <p class="meta">{{ s.nextRun ? $t('backups.next_run', { when: dateTime(s.nextRun) }) : $t('backups.schedule_off') }}</p>
          </div>
        </li>
      </ul>
    </section>

    <section v-if="data?.deleted.length" class="card" aria-labelledby="deleted-title">
      <h2 id="deleted-title">{{ $t('backups.deleted_title') }}</h2>
      <p class="meta">{{ $t('backups.deleted_lead') }}</p>
      <ul class="rows">
        <li v-for="b in data.deleted" :key="b.id" data-test="deleted-row">
          <InlineConfirm
            v-if="confirming === b.id"
            :question="$t('backups.erase_question', { name: b.serverName })"
            :confirm="$t('backups.erase')"
            danger
            :busy="erasing"
            @ok="erase(b.id)"
            @cancel="confirming = null"
          />
          <template v-else>
            <div>
              <p class="name">{{ b.serverName }}</p>
              <p class="meta">{{ dateTime(b.createdAt) }} · {{ bytes(b.sizeBytes) }}</p>
            </div>
            <div class="row-actions">
              <a class="link" :href="downloadUrl(b.id)" download>
                <Download :size="16" aria-hidden="true" />
                {{ $t('backups.download') }}
              </a>
              <button type="button" class="link danger" data-test="erase" @click="confirming = b.id">{{ $t('backups.erase') }}</button>
            </div>
          </template>
        </li>
      </ul>
    </section>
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
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--s-3);
}
h1 {
  font-size: var(--fs-3xl);
  font-weight: 800;
  letter-spacing: -0.015em;
}
h2 {
  font-size: var(--fs-lg);
  font-weight: 800;
}
.card {
  display: flex;
  flex-direction: column;
  gap: var(--s-3);
  padding: var(--s-6) var(--s-8);
  border-radius: var(--r-card);
  background: var(--surface);
  box-shadow: var(--shadow-card);
}
.disk {
  display: inline-flex;
  align-items: center;
  gap: var(--s-2);
  color: var(--ink-2);
  font-weight: 600;
}
.disk.low {
  color: var(--bad);
  font-weight: 700;
}
.rows {
  margin: 0;
  padding: 0;
  list-style: none;
}
.rows li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s-3);
  min-height: 64px;
  padding: var(--s-3) 0;
  border-top: 1px solid var(--line);
}
.rows li:first-child {
  border-top: 0;
}
.name {
  color: var(--ink);
  font-size: var(--fs-lg);
  font-weight: 800;
}
.times {
  text-align: right;
  font-weight: 600;
}
.meta,
.empty {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.row-actions {
  display: flex;
  gap: var(--s-1);
}
.link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 40px;
  padding: 0 var(--s-3);
  border: 0;
  border-radius: var(--r-control);
  background: transparent;
  color: var(--ink);
  font: inherit;
  font-weight: 700;
  text-decoration: none;
  cursor: pointer;
}
.link:hover {
  background: var(--ground);
}
.link.danger {
  color: var(--bad);
}
.error {
  color: var(--bad);
  font-weight: 700;
}
@media (max-width: 719px) {
  .page {
    padding: 0 var(--s-5) calc(var(--bottom-bar-h) + var(--s-8));
  }
  .card {
    padding: var(--s-5);
  }
  .times {
    text-align: left;
  }
}
</style>
