<script setup lang="ts">
defineProps<{ caption: string; headers: readonly string[] }>()
</script>

<template>
  <div class="data-table">
    <div v-if="$slots.tools" class="table-tools"><slot name="tools" /></div>
    <div class="table-scroll" tabindex="0" role="region" :aria-label="caption">
      <table>
        <caption>{{ caption }}</caption>
        <thead><tr><th v-for="header in headers" :key="header" scope="col">{{ header }}</th></tr></thead>
        <tbody><slot /></tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.data-table { min-width: 0; margin-block: .85rem; }
.table-tools { display: flex; align-items: center; flex-wrap: wrap; gap: .6rem; margin-bottom: .65rem; }
.table-scroll { max-width: 100%; overflow-x: auto; border: 1px solid var(--line); border-radius: .7rem; background: var(--surface); }
table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; text-align: start; }
caption { padding: .8rem 1rem; text-align: start; font-weight: 650; }
th { background: var(--wash); font-size: .875rem; color: var(--ink); text-align: start; }
th, :deep(td) { padding: .7rem .9rem; border-top: 1px solid var(--line); vertical-align: top; overflow-wrap: break-word; }
:deep(td) { min-width: 7rem; }
:deep(td .btn) { margin: 0; }
tbody :deep(tr:focus-within) { background: var(--warm); }
@media (hover: hover) { tbody :deep(tr:hover) { background: var(--wash); } }
@media (max-width: 40rem) { th, :deep(td) { padding: .6rem .7rem; } }
</style>
