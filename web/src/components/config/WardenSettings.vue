<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ApiError } from "@/api/client";
import { patchSettings, type SettingsInput } from "@/api/settings";
import type { ServerSummary } from "@/domain/server";
import { useErrorText } from "@/composables/errors";
import { useServersStore } from "@/stores/servers";
import TextField from "../TextField.vue";
import SaveBar from "./SaveBar.vue";
import VersionPanel from "./VersionPanel.vue";
import ComposeViewer from "./ComposeViewer.vue";

// Warden's own settings of a server: its name, its RAM, and whether it
// starts with the machine. Memory takes effect at the next start.
const props = defineProps<{ server: ServerSummary }>();
const emit = defineEmits<{ dirty: [boolean] }>();
const errorText = useErrorText();
const store = useServersStore();

const original = () => ({
  name: props.server.name,
  memoryGb: String(props.server.memoryMb / 1024),
  autostart: props.server.autostart ?? true,
});
const base = ref(original());
const name = ref<string | number>(base.value.name);
const memoryGb = ref<string | number>(base.value.memoryGb);
const autostart = ref(base.value.autostart);
const errors = ref<Record<string, string>>({});
const formError = ref("");
const busy = ref(false);
const saved = ref(false);

const memoryMb = computed(() =>
  Math.round(Number(String(memoryGb.value).replace(",", ".")) * 1024),
);
const changes = computed(() => {
  const out: SettingsInput = {};
  if (String(name.value).trim() !== base.value.name) out.name = String(name.value).trim();
  if (String(memoryGb.value) !== base.value.memoryGb) out.memoryMb = memoryMb.value;
  if (autostart.value !== base.value.autostart) out.autostart = autostart.value;
  return out;
});
const count = computed(() => Object.keys(changes.value).length);
watch(count, (n) => {
  emit("dirty", n > 0);
  if (n > 0) saved.value = false;
});

function cancel() {
  name.value = base.value.name;
  memoryGb.value = base.value.memoryGb;
  autostart.value = base.value.autostart;
  errors.value = {};
  formError.value = "";
}

async function save() {
  busy.value = true;
  errors.value = {};
  formError.value = "";
  try {
    await patchSettings(props.server.id, changes.value);
    base.value = {
      name: String(name.value).trim(),
      memoryGb: String(memoryGb.value),
      autostart: autostart.value,
    };
    saved.value = true;
    await store.refresh();
  } catch (e) {
    const field = e instanceof ApiError ? e.field : undefined;
    if (field === "name" || field === "memory" || field === "memoryMb")
      errors.value[field === "name" ? "name" : "memory"] = errorText(e);
    else formError.value = errorText(e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section class="warden" data-test="warden-settings">
    <p v-if="saved && !count" class="note ok" role="status">{{ $t("config.saved") }}</p>
    <p v-if="formError" class="error" role="alert">{{ formError }}</p>
    <div class="pair">
      <TextField
        v-model="name"
        name="name"
        :label="$t('create.name')"
        :hint="$t('create.name_hint')"
        :error="errors.name"
      />
      <TextField
        v-model="memoryGb"
        name="memory"
        type="number"
        :label="$t('create.memory')"
        :hint="$t('config.warden.memory_hint')"
        :error="errors.memory"
      />
    </div>
    <label class="check">
      <input v-model="autostart" type="checkbox" data-test="autostart" />
      <span>
        <strong>{{ $t("config.warden.autostart") }}</strong>
        <span class="hint">{{ $t("config.warden.autostart_hint") }}</span>
      </span>
    </label>
    <SaveBar v-if="count" :count="count" :busy="busy" @cancel="cancel" @save="save" />
    <VersionPanel :server="server" />
    <ComposeViewer :server-id="server.id" />
  </section>
</template>

<style scoped>
.warden {
  display: flex;
  flex-direction: column;
  gap: var(--s-5);
}
.pair {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--s-4);
}
@media (max-width: 719px) {
  .pair {
    grid-template-columns: 1fr;
  }
}
.check {
  display: flex;
  align-items: flex-start;
  gap: var(--s-3);
  cursor: pointer;
}
.check input {
  width: 20px;
  height: 20px;
  margin-top: 2px;
  accent-color: var(--ink);
}
.check > span {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.hint {
  color: var(--ink-2);
  font-size: var(--fs-sm);
}
.note.ok {
  color: var(--ok);
  font-weight: 700;
}
.error {
  color: var(--bad);
  font-weight: 700;
}
</style>
