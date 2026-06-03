<script setup lang="ts">
defineProps<{ columns: string[] }>()
</script>

<template>
  <table class="ui-table">
    <thead>
      <tr>
        <th v-for="col in columns" :key="col">{{ col }}</th>
      </tr>
    </thead>
    <tbody>
      <slot />
    </tbody>
  </table>
</template>

<style scoped>
.ui-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-base);
}

.ui-table :deep(th),
.ui-table :deep(td) {
  padding: var(--space-2) var(--space-3);
  text-align: left;
  border-bottom: 1px solid var(--color-border);
}

.ui-table :deep(th) {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  font-weight: 600;
}
</style>
