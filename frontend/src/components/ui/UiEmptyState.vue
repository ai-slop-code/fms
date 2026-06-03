<script setup lang="ts">
defineProps<{ title?: string; message?: string }>()
</script>

<template>
  <div class="ui-empty">
    <h3 class="ui-empty__title">{{ title ?? 'Nothing here yet' }}</h3>
    <p v-if="message" class="ui-empty__message">{{ message }}</p>
    <slot />
  </div>
</template>

<style scoped>
.ui-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-8) var(--space-4);
  text-align: center;
  color: var(--color-text-muted);
}

.ui-empty__title {
  margin: 0;
  font-size: var(--text-lg);
  color: var(--color-text);
}

.ui-empty__message {
  margin: 0;
  max-width: 360px;
}
</style>
