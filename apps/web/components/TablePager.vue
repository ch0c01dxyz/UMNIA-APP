<script setup lang="ts">
defineProps<{ offset: number; size: number; more: boolean; busy: boolean; nextLabel?: string }>()
defineEmits<{ previous: []; next: [] }>()
</script>
<template>
  <div v-if="more || offset" class="table-pager" aria-label="Halaman tabel" :aria-busy="busy">
    <button type="button" class="btn btn-secondary" :disabled="busy || offset === 0" @click="$emit('previous')">Sebelumnya</button>
    <span role="status">Halaman {{ Math.floor(offset / size) + 1 }}</span>
    <button type="button" class="btn btn-secondary" :disabled="busy || !more" @click="$emit('next')">{{ busy ? 'Memuat…' : nextLabel ?? 'Muat lebih' }}</button>
  </div>
</template>
<style scoped>
.table-pager { display: flex; align-items: baseline; gap: .75rem; flex-wrap: wrap; }
</style>
