<script setup lang="ts">
defineProps<{ size?: 'sm' | 'md' }>()
</script>

<template>
  <span
    class="ui-spinner"
    :class="`ui-spinner--${size ?? 'md'}`"
    aria-label="Loading"
    role="status"
  />
</template>

<style scoped>
.ui-spinner {
  display: inline-block;
  border: 2px solid var(--color-border);
  border-top-color: var(--color-primary);
  border-radius: 50%;
  animation: ui-spinner-spin 0.6s linear infinite;
}

.ui-spinner--sm {
  width: 14px;
  height: 14px;
}

.ui-spinner--md {
  width: 22px;
  height: 22px;
}

@keyframes ui-spinner-spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
