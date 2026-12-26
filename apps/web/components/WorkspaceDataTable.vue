<script setup lang="ts">
defineProps<{ caption: string; headers: readonly string[]; directory?: boolean }>()
</script>

<template>
  <div class="data-table" :class="{ directory }">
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

.directory { container: directory / inline-size; border: 1px solid var(--line); border-radius: .9rem; background: var(--surface); }
.directory .table-tools { justify-content: flex-end; margin: 0; padding: .65rem 1rem; border-bottom: 1px solid var(--line); }
.directory .table-scroll { border: 0; border-radius: inherit; }
.directory caption { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
.directory th { border-top: 0; color: var(--muted); font-weight: 650; white-space: nowrap; }
.directory :deep(td) { vertical-align: middle; min-width: 0; }
.directory :deep(td.record-name) { font-weight: 650; }
.directory :deep(.amount) { font-variant-numeric: tabular-nums; white-space: nowrap; }
.directory :deep(.record-actions) { display: flex; flex-wrap: wrap; gap: .5rem; }
.directory :deep(tbody tr:nth-child(even)) { background: color-mix(in srgb, var(--wash) 42%, var(--surface)); }
.directory :deep(tr:focus-within) { box-shadow: inset 3px 0 var(--accent); }

@container directory (max-width: 44rem) {
  .directory table, .directory tbody { display: block; }
  .directory thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .directory :deep(tbody tr) { display: block; padding: .75rem 1rem; border-top: 1px solid var(--line); }
  .directory :deep(tbody tr:first-child) { border-top: 0; }
  .directory :deep(td) { display: grid; grid-template-columns: minmax(5rem, 35%) minmax(0, 1fr); align-items: baseline; gap: .5rem; border: 0; padding: .35rem 0; text-align: start; white-space: normal; overflow-wrap: anywhere; }
  .directory :deep(td)::before { content: attr(data-label); font-size: .85rem; font-weight: 500; color: var(--muted); }
  .directory :deep(td .btn), .directory :deep(td .link-button) { min-height: 44px; }
  .directory :deep(td > section) { grid-column: 1 / -1; }
}
</style>
