<script setup lang="ts">
defineProps<{ variant?: 'neutral' | 'success' | 'danger' | 'warning' }>()
</script>

<template>
  <span class="ui-badge" :class="`ui-badge--${variant ?? 'neutral'}`">
    <slot />
  </span>
</template>

<style scoped>
.ui-badge {
  display: inline-flex;
  align-items: center;
  padding: var(--space-1) var(--space-2);
  border-radius: var(--radius-sm);
  font-size: var(--text-sm);
  font-weight: 600;
}

.ui-badge--neutral {
  background: var(--color-surface-2);
  color: var(--color-text-muted);
}

.ui-badge--success {
  background: rgba(46, 160, 67, 0.15);
  color: var(--color-success);
}

.ui-badge--danger {
  background: rgba(248, 81, 73, 0.15);
  color: var(--color-danger);
}

.ui-badge--warning {
  background: rgba(210, 153, 34, 0.15);
  color: var(--color-warning);
}
</style>
