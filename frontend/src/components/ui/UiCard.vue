<script setup lang="ts">
defineProps<{ title?: string }>()
</script>

<template>
  <section class="ui-card">
    <header v-if="title || $slots.header" class="ui-card__header">
      <slot name="header">
        <h2 class="ui-card__title">{{ title }}</h2>
      </slot>
    </header>
    <div class="ui-card__body">
      <slot />
    </div>
    <footer v-if="$slots.footer" class="ui-card__footer">
      <slot name="footer" />
    </footer>
  </section>
</template>

<style scoped>
.ui-card {
  background: var(--color-surface);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

.ui-card__header {
  padding: var(--space-4);
  border-bottom: 1px solid var(--color-border);
}

.ui-card__title {
  margin: 0;
  font-size: var(--text-lg);
}

.ui-card__body {
  padding: var(--space-4);
}

.ui-card__footer {
  padding: var(--space-4);
  border-top: 1px solid var(--color-border);
}
</style>
