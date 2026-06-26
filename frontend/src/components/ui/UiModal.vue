<script setup lang="ts">
const props = defineProps<{ title?: string; wide?: boolean }>()
const open = defineModel<boolean>('open', { default: false })
</script>

<template>
  <Teleport to="body">
    <div v-show="open" class="ui-modal" :aria-hidden="!open" @click.self="open = false">
      <div
        class="ui-modal__panel"
        :class="{ 'ui-modal__panel--wide': props.wide }"
        role="dialog"
        aria-modal="true"
      >
        <header class="ui-modal__header">
          <h2 class="ui-modal__title">{{ title }}</h2>
          <button class="ui-modal__close" aria-label="Close" @click="open = false">&times;</button>
        </header>
        <div class="ui-modal__body">
          <slot />
        </div>
        <footer v-if="$slots.footer" class="ui-modal__footer">
          <slot name="footer" />
        </footer>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.ui-modal {
  position: fixed;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(0, 0, 0, 0.6);
  padding: var(--space-4);
  z-index: 100;
}

.ui-modal__panel {
  width: 100%;
  max-width: 480px;
  background: var(--color-surface);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-md);
}

.ui-modal__panel--wide {
  max-width: 960px;
}

.ui-modal__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-4);
  border-bottom: 1px solid var(--color-border);
}

.ui-modal__title {
  margin: 0;
  font-size: var(--text-lg);
}

.ui-modal__close {
  background: none;
  border: none;
  color: var(--color-text-muted);
  font-size: var(--text-xl);
  cursor: pointer;
}

.ui-modal__body {
  padding: var(--space-4);
}

.ui-modal__footer {
  padding: var(--space-4);
  border-top: 1px solid var(--color-border);
  display: flex;
  justify-content: flex-end;
  gap: var(--space-2);
}
</style>
